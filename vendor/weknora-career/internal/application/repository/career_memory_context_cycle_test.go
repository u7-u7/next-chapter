package repository

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"testing"
	"time"

	model "github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	"github.com/Tencent/WeKnora/internal/application/careermatchreview"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// Unlike the155 FK-only synthetic ledgers, this regression goes through actual
// repository Issue/Confirm/Claim/Consume/Complete with domain-validated synthetic
// output. Still no external model/native transport or objective score is claimed.
func TestCareerMemoryContextPostgresRoadmapAppendCannotClosePublishedCycle(t *testing.T) {
	c := contextPG(t)
	basis := c.session.Session.Basis
	sources, e := c.f.matches.Sources(c.ctx, basis.Resume.StructureID, basis.Resume.Revision, basis.Job.StructureID, basis.Job.Revision)
	require.NoError(t, e)
	pins, e := careermatchreview.Pins(sources)
	require.NoError(t, e)
	content, e := careermatchreview.Build(sources, nil, true)
	require.NoError(t, e)
	report, e := c.f.matches.Create(c.ctx, types.CareerMatchCreate{Basis: pins, Content: content, IdempotencyKey: roadmapKey()})
	require.NoError(t, e)
	plans := NewCareerRoadmapRepository(c.f.db)
	pc := roadmapContent()
	pc.Tasks[0].SourceRefs = []types.CareerRoadmapSourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: report.Revision, RequirementID: report.Assessments[0].RequirementID}}
	plan, e := plans.Create(c.ctx, roadmapCreate(pc))
	require.NoError(t, e)
	plan, e = plans.Checkin(c.ctx, plan.ID, roadmapComplete(plan, plan.Tasks[0].ID))
	require.NoError(t, e)
	memories := NewCareerMemoryRepository(c.f.db)
	mc := memoryCreate()
	mc.SourceRefs = []types.CareerMemorySourceRef{{Kind: "roadmap_checkin", RoadmapID: plan.ID, Revision: plan.Revision, CheckinID: plan.Checkins[0].ID}}
	memory, e := memories.Create(c.ctx, mc)
	require.NoError(t, e)
	memory, e = memories.Confirm(c.ctx, memory.ID, memoryUsageConfirm(t, c.f.db, 1))
	require.NoError(t, e)
	generation := NewCareerInterviewGenerationRepository(c.f.db)
	now := time.Now().UTC().Truncate(time.Microsecond)
	issue := types.CareerInterviewIntentIssue{SessionID: c.session.Session.ID, ExpectedRevision: 1, Operation: "question", SelectedMemories: []types.CareerInterviewMemorySelection{{MemoryID: memory.ID, ExpectedRevision: memory.Revision}}, ModelID: "synthetic-model", ModelDigest: roadmapKey(), ProtocolDigest: igProtocolDigest(t, "tech", "question"), Provider: "synthetic", ModelName: "synthetic", Destination: "https://synthetic.invalid/v1", Now: now}
	start := func(in types.CareerInterviewIntentIssue) *types.CareerInterviewGenerationLease {
		preview, e := generation.IssueIntent(c.ctx, in)
		require.NoError(t, e)
		digest, e := model.ProtocolDigest(preview.ModelInput)
		require.NoError(t, e)
		run, e := generation.ConfirmIntent(c.ctx, types.CareerInterviewIntentConfirm{IntentID: preview.ID, RequestKey: roadmapKey(), CurrentModelDigest: in.ModelDigest, CurrentProtocolDigest: digest, Approved: true, Now: in.Now})
		require.NoError(t, e)
		lease, e := generation.Claim(context.Background(), run.ID, in.Now.Add(time.Second))
		require.NoError(t, e)
		require.NotNil(t, lease)
		return lease
	}
	lease := start(issue)
	igSuccess(t, generation, lease, now.Add(2*time.Second))
	sessions := NewCareerInterviewRepository(c.f.db)
	v, e := sessions.Get(c.ctx, c.session.Session.ID)
	require.NoError(t, e)
	require.Len(t, v.Messages, 1)
	_, e = sessions.Answer(c.ctx, v.Session.ID, types.CareerInterviewAnswer{ExpectedRevision: 2, QuestionID: v.Messages[0].ID, QuestionSequence: 1, Text: "我提供真实的合成回答供存储测试", RequestKey: roadmapKey()})
	require.NoError(t, e)
	ended, e := sessions.End(c.ctx, v.Session.ID, 3)
	require.NoError(t, e)
	issue.Operation = "review"
	issue.SelectedMemories = nil
	issue.ExpectedRevision = ended.Revision
	issue.ProtocolDigest = igProtocolDigest(t, "tech", "review")
	issue.Now = now.Add(5 * time.Second)
	reviewLease := start(issue)
	review := types.CareerInterviewReviewOutput{RubricVersion: types.CareerInterviewRubricVersion, AssessmentKind: "model_subjective", Dimensions: []types.CareerInterviewDimension{}}
	for _, id := range []string{"relevance", "reasoning", "evidence_specificity", "communication"} {
		review.Dimensions = append(review.Dimensions, types.CareerInterviewDimension{ID: id, Status: "insufficient_evidence", Assessment: "合成证据不足", Improvement: "保留用户确认的练习建议", Evidence: []types.CareerInterviewAnswerReference{}})
	}
	raw, e := json.Marshal(review)
	require.NoError(t, e)
	ok, e := generation.ConsumeSend(context.Background(), reviewLease.Binding, now.Add(7*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	ok, e = generation.Complete(context.Background(), types.CareerInterviewGenerationComplete{Binding: reviewLease.Binding, RawOutput: raw}, now.Add(8*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	beforeLinks := contextCount(t, c.f.db, "career_roadmap_source_links", "roadmap_id=?", plan.ID)
	next := plan.CareerRoadmapPlanContent
	next.Tasks = append([]types.CareerRoadmapTask(nil), plan.Tasks...)
	next.Tasks[1].SourceRefs = []types.CareerRoadmapSourceRef{{Kind: "interview_review_dimension", RunID: reviewLease.Run.ID, DimensionID: "reasoning"}}
	_, e = plans.Edit(c.ctx, plan.ID, types.CareerRoadmapEdit{Content: next, ExpectedRevision: plan.Revision, RequestKey: roadmapKey(), Now: roadmapNow().Add(time.Minute)})
	require.ErrorIs(t, e, types.ErrCareerMemoryDependencyCycle)
	got, e := plans.Get(c.ctx, plan.ID, 0)
	require.NoError(t, e)
	require.Equal(t, plan.CareerRoadmapSnapshot, got.CareerRoadmapSnapshot)
	require.Equal(t, beforeLinks, contextCount(t, c.f.db, "career_roadmap_source_links", "roadmap_id=?", plan.ID))
	// Failed edge insertion did not poison future preview with a persisted cycle.
	_, e = NewCareerDeletionImpactRepository(c.f.db).Preview(c.ctx, types.CareerDeletionPreviewCreate{Target: types.CareerDeletionTarget{Kind: "roadmap", ID: plan.ID, ExpectedRevision: plan.Revision, Operation: "delete"}})
	require.NoError(t, e)
}

// Deliberately synthetic GRAPH-only defense: the current public state machine
// cannot have two active sessions that already own successful ended reviews.
// A schema-local view extension supplies abstract predecessor edges without
// fabricating such private review bodies. Real155 published links and the
// transaction/cycle/publish implementation remain under test, not HTTP reachability.
func TestCareerMemoryContextPostgresSyntheticCrossPendingGraphRejectsSecondPublication(t *testing.T) {
	c := contextPG(t)
	sessions := NewCareerInterviewRepository(c.f.db)
	basis := c.session.Session.Basis
	other, e := sessions.Create(c.ctx, types.CareerInterviewCreate{Mode: "tech", ResumeStructureID: basis.Resume.StructureID, ResumeRevision: basis.Resume.Revision, JobStructureID: basis.Job.StructureID, JobRevision: basis.Job.Revision, RequestKey: roadmapKey()})
	require.NoError(t, e)
	mr := NewCareerMemoryRepository(c.f.db)
	m, e := mr.Create(c.ctx, memoryCreate())
	require.NoError(t, e)
	m, e = mr.Confirm(c.ctx, m.ID, memoryUsageConfirm(t, c.f.db, 1))
	require.NoError(t, e)
	second := &contextFixture{f: c.f, ctx: c.ctx, session: other, memory: m}
	i1, _ := c.intent(t)
	r1 := c.run(t, i1, true)
	i2, _ := second.intent(t)
	r2 := second.run(t, i2, true)
	var original string
	require.NoError(t, c.f.db.Raw("SELECT pg_get_viewdef('career_memory_context_edges'::regclass,true)").Scan(&original).Error)
	require.NoError(t, c.f.db.Exec(`CREATE TABLE career_test_abstract_edges(tenant_id BIGINT,subject_id TEXT,child_kind TEXT,child_id UUID,parent_kind TEXT,parent_id UUID,published BOOLEAN)`).Error)
	require.NoError(t, c.f.db.Exec(`INSERT INTO career_test_abstract_edges VALUES(11,'web_user:alice','memory',?,'interview',?,false),(11,'web_user:alice','memory',?,'interview',?,false)`, c.memory.ID, other.Session.ID, m.ID, c.session.Session.ID).Error)
	require.NoError(t, c.f.db.Exec("CREATE OR REPLACE VIEW career_memory_context_edges AS SELECT tenant_id,subject_id::varchar(512) AS subject_id,child_kind,child_id,parent_kind,parent_id,published FROM ("+strings.TrimSuffix(strings.TrimSpace(original), ";")+" UNION SELECT * FROM career_test_abstract_edges) synthetic_edges").Error)
	q := syntheticInterviewQuestion(t, c.f.db, r1.SessionID)
	require.NoError(t, c.owned(func(tx *gorm.DB, s types.CareerScope) error {
		if e := contextSyntheticOutput(tx, r1, q.ID, q.Text); e != nil {
			return e
		}
		return careerPublishInterviewMemoryLineage(tx, s, r1.ID, r1.SessionID, &q.ID)
	}))
	// Same owner transaction: an attempted private output before rejected
	// publication must rollback, as Complete's savepoint does in production.
	e = second.owned(func(tx *gorm.DB, s types.CareerScope) error {
		msg := types.CareerInterviewMessageRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, SessionID: r2.SessionID, Sequence: 1, Role: "assistant", Kind: "question", Text: "明确合成的未发布输出", CreatedAt: time.Now().UTC()}
		if e := tx.Create(&msg).Error; e != nil {
			return e
		}
		if e := contextSyntheticOutput(tx, r2, msg.ID, msg.Text); e != nil {
			return e
		}
		return careerPublishInterviewMemoryLineage(tx, s, r2.ID, r2.SessionID, &msg.ID)
	})
	require.ErrorIs(t, e, types.ErrCareerMemoryDependencyCycle)
	require.Zero(t, contextCount(t, c.f.db, "career_interview_messages", "session_id=?", r2.SessionID))
	require.Zero(t, contextCount(t, c.f.db, "career_interview_session_memory_links", "session_id=?", r2.SessionID))
	var old types.CareerInterviewRunRecord
	require.NoError(t, c.f.db.Take(&old, "id=?", r2.ID).Error)
	require.NotNil(t, old.SendConsumedAt) // graph denial never manufactures a fresh delivery permit.
}

func TestCareerMemoryContextPostgresEndedCannotAcquireNewSelectedMemory(t *testing.T) {
	c := contextPG(t)
	generation := NewCareerInterviewGenerationRepository(c.f.db)
	sessions := NewCareerInterviewRepository(c.f.db)
	now := time.Now().UTC()
	in := types.CareerInterviewIntentIssue{SessionID: c.session.Session.ID, ExpectedRevision: 1, Operation: "question", ModelID: "synthetic", ModelDigest: roadmapKey(), ProtocolDigest: igProtocolDigest(t, "tech", "question"), Provider: "synthetic", ModelName: "synthetic", Destination: "https://synthetic.invalid/v1", Now: now}
	first, _ := igStart(t, generation, c.ctx, in)
	igSuccess(t, generation, first, now.Add(2*time.Second))
	v, e := sessions.Get(c.ctx, in.SessionID)
	require.NoError(t, e)
	_, e = sessions.Answer(c.ctx, in.SessionID, types.CareerInterviewAnswer{ExpectedRevision: 2, QuestionID: v.Messages[0].ID, QuestionSequence: 1, Text: "合成回答", RequestKey: roadmapKey()})
	require.NoError(t, e)
	in.ExpectedRevision = 3
	in.Operation = "followup"
	in.ProtocolDigest = igProtocolDigest(t, "tech", "followup")
	in.Now = now.Add(4 * time.Second)
	pending, _ := igStart(t, generation, c.ctx, in)
	ok, e := generation.ConsumeSend(context.Background(), pending.Binding, now.Add(6*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	ended, e := sessions.End(c.ctx, in.SessionID, 3)
	require.NoError(t, e)
	ok, e = generation.Complete(context.Background(), types.CareerInterviewGenerationComplete{Binding: pending.Binding, RawOutput: igQuestion(t, pending.Input)}, now.Add(7*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
	require.EqualValues(t, 2, contextCount(t, c.f.db, "career_interview_messages", "session_id=?", in.SessionID))
	for _, op := range []string{"question", "followup", "review"} {
		in.ExpectedRevision = ended.Revision
		in.Operation = op
		in.ProtocolDigest = igProtocolDigest(t, "tech", op)
		in.SelectedMemories = []types.CareerInterviewMemorySelection{{MemoryID: c.memory.ID, ExpectedRevision: c.memory.Revision}}
		_, e = generation.IssueIntent(c.ctx, in)
		require.Error(t, e, "ended/new selection must not gain authority for %s", op)
	}
}
