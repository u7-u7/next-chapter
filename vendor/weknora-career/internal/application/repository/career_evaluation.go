package repository

import (
	"context"
	"encoding/json"
	"errors"
	domain "github.com/Tencent/WeKnora/internal/careerevaluation"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"reflect"
	"time"
)

type careerEvaluationRepository struct{ db *gorm.DB }

func NewCareerEvaluationRepository(db *gorm.DB) interfaces.CareerEvaluationRepository {
	return &careerEvaluationRepository{db}
}
func (r *careerEvaluationRepository) owned(ctx context.Context, fn func(*gorm.DB, types.CareerScope) error) error {
	return (&careerMatchRepository{r.db}).transaction(ctx, fn)
}
func evaluationFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerEvaluationRecord, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var row types.CareerEvaluationRecord
	if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&row).Error; e != nil {
		return nil, structureNotFound(e)
	}
	return &row, nil
}
func evaluationRead(tx *gorm.DB, s types.CareerScope, row *types.CareerEvaluationRecord, revision int64) (*types.CareerEvaluationDatasetView, error) {
	state, registry, e := evaluationSources(tx, s, row)
	if e != nil {
		return nil, e
	}
	if revision == 0 {
		revision = row.CurrentRevision
	}
	var snap types.CareerEvaluationSnapshotRecord
	if e = documentScope(tx, s).Where("dataset_id=? AND revision=?", row.ID, revision).Take(&snap).Error; e != nil {
		return nil, structureNotFound(e)
	}
	if snap.Content.ID != row.ID || snap.Content.Revision != revision {
		return nil, types.ErrCareerConflict
	}
	if e = domain.ValidateSnapshot(&snap.Content); e != nil {
		return nil, e
	}
	for _, v := range snap.Content.Evidence {
		resolved, ok := registry[v.ID]
		if !ok || !reflect.DeepEqual(v, resolved) {
			return nil, types.ErrCareerConflict
		}
	}
	return &types.CareerEvaluationDatasetView{CareerEvaluationDatasetSnapshot: snap.Content, SourceState: state}, nil
}
func evaluationFingerprint(op, id, observation string, in any) (string, error) {
	raw, e := json.Marshal(struct {
		Operation, ID, Observation string
		Input                      any
	}{op, id, observation, in})
	if e != nil {
		return "", types.ErrCareerEvaluationInvalid
	}
	if len(raw) > types.CareerEvaluationMaxRequestBytes {
		return "", types.ErrCareerEvaluationLimit
	}
	return structureDigest(string(raw)), nil
}
func evaluationReceipt(tx *gorm.DB, s types.CareerScope, key, fp, op string) (*types.CareerEvaluationReceipt, error) {
	if !validExtractionDigest(key) {
		return nil, types.ErrCareerEvaluationInvalid
	}
	var rec types.CareerEvaluationReceipt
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
func evaluationReplay(tx *gorm.DB, s types.CareerScope, rec *types.CareerEvaluationReceipt) (*types.CareerEvaluationDatasetView, error) {
	if rec.Deleted || rec.DatasetID == nil || rec.Revision == nil || rec.ObservationID != nil {
		return nil, types.ErrCareerNotFound
	}
	row, e := evaluationFind(tx, s, *rec.DatasetID)
	if e != nil {
		return nil, e
	}
	return evaluationRead(tx, s, row, *rec.Revision)
}
func evaluationCapacity(tx *gorm.DB, s types.CareerScope, size int64) error {
	var total int64
	for _, model := range []any{&types.CareerEvaluationSnapshotRecord{}, &types.CareerEvaluationEvidenceRecord{}, &types.CareerEvaluationObservationRecord{}} {
		var n int64
		if e := documentScope(tx, s).Model(model).Select("COALESCE(SUM(byte_size),0)").Scan(&n).Error; e != nil {
			return e
		}
		total += n
	}
	if total+size > types.CareerEvaluationMaxOwnerBytes {
		return types.ErrCareerEvaluationLimit
	}
	var n int64
	if e := documentScope(tx, s).Model(&types.CareerEvaluationReceipt{}).Count(&n).Error; e != nil {
		return e
	}
	if n >= types.CareerEvaluationMaxReceipts {
		return types.ErrCareerEvaluationLimit
	}
	return nil
}
func evaluationPersist(tx *gorm.DB, s types.CareerScope, row *types.CareerEvaluationRecord, next *types.CareerEvaluationDatasetSnapshot, added []types.CareerEvaluationEvidenceRecord, addSize int64, key, fp, op string, creating bool) (*types.CareerEvaluationDatasetView, error) {
	if e := domain.ValidateSnapshot(next); e != nil {
		return nil, e
	}
	raw, e := json.Marshal(next)
	if e != nil {
		return nil, types.ErrCareerEvaluationInvalid
	}
	if len(raw) > types.CareerEvaluationMaxSnapshotBytes {
		return nil, types.ErrCareerEvaluationLimit
	}
	if e = evaluationCapacity(tx, s, int64(len(raw))+addSize); e != nil {
		return nil, e
	}
	if !creating {
		q := documentScope(tx, s).Model(&types.CareerEvaluationRecord{}).Where("id=? AND current_revision=?", row.ID, row.CurrentRevision).Updates(map[string]any{"current_revision": next.Revision, "updated_at": next.UpdatedAt})
		if q.Error != nil {
			return nil, q.Error
		}
		if q.RowsAffected != 1 {
			return nil, types.ErrCareerConflict
		}
	}
	for _, v := range added {
		if e = tx.Create(&v).Error; e != nil {
			return nil, e
		}
	}
	snap := types.CareerEvaluationSnapshotRecord{DatasetID: row.ID, Revision: next.Revision, TenantID: s.TenantID, SubjectID: s.SubjectID, Content: *next, ByteSize: int64(len(raw)), CreatedAt: next.UpdatedAt}
	if e = tx.Create(&snap).Error; e != nil {
		return nil, e
	}
	rec := types.CareerEvaluationReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: key, Operation: op, Fingerprint: fp, DatasetID: &row.ID, Revision: &next.Revision}
	if e = tx.Create(&rec).Error; e != nil {
		return nil, e
	}
	row.CurrentRevision = next.Revision
	return evaluationRead(tx, s, row, next.Revision)
}
func (r *careerEvaluationRepository) Create(ctx context.Context, in types.CareerEvaluationDatasetCreate) (out *types.CareerEvaluationDatasetView, err error) {
	if e := domain.ValidateContent(in.Content); e != nil {
		return nil, e
	}
	now := extractionNow(in.Now)
	in.Now = time.Time{}
	fp, e := evaluationFingerprint("create", "", "", in)
	if e != nil {
		return nil, e
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		rec, e := evaluationReceipt(tx, s, in.RequestKey, fp, "create")
		if e != nil {
			return e
		}
		if rec != nil {
			out, e = evaluationReplay(tx, s, rec)
			return e
		}
		var n int64
		if e = documentScope(tx, s).Model(&types.CareerEvaluationRecord{}).Count(&n).Error; e != nil {
			return e
		}
		if n >= types.CareerEvaluationMaxDatasets {
			return types.ErrCareerEvaluationLimit
		}
		row := &types.CareerEvaluationRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, CurrentRevision: 1, Linked: len(in.Content.Evidence) > 0, CreatedAt: now, UpdatedAt: now}
		evidence, added, size, e := evaluationBuild(tx, s, row, in.Content, nil)
		if e != nil {
			return e
		}
		if e = tx.Create(row).Error; e != nil {
			return e
		}
		next := &types.CareerEvaluationDatasetSnapshot{ID: row.ID, Revision: 1, Title: in.Content.Title, Evidence: evidence, Cases: in.Content.Cases, CreatedAt: now, UpdatedAt: now}
		out, e = evaluationPersist(tx, s, row, next, added, size, in.RequestKey, fp, "create", true)
		return e
	})
	return
}
func (r *careerEvaluationRepository) Get(ctx context.Context, id string, revision int64) (out *types.CareerEvaluationDatasetView, err error) {
	if revision < 0 || revision > types.CareerEvaluationMaxRevisions {
		return nil, types.ErrCareerEvaluationInvalid
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := evaluationFind(tx, s, id)
		if e != nil {
			return e
		}
		out, e = evaluationRead(tx, s, row, revision)
		return e
	})
	return
}
func evaluationPage(limit, offset int) error {
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return types.ErrCareerEvaluationInvalid
	}
	return nil
}
func (r *careerEvaluationRepository) List(ctx context.Context, limit, offset int) (out []types.CareerEvaluationDatasetSummary, total int64, err error) {
	if e := evaluationPage(limit, offset); e != nil {
		return nil, 0, e
	}
	out = []types.CareerEvaluationDatasetSummary{}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		q := documentScope(tx, s).Model(&types.CareerEvaluationRecord{})
		if e := q.Count(&total).Error; e != nil {
			return e
		}
		var rows []types.CareerEvaluationRecord
		if e := q.Order("updated_at DESC,id DESC").Limit(limit).Offset(offset).Find(&rows).Error; e != nil {
			return e
		}
		for _, row := range rows {
			v, e := evaluationRead(tx, s, &row, 0)
			if e != nil {
				return e
			}
			out = append(out, types.CareerEvaluationDatasetSummary{ID: v.ID, Revision: v.Revision, Title: v.Title, EvidenceCount: len(v.Evidence), CaseCount: len(v.Cases), UpdatedAt: v.UpdatedAt})
		}
		return nil
	})
	return
}
func (r *careerEvaluationRepository) Revisions(ctx context.Context, id string, limit, offset int) (out []types.CareerEvaluationRevisionSummary, total int64, err error) {
	if e := evaluationPage(limit, offset); e != nil {
		return nil, 0, e
	}
	out = []types.CareerEvaluationRevisionSummary{}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := evaluationFind(tx, s, id)
		if e != nil {
			return e
		}
		if _, _, e = evaluationSources(tx, s, row); e != nil {
			return e
		}
		q := documentScope(tx, s).Model(&types.CareerEvaluationSnapshotRecord{}).Where("dataset_id=?", id)
		if e = q.Count(&total).Error; e != nil {
			return e
		}
		return q.Select("revision,created_at").Order("revision DESC").Limit(limit).Offset(offset).Scan(&out).Error
	})
	return
}
func (r *careerEvaluationRepository) Edit(ctx context.Context, id string, in types.CareerEvaluationDatasetEdit) (out *types.CareerEvaluationDatasetView, err error) {
	if e := domain.ValidateContent(in.Content); e != nil {
		return nil, e
	}
	now := extractionNow(in.Now)
	in.Now = time.Time{}
	fp, e := evaluationFingerprint("edit", id, "", in)
	if e != nil {
		return nil, e
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		rec, e := evaluationReceipt(tx, s, in.RequestKey, fp, "edit")
		if e != nil {
			return e
		}
		if rec != nil {
			out, e = evaluationReplay(tx, s, rec)
			return e
		}
		row, e := evaluationFind(tx, s, id)
		if e != nil {
			return e
		}
		old, e := evaluationRead(tx, s, row, 0)
		if e != nil {
			return e
		}
		if row.CurrentRevision != in.ExpectedRevision {
			return types.ErrCareerConflict
		}
		if row.CurrentRevision >= types.CareerEvaluationMaxRevisions {
			return types.ErrCareerEvaluationLimit
		}
		if now.Before(old.UpdatedAt) {
			return types.ErrCareerEvaluationInvalid
		}
		evidence, added, size, e := evaluationBuild(tx, s, row, in.Content, &old.CareerEvaluationDatasetSnapshot)
		if e != nil {
			return e
		}
		next := &types.CareerEvaluationDatasetSnapshot{ID: id, Revision: row.CurrentRevision + 1, Title: in.Content.Title, Evidence: evidence, Cases: in.Content.Cases, CreatedAt: row.CreatedAt, UpdatedAt: now}
		out, e = evaluationPersist(tx, s, row, next, added, size, in.RequestKey, fp, "edit", false)
		return e
	})
	return
}
func evaluationAbsent(tx *gorm.DB, s types.CareerScope, id string) error {
	for _, entry := range []struct {
		model any
		col   string
	}{{&types.CareerEvaluationRecord{}, "id"}, {&types.CareerEvaluationSnapshotRecord{}, "dataset_id"}, {&types.CareerEvaluationEvidenceRecord{}, "dataset_id"}, {&types.CareerEvaluationObservationRecord{}, "dataset_id"}} {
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
func (r *careerEvaluationRepository) Delete(ctx context.Context, id string, in types.CareerEvaluationDatasetDelete) error {
	fp, e := evaluationFingerprint("delete", id, "", in)
	if e != nil {
		return e
	}
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		rec, e := evaluationReceipt(tx, s, in.RequestKey, fp, "delete")
		if e != nil {
			return e
		}
		if rec != nil {
			if !rec.Deleted {
				return types.ErrCareerConflict
			}
			return evaluationAbsent(tx, s, id)
		}
		row, e := evaluationFind(tx, s, id)
		if e != nil {
			return e
		}
		if row.CurrentRevision != in.ExpectedRevision {
			return types.ErrCareerConflict
		}
		if e = documentScope(tx, s).Where("id=?", id).Delete(&types.CareerEvaluationRecord{}).Error; e != nil {
			return e
		}
		if e = evaluationAbsent(tx, s, id); e != nil {
			return e
		}
		return tx.Create(&types.CareerEvaluationReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: in.RequestKey, Operation: "delete", Fingerprint: fp, Deleted: true}).Error
	})
}
