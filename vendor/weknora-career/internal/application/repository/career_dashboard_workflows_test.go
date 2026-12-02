package repository

import (
	"context"
	"database/sql/driver"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func dashboardQueryPattern(query string) string {
	for i := 1; strings.Contains(query, "?"); i++ {
		query = strings.Replace(query, "?", "$"+strconv.Itoa(i), 1)
	}
	return regexp.QuoteMeta(query)
}

func dashboardSQLMock(t *testing.T) (*careerRepository, sqlmock.Sqlmock) {
	t.Helper()
	raw, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, mock.ExpectationsWereMet()); _ = raw.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: raw}), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	return &careerRepository{db}, mock
}
func dashboardMockAdmission(mock sqlmock.Sqlmock) {
	now := time.Now().UTC()
	mock.ExpectQuery("SELECT m.id AS membership_id").WithArgs("alice", uint64(11)).WillReturnRows(sqlmock.NewRows([]string{"membership_id", "membership_updated_at", "user_updated_at"}).AddRow(1, now, now))
}
func dashboardMockTables(mock sqlmock.Sqlmock, tables careerDashboardTables) {
	mock.ExpectQuery("SELECT.*to_regclass").WillReturnRows(sqlmock.NewRows([]string{"documents", "applications", "interviews", "roadmaps"}).AddRow(tables.Documents, tables.Applications, tables.Interviews, tables.Roadmaps))
}
func TestCareerDashboardOptionalMetricNullVersusZero(t *testing.T) {
	for _, available := range []bool{false, true} {
		t.Run(map[bool]string{false: "unavailable", true: "empty"}[available], func(t *testing.T) {
			r, mock := dashboardSQLMock(t)
			dashboardMockAdmission(mock)
			tables := careerDashboardTables{available, available, available, available}
			dashboardMockTables(mock, tables)
			query, args := careerDashboardProjection(types.CareerScope{TenantID: 11, SubjectID: "web_user:alice"}, tables)
			values := make([]driver.Value, len(args))
			for i, v := range args {
				values[i] = v
			}
			var metric driver.Value
			if available {
				metric = int64(0)
			}
			mock.ExpectQuery(dashboardQueryPattern(query)).WithArgs(values...).WillReturnRows(sqlmock.NewRows([]string{"profile_exists", "goal_count", "active_goal_count", "resume_count", "application_count", "completed_interview_count", "learning_checkin_count", "invalid_roadmap"}).AddRow(false, 0, 0, metric, metric, metric, metric, false))
			got, err := r.Dashboard(careerRepoContext(11, "alice"))
			require.NoError(t, err)
			for _, v := range []*int64{got.ResumeCount, got.ApplicationCount, got.CompletedInterviewCount, got.LearningCheckinCount} {
				if available {
					require.NotNil(t, v)
					require.Zero(t, *v)
				} else {
					require.Nil(t, v)
				}
			}
		})
	}
}
func TestCareerDashboardErrorsDoNotBecomeSuccessfulEmptyMetrics(t *testing.T) {
	for _, stage := range []string{"catalog", "aggregate", "invalid-current-snapshot"} {
		t.Run(stage, func(t *testing.T) {
			r, mock := dashboardSQLMock(t)
			dashboardMockAdmission(mock)
			if stage == "catalog" {
				mock.ExpectQuery("SELECT.*to_regclass").WillReturnError(errors.New("catalog unavailable"))
			} else {
				tables := careerDashboardTables{true, true, true, true}
				dashboardMockTables(mock, tables)
				query, _ := careerDashboardProjection(types.CareerScope{TenantID: 11, SubjectID: "web_user:alice"}, tables)
				expected := mock.ExpectQuery(dashboardQueryPattern(query))
				if stage == "aggregate" {
					expected.WillReturnError(errors.New("column missing"))
				} else {
					expected.WillReturnRows(sqlmock.NewRows([]string{"invalid_roadmap"}).AddRow(true))
				}
			}
			got, err := r.Dashboard(careerRepoContext(11, "alice"))
			require.Error(t, err)
			require.Nil(t, got)
			if stage == "invalid-current-snapshot" {
				require.ErrorIs(t, err, types.ErrCareerConflict)
			}
		})
	}
}
func TestCareerDashboardProjectionScopesEveryPrivateMetric(t *testing.T) {
	query, args := careerDashboardProjection(types.CareerScope{TenantID: 91, SubjectID: "web_user:private"}, careerDashboardTables{true, true, true, true})
	require.Len(t, args, 12)
	for i := 0; i < len(args); i += 2 {
		require.Equal(t, uint64(91), args[i])
		require.Equal(t, "web_user:private", args[i+1])
	}
	require.Contains(t, query, "s.revision=r.current_revision")
	require.Contains(t, query, "s.tenant_id=r.tenant_id AND s.subject_id=r.subject_id")
	require.Contains(t, query, "status='ended'")
	require.Contains(t, query, "WHERE v->>'checkin_id'=c->>'id'")
	require.NotContains(t, query, "career_roadmap_events")
}

