package repository

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func recallReady(t *testing.T, db *gorm.DB, p interfaces.CareerMemoryProjectionRepository, ctx context.Context, memory *types.CareerMemoryView) *types.CareerMemoryProjection {
	t.Helper()
	row, _ := projectionGrant(t, db, p, ctx, memory)
	lease, e := p.Claim(context.Background())
	require.NoError(t, e)
	require.NotNil(t, lease)
	body, e := p.ConsumeWrite(context.Background(), *lease, projectionTestRecipient)
	require.NoError(t, e)
	require.Equal(t, memory.Content, body.Content)
	require.NoError(t, p.Complete(context.Background(), *lease, types.CareerProjectionObservation{Matching: true}, true))
	return row
}
func recallPrepare(row *types.CareerMemoryProjection) types.CareerRecallPrepare {
	return types.CareerRecallPrepare{CareerRecallIssue: types.CareerRecallIssue{ProjectionIDs: []string{row.ID}, Purpose: row.Purpose, Query: "SYNTHETIC_PRIVATE 我应该先练习什么？😀é", TopK: 1}, RecipientDigest: row.RecipientDigest, Destination: row.Destination}
}
func recallFixture(t *testing.T) (*matchFixture, interfaces.CareerMemoryRepository, interfaces.CareerMemoryProjectionRepository, interfaces.CareerMemoryRecallRepository, context.Context, *types.CareerMemoryView, *types.CareerMemoryProjection) {
	t.Helper()
	f, mem, p, ctx, memory := projectionFixture(t)
	row := recallReady(t, f.db, p, ctx, memory)
	return f, mem, p, NewCareerMemoryRecallRepository(f.db), ctx, memory, row
}
func recallCount(t *testing.T, db *gorm.DB, table, where string, args ...any) int64 {
	t.Helper()
	var n int64
	require.NoError(t, db.Table(table).Where(where, args...).Count(&n).Error)
	return n
}
func TestCareerRecallPostgresSeparateConsentAndCanonicalResults(t *testing.T) {
	f, _, _, r, ctx, memory, projection := recallFixture(t)
	for _, change := range []func(*types.CareerRecallPrepare){func(v *types.CareerRecallPrepare) { v.ProjectionIDs = nil }, func(v *types.CareerRecallPrepare) { v.ProjectionIDs = append(v.ProjectionIDs, v.ProjectionIDs[0]) }, func(v *types.CareerRecallPrepare) { v.Query = " " }, func(v *types.CareerRecallPrepare) { v.Query = strings.Repeat("界", 1001) }, func(v *types.CareerRecallPrepare) { v.TopK = 6 }, func(v *types.CareerRecallPrepare) { v.Purpose = "all" }} {
		bad := recallPrepare(projection)
		change(&bad)
		_, e := r.Issue(ctx, bad)
		require.ErrorIs(t, e, types.ErrCareerRecallInvalid)
	}
	in := recallPrepare(projection)
	in.TopK = 2
	view, e := r.Issue(ctx, in)
	require.NoError(t, e)
	require.Equal(t, "awaiting_consent", view.Status)
	require.Equal(t, memory.Content, view.Selected[0].Content)
	require.Zero(t, recallCount(t, f.db, "career_model_request_reservations", "operation='openviking_recall'"))
	before, e := r.Result(ctx, view.ID, projectionTestRecipient)
	require.NoError(t, e)
	require.False(t, before.Available)
	require.Empty(t, before.Hits)
	require.ErrorIs(t, r.Check(ctx, view.ID, projectionTestRecipient), types.ErrCareerConflict)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = r.View(other, view.ID)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, e = r.Consume(other, view.ID, projectionTestRecipient, roadmapKey())
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		require.ErrorIs(t, r.Delete(other, view.ID), types.ErrCareerNotFound)
	}
	key := roadmapKey()
	dispatch, e := r.Consume(ctx, view.ID, projectionTestRecipient, key)
	require.NoError(t, e)
	require.Equal(t, in.Query, dispatch.Text)
	require.Len(t, dispatch.Refs, 1)
	require.False(t, dispatch.Replayed)
	require.NoError(t, r.Check(ctx, view.ID, projectionTestRecipient))
	again, e := r.Consume(ctx, view.ID, projectionTestRecipient, key)
	require.NoError(t, e)
	require.True(t, again.Replayed)
	require.Empty(t, again.Text)
	require.Empty(t, again.Refs)
	_, e = r.Consume(ctx, view.ID, projectionTestRecipient, roadmapKey())
	require.ErrorIs(t, e, types.ErrCareerConflict)
	for _, hits := range [][]types.CareerRecallCandidate{{{ProjectionID: uuid.NewString(), Score: 1}}, {{ProjectionID: projection.ID, Score: math.NaN()}}, {{ProjectionID: projection.ID, Score: math.Inf(1)}}, {{ProjectionID: projection.ID, Score: 1}, {ProjectionID: projection.ID, Score: 2}}} {
		require.ErrorIs(t, r.Complete(ctx, view.ID, projectionTestRecipient, hits), types.ErrCareerRecallInvalid)
	}
	require.NoError(t, r.Complete(ctx, view.ID, projectionTestRecipient, []types.CareerRecallCandidate{{ProjectionID: projection.ID, Score: 2.5}}))
	result, e := r.Result(ctx, view.ID, projectionTestRecipient)
	require.NoError(t, e)
	require.True(t, result.Available)
	require.Equal(t, "ready", result.Reason)
	require.Len(t, result.Hits, 1)
	require.Equal(t, memory.Content, result.Hits[0].Content)
	require.Equal(t, 2.5, result.Hits[0].Score)
	require.NoError(t, r.Fail(ctx, view.ID, "provider_failed"))
	require.ErrorIs(t, r.Complete(ctx, view.ID, projectionTestRecipient, nil), types.ErrCareerConflict)
	var stored careerRecallRecord
	require.NoError(t, f.db.Take(&stored, "id=?", view.ID).Error)
	require.Equal(t, "succeeded", stored.Status)
	b, e := json.Marshal(stored)
	require.NoError(t, e)
	require.JSONEq(t, "{}", string(b))
	require.False(t, f.db.Migrator().HasColumn(&careerRecallSelection{}, "content"))
	require.False(t, f.db.Migrator().HasColumn(&careerRecallRecord{}, "memory_content"))
	require.NoError(t, r.Delete(ctx, view.ID))
	require.Zero(t, recallCount(t, f.db, "career_memory_recalls", "id=?", view.ID))
	require.Zero(t, recallCount(t, f.db, "career_memory_recall_selections", "query_id=?", view.ID))
	require.EqualValues(t, 1, recallCount(t, f.db, "career_model_request_reservations", "operation='openviking_recall'"))
}
func TestCareerRecallPostgresBudgetAndGlobalPrivacy(t *testing.T) {
	f, _, _, r, ctx, _, projection := recallFixture(t)
	prefs := NewCareerPreferencesRepository(f.db)
	_, e := prefs.Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: 1, CareerPreferenceFields: types.CareerPreferenceFields{AllowModelTransmission: true, DailyModelCallLimit: 1}})
	require.NoError(t, e)
	view, e := r.Issue(ctx, recallPrepare(projection))
	require.NoError(t, e)
	_, e = r.Consume(ctx, view.ID, projectionTestRecipient, roadmapKey())
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.Zero(t, recallCount(t, f.db, "career_model_request_reservations", "operation='openviking_recall'"))
	_, e = prefs.Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: 2, CareerPreferenceFields: types.CareerPreferenceFields{AllowModelTransmission: true, DailyModelCallLimit: 20}})
	require.NoError(t, e)
	_, e = r.Consume(ctx, view.ID, projectionTestRecipient, roadmapKey())
	require.NoError(t, e)
	_, e = prefs.Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: 3, CareerPreferenceFields: types.CareerPreferenceFields{AllowModelTransmission: false, DailyModelCallLimit: 20}})
	require.NoError(t, e)
	require.Zero(t, recallCount(t, f.db, "career_memory_recalls", "id=?", view.ID))
	require.EqualValues(t, 1, recallCount(t, f.db, "career_model_request_reservations", "operation='openviking_recall'"))
	_, e = r.View(ctx, view.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	require.Error(t, r.Complete(ctx, view.ID, projectionTestRecipient, nil))
}
func TestCareerRecallPostgresLifecycleErasesQueriesAndKeepsBudget(t *testing.T) {
	for _, op := range []string{"revoke", "memory_edit", "memory_delete", "member", "user", "tenant"} {
		t.Run(op, func(t *testing.T) {
			f, mem, p, r, ctx, memory, projection := recallFixture(t)
			view, e := r.Issue(ctx, recallPrepare(projection))
			require.NoError(t, e)
			_, e = r.Consume(ctx, view.ID, projectionTestRecipient, roadmapKey())
			require.NoError(t, e)
			require.NoError(t, r.Complete(ctx, view.ID, projectionTestRecipient, []types.CareerRecallCandidate{{ProjectionID: projection.ID, Score: 1}}))
			switch op {
			case "revoke":
				_, e = p.Revoke(ctx, projection.ID)
			case "memory_edit":
				_, e = mem.Edit(ctx, memory.ID, types.CareerMemoryEdit{CareerMemoryContent: memory.CareerMemoryContent, ExpectedRevision: memory.Revision, RequestKey: roadmapKey()})
			case "memory_delete":
				_, e = mem.Delete(ctx, memory.ID, types.CareerMemoryDelete{ExpectedRevision: memory.Revision, RequestKey: roadmapKey()})
			case "member":
				e = f.db.Exec("DELETE FROM tenant_members WHERE tenant_id=11 AND user_id='alice'").Error
			case "user":
				e = f.db.Exec("DELETE FROM users WHERE id='alice'").Error
			case "tenant":
				e = f.db.Exec("DELETE FROM tenants WHERE id=11").Error
			}
			require.NoError(t, e)
			require.Zero(t, recallCount(t, f.db, "career_memory_recalls", "id=?", view.ID))
			require.Zero(t, recallCount(t, f.db, "career_memory_recall_selections", "query_id=?", view.ID))
			if op != "tenant" {
				require.EqualValues(t, 1, recallCount(t, f.db, "career_model_request_reservations", "operation='openviking_recall'"))
			}
			require.NotNil(t, projectionRow(t, f.db, projection.ID).RetiredAt)
		})
	}
}
func TestCareerRecallPostgresSourceRevisionAndDeletion(t *testing.T) {
	for _, erase := range []bool{false, true} {
		t.Run(map[bool]string{false: "report revision", true: "source original deletion"}[erase], func(t *testing.T) {
			f, mem, ctx := memoryPG(t)
			_, command := f.pair(t, ctx)
			report, e := f.matches.Create(ctx, command)
			require.NoError(t, e)
			create := memoryCreate()
			create.SourceRefs = []types.CareerMemorySourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: int64(report.Revision), RequirementID: report.Assessments[0].RequirementID}}
			memory, e := mem.Create(ctx, create)
			require.NoError(t, e)
			memory, e = mem.Confirm(ctx, memory.ID, memoryUsageConfirm(t, f.db, memory.Revision))
			require.NoError(t, e)
			p := NewCareerMemoryProjectionRepository(f.db)
			projection := recallReady(t, f.db, p, ctx, memory)
			r := NewCareerMemoryRecallRepository(f.db)
			view, e := r.Issue(ctx, recallPrepare(projection))
			require.NoError(t, e)
			_, e = r.Consume(ctx, view.ID, projectionTestRecipient, roadmapKey())
			require.NoError(t, e)
			if erase {
				e = f.source.Delete(ctx, "resume", report.Basis.Resume.Source.DocumentID, 1)
			} else {
				_, e = f.matches.Review(ctx, report.ID, report.Revision, report.CareerMatchContent)
			}
			require.NoError(t, e)
			_, e = r.View(ctx, view.ID)
			require.ErrorIs(t, e, types.ErrCareerNotFound)
			require.Zero(t, recallCount(t, f.db, "career_memory_recalls", "id=?", view.ID))
			require.Error(t, r.Complete(ctx, view.ID, projectionTestRecipient, []types.CareerRecallCandidate{{ProjectionID: projection.ID, Score: 1}}))
		})
	}
}
func TestCareerRecallPostgresGuardsExpiryAndRollback(t *testing.T) {
	f, _, _, r, ctx, _, projection := recallFixture(t)
	down, e := os.ReadFile("../../../migrations/versioned/000167_career_memory_recall.down.sql")
	require.NoError(t, e)
	careerRepositoryMigration(t, f.db, "000168_career_interview_recall_context.down.sql")
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	careerRepositoryMigration(t, f.db, "000167_career_memory_recall.up.sql")
	careerRepositoryMigration(t, f.db, "000168_career_interview_recall_context.up.sql")
	view, e := r.Issue(ctx, recallPrepare(projection))
	require.NoError(t, e)
	require.Error(t, f.db.Model(&careerRecallRecord{}).Where("id=?", view.ID).Update("query_text", "replacement").Error)
	require.Error(t, f.db.Where("query_id=?", view.ID).Delete(&careerRecallSelection{}).Error)
	require.Error(t, f.db.Model(&careerRecallRecord{}).Where("id=?", view.ID).Updates(map[string]any{"status": "sending", "send_consumed_at": gorm.Expr("clock_timestamp()"), "deadline_at": gorm.Expr("clock_timestamp()+interval '20 seconds'"), "request_key": roadmapKey()}).Error, "raw update cannot bypass budget admission")
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	// Historical never-sent preview fixture, not a claim that five minutes elapsed.
	var historic careerRecallRecord
	require.NoError(t, f.db.Take(&historic, "id=?", view.ID).Error)
	historic.ID = uuid.NewString()
	historic.CreatedAt = historic.CreatedAt.Add(-6 * time.Minute)
	historic.ExpiresAt = historic.CreatedAt.Add(5 * time.Minute)
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Create(&historic).Error; e != nil {
			return e
		}
		return tx.Create(&careerRecallSelection{QueryID: historic.ID, ProjectionID: projection.ID, TenantID: historic.TenantID, SubjectID: historic.SubjectID}).Error
	}))
	janitor := historic
	janitor.ID = uuid.NewString()
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Create(&janitor).Error; e != nil {
			return e
		}
		return tx.Create(&careerRecallSelection{QueryID: janitor.ID, ProjectionID: projection.ID, TenantID: janitor.TenantID, SubjectID: janitor.SubjectID}).Error
	}))
	require.ErrorIs(t, r.PurgeExpired(ctx), types.ErrCareerForbidden)
	require.EqualValues(t, 1, recallCount(t, f.db, "career_memory_recalls", "id=?", janitor.ID))
	require.NoError(t, r.PurgeExpired(context.Background()))
	require.Zero(t, recallCount(t, f.db, "career_memory_recalls", "id=?", janitor.ID))
	_, e = r.View(ctx, historic.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	require.Zero(t, recallCount(t, f.db, "career_memory_recalls", "id=?", historic.ID))
	_, e = r.Consume(ctx, view.ID, projectionTestRecipient, roadmapKey())
	require.NoError(t, e)
	require.NoError(t, r.Fail(ctx, view.ID, "cancelled"))
	require.ErrorIs(t, r.Complete(ctx, view.ID, projectionTestRecipient, nil), types.ErrCareerConflict)
	require.NoError(t, r.Delete(ctx, view.ID))
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }), "possible delivery ledger prevents rollback after query erasure")
}
func TestCareerRecallPostgresConcurrentConsume(t *testing.T) {
	f, _, _, r, ctx, _, projection := recallFixture(t)
	view, e := r.Issue(ctx, recallPrepare(projection))
	require.NoError(t, e)
	second, e := gorm.Open(postgres.Open(f.dsn+" search_path="+f.schema), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, e)
	pool, e := second.DB()
	require.NoError(t, e)
	t.Cleanup(func() { _ = pool.Close() })
	type answer struct {
		v *types.CareerRecallDispatch
		e error
	}
	answers := make(chan answer, 2)
	key := roadmapKey()
	for _, repo := range []interfaces.CareerMemoryRecallRepository{r, NewCareerMemoryRecallRepository(second)} {
		go func(repo interfaces.CareerMemoryRecallRepository) {
			v, e := repo.Consume(ctx, view.ID, projectionTestRecipient, key)
			answers <- answer{v, e}
		}(repo)
	}
	a, b := <-answers, <-answers
	require.NoError(t, a.e)
	require.NoError(t, b.e)
	require.NotEqual(t, a.v.Replayed, b.v.Replayed)
	require.EqualValues(t, 1, recallCount(t, f.db, "career_model_request_reservations", "operation='openviking_recall'"))
}

