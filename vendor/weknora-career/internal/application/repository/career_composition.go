package repository

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"github.com/Tencent/WeKnora/internal/application/careermatchreview"
	"github.com/Tencent/WeKnora/internal/infrastructure/careercompose"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type careerCompositionRepository struct{ db *gorm.DB }

func NewCareerCompositionRepository(db *gorm.DB) interfaces.CareerCompositionRepository {
	return &careerCompositionRepository{db: db}
}
func (r *careerCompositionRepository) transaction(ctx context.Context, fn func(*gorm.DB, types.CareerScope) error) error {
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
func (r *careerCompositionRepository) Sources(ctx context.Context, resume string, rr int, job string, jr int) (out *types.CareerMatchSources, err error) {
	err = r.transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		out, err = matchSources(tx, s, resume, rr, job, jr)
		if err != nil {
			return err
		}
		_, err = compositionBaselineGroups(out.Resume)
		if err != nil {
			return types.ErrCareerCompositionInvalid
		}
		return nil
	})
	return
}

// compositionBaselineGroups preserves source sequence only. Parser group IDs
// are not reviewed semantic blocks and never imply safe movability.
func compositionBaselineGroups(source *types.CareerStructure) ([]types.CareerCompositionGroup, error) {
	if source == nil || source.Basis.DocumentKind != types.CareerResume || len(source.Claims) > types.CareerStructureMaxClaims {
		return nil, types.ErrCareerCompositionInvalid
	}
	groups := []types.CareerCompositionGroup{}
	seenGroups, seenClaims := map[string]bool{}, map[string]bool{}
	for _, claim := range source.Claims {
		if !structureID(claim.ID) || !structureID(claim.GroupID) || seenClaims[claim.ID] {
			return nil, types.ErrCareerCompositionInvalid
		}
		seenClaims[claim.ID] = true
		n := len(groups)
		if n == 0 || groups[n-1].ID != claim.GroupID {
			if seenGroups[claim.GroupID] {
				return nil, types.ErrCareerCompositionInvalid
			}
			seenGroups[claim.GroupID] = true
			groups = append(groups, types.CareerCompositionGroup{ID: claim.GroupID, Kind: claim.Kind, Members: []types.CareerStructureClaim{}, Eligible: false})
			n++
		}
		if groups[n-1].Kind != claim.Kind {
			return nil, types.ErrCareerCompositionInvalid
		}
		groups[n-1].Members = append(groups[n-1].Members, claim)
	}
	return groups, nil
}
func compositionFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerCompositionRecord, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var row types.CareerCompositionRecord
	if err := documentScope(tx, s).Where("id=?", id).Take(&row).Error; err != nil {
		return nil, structureNotFound(err)
	}
	return &row, nil
}
func compositionLive(tx *gorm.DB, s types.CareerScope, row *types.CareerCompositionRecord) (*types.CareerMatchSources, []types.CareerCompositionGroup, error) {
	sources, err := matchSources(tx, s, row.ResumeStructureID, row.ResumeRevision, row.JobStructureID, row.JobRevision)
	if err != nil {
		return nil, nil, err
	}
	basis, err := careermatchreview.Pins(sources)
	if err != nil {
		return nil, nil, err
	}
	if !reflect.DeepEqual(basis, row.Basis) {
		return nil, nil, types.ErrCareerConflict
	}
	groups, err := compositionBaselineGroups(sources.Resume)
	if err != nil {
		return nil, nil, types.ErrCareerCompositionInvalid
	}
	return sources, groups, nil
}
func compositionRead(tx *gorm.DB, s types.CareerScope, row *types.CareerCompositionRecord, revision int) (*types.CareerComposition, error) {
	sources, groups, err := compositionLive(tx, s, row)
	if err != nil {
		return nil, err
	}
	if revision == 0 {
		revision = row.CurrentRevision
	}
	if revision < 1 {
		return nil, types.ErrCareerNotFound
	}
	var snapshot types.CareerCompositionSnapshot
	if err = documentScope(tx, s).Where("composition_id=? AND revision=?", row.ID, revision).Take(&snapshot).Error; err != nil {
		return nil, structureNotFound(err)
	}
	// No proposal or attempt table exists in this foundation: only the exact
	// baseline is readable, never a counterfeit generated/accepted document.
	if err = compositionValidateSnapshot(sources, &snapshot); err != nil {
		return nil, err
	}
	order := make([]string, 0, len(groups))
	rendered := make([]types.CareerCompositionGroup, 0, len(groups))
	for _, g := range groups {
		order = append(order, g.ID)
		rendered = append(rendered, types.CareerCompositionGroup{ID: g.ID, Kind: g.Kind, Members: g.Members, Eligible: false})
	}
	if !reflect.DeepEqual(order, snapshot.GroupOrder) {
		return nil, types.ErrCareerConflict
	}
	return &types.CareerComposition{BoundaryReview: snapshot.BoundaryReview, ID: row.ID, Basis: row.Basis, Revision: revision, Stage: snapshot.Stage, CreatedAt: row.CreatedAt.UTC(), UpdatedAt: snapshot.CreatedAt.UTC(), Groups: rendered, BeforeOrder: order, AfterOrder: append([]string{}, order...), ReviewState: careermatchreview.State(sources), GenerationAvailable: false, ExportAvailable: false}, nil
}
func (r *careerCompositionRepository) Create(ctx context.Context, input types.CareerCompositionCreate) (out *types.CareerComposition, err error) {
	if !validExtractionDigest(input.IdempotencyKey) {
		return nil, types.ErrCareerCompositionInvalid
	}
	raw, e := json.Marshal(input.Basis)
	if e != nil {
		return nil, types.ErrCareerCompositionInvalid
	}
	fingerprint := structureDigest(string(raw))
	err = r.transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var receipt types.CareerCompositionReceipt
		e := documentScope(tx, s).Where("request_key=?", input.IdempotencyKey).Take(&receipt).Error
		if e == nil {
			if receipt.CompositionID == nil {
				return types.ErrCareerNotFound
			}
			if receipt.Fingerprint != fingerprint {
				return types.ErrCareerConflict
			}
			row, e := compositionFind(tx, s, *receipt.CompositionID)
			if e != nil {
				return e
			}
			out, e = compositionRead(tx, s, row, 0)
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
		groups, e := compositionBaselineGroups(sources.Resume)
		if e != nil {
			return types.ErrCareerCompositionInvalid
		}
		var count int64
		if e = documentScope(tx, s).Model(&types.CareerCompositionRecord{}).Count(&count).Error; e != nil {
			return e
		}
		if count >= types.CareerCompositionMaxRecords {
			return types.ErrCareerCompositionLimit
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		row := &types.CareerCompositionRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, ResumeStructureID: b.Resume.StructureID, ResumeRevision: b.Resume.Revision, JobStructureID: b.Job.StructureID, JobRevision: b.Job.Revision, Basis: b, CurrentRevision: 1, CreatedAt: now, UpdatedAt: now}
		order := []string{}
		for _, g := range groups {
			order = append(order, g.ID)
		}
		snapshot := &types.CareerCompositionSnapshot{CompositionID: row.ID, Revision: 1, TenantID: s.TenantID, SubjectID: s.SubjectID, Stage: "baseline", GroupOrder: order, CreatedAt: now}
		// Bound retained metadata. Original text remains in its immutable source; it
		// is reconstructed under live authorization rather than duplicated here.
		bytes, e := json.Marshal(struct {
			Basis    types.CareerMatchBasis
			Snapshot *types.CareerCompositionSnapshot
		}{b, snapshot})
		if e != nil {
			return types.ErrCareerCompositionInvalid
		}
		if len(bytes) > types.CareerCompositionMaxSnapshotBytes {
			return types.ErrCareerCompositionLimit
		}
		snapshot.ByteSize = int64(len(bytes))
		var used int64
		if e = documentScope(tx, s).Model(&types.CareerCompositionSnapshot{}).Select("COALESCE(SUM(byte_size),0)").Scan(&used).Error; e != nil {
			return e
		}
		if used+snapshot.ByteSize > types.CareerCompositionMaxOwnerBytes {
			return types.ErrCareerCompositionLimit
		}
		if e = tx.Create(row).Error; e != nil {
			return e
		}
		if e = tx.Create(snapshot).Error; e != nil {
			return e
		}
		receipt = types.CareerCompositionReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: input.IdempotencyKey, Fingerprint: fingerprint, CompositionID: &row.ID}
		if e = tx.Create(&receipt).Error; e != nil {
			return e
		}
		out, e = compositionRead(tx, s, row, 0)
		return e
	})
	return
}
func (r *careerCompositionRepository) Get(ctx context.Context, id string, revision int) (out *types.CareerComposition, err error) {
	err = r.transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := compositionFind(tx, s, id)
		if e != nil {
			return e
		}
		out, e = compositionRead(tx, s, row, revision)
		return e
	})
	return
}
func compositionPage(limit, offset int) error {
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return types.ErrCareerCompositionInvalid
	}
	return nil
}
func (r *careerCompositionRepository) List(ctx context.Context, limit, offset int) (out []*types.CareerCompositionSummary, total int64, err error) {
	out = []*types.CareerCompositionSummary{}
	if err = compositionPage(limit, offset); err != nil {
		return
	}
	err = r.transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		q := func() *gorm.DB { return documentScope(tx, s).Model(&types.CareerCompositionRecord{}) }
		if e := q().Count(&total).Error; e != nil {
			return e
		}
		var rows []types.CareerCompositionRecord
		if e := q().Order("created_at DESC,id DESC").Limit(limit).Offset(offset).Find(&rows).Error; e != nil {
			return e
		}
		for i := range rows {
			v, e := compositionRead(tx, s, &rows[i], 0)
			if e != nil {
				return e
			}
			out = append(out, &types.CareerCompositionSummary{ID: v.ID, Basis: v.Basis, Revision: v.Revision, Stage: v.Stage, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt, ReviewState: v.ReviewState})
		}
		return nil
	})
	return
}
func (r *careerCompositionRepository) Revisions(ctx context.Context, id string, limit, offset int) (out []*types.CareerCompositionRevisionSummary, total int64, err error) {
	out = []*types.CareerCompositionRevisionSummary{}
	if err = compositionPage(limit, offset); err != nil {
		return
	}
	err = r.transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := compositionFind(tx, s, id)
		if e != nil {
			return e
		}
		if _, _, e = compositionLive(tx, s, row); e != nil {
			return e
		}
		q := func() *gorm.DB {
			return documentScope(tx, s).Model(&types.CareerCompositionSnapshot{}).Where("composition_id=?", id)
		}
		if e = q().Count(&total).Error; e != nil {
			return e
		}
		var snaps []types.CareerCompositionSnapshot
		if e = q().Order("revision DESC").Limit(limit).Offset(offset).Find(&snaps).Error; e != nil {
			return e
		}
		for _, snap := range snaps {
			if _, e := compositionRead(tx, s, row, snap.Revision); e != nil {
				return e
			}
			out = append(out, &types.CareerCompositionRevisionSummary{Revision: snap.Revision, Stage: snap.Stage, CreatedAt: snap.CreatedAt.UTC()})
		}
		return nil
	})
	return
}
func (r *careerCompositionRepository) Delete(ctx context.Context, id string, expected int) error {
	return r.transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := compositionFind(tx, s, id)
		if e != nil {
			return e
		}
		if _, _, e = compositionLive(tx, s, row); e != nil {
			return e
		}
		if row.CurrentRevision != expected {
			return types.ErrCareerConflict
		}
		result := documentScope(tx, s).Where("id=? AND current_revision=?", id, expected).Delete(&types.CareerCompositionRecord{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return types.ErrCareerConflict
		}
		return nil
	})
}

