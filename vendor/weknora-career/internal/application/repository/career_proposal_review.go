package repository

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"github.com/Tencent/WeKnora/internal/application/careermatchreview"
	"github.com/Tencent/WeKnora/internal/infrastructure/careercompose"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerrewrite"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type careerProposalReviewRepository struct{ db *gorm.DB }

func NewCareerProposalReviewRepository(db *gorm.DB) interfaces.CareerProposalReviewRepository {
	return &careerProposalReviewRepository{db}
}
func (r *careerProposalReviewRepository) owned(ctx context.Context, fn func(*gorm.DB, types.CareerScope) error) error {
	return (&careerCompositionRepository{r.db}).transaction(ctx, fn)
}

type compositionProposal struct {
	run      *types.CareerGenerationRun
	material *generationMaterial
	ordering *careercompose.Proposal
	rewrite  *careerrewrite.Proposal
}

func proposalReviewLoad(tx *gorm.DB, s types.CareerScope, id string, revision int) (*types.CareerProposalReviewView, *compositionProposal, *types.CareerMatchSources, error) {
	return proposalReviewLoadStack(tx, s, id, revision, map[string]bool{})
}
func proposalReviewLoadStack(tx *gorm.DB, s types.CareerScope, id string, revision int, stack map[string]bool) (*types.CareerProposalReviewView, *compositionProposal, *types.CareerMatchSources, error) {
	run, e := generationFind(tx, s, id)
	if e != nil {
		return nil, nil, nil, e
	}
	material, e := generationMaterialSource(tx, run, false, stack)
	if e != nil {
		return nil, nil, nil, e
	}
	if run.Status != types.CareerGenerationSucceeded || !run.HasProposal {
		return nil, nil, nil, types.ErrCareerNotFound
	}
	var stored types.CareerGenerationProposal
	if e = documentScope(tx, s).Take(&stored, "run_id=?", id).Error; e != nil {
		return nil, nil, nil, structureNotFound(e)
	}
	p := &compositionProposal{run: run, material: material}
	if run.Operation == types.CareerGenerationRewrite {
		p.rewrite, e = material.rewrite.Parse(stored.CanonicalJSON)
	} else {
		p.ordering, e = material.ordering.Parse(stored.CanonicalJSON)
	}
	if e != nil {
		return nil, nil, nil, types.ErrCareerCompositionInvalid
	}
	canonical, e := material.parse(stored.CanonicalJSON)
	if e != nil || !bytes.Equal(canonical, stored.CanonicalJSON) {
		return nil, nil, nil, types.ErrCareerCompositionInvalid
	}
	row, e := compositionFind(tx, s, run.CompositionID)
	if e != nil {
		return nil, nil, nil, e
	}
	if revision < 0 || revision > 50 {
		return nil, nil, nil, types.ErrCareerCompositionInvalid
	}
	review := types.CareerProposalReview{RunID: id, TenantID: s.TenantID, SubjectID: s.SubjectID, Decisions: []types.CareerProposalDecision{}}
	q := documentScope(tx, s).Where("run_id=?", id)
	if revision > 0 {
		q = q.Where("revision=?", revision)
	} else {
		q = q.Order("revision DESC")
	}
	e = q.Take(&review).Error
	if errors.Is(e, gorm.ErrRecordNotFound) && revision == 0 {
		if p.rewrite != nil {
			for _, v := range p.rewrite.Suggestions() {
				review.Decisions = append(review.Decisions, types.CareerProposalDecision{BlockID: v.BlockID, ClaimID: v.ClaimID, Status: "pending"})
			}
		} else {
			for _, v := range p.ordering.Suggestions {
				review.Decisions = append(review.Decisions, types.CareerProposalDecision{BlockID: v.GroupID, Status: "pending"})
			}
		}
	} else if e != nil {
		return nil, nil, nil, structureNotFound(e)
	}
	view, e := proposalReviewPreview(run, &review, p)
	if e != nil {
		return nil, nil, nil, e
	}
	view.Stale = row.CurrentRevision != run.BoundaryRevision || material.sources.ResumeCurrentRevision != material.sources.Resume.Revision || material.sources.JobCurrentRevision != material.sources.Job.Revision
	if run.Operation == types.CareerGenerationRewrite {
		for _, pin := range []types.CareerMatchPin{row.Basis.Resume, row.Basis.Job} {
			d, err := documentFind(tx, s, pin.Source.DocumentKind, pin.Source.DocumentID, false)
			if err != nil {
				return nil, nil, nil, err
			}
			view.Stale = view.Stale || d.CurrentVersionID != pin.Source.VersionID
		}
	}
	view.CanApprove = view.CanApprove && !view.Stale
	return view, p, material.sources, nil
}
func proposalReviewPreview(run *types.CareerGenerationRun, r *types.CareerProposalReview, p *compositionProposal) (*types.CareerProposalReviewView, error) {
	if p.rewrite != nil {
		preview, e := p.rewrite.Preview(r.Decisions)
		if e != nil {
			return nil, types.ErrCareerCompositionInvalid
		}
		order := p.material.rewrite.BlockOrder()
		by := map[string]careercompose.Group{}
		for _, g := range p.material.rewrite.Groups() {
			by[g.ID] = g
		}
		groups := []types.CareerCompositionGroup{}
		for _, id := range order {
			g, ok := by[id]
			if !ok {
				return nil, types.ErrCareerConflict
			}
			groups = append(groups, types.CareerCompositionGroup{ID: g.ID, Kind: g.Kind, Members: g.Members, Eligible: g.Eligible})
		}
		return &types.CareerProposalReviewView{Operation: run.Operation, RewriteSuggestions: preview.Suggestions, RenderedBlocks: preview.RenderedBlocks, RenderedDigest: preview.RenderedDigest, Review: *r, CompositionID: run.CompositionID, BoundaryRevision: run.BoundaryRevision, Groups: groups, BeforeOrder: append([]string{}, order...), AfterOrder: append([]string{}, order...), CanApprove: preview.CanApprove}, nil
	}
	d := make([]careercompose.Decision, 0, len(r.Decisions))
	for _, v := range r.Decisions {
		if v.ClaimID != "" {
			return nil, types.ErrCareerCompositionInvalid
		}
		d = append(d, careercompose.Decision{GroupID: v.BlockID, Status: v.Status})
	}
	preview, e := p.ordering.Preview(d)
	if e != nil {
		return nil, types.ErrCareerCompositionInvalid
	}
	groups := make([]types.CareerCompositionGroup, 0, len(preview.Groups))
	for _, g := range preview.Groups {
		groups = append(groups, types.CareerCompositionGroup{ID: g.ID, Kind: g.Kind, Members: g.Members, Eligible: g.Eligible})
	}
	return &types.CareerProposalReviewView{Review: *r, CompositionID: run.CompositionID, BoundaryRevision: run.BoundaryRevision, Groups: groups, BeforeOrder: preview.BeforeOrder, AfterOrder: preview.AfterOrder, CanApprove: preview.CanConfirm}, nil
}
func (r *careerProposalReviewRepository) Review(ctx context.Context, id string, revision int, expected ...string) (out *types.CareerProposalReviewView, err error) {
	op, e := generationExpectedOperation(expected, false)
	if e != nil {
		return nil, e
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		run, e := generationFind(tx, s, id)
		if e != nil {
			return e
		}
		if run.Operation != op {
			return types.ErrCareerConflict
		}
		out, _, _, err = proposalReviewLoad(tx, s, id, revision)
		return err
	})
	return
}
func (r *careerProposalReviewRepository) SaveReview(ctx context.Context, id string, expected int, decisions []types.CareerProposalDecision, operations ...string) (out *types.CareerProposalReviewView, err error) {
	op, e := generationExpectedOperation(operations, false)
	if e != nil {
		return nil, e
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		run, e := generationFind(tx, s, id)
		if e != nil {
			return e
		}
		if run.Operation != op {
			return types.ErrCareerConflict
		}
		v, p, _, e := proposalReviewLoad(tx, s, id, 0)
		if e != nil {
			return e
		}
		if v.Stale || v.Review.Revision != expected {
			return types.ErrCareerConflict
		}
		if expected >= 50 {
			return types.ErrCareerCompositionLimit
		}
		if op == types.CareerGenerationRewrite {
			if _, e = generationMaterialSource(tx, run, true, map[string]bool{}); e != nil {
				return e
			}
		}
		var count int64
		if e = documentScope(tx, s).Model(&types.CareerProposalReview{}).Count(&count).Error; e != nil {
			return e
		}
		if count >= 1000 {
			return types.ErrCareerCompositionLimit
		}
		next := types.CareerProposalReview{RunID: id, Revision: expected + 1, TenantID: s.TenantID, SubjectID: s.SubjectID, Decisions: decisions, CreatedAt: time.Now().UTC()}
		out, e = proposalReviewPreview(run, &next, p)
		if e != nil {
			return e
		}
		return tx.Create(&next).Error
	})
	return
}
func (r *careerProposalReviewRepository) Approve(ctx context.Context, id string, revision int, confirmed bool, key string, operations ...string) (out *types.CareerApprovedComposition, err error) {
	if !confirmed || revision < 1 || !validExtractionDigest(key) {
		return nil, types.ErrCareerCompositionInvalid
	}
	op, e := generationExpectedOperation(operations, false)
	if e != nil {
		return nil, e
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		run, e := generationFind(tx, s, id)
		if e != nil {
			return e
		}
		if run.Operation != op {
			return types.ErrCareerConflict
		}
		v, p, sources, e := proposalReviewLoad(tx, s, id, revision)
		if e != nil {
			return e
		}
		var prior types.CareerApprovedComposition
		e = documentScope(tx, s).Take(&prior, "request_key=?", key).Error
		if e == nil {
			if prior.RunID != id || prior.ReviewRevision != revision || prior.Operation != op {
				return types.ErrCareerConflict
			}
			if _, e = approvedPreviewInternal(tx, s, prior.ID, map[string]bool{}); e != nil {
				return e
			}
			out = &prior
			return nil
		}
		if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		var latest int
		if e = documentScope(tx, s).Model(&types.CareerProposalReview{}).Where("run_id=?", id).Select("COALESCE(MAX(revision),0)").Scan(&latest).Error; e != nil {
			return e
		}
		if !v.CanApprove || v.Stale || latest != revision {
			return types.ErrCareerConflict
		}
		if op == types.CareerGenerationRewrite {
			if _, e = generationMaterialSource(tx, run, true, map[string]bool{}); e != nil {
				return e
			}
		}
		var count int64
		if e = documentScope(tx, s).Model(&types.CareerApprovedComposition{}).Where("run_id=? AND review_revision=?", id, revision).Count(&count).Error; e != nil {
			return e
		}
		if count != 0 {
			return types.ErrCareerConflict
		}
		basis, e := careermatchreview.Pins(sources)
		if e != nil {
			return e
		}
		out = &types.CareerApprovedComposition{Operation: op, BaseApprovedID: run.BaseApprovedID, ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, RunID: id, ReviewRevision: revision, CompositionID: v.CompositionID, BoundaryRevision: v.BoundaryRevision, Basis: basis, BlockOrder: v.AfterOrder, RequestKey: key, CreatedAt: time.Now().UTC()}
		if p.rewrite != nil {
			doc, e := p.rewrite.BuildApprovedDocument(v.Review.Decisions)
			if e != nil {
				return types.ErrCareerCompositionInvalid
			}
			raw, e := json.Marshal(doc)
			if e != nil || len(raw) > types.CareerCompositionMaxSnapshotBytes {
				return types.ErrCareerGenerationLimit
			}
			if e = generationPrivateTextCapacity(tx, s, int64(len(raw))); e != nil {
				return e
			}
			out.RewriteJSON, out.RewriteByteSize, out.RewriteDigest = raw, int64(len(raw)), structureDigest(string(raw))
		}
		if e = tx.Create(out).Error; e != nil {
			return e
		}
		if op == types.CareerGenerationRewrite {
			// 首次批准与后续读取必须采用同一数据库时间表示，避免严格版本核对误判。
			return documentScope(tx, s).Take(out, "id=?", out.ID).Error
		}
		return nil
	})
	return
}
func approvedCompositionCheck(tx *gorm.DB, s types.CareerScope, v *types.CareerApprovedComposition) error {
	p, e := approvedPreviewInternal(tx, s, v.ID, map[string]bool{})
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(p.Version, *v) {
		return types.ErrCareerConflict
	}
	return nil
}
func (r *careerProposalReviewRepository) Approved(ctx context.Context, id string, expected ...string) (out *types.CareerApprovedComposition, err error) {
	op, e := generationExpectedOperation(expected, false)
	if e != nil {
		return nil, e
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if !structureID(id) {
			return types.ErrCareerNotFound
		}
		out = &types.CareerApprovedComposition{}
		if e := documentScope(tx, s).Take(out, "id=?", id).Error; e != nil {
			return structureNotFound(e)
		}
		if out.Operation != op {
			return types.ErrCareerConflict
		}
		return approvedCompositionCheck(tx, s, out)
	})
	return
}
func (r *careerProposalReviewRepository) ListApproved(ctx context.Context, id string, limit, offset int, expected ...string) (out []*types.CareerApprovedComposition, total int64, err error) {
	if limit < 1 || limit > 100 || offset < 0 {
		return nil, 0, types.ErrCareerCompositionInvalid
	}
	op, e := generationExpectedOperation(expected, true)
	if e != nil {
		return nil, 0, e
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := compositionFind(tx, s, id)
		if e != nil {
			return e
		}
		if _, _, e = compositionLive(tx, s, row); e != nil {
			return e
		}
		q := func() *gorm.DB {
			v := documentScope(tx, s).Model(&types.CareerApprovedComposition{}).Where("composition_id=?", id)
			if op != "all" {
				v = v.Where("operation=?", op)
			}
			return v
		}
		if e = q().Count(&total).Error; e != nil {
			return e
		}
		out = []*types.CareerApprovedComposition{}
		if e = q().Order("created_at DESC,id DESC").Limit(limit).Offset(offset).Find(&out).Error; e != nil {
			return e
		}
		for _, v := range out {
			if e = approvedCompositionCheck(tx, s, v); e != nil {
				return e
			}
		}
		return nil
	})
	return
}
