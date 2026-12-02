package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

var errNativeCleanupIdentity = errors.New("private cleanup identity mismatch")
var errNativeCleanupLease = errors.New("private cleanup lease expired")

type careerNativeIndexMaintenanceRepository struct{ db *gorm.DB }

func NewCareerNativeIndexMaintenanceRepository(db *gorm.DB) interfaces.CareerNativeIndexMaintenanceRepository {
	return &careerNativeIndexMaintenanceRepository{db: db}
}

// Reject caller-owned transactions: reindex must see a COMMITTED deletion in
// a fresh transaction, not a nested Gorm savepoint in the deleting transaction.
func (r *careerNativeIndexMaintenanceRepository) root(ctx context.Context) (*gorm.DB, error) {
	if e := extractionWorkerContext(ctx); e != nil {
		return nil, e
	}
	if r == nil || r.db == nil || r.db.Statement == nil {
		return nil, types.ErrCareerNativeIndexUnavailable
	}
	if _, nested := r.db.Statement.ConnPool.(gorm.TxCommitter); nested {
		return nil, types.ErrCareerNativeInvalid
	}
	return r.db.Session(&gorm.Session{Logger: logger.Discard}).WithContext(ctx), nil
}

type nativeIndexCleanup struct {
	CorpusID, OwnerKey, RelationName, IndexName, State string
	CorpusGeneration                                   int64
	RelationOID                                        uint32 `gorm:"column:relation_oid"`
	IndexOID                                           uint32 `gorm:"column:index_oid"`
	Attempts                                           int
	LeaseToken                                         *string
	LeaseUntil                                         *time.Time
}

func (nativeIndexCleanup) TableName() string { return "career_native_index_cleanup" }

func (r *careerNativeIndexMaintenanceRepository) ClaimCleanup(ctx context.Context) (*types.CareerNativeIndexCleanupLease, error) {
	if e := extractionWorkerContext(ctx); e != nil {
		return nil, e
	}
	bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	db, e := r.root(bounded)
	if e != nil {
		return nil, e
	}
	var lease *types.CareerNativeIndexCleanupLease
	e = db.Transaction(func(tx *gorm.DB) error {
		var task nativeIndexCleanup
		q := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("state='pending' OR (state='running' AND lease_until<clock_timestamp())").Order("attempts,created_at,corpus_id").Limit(1).Find(&task)
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected == 0 {
			return nil
		}
		token := uuid.NewString()
		updated := tx.Model(&nativeIndexCleanup{}).Where("corpus_id=?", task.CorpusID).Updates(map[string]any{"state": "running", "attempts": task.Attempts + 1, "lease_token": token, "lease_until": gorm.Expr("clock_timestamp()+interval '1 minute'"), "error_code": ""})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return types.ErrCareerConflict
		}
		lease = &types.CareerNativeIndexCleanupLease{CorpusID: task.CorpusID, Token: token}
		return bounded.Err()
	})
	if e != nil {
		return nil, nativeIndexSafeError(bounded, e)
	}
	return lease, nil
}

func (r *careerNativeIndexMaintenanceRepository) CompleteCleanup(ctx context.Context, lease types.CareerNativeIndexCleanupLease) (bool, error) {
	if e := extractionWorkerContext(ctx); e != nil {
		return false, e
	}
	if !structureID(lease.CorpusID) || !structureID(lease.Token) {
		return false, types.ErrCareerNativeInvalid
	}
	bounded, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	db, e := r.root(bounded)
	if e != nil {
		return false, e
	}
	completed := false
	e = db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("SET LOCAL statement_timeout='25s'; SET LOCAL lock_timeout='5s'").Error; e != nil {
			return e
		}
		var task nativeIndexCleanup
		q := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("corpus_id=? AND state='running' AND lease_token=? AND lease_until>clock_timestamp()", lease.CorpusID, lease.Token).Limit(1).Find(&task)
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected == 0 {
			return nil
		}
		if e := nativeIndexRemoveOrphan(tx, task); e != nil {
			return e
		}
		q = tx.Model(&nativeIndexCleanup{}).Where("corpus_id=? AND state='running' AND lease_token=? AND lease_until>clock_timestamp()", lease.CorpusID, lease.Token).Updates(map[string]any{"state": "verified_online", "lease_token": nil, "lease_until": nil, "verified_at": gorm.Expr("clock_timestamp()"), "error_code": ""})
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected != 1 {
			return errNativeCleanupLease
		}
		completed = true
		return bounded.Err()
	})
	if e == nil {
		return completed, nil
	}
	if errors.Is(e, errNativeCleanupLease) {
		return false, nil
	}
	r.releaseCleanup(ctx, lease, e)
	return false, nativeIndexSafeError(bounded, e)
}