// Real PostgreSQL integration. Existing source/roadmap APIs create the fixtures;
// no model or external service is called. Skips explicitly when DSN is absent.
func TestCareerDashboardPostgresWorkflowCountsIsolationHistoryAndDeletion(t *testing.T) {
	f, roadmaps, alice := roadmapPG(t)
	careerRepositoryMigration(t, f.db, "000135_career_foundation.up.sql")
	dashboard := NewCareerRepository(f.db)
	apps := NewCareerApplicationRepository(f.db)
	interviews := NewCareerInterviewRepository(f.db)
	contexts := []context.Context{alice, careerRepoContext(11, "bob"), careerRepoContext(12, "alice")}
	var aliceApp string
	var aliceInterview string
	var alicePlan *types.CareerRoadmapView
	for i, ctx := range contexts {
		app, err := apps.Create(ctx, applicationFields(), applicationKey())
		require.NoError(t, err)
		source, _ := f.pair(t, ctx)
		in := types.CareerInterviewCreate{Mode: "tech", ResumeStructureID: source.Resume.ID, ResumeRevision: source.Resume.Revision, JobStructureID: source.Job.ID, JobRevision: source.Job.Revision, RequestKey: structureDigest(uuid.NewString())}
		session, err := interviews.Create(ctx, in)
		require.NoError(t, err)
		q := syntheticInterviewQuestion(t, f.db, session.Session.ID)
		_, err = interviews.Answer(ctx, session.Session.ID, interviewAnswer(q, 2))
		require.NoError(t, err)
		_, err = interviews.End(ctx, session.Session.ID, 3)
		require.NoError(t, err)
		in.RequestKey = structureDigest(uuid.NewString())
		_, err = interviews.Create(ctx, in)
		require.NoError(t, err) // draft is not completed
		plan, err := roadmaps.Create(ctx, roadmapCreate(roadmapContent()))
		require.NoError(t, err)
		plan, err = roadmaps.Checkin(ctx, plan.ID, roadmapComplete(plan, plan.Tasks[0].ID))
		require.NoError(t, err)
		progress := roadmapComplete(plan, plan.Tasks[1].ID)
		progress.Kind = "progress"
		plan, err = roadmaps.Checkin(ctx, plan.ID, progress)
		require.NoError(t, err)
		if i == 0 {
			aliceApp = app.ID
			aliceInterview = session.Session.ID
			alicePlan = plan
		}
	}
	assertCounts := func(ctx context.Context, applications, ended, checkins int64) {
		t.Helper()
		got, err := dashboard.Dashboard(ctx)
		require.NoError(t, err)
		require.NotNil(t, got.ApplicationCount)
		require.NotNil(t, got.CompletedInterviewCount)
		require.NotNil(t, got.LearningCheckinCount)
		require.Equal(t, applications, *got.ApplicationCount)
		require.Equal(t, ended, *got.CompletedInterviewCount)
		require.Equal(t, checkins, *got.LearningCheckinCount)
	}
	for _, ctx := range contexts {
		assertCounts(ctx, 1, 1, 2)
	}
	// New snapshots contain previous events, which must not be counted again.
	next, err := roadmaps.Revoke(alice, alicePlan.ID, alicePlan.Checkins[1].ID, types.CareerRoadmapCheckinRevoke{ExpectedRevision: alicePlan.Revision, Reason: "合成撤销", RequestKey: roadmapKey(), Now: roadmapNow()})
	require.NoError(t, err)
	assertCounts(alice, 1, 1, 1)
	require.NoError(t, apps.Delete(alice, aliceApp, 1))
	require.NoError(t, interviews.Delete(alice, aliceInterview, 4))
	// This API's deletion-consent gate is exercised by existing deletion suites;
	// use the repository fixture's DB to verify actual cascading count behavior.
	require.NoError(t, f.db.Delete(&types.CareerRoadmapRecord{}, "id=?", next.ID).Error)
	assertCounts(alice, 0, 0, 0)
	for _, ctx := range contexts[1:] {
		assertCounts(ctx, 1, 1, 2)
	}
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='suspended' WHERE tenant_id=11 AND user_id='alice'").Error)
	_, err = dashboard.Dashboard(alice)
	require.ErrorIs(t, err, types.ErrCareerForbidden)
}

func TestCareerDashboardPostgresSourceDeletionRemovesCheckins(t *testing.T) {
	f, roadmaps, ctx := roadmapPG(t)
	careerRepositoryMigration(t, f.db, "000135_career_foundation.up.sql")
	_, create := f.pair(t, ctx)
	report, err := f.matches.Create(ctx, create)
	require.NoError(t, err)
	content := roadmapContent()
	content.Tasks[0].SourceRefs = []types.CareerRoadmapSourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: report.Revision, RequirementID: report.Assessments[0].RequirementID}}
	plan, err := roadmaps.Create(ctx, roadmapCreate(content))
	require.NoError(t, err)
	_, err = roadmaps.Checkin(ctx, plan.ID, roadmapComplete(plan, plan.Tasks[0].ID))
	require.NoError(t, err)
	dashboard := NewCareerRepository(f.db)
	got, err := dashboard.Dashboard(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 1, *got.LearningCheckinCount)
	// Synthetic database deletion exercises the real FK and source-link trigger.
	require.NoError(t, f.db.Delete(&types.CareerDocument{}, "id=?", report.Basis.Resume.Source.DocumentID).Error)
	got, err = dashboard.Dashboard(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 0, *got.LearningCheckinCount)
}

func TestCareerDashboardPostgresMissingCurrentSnapshotIsAnError(t *testing.T) {
	f, roadmaps, ctx := roadmapPG(t)
	careerRepositoryMigration(t, f.db, "000135_career_foundation.up.sql")
	plan, err := roadmaps.Create(ctx, roadmapCreate(roadmapContent()))
	require.NoError(t, err)
	// Deliberately corrupt a synthetic plan's revision pointer without inserting
	// its next snapshot. Historical revision 1 must never be silently substituted.
	require.NoError(t, f.db.Exec("UPDATE career_roadmaps SET current_revision=current_revision+1 WHERE id=?", plan.ID).Error)
	got, err := NewCareerRepository(f.db).Dashboard(ctx)
	require.ErrorIs(t, err, types.ErrCareerConflict)
	require.Nil(t, got)
}
