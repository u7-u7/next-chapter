package repository

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"os"
	"sync"
	"testing"
	"time"
)

func proposalReviewPG(t *testing.T, legacy ...bool) (*generationFixture, interfaces.CareerProposalReviewRepository, context.Context, *types.CareerGenerationRun) {
	t.Helper()
	f := generationPG(t, legacy...)
	if careerLegacyFixture(legacy) && !f.db.Migrator().HasTable("career_proposal_reviews") {
		b, e := os.ReadFile("../../../migrations/versioned/000144_career_proposal_reviews.up.sql")
		require.NoError(t, e)
		require.NoError(t, f.db.Exec(string(b)).Error)
	}
	ctx, c := f.generationCommand(t)
	run, e := f.generations.Create(ctx, c)
	require.NoError(t, e)
	w := context.Background()
	lease, e := f.generations.Claim(w, run.ID, c.Now.Add(time.Second))
	require.NoError(t, e)
	require.NotNil(t, lease)
	ok, e := f.generations.ConsumeSend(w, run.ID, lease.Token, c.ModelDigest, c.PayloadDigest, c.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	ok, e = f.generations.Complete(w, types.CareerGenerationCompletion{RunID: run.ID, LeaseToken: lease.Token, Status: "succeeded", ProposalJSON: generationResult(t, lease)}, c.Now.Add(3*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	return f, NewCareerProposalReviewRepository(f.db), ctx, run
}
func acceptedReview(v *types.CareerProposalReviewView) []types.CareerProposalDecision {
	d := append([]types.CareerProposalDecision{}, v.Review.Decisions...)
	for i := range d {
		d[i].Status = "accepted"
	}
	return d
}
func TestCareerProposalReviewPostgresHistoryApprovalAndDeletion(t *testing.T) {
	f, r, ctx, run := proposalReviewPG(t)
	v, e := r.Review(ctx, run.ID, 0)
	require.NoError(t, e)
	require.Zero(t, v.Review.Revision)
	require.False(t, v.CanApprove)
	_, e = r.Approve(ctx, run.ID, 0, true, structureDigest("key"))
	require.Error(t, e)
	v, e = r.SaveReview(ctx, run.ID, 0, acceptedReview(v))
	require.NoError(t, e)
	require.Equal(t, 1, v.Review.Revision)
	require.True(t, v.CanApprove)
	_, e = r.SaveReview(ctx, run.ID, 0, v.Review.Decisions)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	key := structureDigest(uuid.NewString())
	_, e = r.Approve(ctx, run.ID, 1, false, key)
	require.ErrorIs(t, e, types.ErrCareerCompositionInvalid)
	approved, e := r.Approve(ctx, run.ID, 1, true, key)
	require.NoError(t, e)
	require.Equal(t, v.AfterOrder, approved.BlockOrder)
	same, e := r.Approve(ctx, run.ID, 1, true, key)
	require.NoError(t, e)
	require.Equal(t, approved.ID, same.ID)
	_, e = r.Approve(ctx, run.ID, 1, true, structureDigest(uuid.NewString()))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	rejected := acceptedReview(v)
	for i := range rejected {
		rejected[i].Status = "rejected"
	}
	next, e := r.SaveReview(ctx, run.ID, 1, rejected)
	require.NoError(t, e)
	require.Equal(t, next.BeforeOrder, next.AfterOrder)
	old, e := r.Review(ctx, run.ID, 1)
	require.NoError(t, e)
	require.Equal(t, v.Review.Decisions, old.Review.Decisions)
	got, e := r.Approved(ctx, approved.ID)
	require.NoError(t, e)
	require.Equal(t, approved.BlockOrder, got.BlockOrder)
	rows, total, e := r.ListApproved(ctx, run.CompositionID, 10, 0)
	require.NoError(t, e)
	require.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	require.Error(t, f.db.Exec("UPDATE career_proposal_reviews SET revision=3 WHERE run_id=?", run.ID).Error)
	require.Error(t, f.db.Exec("UPDATE career_approved_compositions SET request_key=? WHERE id=?", structureDigest("changed"), approved.ID).Error)
	require.NoError(t, f.compositions.Delete(ctx, run.CompositionID, 2))
	_, e = r.Approved(ctx, approved.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	var count int64
	require.NoError(t, f.db.Model(&types.CareerProposalReview{}).Count(&count).Error)
	require.Zero(t, count)
	require.NoError(t, f.db.Model(&types.CareerApprovedComposition{}).Count(&count).Error)
	require.Zero(t, count)
}
func TestCareerProposalReviewPostgresScopeAndBoundary(t *testing.T) {
	f, r, ctx, run := proposalReviewPG(t)
	v, e := r.Review(ctx, run.ID, 0)
	require.NoError(t, e)
	v, e = r.SaveReview(ctx, run.ID, 0, acceptedReview(v))
	require.NoError(t, e)
	key := structureDigest(uuid.NewString())
	approved, e := r.Approve(ctx, run.ID, 1, true, key)
	require.NoError(t, e)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = r.Review(other, run.ID, 0)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, e = r.SaveReview(other, run.ID, 1, v.Review.Decisions)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, e = r.Approve(other, run.ID, 1, true, key)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, e = r.Approved(other, approved.ID)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, _, e = r.ListApproved(other, run.CompositionID, 10, 0)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	base, e := f.compositions.Get(ctx, run.CompositionID, 0)
	require.NoError(t, e)
	_, e = f.compositions.Review(ctx, base.ID, base.Revision, base.BoundaryReview.Blocks)
	require.NoError(t, e)
	v, e = r.Review(ctx, run.ID, 0)
	require.NoError(t, e)
	require.True(t, v.Stale)
	require.False(t, v.CanApprove)
	_, e = r.SaveReview(ctx, run.ID, 1, v.Review.Decisions)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	_, e = r.Approve(ctx, run.ID, 1, true, structureDigest(uuid.NewString()))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	same, e := r.Approved(ctx, approved.ID)
	require.NoError(t, e)
	require.Equal(t, approved.BlockOrder, same.BlockOrder)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='inactive' WHERE user_id='alice' AND tenant_id=11").Error)
	_, e = r.Approved(ctx, approved.ID)
	require.Error(t, e)
}
func TestCareerProposalReviewPostgresConcurrentCASAndValidation(t *testing.T) {
	f, r, ctx, run := proposalReviewPG(t)
	v, e := r.Review(ctx, run.ID, 0)
	require.NoError(t, e)
	_, e = r.SaveReview(ctx, run.ID, 0, nil)
	require.ErrorIs(t, e, types.ErrCareerCompositionInvalid)
	d := acceptedReview(v)
	bad := append([]types.CareerProposalDecision{}, d...)
	bad[0].BlockID = uuid.NewString()
	_, e = r.SaveReview(ctx, run.ID, 0, bad)
	require.ErrorIs(t, e, types.ErrCareerCompositionInvalid)
	var wg sync.WaitGroup
	results := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, e := r.SaveReview(ctx, run.ID, 0, d); results <- e }()
	}
	wg.Wait()
	close(results)
	successes := 0
	for e := range results {
		if e == nil {
			successes++
		} else {
			require.ErrorIs(t, e, types.ErrCareerConflict)
		}
	}
	require.Equal(t, 1, successes)
	var count int64
	require.NoError(t, f.db.Model(&types.CareerProposalReview{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
}
func TestCareerProposalReviewPostgresSourceChangeAndUnsuccessfulRun(t *testing.T) {
	f, r, ctx, run := proposalReviewPG(t)
	v, e := r.Review(ctx, run.ID, 0)
	require.NoError(t, e)
	v, e = r.SaveReview(ctx, run.ID, 0, acceptedReview(v))
	require.NoError(t, e)
	c, e := f.compositions.Get(ctx, run.CompositionID, 0)
	require.NoError(t, e)
	source, e := f.structures.Get(ctx, c.Basis.Resume.StructureID, c.Basis.Resume.Revision)
	require.NoError(t, e)
	_, e = f.structures.Review(ctx, source.ID, source.Revision, source.Claims, source.Diagnostics)
	require.NoError(t, e)
	stale, e := r.Review(ctx, run.ID, 0)
	require.NoError(t, e)
	require.True(t, stale.Stale)
	_, e = r.Approve(ctx, run.ID, 1, true, structureDigest(uuid.NewString()))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	_, e = r.SaveReview(ctx, run.ID, 1, v.Review.Decisions)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	_, command := f.generationCommand(t)
	queued, e := f.generations.Create(ctx, command)
	require.NoError(t, e)
	_, e = r.Review(ctx, queued.ID, 0)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = r.SaveReview(ctx, queued.ID, 0, v.Review.Decisions)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}

func TestCareerProposalReviewPostgresDeletedSourceInvalidatesApproval(t *testing.T) {
	f, r, ctx, run := proposalReviewPG(t)
	v, e := r.Review(ctx, run.ID, 0)
	require.NoError(t, e)
	_, e = r.SaveReview(ctx, run.ID, 0, acceptedReview(v))
	require.NoError(t, e)
	key := structureDigest(uuid.NewString())
	approved, e := r.Approve(ctx, run.ID, 1, true, key)
	require.NoError(t, e)
	require.NoError(t, f.db.Delete(&types.CareerDocument{}, "id=?", approved.Basis.Resume.Source.DocumentID).Error)
	_, e = r.Approved(ctx, approved.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = r.Approve(ctx, run.ID, 1, true, key)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	var n int64
	require.NoError(t, f.db.Model(&types.CareerApprovedComposition{}).Count(&n).Error)
	require.Zero(t, n)
}
