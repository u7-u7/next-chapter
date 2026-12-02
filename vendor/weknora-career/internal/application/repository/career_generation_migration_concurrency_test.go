package repository

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Start rollback with a transaction's first history row still uncommitted.
// Wait for an actual PostgreSQL relation-lock wait before committing that row.
// Without a lock before EXISTS, rollback observes empty history, waits at DROP,
// then silently destroys the committed history when its DDL lock is granted.
func assertCareerRollbackWaitsForHistory(t *testing.T, db, writer *gorm.DB, path, message string) {
	t.Helper()
	defer writer.Rollback()
	sql, err := os.ReadFile(path)
	require.NoError(t, err)
	tag := "career_rollback_" + uuid.NewString()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- db.WithContext(ctx).Exec("/* " + tag + " */\n" + string(sql)).Error }()
	require.Eventually(t, func() bool {
		var waiting int64
		err := db.Raw("SELECT count(*) FROM pg_stat_activity WHERE pid<>pg_backend_pid() AND query LIKE ? AND wait_event_type='Lock'", "%"+tag+"%").Scan(&waiting).Error
		return err == nil && waiting > 0
	}, 4*time.Second, 20*time.Millisecond)
	require.NoError(t, writer.Commit().Error)
	require.ErrorContains(t, <-done, message)
}

func TestCareerGenerationPostgresRollbackConcurrentFirstRun(t *testing.T) {
	f := generationPG(t, true)
	ctx, cmd := f.generationCommand(t)
	parallel := structureParallel(t, f.structureFixture)
	tx := parallel.Begin()
	require.NoError(t, tx.Error)
	defer tx.Rollback()
	run, err := NewCareerGenerationRepository(tx).Create(ctx, cmd)
	require.NoError(t, err)
	assertCareerRollbackWaitsForHistory(t, parallel, tx, "../../../migrations/versioned/000142_career_composition_generations.down.sql", "cannot remove generation schema with history")
	got, err := f.generations.Get(ctx, run.ID)
	require.NoError(t, err)
	require.Equal(t, run.ID, got.ID)
	var count int64
	require.NoError(t, f.db.Model(&types.CareerGenerationReceipt{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
}

func TestCareerGenerationIntentPostgresRollbackConcurrentFirstIntent(t *testing.T) {
	f, repo, ctx, cmd := intentPG(t, true)
	parallel := structureParallel(t, f.structureFixture)
	tx := parallel.Begin()
	require.NoError(t, tx.Error)
	defer tx.Rollback()
	intent, err := NewCareerGenerationIntentRepository(tx).Issue(ctx, cmd)
	require.NoError(t, err)
	assertCareerRollbackWaitsForHistory(t, parallel, tx, "../../../migrations/versioned/000143_career_generation_intents.down.sql", "cannot remove intent schema with consent history")
	got, err := repo.Get(ctx, intent.ID, cmd.Now)
	require.NoError(t, err)
	require.Equal(t, intent.ID, got.ID)
}

func TestCareerGenerationIntentPostgresRollbackEmptyReapply(t *testing.T) {
	f, repo, ctx, cmd := intentPG(t, true)
	generationMigration(t, f.db, "000175_career_rewrite_reasons", "down")
	generationMigration(t, f.db, "000170_career_text_rewrite", "down")
	generationMigration(t, f.db, "000147_career_composition_generation_slots", "down")
	down, err := os.ReadFile("../../../migrations/versioned/000143_career_generation_intents.down.sql")
	require.NoError(t, err)
	up, err := os.ReadFile("../../../migrations/versioned/000143_career_generation_intents.up.sql")
	require.NoError(t, err)
	require.NoError(t, f.db.Exec(string(down)).Error)
	require.False(t, f.db.Migrator().HasTable(&types.CareerGenerationIntent{}))
	require.NoError(t, f.db.Exec(string(up)).Error)
	generationMigration(t, f.db, "000147_career_composition_generation_slots", "up")
	generationMigration(t, f.db, "000170_career_text_rewrite", "up")
	generationMigration(t, f.db, "000175_career_rewrite_reasons", "up")
	_, err = repo.Issue(ctx, cmd)
	require.NoError(t, err)
	require.ErrorContains(t, f.db.Exec(string(down)).Error, "cannot remove intent schema with consent history")
}
