package careerinterviewmodel

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/infrastructure/careerinterview"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func recallInputFixture() types.CareerInterviewInput {
	in := memoryInputFixture()
	in.MemoryContext.Selected[0].Recall = &types.CareerInterviewRecallContext{QueryID: "00000000-0000-4000-8000-000000000002", ProjectionID: "00000000-0000-4000-8000-000000000003", Purpose: "interview_practice", UseUntil: time.Unix(1800000000, 0).UTC()}
	return in
}
func TestRecallWirePreservesManualGoldenAndHasDistinctProtocol(t *testing.T) {
	manual := memoryInputFixture()
	raw, e := json.Marshal(manual)
	require.NoError(t, e)
	require.Equal(t, `{"memory_context":{"protocol_version":"career-interview-memory-context/v1","selected":[{"memory_id":"00000000-0000-4000-8000-000000000001","revision":2,"kind":"preference","content":"希望练习追问，不代表能力事实","source_evidence":[]}],"historical":[]},"operation":"question","mode":"tech","session_revision":1,"expected_next_sequence":1,"sources":[{"id":"resume","kind":"resume","text":"参与Go项目，未独立负责"},{"id":"job","kind":"job","text":"需要Go经验"}],"transcript":[],"rubric_version":"interview-subjective-evidence-v1"}`, string(raw))
	oldProtocol, e := ProtocolDigest(manual)
	require.NoError(t, e)
	require.Equal(t, "8c8f44051f283b401e9df4de90402b0d14a61a7d66a5c96926a5299e3f054674", oldProtocol)
	p, e := careerinterview.Prepare(manual)
	require.NoError(t, e)
	old, e := BuildDisclosure(p, time.Unix(1, 0).UTC())
	require.NoError(t, e)
	recalled := recallInputFixture()
	versioned, e := ProtocolDigest(recalled)
	require.NoError(t, e)
	require.NotEqual(t, oldProtocol, versioned)
	p, e = careerinterview.Prepare(recalled)
	require.NoError(t, e)
	d, e := BuildDisclosure(p, time.Unix(1, 0).UTC())
	require.NoError(t, e)
	require.Contains(t, d.Messages[0].Content, "Recall query_id, projection_id, purpose and use_until")
	require.NotContains(t, old.Messages[0].Content, "Recall query_id")
	require.Contains(t, d.Messages[1].Content, `"query_id":"00000000-0000-4000-8000-000000000002"`)
	require.Contains(t, d.Messages[1].Content, `"projection_id":"00000000-0000-4000-8000-000000000003"`)
	require.NotContains(t, d.Messages[1].Content, `"query":`)
	require.NotContains(t, d.Messages[1].Content, `"query_text":`)
	// Values bind the payload, while protocol identity binds the exact static wire.
	originalPayload, e := PayloadDigest(p)
	require.NoError(t, e)
	recalled.MemoryContext.Selected[0].Recall.UseUntil = recalled.MemoryContext.Selected[0].Recall.UseUntil.Add(time.Second)
	changed, e := careerinterview.Prepare(recalled)
	require.NoError(t, e)
	changedPayload, e := PayloadDigest(changed)
	require.NoError(t, e)
	require.NotEqual(t, originalPayload, changedPayload)
	sameProtocol, e := ProtocolDigest(recalled)
	require.NoError(t, e)
	require.Equal(t, versioned, sameProtocol)
	// Historical-only recall also requires the new protocol fingerprint.
	in := memoryInputFixture()
	m := in.MemoryContext.Selected[0]
	in.MemoryContext.Selected = nil
	in.MemoryContext.Historical = []types.CareerInterviewHistoricalMemory{{MemoryID: m.MemoryID, PinnedRevision: 2, CurrentRevision: 2, CurrentStatus: types.CareerMemoryConfirmed, SourceEvidence: []types.CareerMemorySourceEvidence{}, PublishedRunIDs: []string{uuid.NewString()}, MessageIDs: []string{}, RecallGrants: []types.CareerInterviewRecallContext{*recallInputFixture().MemoryContext.Selected[0].Recall}}}
	historicalProtocol, e := ProtocolDigest(in)
	require.NoError(t, e)
	require.Equal(t, versioned, historicalProtocol)
}
func TestRecallWireRejectsInvalidGrantBeforeFingerprint(t *testing.T) {
	for _, change := range []func(*types.CareerInterviewRecallContext){func(v *types.CareerInterviewRecallContext) { v.QueryID = "bad" }, func(v *types.CareerInterviewRecallContext) { v.ProjectionID = "bad" }, func(v *types.CareerInterviewRecallContext) { v.Purpose = "career_coaching" }, func(v *types.CareerInterviewRecallContext) { v.UseUntil = time.Time{} }} {
		in := recallInputFixture()
		change(in.MemoryContext.Selected[0].Recall)
		_, e := ProtocolDigest(in)
		require.ErrorIs(t, e, InvalidInput)
		_, e = careerinterview.Prepare(in)
		require.Error(t, e)
	}
}
func TestRecallGrantIdentifiersCannotBecomeEvidence(t *testing.T) {
	in := recallInputFixture()
	p, e := careerinterview.Prepare(in)
	require.NoError(t, e)
	grant := in.MemoryContext.Selected[0].Recall
	for _, id := range []string{grant.QueryID, grant.ProjectionID} {
		raw, e := json.Marshal(types.CareerInterviewQuestionOutput{Text: "问题", SourceReferences: []types.CareerInterviewSourceReference{{SourceID: id, Start: 0, End: 2, Quote: "希望"}}, AnswerReferences: []types.CareerInterviewAnswerReference{}})
		require.NoError(t, e)
		_, e = p.ParseQuestion(raw)
		require.Error(t, e)
	}
	in.Transcript = []types.CareerInterviewMessage{{ID: uuid.NewString(), Sequence: 1, Role: "assistant", Kind: "question", Text: "问题"}, {ID: uuid.NewString(), Sequence: 2, Role: "user", Kind: "answer", Text: "真实回答"}}
	in.ExpectedNextSequence = 3
	in.Operation = "followup"
	p, e = careerinterview.Prepare(in)
	require.NoError(t, e)
	for _, id := range []string{grant.QueryID, grant.ProjectionID} {
		raw, e := json.Marshal(types.CareerInterviewQuestionOutput{Text: "问题", SourceReferences: []types.CareerInterviewSourceReference{}, AnswerReferences: []types.CareerInterviewAnswerReference{{AnswerID: id, Start: 0, End: 2, Quote: "真实"}}})
		require.NoError(t, e)
		_, e = p.ParseQuestion(raw)
		require.Error(t, e)
	}
}
