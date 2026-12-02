package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	domain "github.com/Tencent/WeKnora/internal/careerroadmap"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type careerRoadmapRepository struct{ db *gorm.DB }

func NewCareerRoadmapRepository(db *gorm.DB) interfaces.CareerRoadmapRepository {
	return &careerRoadmapRepository{db}
}
func (r *careerRoadmapRepository) owned(ctx context.Context, fn func(*gorm.DB, types.CareerScope) error) error {
	return (&careerMatchRepository{r.db}).transaction(ctx, fn)
}
func roadmapFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerRoadmapRecord, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var row types.CareerRoadmapRecord
	if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&row).Error; e != nil {
		return nil, structureNotFound(e)
	}
	return &row, nil
}
func roadmapRead(tx *gorm.DB, s types.CareerScope, row *types.CareerRoadmapRecord, revision int64) (*types.CareerRoadmapView, error) {
	state, e := roadmapSources(tx, s, row)
	if e != nil {
		return nil, e
	}
	if revision == 0 {
		revision = row.CurrentRevision
	}
	var snap types.CareerRoadmapSnapshotRecord
	if e = documentScope(tx, s).Where("roadmap_id=? AND revision=?", row.ID, revision).Take(&snap).Error; e != nil {
		return nil, structureNotFound(e)
	}
	if snap.Content.ID != row.ID || snap.Content.Revision != revision {
		return nil, types.ErrCareerConflict
	}
	if e = domain.ValidateSnapshot(&snap.Content); e != nil {
		return nil, e
	}
	return &types.CareerRoadmapView{CareerRoadmapSnapshot: snap.Content, SourceState: state}, nil
}
func roadmapFingerprint(op, id, event string, in any) (string, error) {
	b, e := json.Marshal(struct {
		Operation, ID, Event string
		Input                any
	}{op, id, event, in})
	if e != nil {
		return "", types.ErrCareerRoadmapInvalid
	}
	if len(b) > types.CareerRoadmapMaxRequestBytes {
		return "", types.ErrCareerRoadmapLimit
	}
	return structureDigest(string(b)), nil
}
func roadmapReceipt(tx *gorm.DB, s types.CareerScope, key, fp, op string) (*types.CareerRoadmapReceipt, error) {
	if !validExtractionDigest(key) {
		return nil, types.ErrCareerRoadmapInvalid
	}
	var rec types.CareerRoadmapReceipt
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
func roadmapReplay(tx *gorm.DB, s types.CareerScope, rec *types.CareerRoadmapReceipt) (*types.CareerRoadmapView, error) {
	if rec.Deleted || rec.RoadmapID == nil || rec.Revision == nil {
		return nil, types.ErrCareerNotFound
	}
	row, e := roadmapFind(tx, s, *rec.RoadmapID)
	if e != nil {
		return nil, e
	}
	return roadmapRead(tx, s, row, *rec.Revision)
}
func roadmapCapacity(tx *gorm.DB, s types.CareerScope, size int64) error {
	var total int64
	for _, model := range []any{&types.CareerRoadmapSnapshotRecord{}, &types.CareerRoadmapEventRecord{}} {
		var n int64
		if e := documentScope(tx, s).Model(model).Select("COALESCE(SUM(byte_size),0)").Scan(&n).Error; e != nil {
			return e
		}
		total += n
	}
	if total+size > types.CareerRoadmapMaxOwnerBytes {
		return types.ErrCareerRoadmapLimit
	}
	var receipts int64
	if e := documentScope(tx, s).Model(&types.CareerRoadmapReceipt{}).Count(&receipts).Error; e != nil {
		return e
	}
	if receipts >= 10000 {
		return types.ErrCareerRoadmapLimit
	}
	return nil
}
func roadmapPersist(tx *gorm.DB, s types.CareerScope, row *types.CareerRoadmapRecord, next *types.CareerRoadmapSnapshot, event *types.CareerRoadmapEventRecord, op, key, fp string, created bool) (*types.CareerRoadmapView, error) {
	if next.Revision > types.CareerRoadmapMaxRevisions {
		return nil, types.ErrCareerRoadmapLimit
	}
	if e := domain.ValidateSnapshot(next); e != nil {
		return nil, e
	}
	raw, e := json.Marshal(next)
	if e != nil {
		return nil, types.ErrCareerRoadmapInvalid
	}
	if len(raw) > types.CareerRoadmapMaxSnapshotBytes {
		return nil, types.ErrCareerRoadmapLimit
	}
	size := int64(len(raw))
	if event != nil {
		size += event.ByteSize
	}
	if e = roadmapCapacity(tx, s, size); e != nil {
		return nil, e
	}
	if !created {
		result := documentScope(tx, s).Model(&types.CareerRoadmapRecord{}).Where("id=? AND current_revision=?", row.ID, row.CurrentRevision).Updates(map[string]any{"current_revision": next.Revision, "updated_at": next.UpdatedAt})
		if result.Error != nil {
			return nil, result.Error
		}
		if result.RowsAffected != 1 {
			return nil, types.ErrCareerConflict
		}
	}
	snap := types.CareerRoadmapSnapshotRecord{RoadmapID: row.ID, Revision: next.Revision, TenantID: s.TenantID, SubjectID: s.SubjectID, Operation: op, Content: *next, ByteSize: int64(len(raw)), CreatedAt: next.UpdatedAt}
	if e = tx.Create(&snap).Error; e != nil {
		return nil, e
	}
	if event != nil {
		if e = tx.Create(event).Error; e != nil {
			return nil, e
		}
	}
	rec := types.CareerRoadmapReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: key, Operation: op, Fingerprint: fp, RoadmapID: &row.ID, Revision: &next.Revision}
	if e = tx.Create(&rec).Error; e != nil {
		return nil, e
	}
	row.CurrentRevision = next.Revision
	return roadmapRead(tx, s, row, next.Revision)
}
func (r *careerRoadmapRepository) Create(ctx context.Context, in types.CareerRoadmapCreate) (out *types.CareerRoadmapView, err error) {
	now := extractionNow(in.Now)
	in.Now = time.Time{}
	fp, e := roadmapFingerprint("create", "", "", in)
	if e != nil {
		return nil, e
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		rec, e := roadmapReceipt(tx, s, in.RequestKey, fp, "create")
		if e != nil {
			return e
		}
		if rec != nil {
			out, e = roadmapReplay(tx, s, rec)
			return e
		}
		if e = domain.ValidateContent(in.Content); e != nil {
			return e
		}
		var n int64
		if e = documentScope(tx, s).Model(&types.CareerRoadmapRecord{}).Count(&n).Error; e != nil {
			return e
		}
		if n >= types.CareerRoadmapMaxPlans {
			return types.ErrCareerRoadmapLimit
		}
		row := &types.CareerRoadmapRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, CurrentRevision: 1, CreatedAt: now, UpdatedAt: now}
		if e = roadmapAttach(tx, s, row, in.Content, true); e != nil {
			return e
		}
		if e = tx.Create(row).Error; e != nil {
			return e
		}
		if e = roadmapAttach(tx, s, row, in.Content, false); e != nil {
			return e
		}
		snapshot := &types.CareerRoadmapSnapshot{ID: row.ID, Revision: 1, Origin: types.CareerRoadmapOrigin, WindowDays: 30, ResourceVerification: "unverified", OriginalWindowStart: in.Content.WindowStart, CareerRoadmapPlanContent: in.Content, Checkins: []types.CareerRoadmapCheckin{}, Revocations: []types.CareerRoadmapRevocation{}, CreatedAt: now, UpdatedAt: now}
		snapshot.TaskProgress, e = domain.Progress(snapshot)
		if e != nil {
			return e
		}
		out, e = roadmapPersist(tx, s, row, snapshot, nil, "create", in.RequestKey, fp, true)
		return e
	})
	return
}
func (r *careerRoadmapRepository) Get(ctx context.Context, id string, revision int64) (out *types.CareerRoadmapView, err error) {
	if revision < 0 || revision > types.CareerRoadmapMaxRevisions {
		return nil, types.ErrCareerRoadmapInvalid
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := roadmapFind(tx, s, id)
		if e != nil {
			return e
		}
		out, e = roadmapRead(tx, s, row, revision)
		return e
	})
	return
}
func (r *careerRoadmapRepository) List(ctx context.Context, limit, offset int) (out []types.CareerRoadmapSummary, total int64, err error) {
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return nil, 0, types.ErrCareerRoadmapInvalid
	}
	out = []types.CareerRoadmapSummary{}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		q := documentScope(tx, s).Model(&types.CareerRoadmapRecord{})
		if e := q.Count(&total).Error; e != nil {
			return e
		}
		var rows []types.CareerRoadmapRecord
		if e := q.Order("updated_at DESC,id DESC").Limit(limit).Offset(offset).Find(&rows).Error; e != nil {
			return e
		}
		for _, row := range rows {
			v, e := roadmapRead(tx, s, &row, 0)
			if e != nil {
				return e
			}
			done := 0
			for _, p := range v.TaskProgress {
				if p.Status == "completed" {
					done++
				}
			}
			out = append(out, types.CareerRoadmapSummary{ID: row.ID, Revision: v.Revision, Title: v.ConfirmedGoal.Title, Timezone: v.Timezone, WindowStart: v.WindowStart, TaskCount: len(v.Tasks), CompletedTaskCount: done, UpdatedAt: v.UpdatedAt})
		}
		return nil
	})
	return
}
func (r *careerRoadmapRepository) Revisions(ctx context.Context, id string, limit, offset int) (out []types.CareerRoadmapRevisionSummary, total int64, err error) {
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return nil, 0, types.ErrCareerRoadmapInvalid
	}
	out = []types.CareerRoadmapRevisionSummary{}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := roadmapFind(tx, s, id)
		if e != nil {
			return e
		}
		if _, e = roadmapSources(tx, s, row); e != nil {
			return e
		}
		q := documentScope(tx, s).Model(&types.CareerRoadmapSnapshotRecord{}).Where("roadmap_id=?", id)
		if e = q.Count(&total).Error; e != nil {
			return e
		}
		return q.Select("revision,operation,created_at").Order("revision DESC").Limit(limit).Offset(offset).Scan(&out).Error
	})
	return
}
func (r *careerRoadmapRepository) mutate(ctx context.Context, id, op, key, fp string, expected int64, now time.Time, fn func(*gorm.DB, types.CareerScope, *types.CareerRoadmapRecord, *types.CareerRoadmapSnapshot) (*types.CareerRoadmapSnapshot, *types.CareerRoadmapEventRecord, error)) (out *types.CareerRoadmapView, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		rec, e := roadmapReceipt(tx, s, key, fp, op)
		if e != nil {
			return e
		}
		if rec != nil {
			out, e = roadmapReplay(tx, s, rec)
			return e
		}
		row, e := roadmapFind(tx, s, id)
		if e != nil {
			return e
		}
		current, e := roadmapRead(tx, s, row, 0)
		if e != nil {
			return e
		}
		if row.CurrentRevision != expected {
			return types.ErrCareerConflict
		}
		if expected >= types.CareerRoadmapMaxRevisions {
			return types.ErrCareerRoadmapLimit
		}
		next, event, e := fn(tx, s, row, &current.CareerRoadmapSnapshot)
		if e != nil {
			return e
		}
		next.ID = row.ID
		next.Revision = expected + 1
		next.CreatedAt = row.CreatedAt
		next.UpdatedAt = now
		if event != nil {
			event.RoadmapID = row.ID
			event.TenantID = s.TenantID
			event.SubjectID = s.SubjectID
			event.Revision = next.Revision
			event.CreatedAt = now
		}
		out, e = roadmapPersist(tx, s, row, next, event, op, key, fp, false)
		return e
	})
	return
}
func (r *careerRoadmapRepository) Edit(ctx context.Context, id string, in types.CareerRoadmapEdit) (*types.CareerRoadmapView, error) {
	now := extractionNow(in.Now)
	in.Now = time.Time{}
	fp, e := roadmapFingerprint("edit", id, "", in)
	if e != nil {
		return nil, e
	}
	return r.mutate(ctx, id, "edit", in.RequestKey, fp, in.ExpectedRevision, now, func(tx *gorm.DB, s types.CareerScope, row *types.CareerRoadmapRecord, old *types.CareerRoadmapSnapshot) (*types.CareerRoadmapSnapshot, *types.CareerRoadmapEventRecord, error) {
		if e := domain.ValidateEdit(old, in.Content); e != nil {
			return nil, nil, e
		}
		if old.GenerationSeed != nil && len(old.Tasks) == 0 && len(in.Content.Tasks) > 0 {
			// A cached initial proposal is not permission to adopt stale source
			// context. Ordinary manual edits keep their historical-source contract.
			if e := roadmapInitialSourcesCurrent(tx, s, in.Content); e != nil {
				return nil, nil, e
			}
		}
		currentIDs := map[string]bool{}
		for _, task := range old.Tasks {
			currentIDs[task.ID] = true
		}
		for _, task := range in.Content.Tasks {
			if !currentIDs[task.ID] {
				var n int64
				pattern, _ := json.Marshal([]map[string]string{{"id": task.ID}})
				if e := documentScope(tx, s).Model(&types.CareerRoadmapSnapshotRecord{}).Where("roadmap_id=? AND content->'tasks' @> ?::jsonb", row.ID, string(pattern)).Count(&n).Error; e != nil {
					return nil, nil, e
				}
				if n > 0 {
					return nil, nil, types.ErrCareerConflict
				}
			}
		}
		if e := roadmapAttach(tx, s, row, in.Content, false); e != nil {
			return nil, nil, e
		}
		next := *old
		next.CareerRoadmapPlanContent = in.Content
		next.TaskProgress, e = domain.Progress(&next)
		return &next, nil, e
	})
}
func (r *careerRoadmapRepository) Preview(ctx context.Context, id string, in types.CareerRoadmapPreviewWrite) (out *types.CareerRoadmapPreview, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := roadmapFind(tx, s, id)
		if e != nil {
			return e
		}
		v, e := roadmapRead(tx, s, row, 0)
		if e != nil {
			return e
		}
		if v.Revision != in.ExpectedRevision {
			return types.ErrCareerConflict
		}
		out, e = domain.Preview(&v.CareerRoadmapSnapshot, in)
		return e
	})
	return
}
func (r *careerRoadmapRepository) Reschedule(ctx context.Context, id string, in types.CareerRoadmapReschedule) (*types.CareerRoadmapView, error) {
	now := extractionNow(in.Now)
	in.Now = time.Time{}
	fp, e := roadmapFingerprint("reschedule", id, "", in)
	if e != nil {
		return nil, e
	}
	return r.mutate(ctx, id, "reschedule", in.RequestKey, fp, in.PreviewInput.ExpectedRevision, now, func(_ *gorm.DB, _ types.CareerScope, _ *types.CareerRoadmapRecord, old *types.CareerRoadmapSnapshot) (*types.CareerRoadmapSnapshot, *types.CareerRoadmapEventRecord, error) {
		requested := &types.CareerRoadmapPreview{AlgorithmVersion: in.AlgorithmVersion, BaseRevision: in.PreviewInput.ExpectedRevision, WindowStart: in.PreviewInput.WindowStart, DailyCapacityMinutes: in.PreviewInput.DailyCapacityMinutes, Assignments: in.Assignments, Digest: in.Digest}
		next, e := domain.ApplyPreview(old, requested)
		return next, nil, e
	})
}
func (r *careerRoadmapRepository) Checkin(ctx context.Context, id string, in types.CareerRoadmapCheckinCreate) (*types.CareerRoadmapView, error) {
	now := extractionNow(in.Now)
	in.Now = time.Time{}
	fp, e := roadmapFingerprint("checkin", id, "", in)
	if e != nil {
		return nil, e
	}
	return r.mutate(ctx, id, "checkin", in.RequestKey, fp, in.ExpectedRevision, now, func(_ *gorm.DB, _ types.CareerScope, _ *types.CareerRoadmapRecord, old *types.CareerRoadmapSnapshot) (*types.CareerRoadmapSnapshot, *types.CareerRoadmapEventRecord, error) {
		event := types.CareerRoadmapCheckin{ID: uuid.NewString(), TaskID: in.TaskID, Kind: in.Kind, Note: in.Note, ReportedDate: in.ReportedDate, CreatedAt: now}
		next, e := domain.ApplyCheckin(old, event, now)
		if e != nil {
			return nil, nil, e
		}
		raw, _ := json.Marshal(event)
		return next, &types.CareerRoadmapEventRecord{ID: event.ID, Kind: "checkin", Body: string(raw), ByteSize: int64(len(raw))}, nil
	})
}
func (r *careerRoadmapRepository) Revoke(ctx context.Context, id, eventID string, in types.CareerRoadmapCheckinRevoke) (*types.CareerRoadmapView, error) {
	now := extractionNow(in.Now)
	in.Now = time.Time{}
	fp, e := roadmapFingerprint("revoke", id, eventID, in)
	if e != nil {
		return nil, e
	}
	return r.mutate(ctx, id, "revoke", in.RequestKey, fp, in.ExpectedRevision, now, func(_ *gorm.DB, _ types.CareerScope, _ *types.CareerRoadmapRecord, old *types.CareerRoadmapSnapshot) (*types.CareerRoadmapSnapshot, *types.CareerRoadmapEventRecord, error) {
		event := types.CareerRoadmapRevocation{ID: uuid.NewString(), CheckinID: eventID, Reason: in.Reason, CreatedAt: now}
		next, e := domain.ApplyRevocation(old, event, now)
		if e != nil {
			return nil, nil, e
		}
		raw, _ := json.Marshal(event)
		return next, &types.CareerRoadmapEventRecord{ID: event.ID, Kind: "revoke", Body: string(raw), ByteSize: int64(len(raw))}, nil
	})
}
func (r *careerRoadmapRepository) Delete(ctx context.Context, id string, in types.CareerRoadmapDelete) error {
	in.Now = time.Time{}
	fp, e := roadmapFingerprint("delete", id, "", in)
	if e != nil {
		return e
	}
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		rec, e := roadmapReceipt(tx, s, in.RequestKey, fp, "delete")
		if e != nil {
			return e
		}
		if rec != nil {
			if rec.Deleted {
				return nil
			}
			return types.ErrCareerConflict
		}
		row, e := roadmapFind(tx, s, id)
		if e != nil {
			return e
		}
		if row.CurrentRevision != in.ExpectedRevision {
			return types.ErrCareerConflict
		}
		if e = careerRequireLegacyDeletionConsent(tx, s, types.CareerDeletionTarget{Kind: "roadmap", ID: id, ExpectedRevision: in.ExpectedRevision, Operation: "delete"}); e != nil {
			return e
		}
		// Privacy deletion does not require successful rehydration of old private sources.
		if e = documentScope(tx, s).Where("id=?", id).Delete(&types.CareerRoadmapRecord{}).Error; e != nil {
			return e
		}
		receipt := types.CareerRoadmapReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: in.RequestKey, Operation: "delete", Fingerprint: fp, Deleted: true}
		return tx.Create(&receipt).Error
	})
}