func TestCareerRecallPostgresUseUntilDeadlineActualClock(t *testing.T) {
	f, _, p, ctx, memory := projectionFixture(t)
	input := projectionPrepare(t, f.db, memory)
	require.NoError(t, f.db.Raw("SELECT clock_timestamp()+interval '1 second'").Scan(&input.UseUntil).Error)
	intent, e := p.Prepare(ctx, input)
	require.NoError(t, e)
	projection, e := p.Confirm(ctx, types.CareerProjectionConfirm{IntentID: intent.ID, RequestKey: roadmapKey(), RecipientDigest: projectionTestRecipient, ExplicitConfirm: true})
	require.NoError(t, e)
	lease, e := p.Claim(context.Background())
	require.NoError(t, e)
	_, e = p.ConsumeWrite(context.Background(), *lease, projectionTestRecipient)
	require.NoError(t, e)
	require.NoError(t, p.Complete(context.Background(), *lease, types.CareerProjectionObservation{Matching: true}, true))
	r := NewCareerMemoryRecallRepository(f.db)
	view, e := r.Issue(ctx, recallPrepare(projection))
	require.NoError(t, e)
	dispatch, e := r.Consume(ctx, view.ID, projectionTestRecipient, roadmapKey())
	require.NoError(t, e)
	require.True(t, dispatch.DeadlineAt.Equal(input.UseUntil.UTC().Truncate(time.Microsecond)))
	require.Eventually(t, func() bool {
		var now time.Time
		return f.db.Raw("SELECT clock_timestamp()").Scan(&now).Error == nil && !now.Before(dispatch.DeadlineAt)
	}, 4*time.Second, 20*time.Millisecond)
	require.Error(t, r.Check(ctx, view.ID, projectionTestRecipient))
	_, e = r.View(ctx, view.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	require.Error(t, r.Complete(ctx, view.ID, projectionTestRecipient, nil))
	require.Zero(t, recallCount(t, f.db, "career_memory_recalls", "id=?", view.ID))
	require.EqualValues(t, 1, recallCount(t, f.db, "career_model_request_reservations", "operation='openviking_recall'"))
}