func compositionBoundary(b types.CareerMatchBasis, blocks []types.CareerCompositionBlock) *types.CareerCompositionBoundaryReview {
	return &types.CareerCompositionBoundaryReview{ResumeID: b.Resume.StructureID, ResumeRevision: b.Resume.Revision, ResumeBasis: b.Resume.Source, JobID: b.Job.StructureID, JobRevision: b.Job.Revision, JobBasis: b.Job.Source, Blocks: blocks}
}
func compositionValidateBoundary(sources *types.CareerMatchSources, review *types.CareerCompositionBoundaryReview) error {
	if review == nil {
		return types.ErrCareerCompositionInvalid
	}
	blocks := make([]careercompose.ConfirmedBlock, 0, len(review.Blocks))
	for _, b := range review.Blocks {
		blocks = append(blocks, careercompose.ConfirmedBlock{ID: b.ID, GroupIDs: b.GroupIDs, Confirmed: b.Confirmed, Movable: b.Movable})
	}
	if err := careercompose.ValidateBoundary(sources.Resume, sources.Job, careercompose.BoundaryReview{ResumeID: review.ResumeID, ResumeRevision: review.ResumeRevision, ResumeBasis: review.ResumeBasis, JobID: review.JobID, JobRevision: review.JobRevision, JobBasis: review.JobBasis, Blocks: blocks}); err != nil {
		return types.ErrCareerCompositionInvalid
	}
	return nil
}
func compositionValidateSnapshot(sources *types.CareerMatchSources, snapshot *types.CareerCompositionSnapshot) error {
	if snapshot.Stage == "baseline" && snapshot.BoundaryReview == nil {
		return nil
	}
	if snapshot.Stage != "boundary_reviewed" {
		return types.ErrCareerCompositionInvalid
	}
	return compositionValidateBoundary(sources, snapshot.BoundaryReview)
}
func (r *careerCompositionRepository) Review(ctx context.Context, id string, expected int, blocks []types.CareerCompositionBlock) (out *types.CareerComposition, err error) {
	err = r.transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := compositionFind(tx, s, id)
		if e != nil {
			return e
		}
		sources, groups, e := compositionLive(tx, s, row)
		if e != nil {
			return e
		}
		if expected != row.CurrentRevision {
			return types.ErrCareerConflict
		}
		if expected >= types.CareerCompositionMaxRevisions {
			return types.ErrCareerCompositionLimit
		}
		review := compositionBoundary(row.Basis, blocks)
		if e = compositionValidateBoundary(sources, review); e != nil {
			return e
		}
		order := []string{}
		for _, g := range groups {
			order = append(order, g.ID)
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		snapshot := &types.CareerCompositionSnapshot{CompositionID: row.ID, Revision: expected + 1, TenantID: s.TenantID, SubjectID: s.SubjectID, Stage: "boundary_reviewed", BoundaryReview: review, GroupOrder: order, CreatedAt: now}
		raw, e := json.Marshal(struct {
			Basis    types.CareerMatchBasis
			Snapshot *types.CareerCompositionSnapshot
		}{row.Basis, snapshot})
		if e != nil {
			return types.ErrCareerCompositionInvalid
		}
		if len(raw) > types.CareerCompositionMaxSnapshotBytes {
			return types.ErrCareerCompositionLimit
		}
		snapshot.ByteSize = int64(len(raw))
		var used int64
		if e = documentScope(tx, s).Model(&types.CareerCompositionSnapshot{}).Select("COALESCE(SUM(byte_size),0)").Scan(&used).Error; e != nil {
			return e
		}
		if used+snapshot.ByteSize > types.CareerCompositionMaxOwnerBytes {
			return types.ErrCareerCompositionLimit
		}
		if e = tx.Create(snapshot).Error; e != nil {
			return e
		}
		result := documentScope(tx, s).Model(&types.CareerCompositionRecord{}).Where("id=? AND current_revision=?", id, expected).Updates(map[string]any{"current_revision": expected + 1, "updated_at": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return types.ErrCareerConflict
		}
		row.CurrentRevision = expected + 1
		out, e = compositionRead(tx, s, row, 0)
		return e
	})
	return
}
