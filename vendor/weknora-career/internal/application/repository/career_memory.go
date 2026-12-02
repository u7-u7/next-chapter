package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	domain "github.com/Tencent/WeKnora/internal/careermemory"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type careerMemoryRepository struct{ db *gorm.DB }

func NewCareerMemoryRepository(db *gorm.DB) interfaces.CareerMemoryRepository {
	return &careerMemoryRepository{db}
}
func (r *careerMemoryRepository) owned(ctx context.Context, fn func(*gorm.DB, types.CareerScope) error) error {
	return (&careerMatchRepository{r.db}).transaction(ctx, fn)
}
func memoryFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerMemoryRecord, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var row types.CareerMemoryRecord
	if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&row).Error; e != nil {
		return nil, structureNotFound(e)
	}
	return &row, nil
}
func memoryRead(tx *gorm.DB, s types.CareerScope, row *types.CareerMemoryRecord, revision int64) (*types.CareerMemoryView, error) {
	if revision == 0 {
		revision = row.CurrentRevision
	}
	var snap types.CareerMemorySnapshotRecord
	if e := documentScope(tx, s).Where("memory_id=? AND revision=?", row.ID, revision).Take(&snap).Error; e != nil {
		return nil, structureNotFound(e)
	}
	if snap.Content.ID != row.ID || snap.Content.Revision != revision {
		return nil, types.ErrCareerConflict
	}
	if e := domain.ValidateSnapshot(&snap.Content); e != nil {
		return nil, e
	}
	state, evidence, e := memorySources(tx, s, row, snap.Content.SourceRefs)
	if e != nil {
		return nil, e
	}
	use, pub, e := careerMemoryContextUsage(tx, s, row.ID)
	if e != nil {
		return nil, e
	}
	return &types.CareerMemoryView{CareerMemorySnapshot: snap.Content, SourceState: state, SourceEvidence: evidence, Storage: "private_db", ContextUse: use, IndexState: "not_indexed", ExternalPublication: pub}, nil
}
func memoryFingerprint(op, id string, in any) (string, error) {
	b, e := json.Marshal(struct {
		Operation, ID string
		Input         any
	}{op, id, in})
	if e != nil {
		return "", types.ErrCareerMemoryInvalid
	}
	if len(b) > types.CareerMemoryMaxRequestBytes {
		return "", types.ErrCareerMemoryLimit
	}
	return structureDigest(string(b)), nil
}
func memoryReceipt(tx *gorm.DB, s types.CareerScope, key, fp, op string) (*types.CareerMemoryReceipt, error) {
	if !validExtractionDigest(key) {
		return nil, types.ErrCareerMemoryInvalid
	}
	var rec types.CareerMemoryReceipt
	e := documentScope(tx, s).Where("request_key=?", key).Take(&rec).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	if rec.Fingerprint == "" {
		return nil, types.ErrCareerNotFound
	}
	if rec.Fingerprint != fp || rec.Operation != op {
		return nil, types.ErrCareerConflict
	}
	return &rec, nil
}
func memoryReplay(tx *gorm.DB, s types.CareerScope, rec *types.CareerMemoryReceipt) (*types.CareerMemoryView, error) {
	if rec.Deleted || rec.MemoryID == nil || rec.Revision == nil {
		return nil, types.ErrCareerNotFound
	}
	row, e := memoryFind(tx, s, *rec.MemoryID)
	if e != nil {
		return nil, e
	}
	return memoryRead(tx, s, row, *rec.Revision)
}
func memoryCapacity(tx *gorm.DB, s types.CareerScope, size int64) error {
	var total, n int64
	if e := documentScope(tx, s).Model(&types.CareerMemorySnapshotRecord{}).Select("COALESCE(SUM(byte_size),0)").Scan(&total).Error; e != nil {
		return e
	}
	if total+size > types.CareerMemoryMaxOwnerBytes {
		return types.ErrCareerMemoryLimit
	}
	if e := documentScope(tx, s).Model(&types.CareerMemoryReceipt{}).Count(&n).Error; e != nil {
		return e
	}
	if n >= 10000 {
		return types.ErrCareerMemoryLimit
	}
	return nil
}
func memoryPersist(tx *gorm.DB, s types.CareerScope, row *types.CareerMemoryRecord, next *types.CareerMemorySnapshot, op, key, fp string, creating bool) (*types.CareerMemoryView, error) {
	if e := domain.ValidateSnapshot(next); e != nil {
		return nil, e
	}
	raw, e := json.Marshal(next)
	if e != nil {
		return nil, types.ErrCareerMemoryInvalid
	}
	if len(raw) > types.CareerMemoryMaxSnapshotBytes {
		return nil, types.ErrCareerMemoryLimit
	}
	if e = memoryCapacity(tx, s, int64(len(raw))); e != nil {
		return nil, e
	}
	if !creating {
		q := documentScope(tx, s).Model(&types.CareerMemoryRecord{}).Where("id=? AND current_revision=?", row.ID, row.CurrentRevision).Updates(map[string]any{"current_revision": next.Revision, "updated_at": next.UpdatedAt})
		if q.Error != nil {
			return nil, q.Error
		}
		if q.RowsAffected != 1 {
			return nil, types.ErrCareerConflict
		}
	}
	snap := types.CareerMemorySnapshotRecord{MemoryID: row.ID, Revision: next.Revision, TenantID: s.TenantID, SubjectID: s.SubjectID, Operation: op, Content: *next, ByteSize: int64(len(raw)), CreatedAt: next.UpdatedAt}
	if e = tx.Create(&snap).Error; e != nil {
		return nil, e
	}
	rec := types.CareerMemoryReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: key, Operation: op, Fingerprint: fp, MemoryID: &row.ID, Revision: &next.Revision}
	if e = tx.Create(&rec).Error; e != nil {
		return nil, e
	}
	row.CurrentRevision = next.Revision
	return memoryRead(tx, s, row, next.Revision)
}
func (r *careerMemoryRepository) Create(ctx context.Context, in types.CareerMemoryCreate) (out *types.CareerMemoryView, err error) {
	now := extractionNow(in.Now)
	in.Now = time.Time{}
	fp, e := memoryFingerprint("create", "", in)
	if e != nil {
		return nil, e
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		rec, e := memoryReceipt(tx, s, in.RequestKey, fp, "create")
		if e != nil {
			return e
		}
		if rec != nil {
			out, e = memoryReplay(tx, s, rec)
			return e
		}
		now, e = projectionNow(tx)
		if e != nil {
			return e
		}
		if e = domain.ValidateContent(in.CareerMemoryContent); e != nil {
			return e
		}
		if e = domain.ValidateSources(in.SourceRefs); e != nil {
			return e
		}
		var count int64
		if e = documentScope(tx, s).Model(&types.CareerMemoryRecord{}).Count(&count).Error; e != nil {
			return e
		}
		if count >= types.CareerMemoryMaxRecords {
			return types.ErrCareerMemoryLimit
		}
		row := &types.CareerMemoryRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, CurrentRevision: 1, CreatedAt: now, UpdatedAt: now}
		links := []types.CareerMemorySourceLink{}
		for _, ref := range in.SourceRefs {
			link, _, _, e := memoryResolve(tx, s, ref)
			if e != nil {
				return e
			}
			link.MemoryID = row.ID
			links = append(links, *link)
		}
		if e = tx.Create(row).Error; e != nil {
			return e
		}
		for _, link := range links {
			if e = tx.Create(&link).Error; e != nil {
				return e
			}
		}
		refs := append([]types.CareerMemorySourceRef{}, in.SourceRefs...)
		next := &types.CareerMemorySnapshot{ID: row.ID, Revision: 1, CareerMemoryContent: in.CareerMemoryContent, Status: types.CareerMemoryPending, Origin: types.CareerMemoryOrigin, SourceRefs: refs, CreatedAt: now, UpdatedAt: now}
		out, e = memoryPersist(tx, s, row, next, "create", in.RequestKey, fp, true)
		return e
	})
	return
}
func (r *careerMemoryRepository) Get(ctx context.Context, id string, revision int64) (out *types.CareerMemoryView, err error) {
	if revision < 0 || revision > types.CareerMemoryMaxRevisions {
		return nil, types.ErrCareerMemoryInvalid
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := memoryFind(tx, s, id)
		if e != nil {
			return e
		}
		out, e = memoryRead(tx, s, row, revision)
		return e
	})
	return
}
func (r *careerMemoryRepository) List(ctx context.Context, limit, offset int) (out []types.CareerMemorySummary, total int64, err error) {
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return nil, 0, types.ErrCareerMemoryInvalid
	}
	out = []types.CareerMemorySummary{}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		q := documentScope(tx, s).Model(&types.CareerMemoryRecord{})
		if e := q.Count(&total).Error; e != nil {
			return e
		}
		var rows []types.CareerMemoryRecord
		if e := q.Order("updated_at DESC,id DESC").Limit(limit).Offset(offset).Find(&rows).Error; e != nil {
			return e
		}
		for _, row := range rows {
			v, e := memoryRead(tx, s, &row, 0)
			if e != nil {
				return e
			}
			out = append(out, types.CareerMemorySummary{ID: v.ID, Revision: v.Revision, CareerMemoryContent: v.CareerMemoryContent, Status: v.Status, SourceState: v.SourceState, UpdatedAt: v.UpdatedAt, UsagePolicy: v.UsagePolicy})
		}
		return nil
	})
	return
}
func (r *careerMemoryRepository) Revisions(ctx context.Context, id string, limit, offset int) (out []types.CareerMemoryRevisionSummary, total int64, err error) {
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return nil, 0, types.ErrCareerMemoryInvalid
	}
	out = []types.CareerMemoryRevisionSummary{}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := memoryFind(tx, s, id)
		if e != nil {
			return e
		}
		if _, e = memoryRead(tx, s, row, 0); e != nil {
			return e
		}
		q := documentScope(tx, s).Model(&types.CareerMemorySnapshotRecord{}).Where("memory_id=?", id)
		if e = q.Count(&total).Error; e != nil {
			return e
		}
		return q.Select("revision,operation,content->>'status' AS status,created_at").Order("revision DESC").Limit(limit).Offset(offset).Scan(&out).Error
	})
	return
}
func (r *careerMemoryRepository) mutate(ctx context.Context, id, op, key, fp string, expected int64, fn func(*gorm.DB, *types.CareerMemorySnapshot) (*types.CareerMemorySnapshot, error)) (out *types.CareerMemoryView, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		rec, e := memoryReceipt(tx, s, key, fp, op)
		if e != nil {
			return e
		}
		if rec != nil {
			out, e = memoryReplay(tx, s, rec)
			return e
		}
		row, e := memoryFind(tx, s, id)
		if e != nil {
			return e
		}
		current, e := memoryRead(tx, s, row, 0)
		if e != nil {
			return e
		}
		if expected != row.CurrentRevision {
			return types.ErrCareerConflict
		}
		next, e := fn(tx, &current.CareerMemorySnapshot)
		if e != nil {
			return e
		}
		out, e = memoryPersist(tx, s, row, next, op, key, fp, false)
		return e
	})
	return
}
func (r *careerMemoryRepository) Edit(ctx context.Context, id string, in types.CareerMemoryEdit) (*types.CareerMemoryView, error) {
	now := extractionNow(in.Now)
	in.Now = time.Time{}
	fp, e := memoryFingerprint("edit", id, in)
	if e != nil {
		return nil, e
	}
	return r.mutate(ctx, id, "edit", in.RequestKey, fp, in.ExpectedRevision, func(tx *gorm.DB, old *types.CareerMemorySnapshot) (*types.CareerMemorySnapshot, error) {
		var e error
		now, e = projectionNow(tx)
		if e != nil {
			return nil, e
		}
		return domain.Edit(old, in.CareerMemoryContent, in.ExpectedRevision, now)
	})
}
func (r *careerMemoryRepository) Confirm(ctx context.Context, id string, in types.CareerMemoryConfirm) (*types.CareerMemoryView, error) {
	now := extractionNow(in.Now)
	in.Now = time.Time{}
	fp, e := memoryFingerprint("confirm", id, in)
	if e != nil {
		return nil, e
	}
	return r.mutate(ctx, id, "confirm", in.RequestKey, fp, in.ExpectedRevision, func(tx *gorm.DB, old *types.CareerMemorySnapshot) (*types.CareerMemorySnapshot, error) {
		var e error
		now, e = projectionNow(tx)
		if e != nil {
			return nil, e
		}
		return domain.ConfirmWithPolicy(old, in.ExpectedRevision, in.ExplicitConfirm, in.UsagePolicy, now)
	})
}
func memoryAbsent(tx *gorm.DB, s types.CareerScope, id string) error {
	for _, entry := range []struct {
		model any
		col   string
	}{{&types.CareerMemoryRecord{}, "id"}, {&types.CareerMemorySnapshotRecord{}, "memory_id"}, {&types.CareerMemorySourceLink{}, "memory_id"}} {
		var n int64
		if e := documentScope(tx, s).Model(entry.model).Where(entry.col+"=?", id).Count(&n).Error; e != nil {
			return e
		}
		if n != 0 {
			return types.ErrCareerConflict
		}
	}
	return nil
}
func memoryDeletionResult() *types.CareerMemoryDeletionResult {
	return &types.CareerMemoryDeletionResult{Deleted: true, DatabaseState: "db_absence_verified", IndexState: "not_indexed", ExternalPublication: "not_recalled", CacheState: "not_verified"}
}
func (r *careerMemoryRepository) erase(ctx context.Context, id, op string, in types.CareerMemoryDelete) (out *types.CareerMemoryDeletionResult, err error) {
	in.Now = time.Time{}
	fp, e := memoryFingerprint(op, id, in)
	if e != nil {
		return nil, e
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		rec, e := memoryReceipt(tx, s, in.RequestKey, fp, op)
		if e != nil {
			return e
		}
		if rec != nil {
			if !rec.Deleted {
				return types.ErrCareerConflict
			}
			if e = memoryAbsent(tx, s, id); e != nil {
				return e
			}
			out = memoryDeletionResult()
			return nil
		}
		row, e := memoryFind(tx, s, id)
		if e != nil {
			return e
		}
		if row.CurrentRevision != in.ExpectedRevision {
			return types.ErrCareerConflict
		}
		// Owner-authorized privacy deletion does not depend on successfully rehydrating sources.
		if op == "reject" {
			var snap types.CareerMemorySnapshotRecord
			if e = documentScope(tx, s).Where("memory_id=? AND revision=?", id, row.CurrentRevision).Take(&snap).Error; e != nil {
				return structureNotFound(e)
			}
			if snap.Content.Status != types.CareerMemoryPending {
				return types.ErrCareerConflict
			}
		}
		if e = careerRequireLegacyDeletionConsent(tx, s, types.CareerDeletionTarget{Kind: "memory", ID: id, ExpectedRevision: in.ExpectedRevision, Operation: op}); e != nil {
			return e
		}
		if e = documentScope(tx, s).Where("id=?", id).Delete(&types.CareerMemoryRecord{}).Error; e != nil {
			return e
		}
		if e = memoryAbsent(tx, s, id); e != nil {
			return e
		}
		receipt := types.CareerMemoryReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: in.RequestKey, Operation: op, Fingerprint: fp, Deleted: true}
		if e = tx.Create(&receipt).Error; e != nil {
			return e
		}
		out = memoryDeletionResult()
		return nil
	})
	return
}
func (r *careerMemoryRepository) Reject(ctx context.Context, id string, in types.CareerMemoryDelete) (*types.CareerMemoryDeletionResult, error) {
	return r.erase(ctx, id, "reject", in)
}
func (r *careerMemoryRepository) Delete(ctx context.Context, id string, in types.CareerMemoryDelete) (*types.CareerMemoryDeletionResult, error) {
	return r.erase(ctx, id, "delete", in)
}
