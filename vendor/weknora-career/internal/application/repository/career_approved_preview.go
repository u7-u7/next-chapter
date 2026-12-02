package repository

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"

	"github.com/Tencent/WeKnora/internal/application/careermatchreview"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

func NewCareerApprovedPreviewRepository(db *gorm.DB) interfaces.CareerApprovedPreviewRepository {
	return &careerProposalReviewRepository{db: db}
}

// Full approved documents are rebuilt from their immutable review/proposal and
// exact source/base chain. No current model configuration grants history access.
func approvedPreviewInternal(tx *gorm.DB, s types.CareerScope, id string, stack map[string]bool) (*types.CareerApprovedPreview, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	if stack == nil {
		stack = map[string]bool{}
	}
	if stack[id] || len(stack) >= 50 {
		return nil, types.ErrCareerConflict
	}
	stack[id] = true
	defer delete(stack, id)
	var approved types.CareerApprovedComposition
	if e := documentScope(tx, s).Take(&approved, "id=?", id).Error; e != nil {
		return nil, structureNotFound(e)
	}
	view, p, sources, e := proposalReviewLoadStack(tx, s, approved.RunID, approved.ReviewRevision, stack)
	if e != nil {
		return nil, e
	}
	basis, e := careermatchreview.Pins(sources)
	if e != nil {
		return nil, e
	}
	if approved.Operation != p.run.Operation || !reflect.DeepEqual(approved.BaseApprovedID, p.run.BaseApprovedID) || approved.CompositionID != view.CompositionID || approved.BoundaryRevision != view.BoundaryRevision || !reflect.DeepEqual(approved.Basis, basis) || !reflect.DeepEqual(approved.BlockOrder, view.AfterOrder) || len(view.Groups) != len(approved.BlockOrder) {
		return nil, types.ErrCareerConflict
	}
	for _, d := range view.Review.Decisions {
		if d.Status != "accepted" && d.Status != "rejected" {
			return nil, types.ErrCareerConflict
		}
	}
	seen := map[string]bool{}
	for i, g := range view.Groups {
		if g.ID != approved.BlockOrder[i] || seen[g.ID] || len(g.Members) == 0 {
			return nil, types.ErrCareerConflict
		}
		seen[g.ID] = true
		for _, claim := range g.Members {
			if claim.Status != "confirmed" {
				return nil, types.ErrCareerConflict
			}
		}
	}
	out := &types.CareerApprovedPreview{Version: approved, Groups: view.Groups, BlockOrder: append([]string{}, approved.BlockOrder...)}
	if p.rewrite != nil {
		doc, e := p.rewrite.BuildApprovedDocument(view.Review.Decisions)
		if e != nil {
			return nil, types.ErrCareerConflict
		}
		raw, e := json.Marshal(doc)
		if e != nil || !bytes.Equal(raw, approved.RewriteJSON) || approved.RewriteByteSize != int64(len(raw)) || approved.RewriteDigest != structureDigest(string(raw)) {
			return nil, types.ErrCareerConflict
		}
		out.RewriteDocument = doc
	} else if approved.Operation != "" || len(approved.RewriteJSON) != 0 || approved.RewriteDigest != "" || approved.RewriteByteSize != 0 {
		return nil, types.ErrCareerConflict
	}
	return out, nil
}
func (r *careerProposalReviewRepository) ApprovedPreview(ctx context.Context, id string, expected ...string) (out *types.CareerApprovedPreview, err error) {
	op, e := generationExpectedOperation(expected, false)
	if e != nil {
		return nil, e
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var v types.CareerApprovedComposition
		if !structureID(id) {
			return types.ErrCareerNotFound
		}
		if e := documentScope(tx, s).Take(&v, "id=?", id).Error; e != nil {
			return structureNotFound(e)
		}
		if v.Operation != op {
			return types.ErrCareerConflict
		}
		out, err = approvedPreviewInternal(tx, s, id, map[string]bool{})
		return err
	})
	return
}
