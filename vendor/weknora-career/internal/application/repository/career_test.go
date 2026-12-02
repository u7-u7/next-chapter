package repository

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func careerRepoContext(tenant uint64, user string) context.Context {
	return types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, tenant), types.Principal{Type: types.PrincipalWebUser, ID: user})
}
func careerTestRepo(t *testing.T) (interfaces.CareerRepository, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "career.db")), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&types.CareerProfile{}, &types.CareerGoal{}))
	careerSeedAccess(t, db)
	return NewCareerRepository(db), db
}

func TestCareerRepositoryCRUDIsolationAndRevisions(t *testing.T) {
	repo, _ := careerTestRepo(t)
	exerciseCareerRepository(t, repo)
}

func exerciseCareerRepository(t *testing.T, repo interfaces.CareerRepository) {
	t.Helper()
	alice := careerRepoContext(11, "alice")
	bob := careerRepoContext(11, "bob")
	otherTenant := careerRepoContext(12, "alice")
	profile, err := repo.GetProfile(alice)
	require.NoError(t, err)
	require.Nil(t, profile)
	initial, err := repo.Dashboard(alice)
	require.NoError(t, err)
	require.False(t, initial.ProfileExists)
	require.Zero(t, initial.GoalCount)
	require.Nil(t, initial.ResumeCount)
	require.Nil(t, initial.ApplicationCount)
	require.Nil(t, initial.CompletedInterviewCount)
	require.Nil(t, initial.LearningCheckinCount)
	fields := types.CareerProfileFields{DisplayName: "Alice", Skills: []string{"Go", "中文"}, PreferredLocations: []string{"上海"}}
	_, err = repo.PutProfile(alice, fields, 1)
	require.ErrorIs(t, err, types.ErrCareerConflict)
	profile, err = repo.PutProfile(alice, fields, 0)
	require.NoError(t, err)
	require.EqualValues(t, 1, profile.Revision)
	require.Equal(t, "web_user:alice", profile.SubjectID)
	require.EqualValues(t, 11, profile.TenantID)
	loaded, err := repo.GetProfile(alice)
	require.NoError(t, err)
	require.Equal(t, profile.ID, loaded.ID)
	require.Equal(t, fields.Skills, loaded.Skills)
	_, err = repo.PutProfile(alice, fields, 0)
	require.ErrorIs(t, err, types.ErrCareerConflict)
	fields.DisplayName = ""
	fields.Skills = []string{}
	fields.PreferredLocations = []string{}
	profile, err = repo.PutProfile(alice, fields, 1)
	require.NoError(t, err)
	require.EqualValues(t, 2, profile.Revision)
	require.Empty(t, profile.DisplayName)
	require.NotNil(t, profile.Skills)
	require.Empty(t, profile.Skills)
	require.Equal(t, loaded.CreatedAt, profile.CreatedAt)
	_, err = repo.PutProfile(alice, fields, 1)
	require.ErrorIs(t, err, types.ErrCareerConflict)
	for _, ctx := range []context.Context{bob, otherTenant} {
		absent, err := repo.GetProfile(ctx)
		require.NoError(t, err)
		require.Nil(t, absent)
		_, err = repo.PutProfile(ctx, fields, 2)
		require.ErrorIs(t, err, types.ErrCareerConflict)
	}
	date := "2028-02-29"
	goalFields := types.CareerGoalFields{TargetDate: &date, Title: "Backend engineer", TargetRole: "Go engineer", Priority: "high", Status: "active"}
	goal, err := repo.CreateGoal(alice, goalFields)
	require.NoError(t, err)
	require.EqualValues(t, 1, goal.Revision)
	require.Equal(t, &date, goal.TargetDate)
	other, err := repo.CreateGoal(bob, goalFields)
	require.NoError(t, err)
	require.NotEqual(t, goal.ID, other.ID)
	_, err = repo.CreateGoal(otherTenant, goalFields)
	require.NoError(t, err)
	rows, total, err := repo.ListGoals(alice, 50, 0)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	require.Equal(t, goal.ID, rows[0].ID)
	for _, ctx := range []context.Context{bob, otherTenant} {
		_, err = repo.UpdateGoal(ctx, goal.ID, goalFields, 1)
		require.ErrorIs(t, err, types.ErrCareerNotFound)
		require.ErrorIs(t, repo.DeleteGoal(ctx, goal.ID, 1), types.ErrCareerNotFound)
	}
	_, err = repo.UpdateGoal(alice, uuid.NewString(), goalFields, 1)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	require.ErrorIs(t, repo.DeleteGoal(alice, uuid.NewString(), 1), types.ErrCareerNotFound)
	goalFields.TargetDate = nil
	goalFields.Status = "completed"
	goalFields.Notes = "Synthetic test"
	updated, err := repo.UpdateGoal(alice, goal.ID, goalFields, 1)
	require.NoError(t, err)
	require.EqualValues(t, 2, updated.Revision)
	require.Equal(t, "completed", updated.Status)
	require.Nil(t, updated.TargetDate)
	require.Equal(t, goal.CreatedAt, updated.CreatedAt)
	_, err = repo.UpdateGoal(alice, goal.ID, goalFields, 1)
	require.ErrorIs(t, err, types.ErrCareerConflict)
	require.ErrorIs(t, repo.DeleteGoal(alice, goal.ID, 1), types.ErrCareerConflict)
	_, err = repo.CreateGoal(alice, types.CareerGoalFields{Title: "Second", TargetRole: "Engineer", Priority: "low", Status: "active"})
	require.NoError(t, err)
	rows, total, err = repo.ListGoals(alice, 1, 0)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, rows, 1)
	require.Equal(t, "Second", rows[0].Title)
	rows, total, err = repo.ListGoals(alice, 1, 1)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, rows, 1)
	require.Equal(t, goal.ID, rows[0].ID)
	rows, total, err = repo.ListGoals(alice, 1, 2)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.NotNil(t, rows)
	require.Empty(t, rows)
	dashboard, err := repo.Dashboard(alice)
	require.NoError(t, err)
	require.True(t, dashboard.ProfileExists)
	require.EqualValues(t, 2, dashboard.GoalCount)
	require.EqualValues(t, 1, dashboard.ActiveGoalCount)
	require.Nil(t, dashboard.ResumeCount)
	require.Nil(t, dashboard.ApplicationCount)
	require.Nil(t, dashboard.CompletedInterviewCount)
	require.Nil(t, dashboard.LearningCheckinCount)
	require.NoError(t, repo.DeleteGoal(alice, goal.ID, 2))
	require.ErrorIs(t, repo.DeleteGoal(alice, goal.ID, 2), types.ErrCareerNotFound)
	for _, ctx := range []context.Context{bob, otherTenant} {
		dashboard, err := repo.Dashboard(ctx)
		require.NoError(t, err)
		require.False(t, dashboard.ProfileExists)
		require.EqualValues(t, 1, dashboard.GoalCount)
		require.EqualValues(t, 1, dashboard.ActiveGoalCount)
	}
}

