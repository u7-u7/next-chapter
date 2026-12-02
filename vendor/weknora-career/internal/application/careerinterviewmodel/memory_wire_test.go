package careerinterviewmodel

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/infrastructure/careerinterview"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/providers"
	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func memoryInputFixture() types.CareerInterviewInput {
	in := inputFixture()
	in.MemoryContext = &types.CareerInterviewMemoryContext{ProtocolVersion: types.CareerMemoryContextProtocolVersion, Selected: []types.CareerInterviewSelectedMemory{{MemoryID: "00000000-0000-4000-8000-000000000001", Revision: 2, Kind: types.MemoryKindPreference, Content: "希望练习追问，不代表能力事实", SourceEvidence: []types.CareerMemorySourceEvidence{}}}, Historical: []types.CareerInterviewHistoricalMemory{}}
	return in
}
func TestMemoryLegacyNilGoldenAndVersionBinding(t *testing.T) {
	in := inputFixture()
	raw, e := json.Marshal(in)
	require.NoError(t, e)
	require.Equal(t, `{"operation":"question","mode":"tech","session_revision":1,"expected_next_sequence":1,"sources":[{"id":"resume","kind":"resume","text":"参与Go项目，未独立负责"},{"id":"job","kind":"job","text":"需要Go经验"}],"transcript":[],"rubric_version":"interview-subjective-evidence-v1"}`, string(raw))
	legacy, e := PromptDigest(in.Mode, in.Operation)
	require.NoError(t, e)
	same, e := ProtocolDigest(in)
	require.NoError(t, e)
	require.Equal(t, legacy, same)
	in = memoryInputFixture()
	versioned, e := ProtocolDigest(in)
	require.NoError(t, e)
	require.NotEqual(t, legacy, versioned)
	p, e := careerinterview.Prepare(in)
	require.NoError(t, e)
	d, e := BuildDisclosure(p, time.Unix(1, 0).UTC())
	require.NoError(t, e)
	require.Len(t, d.Messages, 2)
	require.Equal(t, 1, strings.Count(d.Messages[1].Content, "\nUse this JSON schema: "))
	require.Contains(t, d.Messages[0].Content, "never memory labels")
	require.Equal(t, in, d.ModelInput)
	in.MemoryContext.Selected[0].Content = "changed"
	require.NotEqual(t, in, d.ModelInput)
	require.False(t, hashValid(types.CareerMemoryContextErasedDigest))
}