func (r *careerNativeIndexMaintenanceRepository) releaseCleanup(ctx context.Context, lease types.CareerNativeIndexCleanupLease, cause error) {
	// If cancellation prevented cleanup, best-effort release uses a short fresh
	// context. A failed release retains the lease for normal expiry/reclaim.
	fresh, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	db, e := r.root(fresh)
	if e != nil {
		return
	}
	code := "cleanup_unavailable"
	if errors.Is(cause, errNativeCleanupIdentity) {
		code = "identity_mismatch"
	}
	_ = db.Model(&nativeIndexCleanup{}).Where("corpus_id=? AND state='running' AND lease_token=?", lease.CorpusID, lease.Token).Updates(map[string]any{"state": "pending", "lease_token": nil, "lease_until": nil, "error_code": code}).Error
}

func nativeIndexRemoveOrphan(tx *gorm.DB, task nativeIndexCleanup) error {
	if !structureID(task.CorpusID) || task.RelationName != "source_"+strings.ReplaceAll(task.CorpusID, "-", "") || task.IndexName != "search_"+strings.ReplaceAll(task.CorpusID, "-", "") {
		return errNativeCleanupIdentity
	}
	var live bool
	if e := tx.Raw("SELECT EXISTS(SELECT 1 FROM career_native_index_corpora WHERE id=? OR relation_oid=?::oid OR index_oid=?::oid)", task.CorpusID, task.RelationOID, task.IndexOID).Scan(&live).Error; e != nil {
		return e
	}
	if live {
		return errNativeCleanupIdentity
	}
	if e := tx.Exec("SELECT pg_advisory_xact_lock(1667330657,1)").Error; e != nil {
		return e
	}
	absent, e := nativeIndexOrphanCatalog(tx, task)
	if e != nil {
		return e
	}
	if absent {
		return nil
	}
	// Lock by the validated name, then recheck OIDs. A concurrent rename or
	// replacement can at most cause a failed retry, never a drop of its replacement.
	if e = tx.Exec("LOCK TABLE career_private." + task.RelationName + " IN ACCESS EXCLUSIVE MODE").Error; e != nil {
		return e
	}
	if _, e = nativeIndexOrphanCatalog(tx, task); e != nil {
		return e
	}
	var rows int64
	if e = tx.Table("career_private.corpus_chunks").Where("corpus_id=?", task.CorpusID).Count(&rows).Error; e != nil {
		return e
	}
	if rows != 0 {
		return errNativeCleanupIdentity
	}
	return tx.Exec("DROP TABLE career_private." + task.RelationName + " RESTRICT").Error
}

