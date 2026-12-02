package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

func (r *careerRetentionRepository) workerTransaction(ctx context.Context, fn func(*gorm.DB) error) error {
	if err := extractionWorkerContext(ctx); err != nil {
		return err
	}
	if r == nil || r.db == nil || r.db.Statement == nil || r.db.Dialector.Name() != "postgres" {
		return types.ErrCareerRetentionUnavailable
	}
	if _, nested := r.db.Statement.ConnPool.(gorm.TxCommitter); nested {
		return types.ErrCareerRetentionUnavailable
	}
	bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := r.db.Session(&gorm.Session{Logger: logger.Discard}).WithContext(bounded).Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("SET LOCAL lock_timeout='1s'").Error; e != nil {
			return e
		}
		return fn(tx)
	})
	return retentionSafe(bounded, err)
}

func (r *careerRetentionRepository) PurgeExpiredPreviews(ctx context.Context) error {
	return r.workerTransaction(ctx, func(tx *gorm.DB) error {
		return tx.Exec("DELETE FROM career_retention_previews WHERE id IN (SELECT id FROM career_retention_previews WHERE consumed_at IS NULL AND expires_at<=clock_timestamp() ORDER BY expires_at,id LIMIT 100 FOR UPDATE SKIP LOCKED)").Error
	})
}

// Lock only the quota in the candidate scan. Locking a policy first would
// invert web-write lock order. SKIP LOCKED also lets other owners make progress.
const retentionWorkerOwnerSQL = `SELECT q.tenant_id,q.subject_id FROM career_source_quotas q
 JOIN career_retention_policies p ON p.tenant_id=q.tenant_id AND p.subject_id=q.subject_id
 WHERE p.enabled AND EXISTS(SELECT 1 FROM career_documents d
 WHERE d.tenant_id=p.tenant_id AND d.subject_id=p.subject_id AND
 ((d.kind='resume' AND p.resume_days>0 AND d.updated_at+p.resume_days*interval '24 hours'<=clock_timestamp())
 OR(d.kind='job' AND p.job_days>0 AND d.updated_at+p.job_days*interval '24 hours'<=clock_timestamp())))
 ORDER BY p.last_run_at NULLS FIRST,p.tenant_id,p.subject_id LIMIT 1 FOR UPDATE OF q SKIP LOCKED`

func retentionRootHash(s types.CareerScope, doc types.CareerDocument) string {
	return structureDigest(fmt.Sprintf("career-retention/sources/v1\n%d\n%s\n%s\n%s", s.TenantID, s.SubjectID, doc.Kind, doc.ID))
}

// The cursor is an opaque, stable root hash, not its title/body or raw ID.
// Advancing it after both success and failure lets valid due work pass a
// repeatedly failing root. The ring wraps so failed roots are still retried.
const retentionRootHashSQL = "encode(sha256(convert_to('career-retention/sources/v1'||chr(10)||tenant_id::text||chr(10)||subject_id||chr(10)||kind||chr(10)||id::text,'UTF8')),'hex')"

func retentionWorkDue(tx *gorm.DB, s types.CareerScope, policy *careerRetentionPolicyRecord, at time.Time) ([]types.CareerDocument, error) {
	rows := []types.CareerDocument{}
	query := documentScope(tx, s).Where(retentionDueWhere, policy.ResumeDays, policy.ResumeDays, at, policy.JobDays, policy.JobDays, at)
	order := "CASE WHEN " + retentionRootHashSQL + ">? THEN 0 ELSE 1 END," + retentionRootHashSQL
	err := query.Clauses(clause.OrderBy{Expression: clause.Expr{SQL: order, Vars: []any{policy.ScanCursor}, WithoutParentheses: true}}).Limit(1).Find(&rows).Error
	return rows, err
}

