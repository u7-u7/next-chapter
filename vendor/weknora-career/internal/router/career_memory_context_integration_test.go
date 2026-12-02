package router

import (
	"context"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewworker"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"testing"
	"time"
)

// Called only after the parent native PDF/DOCX fixture has produced a real
// session/review using Worker.Run and a controlled transport (never SQL output).
func exerciseMemoryInterviewContextHTTP(t *testing.T, db *gorm.DB, r, disabled *gin.Engine, alice, bob context.Context, modelID string, worker *careerinterviewworker.Worker,
	request func(*gin.Engine, context.Context, string, string, any, int) map[string]any,
	create func() types.CareerInterviewView, calls *int, setWire func(types.CareerInterviewIntentView, any, bool), sourceSession, sourceReviewRun string) {
	t.Helper()
	decode := func(v any, target any) {
		raw, e := json.Marshal(v)
		require.NoError(t, e)
		require.NoError(t, json.Unmarshal(raw, target))
	}
	memory := func(linked bool) types.CareerMemoryView {
		refs := []types.CareerMemorySourceRef{}
		if linked {
			refs = append(refs, types.CareerMemorySourceRef{Kind: "interview_review_dimension", RunID: sourceReviewRun, DimensionID: "communication"})
		}
		var m types.CareerMemoryView
		decode(request(r, alice, "POST", "/memories", types.CareerMemoryCreateWrite{CareerMemoryContent: types.CareerMemoryContent{Kind: "preference", Content: "SYNTHETIC_PRIVATE请用简短问题帮助我练习表达。"}, SourceRefs: refs, IdempotencyKey: uuid.NewString()}, 201)["data"], &m)
		decode(request(r, alice, "POST", "/memories/"+m.ID+"/confirm", types.CareerMemoryConfirmWrite{ExpectedRevision: m.Revision, ExplicitConfirm: true, IdempotencyKey: uuid.NewString(), UsagePolicy: integrationMemoryUsagePolicy(t, db)}, 200)["data"], &m)
		require.Equal(t, types.CareerMemoryConfirmed, m.Status)
		return m
	}
	issue := func(session string, rev int64, op string, selected []types.CareerInterviewMemorySelection) types.CareerInterviewIntentView {
		var intent types.CareerInterviewIntentView
		body := types.CareerInterviewIntentWrite{ExpectedRevision: rev, Operation: op, ModelID: modelID, SelectedMemories: selected}
		request(r, bob, "POST", "/interviews/"+session+"/generation-intents", body, 404)
		decode(request(r, alice, "POST", "/interviews/"+session+"/generation-intents", body, 201)["data"], &intent)
		return intent
	}
	confirm := func(intent types.CareerInterviewIntentView) (types.CareerInterviewRunRecord, types.CareerInterviewIntentConfirmWrite) {
		body := types.CareerInterviewIntentConfirmWrite{ApproveConfirmed: true, IdempotencyKey: uuid.NewString()}
		var run types.CareerInterviewRunRecord
		decode(request(r, alice, "POST", "/interview-generation-intents/"+intent.ID+"/confirm", body, 202)["data"], &run)
		return run, body
	}
	preview := func(m types.CareerMemoryView) types.CareerDeletionImpactPreview {
		var p types.CareerDeletionImpactPreview
		decode(request(r, alice, "POST", "/deletion-impact-previews", types.CareerDeletionPreviewWrite{Target: types.CareerDeletionTarget{Kind: "memory", ID: m.ID, ExpectedRevision: m.Revision, Operation: "delete"}}, 201)["data"], &p)
		return p
	}
	apply := func(p types.CareerDeletionImpactPreview) {
		body := types.CareerDeletionApplyWrite{ExpectedDigest: p.Digest, ExplicitCascadeConsent: true, IdempotencyKey: uuid.NewString()}
		path := "/deletion-impact-previews/" + p.ID + "/apply"
		request(r, bob, "POST", path, body, 404)
		out := request(r, alice, "POST", path, body, 200)["data"].(map[string]any)
		require.Equal(t, "db_absence_verified", out["database_state"])
		require.Equal(t, "not_recalled", out["external_delivery_state"])
		// Same key after target deletion is a receipt restore, not another graph delete.
		again := request(r, alice, "POST", path, body, 200)["data"]
		require.Equal(t, out, again)
	}
	count := func(table, column, id string) int64 {
		var n int64
		require.NoError(t, db.Table(table).Where(column+"=?", id).Count(&n).Error)
		return n
	}
	linked := memory(true)
	session := create()
	path := "/interviews/" + session.Session.ID
	intent := issue(session.Session.ID, 1, "question", []types.CareerInterviewMemorySelection{{MemoryID: linked.ID, ExpectedRevision: linked.Revision}})
	require.NotNil(t, intent.Disclosure)
	require.NotNil(t, intent.ModelInput.MemoryContext)
	require.Equal(t, types.CareerMemoryContextProtocolVersion, intent.Disclosure.ProtocolVersion)
	require.Len(t, intent.ModelInput.MemoryContext.Selected, 1)
	require.Equal(t, linked.Content, intent.ModelInput.MemoryContext.Selected[0].Content)
	source := intent.ModelInput.Sources[0]
	question := types.CareerInterviewQuestionOutput{Text: "请用一个简短示例介绍经历。", SourceReferences: []types.CareerInterviewSourceReference{{SourceID: source.ID, Start: 0, End: 1, Quote: string([]rune(source.Text)[:1])}}, AnswerReferences: []types.CareerInterviewAnswerReference{}}
	run, key := confirm(intent)
	before := *calls
	setWire(intent, question, false)
	require.NoError(t, worker.Run(context.Background(), run.ID))
	require.Equal(t, before+1, *calls)
	decode(request(r, alice, "GET", path, nil, 200)["data"], &session)
	require.Len(t, session.Messages, 1)
	var answered types.CareerInterviewAnswerResult
	decode(request(r, alice, "POST", path+"/answers", types.CareerInterviewAnswerWrite{ExpectedRevision: session.Session.Revision, QuestionID: session.Messages[0].ID, QuestionSequence: 1, Text: "我参与合成练习并记录结果。", IdempotencyKey: uuid.NewString()}, 201)["data"], &answered)
	stale := issue(session.Session.ID, answered.Session.Revision, "followup", []types.CareerInterviewMemorySelection{})
	require.NotNil(t, stale.ModelInput.MemoryContext)
	require.Empty(t, stale.ModelInput.MemoryContext.Selected)
	require.NotEmpty(t, stale.ModelInput.MemoryContext.Historical)
	require.Equal(t, types.CareerMemoryContextProtocolVersion, stale.Disclosure.ProtocolVersion)
	decode(request(r, alice, "PUT", "/memories/"+linked.ID, types.CareerMemoryEditWrite{CareerMemoryContent: types.CareerMemoryContent{Kind: "preference", Content: "SYNTHETIC_PRIVATE我希望先讨论验证步骤。"}, ExpectedRevision: linked.Revision, IdempotencyKey: uuid.NewString()}, 200)["data"], &linked)
	require.Equal(t, types.CareerMemoryPending, linked.Status)
	request(r, alice, "POST", "/interview-generation-intents/"+stale.ID+"/confirm", types.CareerInterviewIntentConfirmWrite{ApproveConfirmed: true, IdempotencyKey: uuid.NewString()}, 409)
	// Historical recovery is separate from the current-context send gate.
	replay := request(disabled, alice, "POST", "/interview-generation-intents/"+intent.ID+"/confirm", key, 202)["data"].(map[string]any)
	require.Equal(t, run.ID, replay["id"])
	require.Equal(t, before+1, *calls)
	var originalDisclosure types.CareerInterviewIntentView
	decode(request(disabled, alice, "GET", "/interview-generation-intents/"+intent.ID, nil, 200)["data"], &originalDisclosure)
	require.Equal(t, intent.Disclosure, originalDisclosure.Disclosure, "history restores the original immutable disclosure, not current edited memory")
	// An edited/reconfirmed memory cannot silently renew the old transcript's
	// native permission. Preserve readonly history, but deny a new send.
	request(r, alice, "POST", "/interviews/"+session.Session.ID+"/generation-intents", types.CareerInterviewIntentWrite{ExpectedRevision: answered.Session.Revision, Operation: "followup", ModelID: modelID}, 409)
	require.Equal(t, before+1, *calls)
	decode(request(r, alice, "GET", path, nil, 200)["data"], &session)
	require.Len(t, session.Messages, 2)
	rejected := request(r, alice, "DELETE", "/memories/"+linked.ID, types.CareerMemoryDeleteWrite{ExpectedRevision: linked.Revision, IdempotencyKey: uuid.NewString()}, 409)
	raw, _ := json.Marshal(rejected)
	require.Contains(t, string(raw), "requires_explicit_cascade_consent")
	require.EqualValues(t, 2, count("career_interview_messages", "session_id", session.Session.ID))
	require.EqualValues(t, 1, count("career_memories", "id", linked.ID))
	p := preview(linked)
	require.GreaterOrEqual(t, p.Counts.PublishedSessions, 1)
	found := false
	for _, item := range p.Items {
		if item.Kind == "interview" && item.ID == session.Session.ID {
			found = true
		}
	}
	require.True(t, found, "impact preview must identify the whole affected session")
	apply(p)
	for _, id := range []string{intent.ID, stale.ID} {
		require.Zero(t, count("career_interview_intent_disclosures", "intent_id", id))
		require.Zero(t, count("career_interview_intent_memory_links", "intent_id", id))
	}
	require.Zero(t, count("career_interview_session_memory_links", "session_id", session.Session.ID))
	request(r, alice, "GET", path, nil, 404)
	request(r, alice, "GET", "/memories/"+linked.ID, nil, 404)
	request(disabled, alice, "POST", "/interview-generation-intents/"+stale.ID+"/confirm", types.CareerInterviewIntentConfirmWrite{ApproveConfirmed: true, IdempotencyKey: uuid.NewString()}, 404)
	for _, entry := range []struct{ table, column, id string }{{"career_interview_messages", "session_id", session.Session.ID}, {"career_interview_generation_outputs", "session_id", session.Session.ID}, {"career_memory_snapshots", "memory_id", linked.ID}} {
		require.Zero(t, count(entry.table, entry.column, entry.id))
	}
	request(r, alice, "GET", "/interviews/"+sourceSession, nil, 200) // memory source is not a dependent.

	// Unknown external delivery did not publish local text: erase context without
	// destroying unrelated session or resetting its irreversible sending slot.
	manual := memory(false)
	pending := create()
	unknownIntent := issue(pending.Session.ID, 1, "question", []types.CareerInterviewMemorySelection{{MemoryID: manual.ID, ExpectedRevision: manual.Revision}})
	unknownRun, unknownKey := confirm(unknownIntent)
	setWire(unknownIntent, question, true)
	sentBefore := *calls
	_ = worker.Run(context.Background(), unknownRun.ID)
	require.Equal(t, sentBefore+1, *calls)
	request(r, alice, "GET", "/interview-generations/"+unknownRun.ID, nil, 200)
	var slotBefore, slotAfter types.CareerInterviewGenerationSlot
	require.NoError(t, db.Where("session_id=?", pending.Session.ID).Take(&slotBefore).Error)
	require.True(t, slotBefore.UnresolvedDelivery)
	unknownPreview := preview(manual)
	require.Zero(t, unknownPreview.Counts.PublishedSessions)
	require.GreaterOrEqual(t, unknownPreview.Counts.UnknownRuns, 1)
	apply(unknownPreview)
	require.Zero(t, count("career_interview_intent_disclosures", "intent_id", unknownIntent.ID))
	require.Zero(t, count("career_interview_intent_memory_links", "intent_id", unknownIntent.ID))
	require.Zero(t, count("career_interview_run_memory_links", "run_id", unknownRun.ID))
	var erased int64
	require.NoError(t, db.Table("career_interview_generation_runs").Where("id=? AND context_erased_at IS NOT NULL AND payload_digest=? AND lease_token=''", unknownRun.ID, types.CareerMemoryContextErasedDigest).Count(&erased).Error)
	require.EqualValues(t, 1, erased)
	require.NoError(t, db.Where("session_id=?", pending.Session.ID).Take(&slotAfter).Error)
	require.Equal(t, slotBefore.HeadRunID, slotAfter.HeadRunID)
	require.Equal(t, slotBefore.Epoch, slotAfter.Epoch)
	require.True(t, slotAfter.UnresolvedDelivery)
	require.EqualValues(t, 1, count("career_interview_generation_runs", "id", unknownRun.ID))
	require.Zero(t, count("career_interview_messages", "session_id", pending.Session.ID))
	require.Zero(t, count("career_memory_snapshots", "memory_id", manual.ID))
	request(r, alice, "GET", "/interviews/"+pending.Session.ID, nil, 200)
	request(disabled, alice, "POST", "/interview-generation-intents/"+unknownIntent.ID+"/confirm", unknownKey, 404)
	request(r, alice, "GET", "/interview-generations/"+unknownRun.ID, nil, 404)
	var history struct {
		Items []types.CareerInterviewRunHistoryItem
	}
	decode(request(r, alice, "GET", "/interviews/"+pending.Session.ID+"/generation-history", nil, 200)["data"], &history)
	require.Len(t, history.Items, 1)
	require.Equal(t, "tombstone", history.Items[0].Kind)
	require.Nil(t, history.Items[0].Run)
	require.True(t, history.Items[0].Tombstone.DeliveryMayHaveOccurred)
	_ = worker.Run(context.Background(), unknownRun.ID)
	require.Equal(t, sentBefore+1, *calls, "erased unknown must never resend")
	next := issue(pending.Session.ID, 1, "question", nil)
	require.True(t, next.DeliveryWarning)
	require.Equal(t, sentBefore+1, *calls)
}

func integrationMemoryUsagePolicy(t *testing.T, db *gorm.DB) *types.CareerMemoryUsagePolicy {
	t.Helper()
	var now time.Time
	require.NoError(t, db.Raw("SELECT clock_timestamp()").Scan(&now).Error)
	return &types.CareerMemoryUsagePolicy{Purposes: []string{"interview_practice", "learning_plan", "career_coaching"}, UseUntil: now.UTC().Add(24 * time.Hour)}
}