func nativeIndexOrphanCatalog(tx *gorm.DB, task nativeIndexCleanup) (bool, error) {
	var state struct {
		TablePresent, IndexPresent bool
		NamedTable, NamedIndex     uint32
	}
	e := tx.Raw(`SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_class WHERE oid=?::oid) AS table_present,
 EXISTS(SELECT 1 FROM pg_catalog.pg_class WHERE oid=?::oid) AS index_present,
 coalesce(to_regclass(?)::oid,0) AS named_table,coalesce(to_regclass(?)::oid,0) AS named_index`, task.RelationOID, task.IndexOID, "career_private."+task.RelationName, "career_private."+task.IndexName).Scan(&state).Error
	if e != nil {
		return false, e
	}
	if !state.TablePresent && !state.IndexPresent && state.NamedTable == 0 && state.NamedIndex == 0 {
		return true, nil
	}
	if !state.TablePresent || state.NamedTable != task.RelationOID || (state.IndexPresent && state.NamedIndex != task.IndexOID) || (!state.IndexPresent && state.NamedIndex != 0) {
		return false, errNativeCleanupIdentity
	}
	var valid bool
	e = tx.Raw(`SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_class t JOIN pg_catalog.pg_namespace n ON n.oid=t.relnamespace
 JOIN pg_catalog.pg_inherits h ON h.inhrelid=t.oid
 WHERE t.oid=?::oid AND t.relname=? AND n.nspname='career_private' AND t.relispartition
 AND h.inhparent='career_private.corpus_chunks'::regclass
 AND pg_catalog.pg_get_expr(t.relpartbound,t.oid)=format('FOR VALUES IN (%L)',?::text)
 AND (NOT EXISTS(SELECT 1 FROM pg_catalog.pg_class WHERE oid=?::oid) OR EXISTS(
 SELECT 1 FROM pg_catalog.pg_index i JOIN pg_catalog.pg_class x ON x.oid=i.indexrelid JOIN pg_catalog.pg_am a ON a.oid=x.relam
 WHERE i.indrelid=t.oid AND x.oid=?::oid AND x.relname=? AND x.relnamespace=t.relnamespace AND a.amname='bm25'
 AND EXISTS(SELECT 1 FROM pg_catalog.pg_depend d JOIN pg_catalog.pg_extension ext ON d.refclassid='pg_catalog.pg_extension'::regclass AND d.refobjid=ext.oid
 WHERE d.classid='pg_catalog.pg_am'::regclass AND d.objid=a.oid AND d.deptype='e' AND ext.extname='pg_search'))))`, task.RelationOID, task.RelationName, task.CorpusID, task.IndexOID, task.IndexOID, task.IndexName).Scan(&valid).Error
	if e != nil {
		return false, e
	}
	if !valid {
		return false, errNativeCleanupIdentity
	}
	return false, nil
}

type nativeIndexPurgeReceipt struct {
	IntentID, PolicyID, SubjectID, Method string
	TenantID                              uint64
	TargetGeneration, TombstoneGeneration int64
	CorpusID                              *string
	CorpusGeneration                      *int64
	RelationOID                           *uint32 `gorm:"column:relation_oid"`
	IndexOID                              *uint32 `gorm:"column:index_oid"`
	OldFilenode, NewFilenode              *uint32
}

func (nativeIndexPurgeReceipt) TableName() string { return "career_native_index_purge_receipts" }

func nativeIndexReceipt(d types.CareerNativePurgeIntent, method string) nativeIndexPurgeReceipt {
	return nativeIndexPurgeReceipt{IntentID: d.ID, PolicyID: d.PolicyID, TargetGeneration: d.TargetGeneration, TombstoneGeneration: d.TombstoneGeneration, TenantID: d.TenantID, SubjectID: d.SubjectID, Method: method}
}

type nativeIndexPurgeTask struct {
	types.CareerNativePurgeIntent
	Attempts int
}

func (nativeIndexPurgeTask) TableName() string { return "career_native_purge_intents" }