// Real native clients and request assemblers, intercepted before any socket opens.
// This verifies the actual system/user contents for every supported API protocol,
// not merely a mock Chat argument. No retries, assets or provider calls are used.
func TestMemoryFinalWireMatchesDisclosureAcrossNativeProtocols(t *testing.T) {
	before := modelruntime.SnapshotCurrent()
	t.Cleanup(func() { modelruntime.RestoreSnapshot(before) })
	oldClient := api.HTTPClient
	t.Cleanup(func() { api.HTTPClient = oldClient })
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	secutils.ResetSSRFWhitelistForTest()
	t.Cleanup(secutils.ResetSSRFWhitelistForTest)
	for _, contextCase := range []struct {
		name  string
		input func() types.CareerInterviewInput
	}{{"manual", memoryInputFixture}, {"recall", recallInputFixture}, {"usage-policy", usageInputFixture}, {"recall-usage-policy", recallUsageInputFixture}} {
		for _, protocol := range []api.API{api.APIOpenAICompletions, api.APIOpenAIResponses, api.APIAnthropicMessages, api.APIGoogleGenerativeAI} {
			t.Run(contextCase.name+"/"+string(protocol), func(t *testing.T) {
				modelruntime.Register(&providers.Definition{ID: "memory-native-fixture", Name: "Synthetic", API: protocol, Auth: providers.AuthBearer, DefaultAPIKey: "synthetic-only", ModelTypes: []types.ModelType{types.ModelTypeKnowledgeQA}})
				ctx, _, m, _, _, old := fixture(t)
				m.model.Parameters.Provider = "memory-native-fixture"
				p, e := careerinterview.Prepare(contextCase.input())
				require.NoError(t, e)
				d, e := BuildDisclosure(p, time.Unix(1, 0).UTC())
				require.NoError(t, e)
				b := old.binding
				b.ModelDigest, e = SnapshotDigest(m.model)
				require.NoError(t, e)
				b.ProtocolDigest, e = ProtocolDigest(p.ModelInput())
				require.NoError(t, e)
				b.PayloadDigest, e = PayloadDigest(p)
				require.NoError(t, e)
				fences, calls := 0, 0
				permit := TrustedPermit(old.scope, old.modelID, p, b, func(context.Context, Binding) error { fences++; return nil })
				require.True(t, permit.valid)
				output := `{"text":"具体职责是什么？","source_references":[{"source_id":"resume","start":0,"end":2,"quote":"参与"}],"answer_references":[]}`
				api.HTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					calls++
					require.Equal(t, 1, fences)
					require.True(t, api.IsPrivateModelCall(r.Context()))
					var body map[string]any
					require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
					require.Empty(t, body["tools"])
					require.NotEqual(t, true, body["stream"])
					var system, user string
					var response any
					switch protocol {
					case api.APIOpenAICompletions:
						msgs := body["messages"].([]any)
						require.Len(t, msgs, 2)
						system = msgs[0].(map[string]any)["content"].(string)
						user = msgs[1].(map[string]any)["content"].(string)
						require.Nil(t, body["response_format"])
						response = map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": output}, "finish_reason": "stop"}}}
					case api.APIOpenAIResponses:
						system = body["instructions"].(string)
						items := body["input"].([]any)
						require.Len(t, items, 1)
						content := items[0].(map[string]any)["content"]
						switch v := content.(type) {
						case string:
							user = v
						case []any:
							require.Len(t, v, 1)
							user = v[0].(map[string]any)["text"].(string)
						default:
							t.Fatalf("unexpected native input encoding")
						}
						response = map[string]any{"id": "synthetic-response", "status": "completed", "output": []any{map[string]any{"type": "message", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": output}}}}}
					case api.APIAnthropicMessages:
						switch v := body["system"].(type) {
						case string:
							system = v
						case []any:
							require.Len(t, v, 1)
							system = v[0].(map[string]any)["text"].(string)
						default:
							t.Fatalf("unexpected native system encoding")
						}
						msgs := body["messages"].([]any)
						require.Len(t, msgs, 1)
						content := msgs[0].(map[string]any)["content"]
						switch v := content.(type) {
						case string:
							user = v
						case []any:
							require.Len(t, v, 1)
							user = v[0].(map[string]any)["text"].(string)
						default:
							t.Fatalf("unexpected native content encoding")
						}
						response = map[string]any{"id": "synthetic-message", "type": "message", "role": "assistant", "content": []any{map[string]any{"type": "text", "text": output}}, "stop_reason": "end_turn"}
					case api.APIGoogleGenerativeAI:
						sys := body["systemInstruction"].(map[string]any)["parts"].([]any)
						require.Len(t, sys, 1)
						system = sys[0].(map[string]any)["text"].(string)
						contents := body["contents"].([]any)
						require.Len(t, contents, 1)
						parts := contents[0].(map[string]any)["parts"].([]any)
						require.Len(t, parts, 1)
						user = parts[0].(map[string]any)["text"].(string)
						response = map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"role": "model", "parts": []any{map[string]any{"text": output}}}, "finishReason": "STOP"}}}
					}
					require.Equal(t, d.Messages[0].Content, system)
					require.Equal(t, d.Messages[1].Content, user)
					require.Equal(t, 1, strings.Count(user, "\nUse this JSON schema: "))
					raw, e := json.Marshal(response)
					require.NoError(t, e)
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(bytes.NewReader(raw)), Request: r}, nil
				})}
				g := New(m, Config{Enabled: true, AllowedModelIDs: []string{"configured"}})
				result, e := g.Generate(ctx, "configured", p, permit)
				require.NoError(t, e)
				require.NotNil(t, result.Question)
				require.Equal(t, 1, calls)
				_, e = g.Generate(ctx, "configured", p, permit)
				require.Error(t, e)
				require.Equal(t, 1, calls)
			})
		}
	}
}
func TestMemoryContextCannotBecomeQuestionEvidence(t *testing.T) {
	in := memoryInputFixture()
	p, e := careerinterview.Prepare(in)
	require.NoError(t, e)
	raw, _ := json.Marshal(types.CareerInterviewQuestionOutput{Text: "问题", SourceReferences: []types.CareerInterviewSourceReference{{SourceID: in.MemoryContext.Selected[0].MemoryID, Start: 0, End: 2, Quote: "希望"}}, AnswerReferences: []types.CareerInterviewAnswerReference{}})
	_, e = p.ParseQuestion(raw)
	require.Error(t, e)
	in.Operation = types.CareerInterviewReviewOperation
	in.ExpectedNextSequence = 3
	in.Transcript = []types.CareerInterviewMessage{{ID: uuid.NewString(), Role: "assistant", Kind: "question", Sequence: 1, Text: "问题"}, {ID: uuid.NewString(), Role: "user", Kind: "skipped", Sequence: 2, Text: ""}}
	_, e = careerinterview.Prepare(in)
	require.Error(t, e)
	in.MemoryContext.Selected = nil
	in.MemoryContext.Historical = []types.CareerInterviewHistoricalMemory{{MemoryID: uuid.NewString(), PinnedRevision: 2, CurrentRevision: 3, CurrentStatus: types.CareerMemoryPending, Changed: true, PublishedRunIDs: []string{uuid.NewString()}, MessageIDs: []string{in.Transcript[0].ID}}}
	_, e = careerinterview.Prepare(in)
	require.NoError(t, e)
	in.MemoryContext.Historical[0].Changed = false
	_, e = careerinterview.Prepare(in)
	require.Error(t, e)
}

