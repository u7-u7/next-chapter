package repository

import (
	"os"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestCareerDashboardPostgresPrivateResumeCount(t *testing.T) {
	dsn := os.Getenv("CAREER_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CAREER_TEST_POSTGRES_DSN required for actual PostgreSQL count verification")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	schema := "career_dashboard_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, db.Exec(`CREATE SCHEMA "`+schema+`"`).Error)
	t.Cleanup(func() { _ = db.Exec(`DROP SCHEMA "` + schema + `" CASCADE`).Error; _ = sqlDB.Close() })
	require.NoError(t, db.Exec(`SET search_path TO "`+schema+`"`).Error)
	careerSeedAccess(t, db)
	migrate := func(file string) {
		t.Helper()
		sql, e := os.ReadFile("../../../migrations/versioned/" + file)
		require.NoError(t, e)
		require.NoError(t, db.Exec(string(sql)).Error)
	}
	migrate("000135_career_foundation.up.sql")
	repo := NewCareerRepository(db)
	alice, bob, other := careerRepoContext(11, "alice"), careerRepoContext(11, "bob"), careerRepoContext(12, "alice")
	before, err := repo.Dashboard(alice)
	require.NoError(t, err)
	require.Nil(t, before.ResumeCount, "missing source migration is unknown, not zero")
	migrate("000136_career_private_sources.up.sql")
	empty, err := repo.Dashboard(alice)
	require.NoError(t, err)
	require.NotNil(t, empty.ResumeCount)
	require.Zero(t, *empty.ResumeCount)
	docs := NewCareerDocumentRepository(db)
	first, err := docs.Write(alice, careerSourceCommand(types.CareerResume))
	require.NoError(t, err)
	_, err = docs.Write(alice, careerSourceCommand(types.CareerResume))
	require.NoError(t, err)
	_, err = docs.Write(alice, careerSourceCommand(types.CareerJob))
	require.NoError(t, err)
	_, err = docs.Write(bob, careerSourceCommand(types.CareerResume))
	require.NoError(t, err)
	_, err = docs.Write(other, careerSourceCommand(types.CareerResume))
	require.NoError(t, err)
	version := careerSourceCommand(types.CareerResume)
	version.DocumentID = first.Document.ID
	version.ExpectedRevision = first.Document.Revision
	_, err = docs.Write(alice, version)
	require.NoError(t, err)
	count, err := repo.Dashboard(alice)
	require.NoError(t, err)
	require.EqualValues(t, 2, *count.ResumeCount, "exclude JD, other owners, other tenants and extra versions")
	require.Nil(t, count.ApplicationCount)
	count, err = repo.Dashboard(bob)
	require.NoError(t, err)
	require.EqualValues(t, 1, *count.ResumeCount)
	count, err = repo.Dashboard(other)
	require.NoError(t, err)
	require.EqualValues(t, 1, *count.ResumeCount)
	careerUpgradeTestSchema(t, db) // New deletion gate requires the real current graph schema.
	require.NoError(t, docs.Delete(alice, types.CareerResume, first.Document.ID, 2))
	count, err = repo.Dashboard(alice)
	require.NoError(t, err)
	require.EqualValues(t, 1, *count.ResumeCount)
	require.NoError(t, db.Exec("UPDATE tenant_members SET status='suspended' WHERE tenant_id=11 AND user_id='alice'").Error)
	_, err = repo.Dashboard(alice)
	require.ErrorIs(t, err, types.ErrCareerForbidden)
	require.NoError(t, db.Exec("UPDATE tenant_members SET status='active' WHERE tenant_id=11 AND user_id='alice'").Error)
	require.NoError(t, db.Exec("ALTER TABLE career_documents RENAME COLUMN kind TO broken_kind").Error)
	_, err = repo.Dashboard(alice)
	require.Error(t, err, "broken source storage must not silently return zero or null")
}