func (r *careerNativeIndexMaintenanceRepository) RebuildNext(ctx context.Context) (bool, error) {
	if e := extractionWorkerContext(ctx); e != nil {
		return false, e
	}
	bounded, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	db, e := r.root(bounded)
	if e != nil {
		return false, e
	}
	if repaired, e := r.repairHeapNext(bounded, db); e != nil || repaired {
		return repaired, e
	}
	var candidate nativeIndexPurgeTask
	q := db.Table("career_native_purge_intents AS d").Where(`d.state='pending' AND (
 NOT EXISTS(SELECT 1 FROM career_native_index_publications p WHERE p.policy_id=d.policy_id)
 OR EXISTS(SELECT 1 FROM career_native_index_publications p JOIN career_native_index_corpora c ON c.id=p.corpus_id WHERE p.policy_id=d.policy_id)
 OR EXISTS(SELECT 1 FROM career_native_index_publications p JOIN career_native_index_cleanup c ON c.corpus_id=p.corpus_id WHERE p.policy_id=d.policy_id AND c.state='verified_online'))`).Order("d.attempts,d.created_at,d.id").Limit(1).Find(&candidate)
	if q.Error != nil {
		return false, nativeIndexSafeError(bounded, q.Error)
	}
	if q.RowsAffected == 0 {
		return false, nil
	}
	completed := false
	e = db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("SET LOCAL statement_timeout='25s'; SET LOCAL lock_timeout='5s'").Error; e != nil {
			return e
		}
		// Existing quota lock, not an INSERT or active-membership lookup: cleanup
		// cannot resurrect an owner or get stuck merely because access was revoked.
		s := types.CareerScope{TenantID: candidate.TenantID, SubjectID: candidate.SubjectID}
		var quota types.CareerSourceQuota
		if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&quota).Error; e != nil {
			return e
		}
		var d types.CareerNativePurgeIntent
		q := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND state='pending'", candidate.ID).Limit(1).Find(&d)
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected == 0 {
			return nil
		}
		var err error
		completed, err = nativeIndexRebuildIntent(tx, d)
		if err != nil {
			return err
		}
		return bounded.Err()
	})
	if e != nil {
		r.retryPurge(ctx, candidate)
		return false, nativeIndexSafeError(bounded, e)
	}
	return completed, nil
}

func (r *careerNativeIndexMaintenanceRepository) retryPurge(ctx context.Context, d nativeIndexPurgeTask) {
	fresh, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	db, e := r.root(fresh)
	if e != nil {
		return
	}
	// Fewer-attempt tasks run first. A damaged old corpus cannot indefinitely
	// starve another owner's deletions; a stale failure cannot overwrite completion.
	_ = db.Model(&nativeIndexPurgeTask{}).Where("id=? AND state='pending' AND attempts=?", d.ID, d.Attempts).Updates(map[string]any{"attempts": d.Attempts + 1, "error_code": "cleanup_unavailable"}).Error
}

func nativeIndexRebuildIntent(tx *gorm.DB, d types.CareerNativePurgeIntent) (bool, error) {
	var p nativeIndexPublication
	e := tx.Take(&p, "policy_id=? AND tenant_id=? AND subject_id=?", d.PolicyID, d.TenantID, d.SubjectID).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		receipt := nativeIndexReceipt(d, "never_published")
		return true, tx.Create(&receipt).Error
	}
	if e != nil {
		return false, e
	}
	if p.RetiredAt == nil || p.PolicyGeneration != d.TargetGeneration {
		return false, types.ErrCareerConflict
	}
	var c nativeIndexCorpus
	e = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&c, "id=? AND tenant_id=? AND subject_id=?", p.CorpusID, d.TenantID, d.SubjectID).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return nativeIndexRemovedReceipt(tx, d, p)
	}
	if e != nil {
		return false, e
	}
	if e = nativeIndexCheckCatalog(tx, c); e != nil {
		return false, e
	}
	if e = nativeIndexRebuildCorpus(tx, c); e != nil {
		return false, e
	}
	var count int64
	e = tx.Model(&nativeIndexPurgeReceipt{}).Where("intent_id=? AND method='index_rebuilt'", d.ID).Count(&count).Error
	if e != nil {
		return false, e
	}
	if count != 1 {
		return false, types.ErrCareerConflict
	}
	return true, nil
}