func TestMemoryNativeControlTokenTransformationFailsBeforeTransport(t *testing.T) {
	oldClient := api.HTTPClient
	t.Cleanup(func() { api.HTTPClient = oldClient })
	sends := 0
	api.HTTPClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		sends++
		t.Fatal("invalid disclosure must never reach transport")
		return nil, nil
	})}
	for _, token := range []string{"[INST]", "[/INST]"} {
		t.Run(token, func(t *testing.T) {
			ctx, _, models, _, _, old := fixture(t)
			in := memoryInputFixture()
			in.MemoryContext.Selected[0].Content = "原始文本 " + token + " 不可静默修改"
			p, e := careerinterview.Prepare(in)
			require.NoError(t, e)
			_, e = BuildDisclosure(p, time.Unix(1, 0).UTC())
			require.ErrorIs(t, e, InvalidInput)
			b := old.binding
			b.PayloadDigest, e = PayloadDigest(p)
			require.NoError(t, e)
			b.ProtocolDigest, e = ProtocolDigest(in)
			require.NoError(t, e)
			fences := 0
			permit := TrustedPermit(old.scope, old.modelID, p, b, func(context.Context, Binding) error { fences++; return nil })
			g := New(models, Config{Enabled: true, AllowedModelIDs: []string{"configured"}})
			_, e = g.Generate(ctx, "configured", p, permit)
			require.ErrorIs(t, e, InvalidInput)
			require.Zero(t, fences)
			require.Zero(t, sends)
			require.Equal(t, in, p.ModelInput())
		})
	}
}

func TestNativeCompleteReasonCompatibilityStillRejectsUnsafeTermination(t *testing.T) {
	for _, reason := range []string{"stop", "end_turn", "max_tokens", "length", "tool_use", "tool_calls", "refusal", "content_filter", "incomplete", "unknown", ""} {
		t.Run(reason, func(t *testing.T) {
			ctx, p, _, c, g, permit := fixture(t)
			original := c.fn
			c.fn = func(ctx context.Context, m []chat.Message, o *chat.ChatOptions) (*types.ChatResponse, error) {
				r, e := original(ctx, m, o)
				if r != nil {
					r.FinishReason = reason
				}
				return r, e
			}
			result, e := g.Generate(ctx, "configured", p, permit)
			if reason == "stop" || reason == "end_turn" {
				require.NoError(t, e)
				require.NotNil(t, result.Question)
			} else {
				require.ErrorIs(t, e, InvalidOutput)
				require.Nil(t, result)
			}
			require.Equal(t, 1, c.calls)
			_, e = g.Generate(ctx, "configured", p, permit)
			require.Error(t, e)
			require.Equal(t, 1, c.calls)
		})
	}
}