func retentionRecordDeletion(tx *gorm.DB, s types.CareerScope, policy *careerRetentionPolicyRecord, doc types.CareerDocument, graph *types.CareerDeletionImpactPreview, now time.Time) error {
	maySend := false
	for _, item := range graph.Items {
		maySend = maySend || item.DeliveryMayHaveOccurred
	}
	rootHash := retentionRootHash(s, doc)
	event := careerRetentionEventRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, Kind: doc.Kind, RootHash: rootHash, PolicyRevision: policy.Revision, DeletedAt: now, ImpactCounts: graph.Counts, DeliveryMayHaveOccurred: maySend}
	if err := tx.Create(&event).Error; err != nil {
		return err
	}
	updated := documentScope(tx, s).Table("career_retention_policies").Where("revision=? AND enabled", policy.Revision).Updates(map[string]any{"deleted_sources": gorm.Expr("deleted_sources+1"), "last_run_at": now, "last_safe_code": "", "scan_cursor": rootHash})
	if updated.Error != nil {
		return updated.Error
	}
	if updated.RowsAffected != 1 {
		return types.ErrCareerConflict
	}
	// These display events do not authorize anything. Consent receipts, model
	// reservations and existing source/projection tombstones are never evicted.
	return tx.Exec("DELETE FROM career_retention_events WHERE id IN (SELECT id FROM career_retention_events WHERE tenant_id=? AND subject_id=? ORDER BY deleted_at DESC,id DESC OFFSET 100)", s.TenantID, s.SubjectID).Error
}

func (r *careerRetentionRepository) recordFailure(ctx context.Context, s types.CareerScope, revision int64, cursor string) {
	if ctx == nil || ctx.Err() != nil || s.TenantID == 0 || revision < 1 {
		return
	}
	bounded, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	// Failure reporting is best effort and cannot override a policy disabled or
	// replaced while the failed deletion transaction released its owner lock.
	_ = r.workerTransaction(bounded, func(tx *gorm.DB) error {
		var quota types.CareerSourceQuota
		q := tx.Raw("SELECT tenant_id,subject_id FROM career_source_quotas WHERE tenant_id=? AND subject_id=? FOR UPDATE SKIP LOCKED", s.TenantID, s.SubjectID).Scan(&quota)
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected == 0 {
			return nil
		}
		policy, err := retentionPolicy(tx, s)
		if err != nil {
			return err
		}
		if !policy.Enabled || policy.Revision != revision {
			return nil
		}
		updates := map[string]any{"last_run_at": gorm.Expr("GREATEST(clock_timestamp(),last_run_at)"), "last_safe_code": "cleanup_failed"}
		if cursor != "" {
			updates["scan_cursor"] = cursor
		}
		return documentScope(tx, s).Table("career_retention_policies").Updates(updates).Error
	})
}

func (r *careerRetentionRepository) Sweep(ctx context.Context) (deleted bool, err error) {
	var scope types.CareerScope
	var revision int64
	var cursor string
	err = r.workerTransaction(ctx, func(tx *gorm.DB) error {
		q := tx.Raw(retentionWorkerOwnerSQL).Scan(&scope)
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected == 0 {
			return nil
		}
		policy, e := retentionPolicy(tx, scope)
		if e != nil {
			return e
		}
		if !policy.Enabled {
			return nil
		}
		revision = policy.Revision
		now, e := retentionNow(tx)
		if e != nil {
			return e
		}
		rows, e := retentionWorkDue(tx, scope, policy, now)
		if e != nil || len(rows) == 0 {
			return e
		}
		doc := rows[0]
		cursor = retentionRootHash(scope, doc)
		target := types.CareerDeletionTarget{Kind: doc.Kind, ID: doc.ID, ExpectedRevision: doc.Revision, Operation: "delete"}
		graph, e := careerDeletionGraphForRetention(tx, scope, target)
		if e != nil {
			return e
		}
		if e = careerDeleteVerifiedTarget(tx, scope, target); e != nil {
			return e
		}
		if e = careerDeletionAbsent(tx, scope, graph.Items); e != nil {
			return e
		}
		if policy.LastRunAt != nil && now.Before(*policy.LastRunAt) {
			now = *policy.LastRunAt
		}
		if e = retentionRecordDeletion(tx, scope, policy, doc, graph, now); e != nil {
			return e
		}
		deleted = true
		return nil
	})
	if err != nil {
		deleted = false
		// An internal operation deadline must advance fair retry progress while
		// the parent is alive. A stopped parent must not start another write.
		if ctx != nil && ctx.Err() == nil && !errors.Is(err, context.Canceled) {
			r.recordFailure(ctx, scope, revision, cursor)
		}
	}
	return
}
