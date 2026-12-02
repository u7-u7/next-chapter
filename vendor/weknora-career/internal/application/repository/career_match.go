package repository

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"github.com/Tencent/WeKnora/internal/application/careermatchreview"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type careerMatchRepository struct{ db *gorm.DB }

func NewCareerMatchRepository(db *gorm.DB) interfaces.CareerMatchRepository {
	return &careerMatchRepository{db: db}
}

// All reads and writes share the source owner's transaction lock. Revocation,
// source deletion and report updates cannot race an authorization snapshot.
func (r *careerMatchRepository) transaction(ctx context.Context, fn func(*gorm.DB, types.CareerScope) error) error {
	db, scope, err := (&careerStructureRepository{db: r.db}).owned(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := structureLock(tx, scope); err != nil {
			return err
		}
		return fn(tx, scope)
	})
}
func matchSources(tx *gorm.DB, scope types.CareerScope, resume string, rr int, job string, jr int) (*types.CareerMatchSources, error) {
	if rr < 1 || jr < 1 || rr > types.CareerStructureMaxRevisions || jr > types.CareerStructureMaxRevisions || resume == job {
		return nil, types.ErrCareerMatchInvalid
	}
	rs, err := structureFind(tx, scope, resume)
	if err != nil {
		return nil, err
	}
	js, err := structureFind(tx, scope, job)
	if err != nil {
		return nil, err
	}
	if rs.DocumentKind != types.CareerResume || js.DocumentKind != types.CareerJob {
		return nil, types.ErrCareerNotFound
	}
	for _, s := range []*types.CareerStructureSet{rs, js} {
		if _, err = structureLive(tx, scope, s); err != nil {
			return nil, err
		}
	}
	rv, err := structureRead(tx, scope, rs, rr)
	if err != nil {
		return nil, err
	}
	jv, err := structureRead(tx, scope, js, jr)
	if err != nil {
		return nil, err
	}
	return &types.CareerMatchSources{Resume: rv, Job: jv, ResumeCurrentRevision: rs.CurrentRevision, JobCurrentRevision: js.CurrentRevision}, nil
}
func (r *careerMatchRepository) Sources(ctx context.Context, resume string, rr int, job string, jr int) (out *types.CareerMatchSources, err error) {
	err = r.transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		out, err = matchSources(tx, s, resume, rr, job, jr)
		return err
	})
	return
}
func matchFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerMatchRecord, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var row types.CareerMatchRecord
	if err := documentScope(tx, s).Where("id=?", id).Take(&row).Error; err != nil {
		return nil, structureNotFound(err)
	}
	return &row, nil
}
func matchLive(tx *gorm.DB, s types.CareerScope, row *types.CareerMatchRecord) (*types.CareerMatchSources, error) {
	sources, err := matchSources(tx, s, row.ResumeStructureID, row.ResumeRevision, row.JobStructureID, row.JobRevision)
	if err != nil {
		return nil, err
	}
	pins, err := careermatchreview.Pins(sources)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(pins, row.Basis) {
		return nil, types.ErrCareerConflict
	}
	return sources, nil
}
func matchRead(tx *gorm.DB, s types.CareerScope, row *types.CareerMatchRecord, revision int) (*types.CareerMatchReport, error) {
	sources, err := matchLive(tx, s, row)
	if err != nil {
		return nil, err
	}
	if revision == 0 {
		revision = row.CurrentRevision
	}
	if revision < 1 {
		return nil, types.ErrCareerNotFound
	}
	var snap types.CareerMatchSnapshot
	if err = documentScope(tx, s).Where("report_id=? AND revision=?", row.ID, revision).Take(&snap).Error; err != nil {
		return nil, structureNotFound(err)
	}
	return &types.CareerMatchReport{ID: row.ID, Basis: row.Basis, Revision: revision, CreatedAt: row.CreatedAt.UTC(), UpdatedAt: snap.CreatedAt.UTC(), CareerMatchContent: snap.Content, ReviewState: careermatchreview.State(sources)}, nil
}
func matchSnapshot(row *types.CareerMatchRecord, content types.CareerMatchContent, revision int, now time.Time) (*types.CareerMatchSnapshot, error) {
	encoded, err := json.Marshal(&types.CareerMatchReport{ID: row.ID, Basis: row.Basis, Revision: revision, CreatedAt: row.CreatedAt, UpdatedAt: now, CareerMatchContent: content})
	if err != nil {
		return nil, types.ErrCareerMatchInvalid
	}
	if len(encoded) > types.CareerMatchMaxSnapshotBytes {
		return nil, types.ErrCareerMatchLimit
	}
	return &types.CareerMatchSnapshot{ReportID: row.ID, Revision: revision, TenantID: row.TenantID, SubjectID: row.SubjectID, Content: content, ByteSize: int64(len(encoded)), CreatedAt: now}, nil
}
func matchCapacity(tx *gorm.DB, s types.CareerScope, bytes int64) error {
	var used int64
	if err := documentScope(tx, s).Model(&types.CareerMatchSnapshot{}).Select("COALESCE(SUM(byte_size),0)").Scan(&used).Error; err != nil {
		return err
	}
	if used+bytes > types.CareerMatchMaxOwnerBytes {
		return types.ErrCareerMatchLimit
	}
	return nil
}
func (r *careerMatchRepository) Create(ctx context.Context, input types.CareerMatchCreate) (out *types.CareerMatchReport, err error) {
	if !validExtractionDigest(input.IdempotencyKey) {
		return nil, types.ErrCareerMatchInvalid
	}
	raw, e := json.Marshal(input.Basis)
	if e != nil {
		return nil, types.ErrCareerMatchInvalid
	}
	fingerprint := structureDigest(string(raw))
	err = r.transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var receipt types.CareerMatchReceipt
		e := documentScope(tx, s).Where("request_key=?", input.IdempotencyKey).Take(&receipt).Error
		if e == nil {
			if receipt.ReportID == nil {
				return types.ErrCareerNotFound
			}
			if receipt.Fingerprint != fingerprint {
				return types.ErrCareerConflict
			}
			row, e := matchFind(tx, s, *receipt.ReportID)
			if e != nil {
				return e
			}
			out, e = matchRead(tx, s, row, 0)
			return e
		}
		if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		b := input.Basis
		sources, e := matchSources(tx, s, b.Resume.StructureID, b.Resume.Revision, b.Job.StructureID, b.Job.Revision)
		if e != nil {
			return e
		}
		pins, e := careermatchreview.Pins(sources)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(pins, b) {
			return types.ErrCareerConflict
		}
		content, e := careermatchreview.Build(sources, nil, true)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(content, input.Content) {
			return types.ErrCareerMatchInvalid
		}
		var count int64
		if e = documentScope(tx, s).Model(&types.CareerMatchRecord{}).Count(&count).Error; e != nil {
			return e
		}
		if count >= types.CareerMatchMaxReports {
			return types.ErrCareerMatchLimit
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		row := &types.CareerMatchRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, ResumeStructureID: b.Resume.StructureID, ResumeRevision: b.Resume.Revision, JobStructureID: b.Job.StructureID, JobRevision: b.Job.Revision, Basis: b, CurrentRevision: 1, CreatedAt: now, UpdatedAt: now}
		snap, e := matchSnapshot(row, content, 1, now)
		if e != nil {
			return e
		}
		if e = matchCapacity(tx, s, snap.ByteSize); e != nil {
			return e
		}
		if e = tx.Create(row).Error; e != nil {
			return e
		}
		if e = tx.Create(snap).Error; e != nil {
			return e
		}
		receipt = types.CareerMatchReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: input.IdempotencyKey, Fingerprint: fingerprint, ReportID: &row.ID}
		if e = tx.Create(&receipt).Error; e != nil {
			return e
		}
		out, e = matchRead(tx, s, row, 0)
		return e
	})
	return
}
func (r *careerMatchRepository) Get(ctx context.Context, id string, revision int) (out *types.CareerMatchReport, err error) {
	err = r.transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := matchFind(tx, s, id)
		if e != nil {
			return e
		}
		out, e = matchRead(tx, s, row, revision)
		return e
	})
	return
}
func (r *careerMatchRepository) Review(ctx context.Context, id string, expected int, content types.CareerMatchContent) (out *types.CareerMatchReport, err error) {
	err = r.transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := matchFind(tx, s, id)
		if e != nil {
			return e
		}
		sources, e := matchLive(tx, s, row)
		if e != nil {
			return e
		}
		if expected != row.CurrentRevision {
			return types.ErrCareerConflict
		}
		if expected >= types.CareerMatchMaxRevisions {
			return types.ErrCareerMatchLimit
		}
		checked, e := careermatchreview.Build(sources, careermatchreview.Inputs(content), false)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(checked, content) {
			return types.ErrCareerMatchInvalid
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		snap, e := matchSnapshot(row, checked, expected+1, now)
		if e != nil {
			return e
		}
		if e = matchCapacity(tx, s, snap.ByteSize); e != nil {
			return e
		}
		res := documentScope(tx, s).Model(&types.CareerMatchRecord{}).Where("id=? AND current_revision=?", id, expected).Updates(map[string]any{"current_revision": expected + 1, "updated_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return types.ErrCareerConflict
		}
		if e = tx.Create(snap).Error; e != nil {
			return e
		}
		row.CurrentRevision = expected + 1
		row.UpdatedAt = now
		out, e = matchRead(tx, s, row, 0)
		return e
	})
	return
}
func matchPage(limit, offset int) error {
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return types.ErrCareerMatchInvalid
	}
	return nil
}
func (r *careerMatchRepository) List(ctx context.Context, limit, offset int) (out []*types.CareerMatchSummary, total int64, err error) {
	out = []*types.CareerMatchSummary{}
	if err = matchPage(limit, offset); err != nil {
		return
	}
	err = r.transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		q := func() *gorm.DB { return documentScope(tx, s).Model(&types.CareerMatchRecord{}) }
		if e := q().Count(&total).Error; e != nil {
			return e
		}
		var rows []types.CareerMatchRecord
		if e := q().Order("created_at DESC,id DESC").Limit(limit).Offset(offset).Find(&rows).Error; e != nil {
			return e
		}
		for i := range rows {
			report, e := matchRead(tx, s, &rows[i], 0)
			if e != nil {
				return e
			}
			out = append(out, &types.CareerMatchSummary{ID: report.ID, Basis: report.Basis, Revision: report.Revision, CreatedAt: report.CreatedAt, UpdatedAt: report.UpdatedAt, RubricVersion: report.RubricVersion, Totals: report.Totals, SelectionCounts: report.Selection.CareerMatchSelectionCounts, ReviewState: report.ReviewState})
		}
		return nil
	})
	return
}
func (r *careerMatchRepository) Revisions(ctx context.Context, id string, limit, offset int) (out []*types.CareerMatchRevisionSummary, total int64, err error) {
	out = []*types.CareerMatchRevisionSummary{}
	if err = matchPage(limit, offset); err != nil {
		return
	}
	err = r.transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := matchFind(tx, s, id)
		if e != nil {
			return e
		}
		if _, e = matchLive(tx, s, row); e != nil {
			return e
		}
		q := func() *gorm.DB {
			return documentScope(tx, s).Model(&types.CareerMatchSnapshot{}).Where("report_id=?", id)
		}
		if e = q().Count(&total).Error; e != nil {
			return e
		}
		var snaps []types.CareerMatchSnapshot
		if e = q().Order("revision DESC").Limit(limit).Offset(offset).Find(&snaps).Error; e != nil {
			return e
		}
		for _, snap := range snaps {
			out = append(out, &types.CareerMatchRevisionSummary{Revision: snap.Revision, CreatedAt: snap.CreatedAt.UTC(), RubricVersion: snap.Content.RubricVersion, Totals: snap.Content.Totals})
		}
		return nil
	})
	return
}
func (r *careerMatchRepository) Delete(ctx context.Context, id string, expected int) error {
	return r.transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := matchFind(tx, s, id)
		if e != nil {
			return e
		}
		if _, e = matchLive(tx, s, row); e != nil {
			return e
		}
		if row.CurrentRevision != expected {
			return types.ErrCareerConflict
		}
		if e = careerRequireLegacyDeletionConsent(tx, s, types.CareerDeletionTarget{Kind: "match", ID: id, ExpectedRevision: int64(expected), Operation: "delete"}); e != nil {
			return e
		}
		res := documentScope(tx, s).Where("id=? AND current_revision=?", id, expected).Delete(&types.CareerMatchRecord{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return types.ErrCareerConflict
		}
		return nil
	})
}
