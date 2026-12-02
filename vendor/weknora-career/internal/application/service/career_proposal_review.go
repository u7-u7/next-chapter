package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

type careerProposalReviewService struct {
	repo interfaces.CareerProposalReviewRepository
}

func NewCareerProposalReviewService(r interfaces.CareerProposalReviewRepository) interfaces.CareerProposalReviewService {
	return &careerProposalReviewService{r}
}
func (s *careerProposalReviewService) Review(ctx context.Context, id string, revision int, expected ...string) (*types.CareerProposalReviewView, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, e
	}
	if revision < 0 || revision > 50 {
		return nil, types.ErrCareerCompositionInvalid
	}
	if _, e := proposalExpectedOperation(expected, false); e != nil {
		return nil, e
	}
	return s.repo.Review(ctx, id, revision, expected...)
}
func (s *careerProposalReviewService) SaveReview(ctx context.Context, id string, in types.CareerProposalReviewWrite) (*types.CareerProposalReviewView, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, e
	}
	if in.ExpectedReviewRevision < 0 || in.ExpectedReviewRevision >= 50 || len(in.Decisions) == 0 || len(in.Decisions) > types.CareerStructureMaxClaims {
		return nil, types.ErrCareerCompositionInvalid
	}
	if _, e := proposalExpectedOperation([]string{in.ExpectedOperation}, false); e != nil {
		return nil, e
	}
	if in.ExpectedOperation == types.CareerGenerationRewrite && len(in.Decisions) > 20 {
		return nil, types.ErrCareerCompositionInvalid
	}
	seen := map[string]bool{}
	for _, d := range in.Decisions {
		u, e := uuid.Parse(d.BlockID)
		key := d.BlockID
		if in.ExpectedOperation == types.CareerGenerationRewrite {
			claim, e := uuid.Parse(d.ClaimID)
			if e != nil || claim == uuid.Nil || claim.String() != d.ClaimID {
				return nil, types.ErrCareerCompositionInvalid
			}
			key = d.ClaimID
		} else if d.ClaimID != "" {
			return nil, types.ErrCareerCompositionInvalid
		}
		if e != nil || u == uuid.Nil || u.String() != d.BlockID || seen[key] || (d.Status != "pending" && d.Status != "accepted" && d.Status != "rejected") {
			return nil, types.ErrCareerCompositionInvalid
		}
		seen[key] = true
	}
	return s.repo.SaveReview(ctx, id, in.ExpectedReviewRevision, in.Decisions, in.ExpectedOperation)
}
func (s *careerProposalReviewService) Approve(ctx context.Context, id string, in types.CareerProposalApproveWrite) (*types.CareerApprovedComposition, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, e
	}
	if _, e := proposalExpectedOperation([]string{in.ExpectedOperation}, false); e != nil {
		return nil, e
	}
	if !in.ExplicitConfirm || in.ReviewRevision < 1 || in.ReviewRevision > 50 {
		return nil, types.ErrCareerCompositionInvalid
	}
	parsed, parseErr := uuid.Parse(in.IdempotencyKey)
	if parseErr != nil || parsed == uuid.Nil || parsed.String() != in.IdempotencyKey {
		return nil, types.ErrCareerCompositionInvalid
	}
	key, e := careerRequestKey(in.IdempotencyKey)
	if e != nil {
		return nil, types.ErrCareerCompositionInvalid
	}
	return s.repo.Approve(ctx, id, in.ReviewRevision, true, key, in.ExpectedOperation)
}
func (s *careerProposalReviewService) Approved(ctx context.Context, id string, expected ...string) (*types.CareerApprovedComposition, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, e
	}
	if _, e := proposalExpectedOperation(expected, false); e != nil {
		return nil, e
	}
	return s.repo.Approved(ctx, id, expected...)
}
func (s *careerProposalReviewService) ListApproved(ctx context.Context, id string, limit, offset int, expected ...string) ([]*types.CareerApprovedComposition, int64, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, 0, e
	}
	if e := compositionPaging(limit, offset); e != nil {
		return nil, 0, e
	}
	if _, e := proposalExpectedOperation(expected, true); e != nil {
		return nil, 0, e
	}
	return s.repo.ListApproved(ctx, id, limit, offset, expected...)
}

func proposalExpectedOperation(values []string, all bool) (string, error) {
	if len(values) > 1 {
		return "", types.ErrCareerCompositionInvalid
	}
	v := ""
	if len(values) == 1 {
		v = values[0]
	}
	if v != "" && v != types.CareerGenerationRewrite && !(all && v == "all") {
		return "", types.ErrCareerCompositionInvalid
	}
	return v, nil
}
