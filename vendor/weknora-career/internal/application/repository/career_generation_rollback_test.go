package repository

import (
	"os"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestCareerGenerationPostgresRollbackPreservesDeletedSourceConsent(t *testing.T) {
	f := generationPG(t, true)
	ctx, command := f.generationCommand(t)
	_, err := f.generations.Create(ctx, command)
	require.NoError(t, err)
	composition, err := f.compositions.Get(ctx, command.CompositionID, 2)
	require.NoError(t, err)
	require.NoError(t, f.db.Delete(&types.CareerDocument{}, "id=?", composition.Basis.Resume.Source.DocumentID).Error)
	var runs int64
	require.NoError(t, f.db.Model(&types.CareerGenerationRun{}).Count(&runs).Error)
	require.Zero(t, runs)
	var before types.CareerGenerationReceipt
	require.NoError(t, f.db.Take(&before, "request_key=?", command.RequestKey).Error)
	require.Nil(t, before.RunID)
	require.Equal(t, command.ConsentDigest, before.ConsentDigest)
	down, err := os.ReadFile("../../../migrations/versioned/000142_career_composition_generations.down.sql")
	require.NoError(t, err)
	require.ErrorContains(t, f.db.Exec(string(down)).Error, "cannot remove generation schema with history")
	var after types.CareerGenerationReceipt
	require.NoError(t, f.db.Take(&after, "request_key=?", command.RequestKey).Error)
	require.Equal(t, before, after)
	require.True(t, f.db.Migrator().HasTable(&types.CareerGenerationRun{}))
	require.True(t, f.db.Migrator().HasTable(&types.CareerGenerationProposal{}))
	// After the denied rollback, a fresh source/request must still not replay consent.
	_, next := f.generationCommand(t)
	next.ConsentDigest = command.ConsentDigest
	_, err = f.generations.Create(ctx, next)
	require.ErrorIs(t, err, types.ErrCareerConflict)
}

func TestCareerGenerationPostgresRollbackEmptyHistoryReapply(t *testing.T) {
	f := generationPG(t, true)
	generationMigration(t, f.db, "000175_career_rewrite_reasons", "down")
	generationMigration(t, f.db, "000170_career_text_rewrite", "down")
	generationMigration(t, f.db, "000144_career_proposal_reviews", "down")
	generationMigration(t, f.db, "000147_career_composition_generation_slots", "down")
	generationMigration(t, f.db, "000143_career_generation_intents", "down")
	down, err := os.ReadFile("../../../migrations/versioned/000142_career_composition_generations.down.sql")
	require.NoError(t, err)
	require.NoError(t, f.db.Exec(string(down)).Error)
	require.False(t, f.db.Migrator().HasTable(&types.CareerGenerationRun{}))
	require.False(t, f.db.Migrator().HasTable(&types.CareerGenerationReceipt{}))
	up, err := os.ReadFile("../../../migrations/versioned/000142_career_composition_generations.up.sql")
	require.NoError(t, err)
	require.NoError(t, f.db.Exec(string(up)).Error)
	generationMigration(t, f.db, "000143_career_generation_intents", "up")
	generationMigration(t, f.db, "000147_career_composition_generation_slots", "up")
	generationMigration(t, f.db, "000144_career_proposal_reviews", "up")
	generationMigration(t, f.db, "000170_career_text_rewrite", "up")
	generationMigration(t, f.db, "000175_career_rewrite_reasons", "up")
	ctx, command := f.generationCommand(t)
	_, err = f.generations.Create(ctx, command)
	require.NoError(t, err)
}
