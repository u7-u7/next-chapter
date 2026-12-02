package repository

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Minimal identity fixtures exercise repository admission, not native auth/login.
func careerSeedAccess(t *testing.T, db *gorm.DB) {
	t.Helper()
	for _, statement := range []string{
		`CREATE TABLE tenants(id BIGINT PRIMARY KEY,status TEXT NOT NULL,deleted_at TIMESTAMP)`,
		`CREATE TABLE users(id TEXT PRIMARY KEY,is_active BOOLEAN NOT NULL,updated_at TIMESTAMP NOT NULL,deleted_at TIMESTAMP,tenant_id BIGINT)`,
		`CREATE TABLE tenant_members(id BIGINT PRIMARY KEY,user_id TEXT NOT NULL,tenant_id BIGINT NOT NULL,status TEXT NOT NULL,updated_at TIMESTAMP NOT NULL,deleted_at TIMESTAMP)`,
	} {
		require.NoError(t, db.Exec(statement).Error)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	require.NoError(t, db.Exec(`INSERT INTO tenants(id,status) VALUES(11,'active'),(12,'active')`).Error)
	for i, user := range []string{"alice", "bob", "quota-race", "bytes-limit"} {
		// NULL home is intentional: joined members need no home-tenant fallback.
		require.NoError(t, db.Exec(`INSERT INTO users(id,is_active,updated_at) VALUES(?,true,?)`, user, now).Error)
		require.NoError(t, db.Exec(`INSERT INTO tenant_members(id,user_id,tenant_id,status,updated_at) VALUES(?,?,11,'active',?)`, i+1, user, now).Error)
	}
	require.NoError(t, db.Exec(`INSERT INTO tenant_members(id,user_id,tenant_id,status,updated_at) VALUES(100,'alice',12,'active',?)`, now).Error)
}

func TestCareerActiveMembershipAdmission(t *testing.T) {
	_, db := careerTestRepo(t)
	require.NoError(t, db.AutoMigrate(&types.CareerDocument{}, &types.CareerDocumentVersion{}, &types.CareerSourceBlob{}, &types.CareerDocumentReceipt{}, &types.CareerSourceQuota{}))
	exerciseCareerMembershipAdmission(t, db)
}

func exerciseCareerMembershipAdmission(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx := careerRepoContext(11, "alice")
	scope, err := types.CareerScopeFromContext(ctx)
	require.NoError(t, err)
	for _, invalid := range []types.CareerScope{{}, {TenantID: 11, SubjectID: "tenant_api_key:synthetic"}, {TenantID: 11, SubjectID: "web_user:"}} {
		_, deny := careerActiveMembership(nil, invalid, false)
		require.ErrorIs(t, deny, types.ErrCareerForbidden)
	}
	_, unavailable := careerActiveMembership(nil, scope, false)
	require.EqualError(t, unavailable, "career access storage unavailable")
	snap, err := careerActiveMembership(db, scope, false)
	require.NoError(t, err)
	require.EqualValues(t, 1, snap.MembershipID)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error { _, err := careerActiveMembership(tx, scope, true); return err }))
	repo := NewCareerRepository(db)
	docs := NewCareerDocumentRepository(db)
	_, err = repo.PutProfile(ctx, types.CareerProfileFields{DisplayName: "synthetic-private"}, 0)
	require.NoError(t, err)
	goalFields := types.CareerGoalFields{Title: "synthetic", TargetRole: "engineer", Priority: "high", Status: "active"}
	goal, err := repo.CreateGoal(ctx, goalFields)
	require.NoError(t, err)
	input := careerSourceCommand(types.CareerResume)
	source, err := docs.Write(ctx, input)
	require.NoError(t, err)
	checkDenied := func(t *testing.T) {
		t.Helper()
		_, err := repo.GetProfile(ctx)
		require.ErrorIs(t, err, types.ErrCareerForbidden)
		_, err = repo.PutProfile(ctx, types.CareerProfileFields{}, 1)
		require.ErrorIs(t, err, types.ErrCareerForbidden)
		_, _, err = repo.ListGoals(ctx, 50, 0)
		require.ErrorIs(t, err, types.ErrCareerForbidden)
		_, err = repo.CreateGoal(ctx, goalFields)
		require.ErrorIs(t, err, types.ErrCareerForbidden)
		_, err = repo.UpdateGoal(ctx, goal.ID, goalFields, 1)
		require.ErrorIs(t, err, types.ErrCareerForbidden)
		require.ErrorIs(t, repo.DeleteGoal(ctx, goal.ID, 1), types.ErrCareerForbidden)
		_, err = repo.Dashboard(ctx)
		require.ErrorIs(t, err, types.ErrCareerForbidden)
		_, _, err = docs.List(ctx, types.CareerResume, 50, 0)
		require.ErrorIs(t, err, types.ErrCareerForbidden)
		for _, id := range []string{source.Document.ID, uuid.NewString()} {
			_, err = docs.Get(ctx, types.CareerResume, id)
			require.ErrorIs(t, err, types.ErrCareerForbidden)
			_, _, err = docs.Download(ctx, id, source.Version.ID)
			require.ErrorIs(t, err, types.ErrCareerForbidden)
			require.ErrorIs(t, docs.Delete(ctx, types.CareerResume, id, 1), types.ErrCareerForbidden)
		}
		_, err = docs.Write(ctx, input)
		require.ErrorIs(t, err, types.ErrCareerForbidden) // idempotency replay is also private
		_, err = docs.Write(ctx, careerSourceCommand(types.CareerJob))
		require.ErrorIs(t, err, types.ErrCareerForbidden)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	changes := []struct {
		name, deny, restore string
		args                []any
	}{
		{"membership suspended", `UPDATE tenant_members SET status='suspended' WHERE id=1`, `UPDATE tenant_members SET status='active' WHERE id=1`, nil},
		{"membership deleted", `UPDATE tenant_members SET deleted_at=? WHERE id=1`, `UPDATE tenant_members SET deleted_at=NULL WHERE id=1`, []any{now}},
		{"user inactive", `UPDATE users SET is_active=false WHERE id='alice'`, `UPDATE users SET is_active=true WHERE id='alice'`, nil},
		{"user deleted", `UPDATE users SET deleted_at=? WHERE id='alice'`, `UPDATE users SET deleted_at=NULL WHERE id='alice'`, []any{now}},
		{"tenant suspended", `UPDATE tenants SET status='suspended' WHERE id=11`, `UPDATE tenants SET status='active' WHERE id=11`, nil},
		{"tenant deleted", `UPDATE tenants SET deleted_at=? WHERE id=11`, `UPDATE tenants SET deleted_at=NULL WHERE id=11`, []any{now}},
	}
	for _, c := range changes {
		t.Run(c.name, func(t *testing.T) {
			require.NoError(t, db.Exec(c.deny, c.args...).Error)
			checkDenied(t)
			require.NoError(t, db.Exec(c.restore).Error)
		})
	}
	require.NoError(t, db.Exec(`DELETE FROM tenant_members WHERE id=1`).Error)
	checkDenied(t)
	// A home tenant value is not permission, even with the native fail-open path.
	require.NoError(t, db.Exec(`UPDATE users SET tenant_id=11 WHERE id='alice'`).Error)
	checkDenied(t)
	require.NoError(t, db.Exec(`INSERT INTO tenant_members(id,user_id,tenant_id,status,updated_at) VALUES(101,'alice',11,'active',?)`, now).Error)
	after, err := careerActiveMembership(db, scope, false)
	require.NoError(t, err)
	require.NotEqual(t, snap.MembershipID, after.MembershipID)
	_, err = docs.Get(ctx, types.CareerResume, source.Document.ID)
	require.NoError(t, err)
	replay, err := docs.Write(ctx, input)
	require.NoError(t, err)
	require.True(t, replay.Replayed)
	_, _, err = docs.Download(ctx, source.Document.ID, source.Version.ID)
	require.NoError(t, err)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, err = docs.Get(other, types.CareerResume, source.Document.ID)
		require.ErrorIs(t, err, types.ErrCareerNotFound)
	}
	// Membership schema failure must not become an existence-dependent 404/403.
	require.NoError(t, db.Exec(`DROP TABLE tenant_members`).Error)
	_, err = repo.GetProfile(ctx)
	require.EqualError(t, err, "career access storage unavailable")
	require.False(t, errors.Is(err, types.ErrCareerForbidden))
	_, err = docs.Get(ctx, types.CareerResume, source.Document.ID)
	require.EqualError(t, err, "career access storage unavailable")
	_, err = docs.Get(context.Background(), types.CareerResume, source.Document.ID)
	require.ErrorIs(t, err, types.ErrCareerUnauthorized)
}

func TestCareerActiveMembershipPostgres(t *testing.T) {
	dsn := os.Getenv("CAREER_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CAREER_TEST_POSTGRES_DSN not set; admission PostgreSQL verification not run")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	schema := "career_admission_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, db.Exec(`CREATE SCHEMA "`+schema+`"`).Error)
	t.Cleanup(func() { _ = db.Exec(`DROP SCHEMA "` + schema + `" CASCADE`).Error; _ = sqlDB.Close() })
	require.NoError(t, db.Exec(`SET search_path TO "`+schema+`"`).Error)
	careerSeedAccess(t, db)
	for _, name := range []string{"000135_career_foundation.up.sql", "000136_career_private_sources.up.sql"} {
		sql, err := os.ReadFile("../../../migrations/versioned/" + name)
		require.NoError(t, err)
		require.NoError(t, db.Exec(string(sql)).Error)
	}
	careerUpgradeTestSchema(t, db)
	exerciseCareerMembershipAdmission(t, db)
}
