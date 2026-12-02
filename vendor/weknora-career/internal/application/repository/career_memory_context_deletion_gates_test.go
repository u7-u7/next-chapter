package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// Source review uses real repository lifecycle + domain-validated synthetic
// outputs; target published fixtures are explicitly raw155 storage fixtures.
// Neither part claims an actual external model/native transport.
func contextReviewSource(t *testing.T, c *contextFixture) (string, int64, string) {
	t.Helper()
	sources, _ := c.f.pair(t, c.ctx)
	sessions := NewCareerInterviewRepository(c.f.db)
	v, e := sessions.Create(c.ctx, types.CareerInterviewCreate{Mode: "tech", ResumeStructureID: sources.Resume.ID, ResumeRevision: sources.Resume.Revision, JobStructureID: sources.Job.ID, JobRevision: sources.Job.Revision, RequestKey: roadmapKey()})
	require.NoError(t, e)
	g := NewCareerInterviewGenerationRepository(c.f.db)
	now := time.Now().UTC()
	in := types.CareerInterviewIntentIssue{SessionID: v.Session.ID, ExpectedRevision: 1, Operation: "question", ModelID: "synthetic", ModelDigest: roadmapKey(), ProtocolDigest: igProtocolDigest(t, "tech", "question"), Provider: "synthetic", ModelName: "synthetic", Destination: "https://synthetic.invalid/v1", Now: now}
	l, _ := igStart(t, g, c.ctx, in)
	igSuccess(t, g, l, now.Add(2*time.Second))
	v, e = sessions.Get(c.ctx, v.Session.ID)
	require.NoError(t, e)
	_, e = sessions.Answer(c.ctx, v.Session.ID, types.CareerInterviewAnswer{ExpectedRevision: 2, QuestionID: v.Messages[0].ID, QuestionSequence: 1, Text: "我的合成回答用于来源校验", RequestKey: roadmapKey()})
	require.NoError(t, e)
	ended, e := sessions.End(c.ctx, v.Session.ID, 3)
	require.NoError(t, e)
	in.ExpectedRevision = ended.Revision
	in.Operation = "review"
	in.ProtocolDigest = igProtocolDigest(t, "tech", "review")
	in.Now = now.Add(4 * time.Second)
	l, _ = igStart(t, g, c.ctx, in)
	out := types.CareerInterviewReviewOutput{RubricVersion: types.CareerInterviewRubricVersion, AssessmentKind: "model_subjective", Dimensions: []types.CareerInterviewDimension{}}
	for _, id := range []string{"relevance", "reasoning", "evidence_specificity", "communication"} {
		out.Dimensions = append(out.Dimensions, types.CareerInterviewDimension{ID: id, Status: "insufficient_evidence", Assessment: "合成不足证据", Improvement: "确认的练习", Evidence: []types.CareerInterviewAnswerReference{}})
	}
	raw, e := json.Marshal(out)
	require.NoError(t, e)
	ok, e := g.ConsumeSend(context.Background(), l.Binding, now.Add(6*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	ok, e = g.Complete(context.Background(), types.CareerInterviewGenerationComplete{Binding: l.Binding, RawOutput: raw}, now.Add(7*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	return v.Session.ID, ended.Revision, l.Run.ID
}
func TestCareerMemoryContextPostgresAdditionalRootDeletionGates(t *testing.T) {
	for _, kind := range []string{"job", "roadmap", "interview", "reject"} {
		t.Run(kind, func(t *testing.T) {
			c := contextPG(t)
			mem := NewCareerMemoryRepository(c.f.db)
			create := memoryCreate()
			target := types.CareerDeletionTarget{Operation: "delete"}
			var legacy func() error
			switch kind {
			case "job", "roadmap":
				sources, cmd := c.f.pair(t, c.ctx)
				report, e := c.f.matches.Create(c.ctx, cmd)
				require.NoError(t, e)
				if kind == "job" {
					var doc types.CareerDocument
					require.NoError(t, c.f.db.Take(&doc, "id=?", sources.Job.Basis.DocumentID).Error)
					target = types.CareerDeletionTarget{Kind: "job", ID: doc.ID, ExpectedRevision: doc.Revision, Operation: "delete"}
					legacy = func() error { return c.f.source.Delete(c.ctx, doc.Kind, doc.ID, doc.Revision) }
					create.SourceRefs = []types.CareerMemorySourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: int64(report.Revision), RequirementID: report.Assessments[0].RequirementID}}
				} else {
					plans := NewCareerRoadmapRepository(c.f.db)
					pc := roadmapContent()
					pc.Tasks[0].SourceRefs = []types.CareerRoadmapSourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: report.Revision, RequirementID: report.Assessments[0].RequirementID}}
					plan, e := plans.Create(c.ctx, roadmapCreate(pc))
					require.NoError(t, e)
					plan, e = plans.Checkin(c.ctx, plan.ID, roadmapComplete(plan, plan.Tasks[0].ID))
					require.NoError(t, e)
					target = types.CareerDeletionTarget{Kind: "roadmap", ID: plan.ID, ExpectedRevision: plan.Revision, Operation: "delete"}
					legacy = func() error {
						return plans.Delete(c.ctx, plan.ID, types.CareerRoadmapDelete{ExpectedRevision: plan.Revision, RequestKey: roadmapKey()})
					}
					create.SourceRefs = []types.CareerMemorySourceRef{{Kind: "roadmap_checkin", RoadmapID: plan.ID, Revision: plan.Revision, CheckinID: plan.Checkins[0].ID}}
				}
			case "interview":
				id, rev, run := contextReviewSource(t, c)
				target = types.CareerDeletionTarget{Kind: "interview", ID: id, ExpectedRevision: rev, Operation: "delete"}
				legacy = func() error { return NewCareerInterviewRepository(c.f.db).Delete(c.ctx, id, rev) }
				create.SourceRefs = []types.CareerMemorySourceRef{{Kind: "interview_review_dimension", RunID: run, DimensionID: "reasoning"}}
			}
			unrelated := c.memory.ID
			m, e := mem.Create(c.ctx, create)
			require.NoError(t, e)
			m, e = mem.Confirm(c.ctx, m.ID, memoryUsageConfirm(t, c.f.db, 1))
			require.NoError(t, e)
			c.memory = m
			run := c.published(t)
			if kind == "reject" {
				edited, e := mem.Edit(c.ctx, m.ID, types.CareerMemoryEdit{CareerMemoryContent: types.CareerMemoryContent{Kind: "preference", Content: "改为未再次确认的目标"}, ExpectedRevision: m.Revision, RequestKey: roadmapKey(), Now: roadmapNow().Add(time.Minute)})
				require.NoError(t, e)
				target = types.CareerDeletionTarget{Kind: "memory", ID: m.ID, ExpectedRevision: edited.Revision, Operation: "reject"}
				legacy = func() error {
					_, e := mem.Reject(c.ctx, m.ID, types.CareerMemoryDelete{ExpectedRevision: edited.Revision, RequestKey: roadmapKey()})
					return e
				}
			}
			require.ErrorIs(t, legacy(), types.ErrCareerCascadeConsentRequired)
			require.EqualValues(t, 1, contextCount(t, c.f.db, "career_memories", "id=?", m.ID))
			require.EqualValues(t, 1, contextCount(t, c.f.db, "career_interview_sessions", "id=?", run.SessionID))
			repo := NewCareerDeletionImpactRepository(c.f.db)
			p, e := repo.Preview(c.ctx, types.CareerDeletionPreviewCreate{Target: target})
			require.NoError(t, e)
			require.Equal(t, 1, p.Counts.PublishedSessions)
			_, e = repo.Apply(c.ctx, types.CareerDeletionApply{PreviewID: p.ID, ExpectedDigest: p.Digest, ExplicitCascadeConsent: true, RequestKey: roadmapKey()})
			require.NoError(t, e)
			memoryAssertAbsent(t, c.f.db, m.ID)
			require.Zero(t, contextCount(t, c.f.db, "career_interview_sessions", "id=?", run.SessionID))
			require.Zero(t, contextCount(t, c.f.db, "career_interview_messages", "session_id=?", run.SessionID))
			require.Zero(t, contextCount(t, c.f.db, "career_interview_generation_outputs", "session_id=?", run.SessionID))
			require.EqualValues(t, 1, contextCount(t, c.f.db, "career_memories", "id=?", unrelated))
			table := map[string]string{"job": "career_documents", "roadmap": "career_roadmaps", "interview": "career_interview_sessions", "memory": "career_memories"}[target.Kind]
			require.Zero(t, contextCount(t, c.f.db, table, "id=?", target.ID))
		})
	}
}
func TestCareerMemoryContextPostgresUnconsumedIntentErasesWholeMultiPinDisclosure(t *testing.T) {
	c := contextPG(t)
	mem := NewCareerMemoryRepository(c.f.db)
	other, e := mem.Create(c.ctx, memoryCreate())
	require.NoError(t, e)
	other, e = mem.Confirm(c.ctx, other.ID, memoryUsageConfirm(t, c.f.db, 1))
	require.NoError(t, e)
	i, _ := c.intentFor(t, []types.CareerInterviewMemorySelection{{MemoryID: c.memory.ID, ExpectedRevision: c.memory.Revision}, {MemoryID: other.ID, ExpectedRevision: other.Revision}})
	require.EqualValues(t, 2, contextCount(t, c.f.db, "career_interview_intent_memory_links", "intent_id=?", i.ID))
	p, e := NewCareerDeletionImpactRepository(c.f.db).Preview(c.ctx, types.CareerDeletionPreviewCreate{Target: types.CareerDeletionTarget{Kind: "memory", ID: c.memory.ID, ExpectedRevision: 2, Operation: "delete"}})
	require.NoError(t, e)
	require.Equal(t, 1, p.Counts.PendingIntents)
	require.Zero(t, p.Counts.PendingRuns)
	require.Zero(t, p.Counts.PublishedSessions)
	_, e = mem.Delete(c.ctx, c.memory.ID, types.CareerMemoryDelete{ExpectedRevision: 2, RequestKey: roadmapKey()})
	require.NoError(t, e)
	var erased types.CareerInterviewIntentRecord
	require.NoError(t, c.f.db.Take(&erased, "id=?", i.ID).Error)
	require.NotNil(t, erased.ContextErasedAt)
	require.Nil(t, erased.ConsumedAt)
	require.Nil(t, erased.RunID)
	require.Equal(t, types.CareerMemoryContextErasedDigest, erased.ModelDigest)
	require.Empty(t, erased.Provider)
	require.Empty(t, erased.Destination)
	require.Zero(t, contextCount(t, c.f.db, "career_interview_intent_disclosures", "intent_id=?", i.ID))
	require.Zero(t, contextCount(t, c.f.db, "career_interview_intent_memory_links", "intent_id=?", i.ID))
	require.Zero(t, contextCount(t, c.f.db, "career_interview_generation_runs", "intent_id=?", i.ID))
	require.EqualValues(t, 1, contextCount(t, c.f.db, "career_memories", "id=?", other.ID))
	require.EqualValues(t, 1, contextCount(t, c.f.db, "career_interview_sessions", "id=?", i.SessionID))
	require.Zero(t, contextCount(t, c.f.db, "career_interview_messages", "session_id=?", i.SessionID))
	g := NewCareerInterviewGenerationRepository(c.f.db)
	_, e = g.GetIntent(c.ctx, i.ID)
	require.ErrorIs(t, e, types.ErrCareerContextDeleted)
	_, e = g.ConfirmIntent(c.ctx, types.CareerInterviewIntentConfirm{IntentID: i.ID, RequestKey: roadmapKey(), CurrentModelDigest: i.ModelDigest, CurrentProtocolDigest: i.ProtocolDigest, Approved: true})
	require.ErrorIs(t, e, types.ErrCareerContextDeleted)
}