func nativeIndexRebuildCorpus(tx *gorm.DB, c nativeIndexCorpus) error {
	if e := nativeIndexRefreshHeap(tx, c); e != nil {
		return e
	}
	if e := tx.Exec(fmt.Sprintf("REINDEX INDEX career_private.%s", c.IndexName)).Error; e != nil {
		return e
	}
	var fresh uint32
	if e := tx.Raw("SELECT pg_catalog.pg_relation_filenode(?::oid)", c.IndexOID).Scan(&fresh).Error; e != nil {
		return e
	}
	if fresh == 0 || fresh == c.IndexFilenode {
		return types.ErrCareerConflict
	}
	q := tx.Model(&nativeIndexCorpus{}).Where("id=? AND generation=? AND index_filenode=?::oid", c.ID, c.Generation, c.IndexFilenode).Updates(map[string]any{"generation": c.Generation + 1, "index_filenode": fresh, "updated_at": gorm.Expr("GREATEST(clock_timestamp(), updated_at)")})
	if q.Error != nil {
		return q.Error
	}
	if q.RowsAffected != 1 {
		return types.ErrCareerConflict
	}
	c.Generation++
	c.IndexFilenode = fresh
	return nativeIndexCheckCatalog(tx, c)
}

// Old unrelated MVCC snapshots can make REINDEX include recently-dead tuples.
// Stage only currently visible, owner-bound rows, then transactionally replace
// the heap while retaining IDs/provenance. No original or shared KB is touched.
func nativeIndexRefreshHeap(tx *gorm.DB, c nativeIndexCorpus) error {
	name := "career_heap_keep_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	columns := "corpus_id,id,tenant_id,subject_id,policy_id,policy_generation,source_sha256,text_sha256,span_start,span_end,content,chunk_sha256,created_at"
	if e := tx.Exec(fmt.Sprintf("CREATE TEMP TABLE %s ON COMMIT DROP AS SELECT %s FROM career_private.%s WHERE corpus_id=? AND tenant_id=? AND subject_id=?", name, columns, c.RelationName), c.ID, c.TenantID, c.SubjectID).Error; e != nil {
		return e
	}
	var counts struct{ Original, Kept int64 }
	if e := tx.Raw(fmt.Sprintf("SELECT (SELECT count(*) FROM career_private.%s) AS original,(SELECT count(*) FROM pg_temp.%s) AS kept", c.RelationName, name)).Scan(&counts).Error; e != nil {
		return e
	}
	if counts.Original != counts.Kept {
		return types.ErrCareerConflict
	}
	if e := tx.Exec("TRUNCATE TABLE ONLY career_private." + c.RelationName + " CONTINUE IDENTITY RESTRICT").Error; e != nil {
		return e
	}
	inserted := tx.Exec(fmt.Sprintf("INSERT INTO career_private.%s(%s) OVERRIDING SYSTEM VALUE SELECT %s FROM pg_temp.%s", c.RelationName, columns, columns, name))
	if inserted.Error != nil {
		return inserted.Error
	}
	if inserted.RowsAffected != counts.Kept {
		return types.ErrCareerConflict
	}
	return nil
}

func nativeIndexRemovedReceipt(tx *gorm.DB, d types.CareerNativePurgeIntent, p nativeIndexPublication) (bool, error) {
	var task nativeIndexCleanup
	q := tx.Where("corpus_id=? AND state='verified_online'", p.CorpusID).Limit(1).Find(&task)
	if q.Error != nil {
		return false, q.Error
	}
	if q.RowsAffected == 0 {
		return false, nil
	}
	receipt := nativeIndexReceipt(d, "corpus_removed")
	receipt.CorpusID = &task.CorpusID
	receipt.CorpusGeneration = &task.CorpusGeneration
	receipt.RelationOID = &task.RelationOID
	receipt.IndexOID = &task.IndexOID
	return true, tx.Create(&receipt).Error
}
