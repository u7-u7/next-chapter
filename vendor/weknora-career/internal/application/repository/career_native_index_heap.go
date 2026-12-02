package repository

import (
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

type nativeIndexHeapState struct {
	CorpusID, SubjectID string
	TenantID            uint64
	RelationFilenode    uint32
	Generation          int64
	NeedsRebuild        bool
	Attempts            int
}

func (nativeIndexHeapState) TableName() string { return "career_native_index_heap_states" }

func nativeIndexHeapReady(tx *gorm.DB, c nativeIndexCorpus) error {
	var ready bool
	e := tx.Raw(`SELECT EXISTS(SELECT 1 FROM career_native_index_heap_states h JOIN career_native_index_corpora c ON c.id=h.corpus_id
 WHERE h.corpus_id=? AND h.tenant_id=? AND h.subject_id=? AND NOT h.needs_rebuild
 AND h.generation<=c.generation AND h.relation_filenode=pg_catalog.pg_relation_filenode(c.relation_oid))`, c.ID, c.TenantID, c.SubjectID).Scan(&ready).Error
	if e != nil {
		return e
	}
	if !ready {
		return types.ErrCareerNativeIndexUnavailable
	}
	return nil
}

func (r *careerNativeIndexMaintenanceRepository) repairHeapNext(ctx context.Context, db *gorm.DB) (bool, error) {
	var installed bool
	if e := db.Raw("SELECT to_regclass('career_native_index_heap_states') IS NOT NULL").Scan(&installed).Error; e != nil {
		return false, nativeIndexSafeError(ctx, e)
	}
	if !installed {
		return false, nil
	} // Older metadata-only never-published cleanup remains valid.
	var task nativeIndexHeapState
	q := db.Table("career_native_index_heap_states AS h").Select("h.*").Joins("JOIN career_native_index_corpora c ON c.id=h.corpus_id").Where("h.needs_rebuild OR h.relation_filenode<>pg_catalog.pg_relation_filenode(c.relation_oid)").Order("h.attempts,c.updated_at,c.id").Limit(1).Find(&task)
	if q.Error != nil {
		return false, nativeIndexSafeError(ctx, q.Error)
	}
	if q.RowsAffected == 0 {
		return false, nil
	}
	repaired := false
	e := db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("SET LOCAL statement_timeout='25s'; SET LOCAL lock_timeout='5s'").Error; e != nil {
			return e
		}
		var quota types.CareerSourceQuota
		s := types.CareerScope{TenantID: task.TenantID, SubjectID: task.SubjectID}
		if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&quota).Error; e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return nil
			}
			return e
		}
		var c nativeIndexCorpus
		q := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", task.CorpusID).Limit(1).Find(&c)
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected == 0 {
			return nil
		}
		if e := nativeIndexHeapReady(tx, c); e == nil {
			return nil
		} else if !errors.Is(e, types.ErrCareerNativeIndexUnavailable) {
			return e
		}
		if e := nativeIndexCheckCatalog(tx, c); e != nil {
			return e
		}
		if e := nativeIndexRebuildCorpus(tx, c); e != nil {
			return e
		}
		if e := nativeIndexHeapReady(tx, c); e != nil {
			return e
		}
		repaired = true
		return ctx.Err()
	})
	if e != nil {
		fresh, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if retry, err := r.root(fresh); err == nil {
			_ = retry.Model(&nativeIndexHeapState{}).Where("corpus_id=? AND attempts=?", task.CorpusID, task.Attempts).Updates(map[string]any{"attempts": task.Attempts + 1, "error_code": "cleanup_unavailable"}).Error
		}
		return false, nativeIndexSafeError(ctx, e)
	}
	return repaired, nil
}
