package repository

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type interviewRecallFixture struct {
	f           *matchFixture
	sessions    interfaces.CareerInterviewRepository
	generation  interfaces.CareerInterviewGenerationRepository
	memories    interfaces.CareerMemoryRepository
	projections interfaces.CareerMemoryProjectionRepository
	recalls     interfaces.CareerMemoryRecallRepository
	ctx         context.Context
	session     *types.CareerInterviewView
	memory      *types.CareerMemoryView
	projection  *types.CareerMemoryProjection
	query       *types.CareerRecallView
	issue       types.CareerInterviewIntentIssue
}

func interviewRecallPG(t *testing.T) *interviewRecallFixture {
	t.Helper()
	f, sessions, _, ctx, session, issue := igPG(t)
	mem := NewCareerMemoryRepository(f.db)
	memory, e := mem.Create(ctx, memoryCreate())
	require.NoError(t, e)
	memory, e = mem.Confirm(ctx, memory.ID, memoryUsageConfirm(t, f.db, memory.Revision))
	require.NoError(t, e)
	p := NewCareerMemoryProjectionRepository(f.db)
	projection := recallReady(t, f.db, p, ctx, memory)
	r := NewCareerMemoryRecallRepository(f.db)
	query, e := r.Issue(ctx, recallPrepare(projection))
	require.NoError(t, e)
	_, e = r.Consume(ctx, query.ID, projectionTestRecipient, roadmapKey())
	require.NoError(t, e)
	require.NoError(t, r.Complete(ctx, query.ID, projectionTestRecipient, []types.CareerRecallCandidate{{ProjectionID: projection.ID, Score: 1.25}}))
	issue.SelectedMemories = []types.CareerInterviewMemorySelection{{MemoryID: memory.ID, ExpectedRevision: memory.Revision, Recall: &types.CareerInterviewRecallSelection{QueryID: query.ID, ProjectionID: projection.ID}}}
	return &interviewRecallFixture{f, sessions, NewCareerInterviewGenerationRepositoryWithProjection(f.db, projectionTestRecipient), mem, p, r, ctx, session, memory, projection, query, issue}
}
func (c *interviewRecallFixture) confirm(t *testing.T, intent *types.CareerInterviewIntentView) *types.CareerInterviewRunRecord {
	t.Helper()
	var frozen types.CareerInterviewIntentRecord
	require.NoError(t, c.f.db.Take(&frozen, "id=?", intent.ID).Error)
	confirm := igConfirm(intent, c.issue)
	confirm.CurrentProtocolDigest = frozen.ProtocolDigest
	run, e := c.generation.ConfirmIntent(c.ctx, confirm)
	require.NoError(t, e)
	return run
}
func (c *interviewRecallFixture) publish(t *testing.T, intent *types.CareerInterviewIntentView) *types.CareerInterviewGenerationLease {
	t.Helper()
	run := c.confirm(t, intent)
	lease, e := c.generation.Claim(context.Background(), run.ID, time.Now())
	require.NoError(t, e)
	require.NotNil(t, lease)
	ok, e := c.generation.ConsumeSend(context.Background(), lease.Binding, time.Now())
	require.NoError(t, e)
	require.True(t, ok)
	ok, e = c.generation.Complete(context.Background(), types.CareerInterviewGenerationComplete{Binding: lease.Binding, RawOutput: igQuestion(t, lease.Input)}, time.Now())
	require.NoError(t, e)
	require.True(t, ok)
	return lease
}
func (c *interviewRecallFixture) answer(t *testing.T) {
	t.Helper()
	view, e := c.sessions.Get(c.ctx, c.session.Session.ID)
	require.NoError(t, e)
	q := view.Messages[len(view.Messages)-1]
	_, e = c.sessions.Answer(c.ctx, view.Session.ID, types.CareerInterviewAnswer{ExpectedRevision: view.Session.Revision, QuestionID: q.ID, QuestionSequence: q.Sequence, Text: "SYNTHETIC_PRIVATE 我先记录验证过程。", RequestKey: roadmapKey()})
	require.NoError(t, e)
	view, e = c.sessions.Get(c.ctx, view.Session.ID)
	require.NoError(t, e)
	c.issue.ExpectedRevision = view.Session.Revision
}
func TestCareerInterviewRecallPostgresFrozenIndependentConsentAndHistory(t *testing.T) {
	c := interviewRecallPG(t)
	intent, e := c.generation.IssueIntent(c.ctx, c.issue)
	require.NoError(t, e)
	selected := intent.ModelInput.MemoryContext.Selected[0]
	require.Equal(t, c.memory.Content, selected.Content)
	require.Equal(t, c.query.ID, selected.Recall.QueryID)
	require.Equal(t, c.projection.ID, selected.Recall.ProjectionID)
	require.Equal(t, "interview_practice", selected.Recall.Purpose)
	require.NoError(t, c.recalls.Delete(c.ctx, c.query.ID))
	lease := c.publish(t, intent)
	for _, table := range []string{"career_interview_intent_projection_links", "career_interview_run_projection_links", "career_interview_session_projection_links"} {
		require.EqualValues(t, 1, recallCount(t, c.f.db, table, "memory_id=?", c.memory.ID))
	}
	c.answer(t)
	// A second successful query for the same immutable grant remains a distinct
	// provenance pair in future transcript history, rather than being collapsed.
	query, e := c.recalls.Issue(c.ctx, recallPrepare(c.projection))
	require.NoError(t, e)
	_, e = c.recalls.Consume(c.ctx, query.ID, projectionTestRecipient, roadmapKey())
	require.NoError(t, e)
	require.NoError(t, c.recalls.Complete(c.ctx, query.ID, projectionTestRecipient, []types.CareerRecallCandidate{{ProjectionID: c.projection.ID, Score: 0.5}}))
	c.issue.SelectedMemories[0].Recall.QueryID = query.ID
	second, e := c.generation.IssueIntent(c.ctx, c.issue)
	require.NoError(t, e)
	require.Len(t, second.ModelInput.MemoryContext.Historical[0].RecallGrants, 1)
	c.publish(t, second)
	c.answer(t)
	c.issue.SelectedMemories = nil
	third, e := c.generation.IssueIntent(c.ctx, c.issue)
	require.NoError(t, e)
	grants := third.ModelInput.MemoryContext.Historical[0].RecallGrants
	require.Len(t, grants, 2)
	require.Less(t, recallGrantKey(grants[0]), recallGrantKey(grants[1]))
	_, e = c.projections.Revoke(c.ctx, c.projection.ID)
	require.NoError(t, e)
	_, e = c.generation.IssueIntent(c.ctx, c.issue)
	require.ErrorIs(t, e, types.ErrCareerMemoryContextChanged)
	// Retirement fences future calls, while owner-only read history is intact.
	old, e := NewCareerInterviewGenerationRepository(c.f.db).GetRun(c.ctx, lease.Run.ID)
	require.NoError(t, e)
	require.Equal(t, "succeeded", old.Status)
	output, e := c.generation.Output(c.ctx, lease.Run.ID)
	require.NoError(t, e)
	require.NotNil(t, output.Question)
}
func TestCareerInterviewRecallPostgresFreshCandidateAndRecipientFences(t *testing.T) {
	c := interviewRecallPG(t)
	for _, mode := range []string{"missing_query", "unreturned", "wrong_projection", "wrong_purpose", "manual_only_runtime", "recipient_changed", "other_owner"} {
		t.Run(mode, func(t *testing.T) {
			in := c.issue
			in.SelectedMemories = append([]types.CareerInterviewMemorySelection(nil), c.issue.SelectedMemories...)
			selection := *in.SelectedMemories[0].Recall
			in.SelectedMemories[0].Recall = &selection
			repo := c.generation
			ctx := c.ctx
			switch mode {
			case "missing_query":
				selection.QueryID = uuid.NewString()
			case "unreturned":
				q, e := c.recalls.Issue(c.ctx, recallPrepare(c.projection))
				require.NoError(t, e)
				_, e = c.recalls.Consume(c.ctx, q.ID, projectionTestRecipient, roadmapKey())
				require.NoError(t, e)
				require.NoError(t, c.recalls.Complete(c.ctx, q.ID, projectionTestRecipient, nil))
				selection.QueryID = q.ID
			case "wrong_projection":
				selection.ProjectionID = uuid.NewString()
			case "wrong_purpose":
				input := projectionPrepare(t, c.f.db, c.memory)
				input.Purpose = "learning_plan"
				i, e := c.projections.Prepare(c.ctx, input)
				require.NoError(t, e)
				p, e := c.projections.Confirm(c.ctx, types.CareerProjectionConfirm{IntentID: i.ID, RequestKey: roadmapKey(), RecipientDigest: projectionTestRecipient, ExplicitConfirm: true})
				require.NoError(t, e)
				l, e := c.projections.Claim(context.Background())
				require.NoError(t, e)
				_, e = c.projections.ConsumeWrite(context.Background(), *l, projectionTestRecipient)
				require.NoError(t, e)
				require.NoError(t, c.projections.Complete(context.Background(), *l, types.CareerProjectionObservation{Matching: true}, true))
				q, e := c.recalls.Issue(c.ctx, recallPrepare(p))
				require.NoError(t, e)
				_, e = c.recalls.Consume(c.ctx, q.ID, projectionTestRecipient, roadmapKey())
				require.NoError(t, e)
				require.NoError(t, c.recalls.Complete(c.ctx, q.ID, projectionTestRecipient, []types.CareerRecallCandidate{{ProjectionID: p.ID, Score: 1}}))
				selection.QueryID, selection.ProjectionID = q.ID, p.ID
			case "manual_only_runtime":
				repo = NewCareerInterviewGenerationRepository(c.f.db)
			case "recipient_changed":
				repo = NewCareerInterviewGenerationRepositoryWithProjection(c.f.db, strings.Repeat("c", 64))
			case "other_owner":
				ctx = careerRepoContext(11, "bob")
			}
			_, e := repo.IssueIntent(ctx, in)
			require.Error(t, e)
			if mode != "other_owner" {
				require.ErrorIs(t, e, types.ErrCareerMemoryContextChanged)
			} else {
				require.ErrorIs(t, e, types.ErrCareerNotFound)
			}
		})
	}
}
func TestCareerInterviewRecallPostgresRevokeBeforeConfirmAndInflight(t *testing.T) {
	for _, stage := range []string{"confirm", "claim_configuration", "inflight", "publish"} {
		t.Run(stage, func(t *testing.T) {
			c := interviewRecallPG(t)
			intent, e := c.generation.IssueIntent(c.ctx, c.issue)
			require.NoError(t, e)
			if stage == "confirm" {
				_, e = c.projections.Revoke(c.ctx, c.projection.ID)
				require.NoError(t, e)
				var stored types.CareerInterviewIntentRecord
				require.NoError(t, c.f.db.Take(&stored, "id=?", intent.ID).Error)
				confirm := igConfirm(intent, c.issue)
				confirm.CurrentProtocolDigest = stored.ProtocolDigest
				_, e = c.generation.ConfirmIntent(c.ctx, confirm)
				require.ErrorIs(t, e, types.ErrCareerMemoryContextChanged)
				return
			}
			run := c.confirm(t, intent)
			if stage == "claim_configuration" {
				repo := NewCareerInterviewGenerationRepositoryWithProjection(c.f.db, strings.Repeat("c", 64))
				lease, e := repo.Claim(context.Background(), run.ID, time.Now())
				require.NoError(t, e)
				require.Nil(t, lease)
				return
			}
			lease, e := c.generation.Claim(context.Background(), run.ID, time.Now())
			require.NoError(t, e)
			require.NotNil(t, lease)
			ok, e := c.generation.ConsumeSend(context.Background(), lease.Binding, time.Now())
			require.NoError(t, e)
			require.True(t, ok)
			_, e = c.projections.Revoke(c.ctx, c.projection.ID)
			require.NoError(t, e)
			if stage == "inflight" {
				ok, e = c.generation.ContinueSend(context.Background(), lease.Binding, time.Now())
			} else {
				ok, e = c.generation.Complete(context.Background(), types.CareerInterviewGenerationComplete{Binding: lease.Binding, RawOutput: igQuestion(t, lease.Input)}, time.Now())
			}
			require.NoError(t, e)
			require.False(t, ok)
			stored, e := c.generation.GetRun(c.ctx, run.ID)
			require.NoError(t, e)
			require.Equal(t, "unknown", stored.Status)
			require.Zero(t, recallCount(t, c.f.db, "career_interview_generation_outputs", "run_id=?", run.ID))
		})
	}
}
func TestCareerInterviewRecallPostgresTTLQueryRemovalAndGrantCutoff(t *testing.T) {
	c := interviewRecallPG(t)
	// A never-sent historical preview starts299s ago; consumption/model consent
	// remain real, then the one-second remaining SQL TTL actually elapses.
	base, e := c.recalls.Issue(c.ctx, recallPrepare(c.projection))
	require.NoError(t, e)
	var row careerRecallRecord
	require.NoError(t, c.f.db.Take(&row, "id=?", base.ID).Error)
	row.ID = uuid.NewString()
	row.CreatedAt = row.CreatedAt.Add(-299 * time.Second)
	row.ExpiresAt = row.CreatedAt.Add(5 * time.Minute)
	require.NoError(t, c.f.db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Create(&row).Error; e != nil {
			return e
		}
		return tx.Create(&careerRecallSelection{QueryID: row.ID, ProjectionID: c.projection.ID, TenantID: row.TenantID, SubjectID: row.SubjectID}).Error
	}))
	_, e = c.recalls.Consume(c.ctx, row.ID, projectionTestRecipient, roadmapKey())
	require.NoError(t, e)
	require.NoError(t, c.recalls.Complete(c.ctx, row.ID, projectionTestRecipient, []types.CareerRecallCandidate{{ProjectionID: c.projection.ID, Score: 1}}))
	c.issue.SelectedMemories[0].Recall.QueryID = row.ID
	intent, e := c.generation.IssueIntent(c.ctx, c.issue)
	require.NoError(t, e)
	require.Eventually(t, func() bool {
		var now time.Time
		return c.f.db.Raw("SELECT clock_timestamp()").Scan(&now).Error == nil && !now.Before(row.ExpiresAt)
	}, 4*time.Second, 20*time.Millisecond)
	require.NoError(t, c.recalls.PurgeExpired(context.Background()))
	_, e = c.recalls.View(c.ctx, row.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	c.publish(t, intent)
}
func TestCareerInterviewRecallPostgresMemoryDeleteCascadesAndRollback(t *testing.T) {
	c := interviewRecallPG(t)
	down, e := os.ReadFile("../../../migrations/versioned/000168_career_interview_recall_context.down.sql")
	require.NoError(t, e)
	require.NoError(t, c.f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	careerRepositoryMigration(t, c.f.db, "000168_career_interview_recall_context.up.sql")
	intent, e := c.generation.IssueIntent(c.ctx, c.issue)
	require.NoError(t, e)
	lease := c.publish(t, intent)
	require.Error(t, c.f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	require.Error(t, c.f.db.Table("career_interview_intent_projection_links").Where("intent_id=?", intent.ID).Update("query_id", uuid.NewString()).Error)
	var link careerInterviewProjectionLink
	require.NoError(t, c.f.db.Table("career_interview_intent_projection_links").Take(&link, "intent_id=?", intent.ID).Error)
	bad := link
	bad.QueryID = uuid.NewString()
	require.Error(t, c.f.db.Exec("INSERT INTO career_interview_intent_projection_links(intent_id,session_id,tenant_id,subject_id,memory_id,memory_revision,query_id,projection_id,purpose,use_until,selected) VALUES(?,?,?,?,?,?,?,?,?,?,?)", intent.ID, link.SessionID, link.TenantID, link.SubjectID, link.MemoryID, link.MemoryRevision, bad.QueryID, link.ProjectionID, link.Purpose, link.UseUntil, true).Error)
	deletions := NewCareerDeletionImpactRepository(c.f.db)
	preview, e := deletions.Preview(c.ctx, types.CareerDeletionPreviewCreate{Target: types.CareerDeletionTarget{Kind: "memory", ID: c.memory.ID, ExpectedRevision: c.memory.Revision, Operation: "delete"}})
	require.NoError(t, e)
	_, e = deletions.Apply(c.ctx, types.CareerDeletionApply{PreviewID: preview.ID, ExpectedDigest: preview.Digest, ExplicitCascadeConsent: true, RequestKey: roadmapKey()})
	require.NoError(t, e)
	for _, table := range []string{"career_interview_intent_projection_links", "career_interview_run_projection_links", "career_interview_session_projection_links"} {
		require.Zero(t, recallCount(t, c.f.db, table, "memory_id=?", c.memory.ID))
	}
	_, e = c.generation.GetRun(c.ctx, lease.Run.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}

func TestCareerInterviewRecallPostgresGrantDeadlineActualClock(t *testing.T) {
	f, _, _, ctx, session, issue := igPG(t)
	memories := NewCareerMemoryRepository(f.db)
	memory, e := memories.Create(ctx, memoryCreate())
	require.NoError(t, e)
	memory, e = memories.Confirm(ctx, memory.ID, memoryUsageConfirm(t, f.db, memory.Revision))
	require.NoError(t, e)
	projections := NewCareerMemoryProjectionRepository(f.db)
	input := projectionPrepare(t, f.db, memory)
	require.NoError(t, f.db.Raw("SELECT clock_timestamp()+interval '2 seconds'").Scan(&input.UseUntil).Error)
	preview, e := projections.Prepare(ctx, input)
	require.NoError(t, e)
	projection, e := projections.Confirm(ctx, types.CareerProjectionConfirm{IntentID: preview.ID, RequestKey: roadmapKey(), RecipientDigest: projectionTestRecipient, ExplicitConfirm: true})
	require.NoError(t, e)
	lease, e := projections.Claim(context.Background())
	require.NoError(t, e)
	_, e = projections.ConsumeWrite(context.Background(), *lease, projectionTestRecipient)
	require.NoError(t, e)
	require.NoError(t, projections.Complete(context.Background(), *lease, types.CareerProjectionObservation{Matching: true}, true))
	recalls := NewCareerMemoryRecallRepository(f.db)
	query, e := recalls.Issue(ctx, recallPrepare(projection))
	require.NoError(t, e)
	_, e = recalls.Consume(ctx, query.ID, projectionTestRecipient, roadmapKey())
	require.NoError(t, e)
	require.NoError(t, recalls.Complete(ctx, query.ID, projectionTestRecipient, []types.CareerRecallCandidate{{ProjectionID: projection.ID, Score: 1}}))
	issue.SelectedMemories = []types.CareerInterviewMemorySelection{{MemoryID: memory.ID, ExpectedRevision: memory.Revision, Recall: &types.CareerInterviewRecallSelection{QueryID: query.ID, ProjectionID: projection.ID}}}
	generation := NewCareerInterviewGenerationRepositoryWithProjection(f.db, projectionTestRecipient)
	c := &interviewRecallFixture{f: f, generation: generation, ctx: ctx, session: session, issue: issue}
	intent, e := generation.IssueIntent(ctx, issue)
	require.NoError(t, e)
	require.True(t, intent.ExpiresAt.Equal(projection.UseUntil))
	run := c.confirm(t, intent)
	require.True(t, run.DeadlineAt.Equal(projection.UseUntil))
	modelLease, e := generation.Claim(context.Background(), run.ID, time.Now())
	require.NoError(t, e)
	require.NotNil(t, modelLease)
	require.True(t, modelLease.Run.DeadlineAt.Equal(projection.UseUntil))
	require.Error(t, f.db.Model(&types.CareerInterviewRunRecord{}).Where("id=?", run.ID).Update("deadline_at", projection.UseUntil.Add(time.Minute)).Error)
	ok, e := generation.ConsumeSend(context.Background(), modelLease.Binding, time.Now())
	require.NoError(t, e)
	require.True(t, ok)
	require.Eventually(t, func() bool {
		var now time.Time
		return f.db.Raw("SELECT clock_timestamp()").Scan(&now).Error == nil && !now.Before(projection.UseUntil)
	}, 5*time.Second, 20*time.Millisecond)
	ok, e = generation.ContinueSend(context.Background(), modelLease.Binding, time.Now())
	require.NoError(t, e)
	require.False(t, ok)
	stored, e := generation.GetRun(ctx, run.ID)
	require.NoError(t, e)
	require.Equal(t, "unknown", stored.Status)
	require.Zero(t, recallCount(t, f.db, "career_interview_generation_outputs", "run_id=?", run.ID))
}
