package repository

import (
	"os"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestCareerProposalReviewPostgresConcurrentApproval(t *testing.T) {
	for _, sameKey := range []bool{true, false} {
		name := "different_keys"
		if sameKey {
			name = "same_key"
		}
		t.Run(name, func(t *testing.T) {
			f, repo, ctx, run := proposalReviewPG(t)
			repo = NewCareerProposalReviewRepository(structureParallel(t, f.structureFixture))
			view, err := repo.Review(ctx, run.ID, 0)
			require.NoError(t, err)
			_, err = repo.SaveReview(ctx, run.ID, 0, acceptedReview(view))
			require.NoError(t, err)
			type result struct {
				row *types.CareerApprovedComposition
				err error
			}
			results := make(chan result, 4)
			start := make(chan struct{})
			var wg sync.WaitGroup
			shared := structureDigest(uuid.NewString())
			for i := 0; i < 4; i++ {
				key := shared
				if !sameKey {
					key = structureDigest(uuid.NewString())
				}
				wg.Add(1)
				go func(key string) {
					defer wg.Done()
					<-start
					row, err := repo.Approve(ctx, run.ID, 1, true, key)
					results <- result{row, err}
				}(key)
			}
			close(start)
			wg.Wait()
			close(results)
			successes, approvedID := 0, ""
			for got := range results {
				if got.err != nil {
					require.False(t, sameKey)
					require.ErrorIs(t, got.err, types.ErrCareerConflict)
					continue
				}
				successes++
				require.NotNil(t, got.row)
				if approvedID == "" {
					approvedID = got.row.ID
				}
				require.Equal(t, approvedID, got.row.ID)
			}
			if sameKey {
				require.Equal(t, 4, successes)
			} else {
				require.Equal(t, 1, successes)
			}
			var count int64
			require.NoError(t, f.db.Model(&types.CareerApprovedComposition{}).Count(&count).Error)
			require.EqualValues(t, 1, count)
		})
	}
}

func TestCareerProposalReviewPostgresRollbackPreservesHistoryAndReceipts(t *testing.T) {
	f, repo, ctx, run := proposalReviewPG(t, true)
	down, err := os.ReadFile("../../../migrations/versioned/000144_career_proposal_reviews.down.sql")
	require.NoError(t, err)
	up, err := os.ReadFile("../../../migrations/versioned/000144_career_proposal_reviews.up.sql")
	require.NoError(t, err)
	// Remove later170 base FKs first; retain the original144 empty/history assertions.
	generationMigration(t, f.db, "000175_career_rewrite_reasons", "down")
	generationMigration(t, f.db, "000170_career_text_rewrite", "down")
	// An empty review schema may be rolled back while generation stays intact.
	require.NoError(t, f.db.Exec(string(down)).Error)
	require.NoError(t, f.db.Exec(string(up)).Error)
	generationMigration(t, f.db, "000170_career_text_rewrite", "up")
	generationMigration(t, f.db, "000175_career_rewrite_reasons", "up")
	view, err := repo.Review(ctx, run.ID, 0)
	require.NoError(t, err)
	_, err = repo.SaveReview(ctx, run.ID, 0, acceptedReview(view))
	require.NoError(t, err)
	// Even unapproved decisions are history, not disposable migration scaffolding.
	require.ErrorContains(t, f.db.Exec(string(down)).Error, "refuse to discard private review history")
	approved, err := repo.Approve(ctx, run.ID, 1, true, structureDigest(uuid.NewString()))
	require.NoError(t, err)
	require.ErrorContains(t, f.db.Exec(string(down)).Error, "refuse to discard private review history")
	got, err := repo.Approved(ctx, approved.ID)
	require.NoError(t, err)
	require.Equal(t, approved.BlockOrder, got.BlockOrder)
	// Explicit source deletion erases private derived history, not send receipts.
	require.NoError(t, f.db.Delete(&types.CareerDocument{}, "id=?", approved.Basis.Resume.Source.DocumentID).Error)
	var before, after int64
	require.NoError(t, f.db.Table("career_composition_generation_receipts").Count(&before).Error)
	require.Positive(t, before)
	generationMigration(t, f.db, "000175_career_rewrite_reasons", "down")
	generationMigration(t, f.db, "000170_career_text_rewrite", "down")
	require.NoError(t, f.db.Exec(string(down)).Error)
	require.NoError(t, f.db.Exec(string(up)).Error)
	generationMigration(t, f.db, "000170_career_text_rewrite", "up")
	require.NoError(t, f.db.Table("career_composition_generation_receipts").Count(&after).Error)
	require.Equal(t, before, after)
	_, err = repo.Approved(ctx, approved.ID)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
}

func TestCareerProposalReviewPostgresRollbackConcurrentFirstReview(t *testing.T) {
	f, repo, ctx, run := proposalReviewPG(t, true)
	view, err := repo.Review(ctx, run.ID, 0)
	require.NoError(t, err)
	parallel := structureParallel(t, f.structureFixture)
	tx := parallel.Begin()
	require.NoError(t, tx.Error)
	defer tx.Rollback()
	_, err = NewCareerProposalReviewRepository(tx).SaveReview(ctx, run.ID, 0, acceptedReview(view))
	require.NoError(t, err)
	assertCareerRollbackWaitsForHistory(t, parallel, tx, "../../../migrations/versioned/000144_career_proposal_reviews.down.sql", "refuse to discard private review history")
	got, err := repo.Review(ctx, run.ID, 1)
	require.NoError(t, err)
	require.Equal(t, 1, got.Review.Revision)
}