func TestCareerRepositoryFailsClosedWithoutScopeAndDatabase(t *testing.T) {
	repo, db := careerTestRepo(t)
	fields := types.CareerGoalFields{Title: "test", TargetRole: "test", Priority: "low", Status: "active"}
	contexts := []context.Context{context.Background(), careerRepoContext(0, "alice"), careerRepoContext(11, ""), types.WithPrincipal(careerRepoContext(11, "alice"), types.Principal{Type: types.PrincipalAPITenant, ID: "key"})}
	for _, ctx := range contexts {
		_, err := repo.GetProfile(ctx)
		require.Error(t, err)
		_, err = repo.PutProfile(ctx, types.CareerProfileFields{}, 0)
		require.Error(t, err)
		_, _, err = repo.ListGoals(ctx, 50, 0)
		require.Error(t, err)
		_, err = repo.CreateGoal(ctx, fields)
		require.Error(t, err)
		_, err = repo.UpdateGoal(ctx, uuid.NewString(), fields, 1)
		require.Error(t, err)
		require.Error(t, repo.DeleteGoal(ctx, uuid.NewString(), 1))
		_, err = repo.Dashboard(ctx)
		require.Error(t, err)
	}
	ctx := careerRepoContext(11, "alice")
	require.NoError(t, db.Migrator().DropTable(&types.CareerProfile{}, &types.CareerGoal{}))
	_, err := repo.GetProfile(ctx)
	require.Error(t, err)
	_, err = repo.PutProfile(ctx, types.CareerProfileFields{}, 0)
	require.Error(t, err)
	_, _, err = repo.ListGoals(ctx, 50, 0)
	require.Error(t, err)
	_, err = repo.CreateGoal(ctx, fields)
	require.Error(t, err)
	_, err = repo.UpdateGoal(ctx, uuid.NewString(), fields, 1)
	require.Error(t, err)
	require.Error(t, repo.DeleteGoal(ctx, uuid.NewString(), 1))
	_, err = repo.Dashboard(ctx)
	require.Error(t, err)
}

// Runs the SAME behavior suite against the actual PostgreSQL migration, not
// AutoMigrate. Set CAREER_TEST_POSTGRES_DSN to an isolated local test database.
// Only a random test schema is created/dropped; no existing application schema is touched.
func TestCareerRepositoryPostgresMigration(t *testing.T) {
	dsn := os.Getenv("CAREER_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CAREER_TEST_POSTGRES_DSN not set; PostgreSQL verification not run")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	schema := "career_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, db.Exec(`CREATE SCHEMA "`+schema+`"`).Error)
	t.Cleanup(func() { _ = db.Exec(`DROP SCHEMA "` + schema + `" CASCADE`).Error; _ = sqlDB.Close() })
	require.NoError(t, db.Exec(`SET search_path TO "`+schema+`"`).Error)
	careerSeedAccess(t, db)
	up, err := os.ReadFile("../../../migrations/versioned/000135_career_foundation.up.sql")
	require.NoError(t, err)
	require.NoError(t, db.Exec(string(up)).Error)
	// Date validation must not depend on the deployment's DateStyle.
	require.NoError(t, db.Exec(`SET DateStyle TO 'SQL, DMY'`).Error)
	exerciseCareerRepository(t, NewCareerRepository(db))
	down, err := os.ReadFile("../../../migrations/versioned/000135_career_foundation.down.sql")
	require.NoError(t, err)
	require.NoError(t, db.Exec(string(down)).Error)
	require.False(t, db.Migrator().HasTable(&types.CareerProfile{}))
	require.False(t, db.Migrator().HasTable(&types.CareerGoal{}))
	// Verify rollback/reapply rather than only parsing the SQL.
	require.NoError(t, db.Exec(string(up)).Error)
}
