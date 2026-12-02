package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

type proposalReviewRepoDouble struct {
	calls int
	key   string
	err   error
}

func (r *proposalReviewRepoDouble) Review(context.Context, string, int, ...string) (*types.CareerProposalReviewView, error) {
	r.calls++
	return &types.CareerProposalReviewView{}, r.err
}
func (r *proposalReviewRepoDouble) SaveReview(context.Context, string, int, []types.CareerProposalDecision, ...string) (*types.CareerProposalReviewView, error) {
	r.calls++
	return &types.CareerProposalReviewView{}, r.err
}
func (r *proposalReviewRepoDouble) Approve(_ context.Context, _ string, _ int, _ bool, key string, _ ...string) (*types.CareerApprovedComposition, error) {
	r.calls++
	r.key = key
	return &types.CareerApprovedComposition{}, r.err
}
func (r *proposalReviewRepoDouble) Approved(context.Context, string, ...string) (*types.CareerApprovedComposition, error) {
	r.calls++
	return &types.CareerApprovedComposition{}, r.err
}
func (r *proposalReviewRepoDouble) ListApproved(context.Context, string, int, int, ...string) ([]*types.CareerApprovedComposition, int64, error) {
	r.calls++
	return []*types.CareerApprovedComposition{}, 0, r.err
}
func TestCareerProposalReviewServiceScopeValidationAndHash(t *testing.T) {
	_, ctx, _ := compositionFixture()
	r := &proposalReviewRepoDouble{}
	s := NewCareerProposalReviewService(r)
	id := uuid.NewString()
	in := types.CareerProposalReviewWrite{ExpectedReviewRevision: 0, Decisions: []types.CareerProposalDecision{{BlockID: uuid.NewString(), Status: "accepted"}}}
	_, e := s.SaveReview(context.Background(), id, in)
	require.Error(t, e)
	require.Zero(t, r.calls)
	_, e = s.SaveReview(ctx, id, in)
	require.NoError(t, e)
	require.Equal(t, 1, r.calls)
	for _, bad := range []types.CareerProposalReviewWrite{{ExpectedReviewRevision: -1, Decisions: in.Decisions}, {ExpectedReviewRevision: 50, Decisions: in.Decisions}, {Decisions: nil}, {Decisions: append(in.Decisions, in.Decisions[0])}, {Decisions: []types.CareerProposalDecision{{BlockID: uuid.NewString(), Status: "APPROVED"}}}} {
		_, e = s.SaveReview(ctx, id, bad)
		require.ErrorIs(t, e, types.ErrCareerCompositionInvalid)
	}
	require.Equal(t, 1, r.calls)
	key := uuid.NewString()
	_, e = s.Approve(ctx, id, types.CareerProposalApproveWrite{ReviewRevision: 1, ExplicitConfirm: true, IdempotencyKey: key})
	require.NoError(t, e)
	require.Len(t, r.key, 64)
	require.NotEqual(t, key, r.key)
	for _, bad := range []types.CareerProposalApproveWrite{{ReviewRevision: 1, ExplicitConfirm: false, IdempotencyKey: key}, {ReviewRevision: 0, ExplicitConfirm: true, IdempotencyKey: key}, {ReviewRevision: 51, ExplicitConfirm: true, IdempotencyKey: key}, {ReviewRevision: 1, ExplicitConfirm: true, IdempotencyKey: "not-uuid"}, {ReviewRevision: 1, ExplicitConfirm: true, IdempotencyKey: strings.ToUpper(key)}, {ReviewRevision: 1, ExplicitConfirm: true, IdempotencyKey: "urn:uuid:" + key}} {
		_, e = s.Approve(ctx, id, bad)
		require.Error(t, e)
	}
	require.Equal(t, 2, r.calls)
	_, e = s.Review(ctx, id, 51)
	require.Error(t, e)
	_, e = s.Approved(ctx, "bad")
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, _, e = s.ListApproved(ctx, id, 101, 0)
	require.Error(t, e)
	require.Equal(t, 2, r.calls)
	r.err = types.ErrCareerConflict
	_, e = s.SaveReview(ctx, id, in)
	require.ErrorIs(t, e, types.ErrCareerConflict)
}

func TestCareerProposalReviewServiceRewriteClaimDecisionsAreSeparate(t *testing.T) {
	_, ctx, _ := compositionFixture()
	repo := &proposalReviewRepoDouble{}
	s := NewCareerProposalReviewService(repo)
	id, block := uuid.NewString(), uuid.NewString()
	write := types.CareerProposalReviewWrite{ExpectedOperation: types.CareerGenerationRewrite, Decisions: []types.CareerProposalDecision{{BlockID: block, ClaimID: uuid.NewString(), Status: "accepted"}, {BlockID: block, ClaimID: uuid.NewString(), Status: "rejected"}}}
	_, e := s.SaveReview(ctx, id, write)
	require.NoError(t, e)
	require.Equal(t, 1, repo.calls, "two different claims in one block are separately reviewable")
	bad := write
	bad.ExpectedOperation = ""
	_, e = s.SaveReview(ctx, id, bad)
	require.ErrorIs(t, e, types.ErrCareerCompositionInvalid)
	bad = write
	bad.Decisions = append([]types.CareerProposalDecision{}, write.Decisions...)
	bad.Decisions[1].ClaimID = bad.Decisions[0].ClaimID
	_, e = s.SaveReview(ctx, id, bad)
	require.ErrorIs(t, e, types.ErrCareerCompositionInvalid)
	bad = write
	bad.Decisions = []types.CareerProposalDecision{{BlockID: block, Status: "accepted"}}
	_, e = s.SaveReview(ctx, id, bad)
	require.ErrorIs(t, e, types.ErrCareerCompositionInvalid)
	_, e = s.Review(ctx, id, 0, "all")
	require.ErrorIs(t, e, types.ErrCareerCompositionInvalid)
	require.Equal(t, 1, repo.calls)
}
