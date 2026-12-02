package careeragentmodel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/infrastructure/careeragent"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerstructure"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/providers"
	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const toolAction = `{"action":"tool","tool":"career_search_private_sources","arguments":{"query":"合成","limit":1}}`
const finalAction = `{"action":"final","answer":{"status":"answered","claims":[{"text":"合成资料存在此片段。","citations":[{"candidate_id":"c1","start":0,"end":2,"quote":"合成"}]}]}}`

type modelStub struct {
	interfaces.ModelService
	value *types.Model
}

func (m *modelStub) GetModelByID(context.Context, string) (*types.Model, error) { return m.value, nil }

type baseChat = chat.Chat
type chatStub struct {
	baseChat
	calls atomic.Int32
	fn    func(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error)
}

func (c *chatStub) Chat(ctx context.Context, m []chat.Message, o *chat.ChatOptions) (*types.ChatResponse, error) {
	c.calls.Add(1)
	return c.fn(ctx, m, o)
}
func input(t *testing.T) *careeragent.Prepared {
	t.Helper()
	text := "合成😀é"
	sha := careerstructure.SHA256(text)
	p, e := careeragent.Prepare(careeragent.State{Question: "PRIVATE_SYNTHETIC_QUESTION", Sources: []careeragent.Source{{PolicyID: uuid.NewString(), Generation: 1, Runes: len([]rune(text)), Basis: types.CareerStructureBasis{DocumentID: uuid.NewString(), VersionID: uuid.NewString(), DocumentKind: "job", SourceSHA256: sha, TextSHA256: sha, SourceProvenance: "provided_job_text", SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion}}}, QueryIDs: []string{}, Observations: []careeragent.Observation{}})
	require.NoError(t, e)
	return p
}
func permitFor(t *testing.T, ctx context.Context, p *careeragent.Prepared, m *modelStub, fence ContinueSend) Permit {
	t.Helper()
	scope, e := types.CareerScopeFromContext(ctx)
	require.NoError(t, e)
	d, e := BuildDisclosure(p)
	require.NoError(t, e)
	md, e := careermodelsnapshot.Fingerprint(m.value)
	require.NoError(t, e)
	b := Binding{CareerAnswerBinding: types.CareerAnswerBinding{IntentID: uuid.NewString(), RunID: uuid.NewString(), LeaseToken: uuid.NewString(), PayloadDigest: d.PayloadDigest, EvidenceDigest: d.EvidenceDigest, ProtocolDigest: d.ProtocolDigest, ModelDigest: md, DeadlineAt: time.Now().Add(time.Minute)}, SessionID: uuid.NewString(), SessionRevision: 1, Step: p.ModelInput().Step}
	return TrustedPermit(scope, m.value.ID, p, b, fence)
}
func fixture(t *testing.T) (context.Context, *careeragent.Prepared, *modelStub, *chatStub, *Generator, Permit) {
	t.Helper()
	ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	p := input(t)
	m := &modelStub{value: &types.Model{ID: "allowed", TenantID: 11, Name: "gpt-4o", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive, Source: types.ModelSourceRemote, Parameters: types.ModelParameters{Provider: "openai", BaseURL: "http://127.0.0.1/v1", APIKey: "SYNTHETIC"}}}
	c := &chatStub{fn: func(ctx context.Context, msg []chat.Message, o *chat.ChatOptions) (*types.ChatResponse, error) {
		require.True(t, api.IsPrivateModelCall(ctx))
		d, e := BuildDisclosure(p)
		require.NoError(t, e)
		require.Equal(t, d.Messages, msg)
		require.Nil(t, o.Format)
		require.Empty(t, o.Tools)
		require.Equal(t, api.CacheRetentionNone, o.CacheRetention)
		return &types.ChatResponse{FinishReason: "stop", Content: toolAction}, nil
	}}
	g := New(m, Config{Enabled: true, AllowedModelIDs: []string{m.value.ID}})
	g.factory = func(*careermodelsnapshot.Snapshot, types.CareerScope, string) (chat.Chat, error) { return c, nil }
	permit := permitFor(t, ctx, p, m, func(context.Context, Binding) error { return nil })
	require.True(t, permit.valid)
	return ctx, p, m, c, g, permit
}
func TestResearchTurnSingleSendAndNoAutomaticContinuation(t *testing.T) {
	ctx, p, m, c, g, permit := fixture(t)
	checks := 0
	permit.fence = func(context.Context, Binding) error { checks++; return nil }
	r, e := g.Generate(ctx, m.value.ID, p, permit)
	require.NoError(t, e)
	require.Equal(t, toolAction, string(r.CopyRawOutput()))
	require.Equal(t, 2, checks)
	a, e := p.Parse(r.CopyRawOutput())
	require.NoError(t, e)
	require.Equal(t, careeragent.SearchTool, a.Tool)
	s := p.State().Sources[0]
	h := careeragent.Hit{Source: 1, Citation: types.CareerNativeIndexHit{PolicyID: s.PolicyID, Generation: 1, Source: s.Basis, Evidence: types.CareerStructureEvidence{Start: 0, End: 2, Quote: "合成", QuoteSHA256: careerstructure.SHA256("合成"), Locators: []types.SourceLocator{}}}}
	next, e := p.Advance(a, "success", []careeragent.Hit{h})
	require.NoError(t, e)
	require.EqualValues(t, 1, c.calls.Load(), "forming a tool observation must not send another model turn")
	_, e = g.Generate(ctx, m.value.ID, next, permit)
	require.Error(t, e)
	require.EqualValues(t, 1, c.calls.Load())
	fresh := permitFor(t, ctx, next, m, func(context.Context, Binding) error { return nil })
	c.fn = func(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
		return &types.ChatResponse{FinishReason: "stop", Content: finalAction}, nil
	}
	r, e = g.Generate(ctx, m.value.ID, next, fresh)
	require.NoError(t, e)
	end, e := next.Parse(r.CopyRawOutput())
	require.NoError(t, e)
	require.Len(t, end.Evidence, 1)
	require.NotNil(t, end.Answer)
	require.EqualValues(t, 2, c.calls.Load())
}
func TestResearchPermitSessionStepAndSourceFencesFailClosed(t *testing.T) {
	for _, kind := range []string{"disabled", "zero", "other-state", "scope", "expired", "step", "session", "revision", "model", "pre-fence", "post-fence", "payload", "source-digest", "protocol"} {
		t.Run(kind, func(t *testing.T) {
			ctx, p, m, c, g, permit := fixture(t)
			checks := 0
			switch kind {
			case "disabled":
				g.enabled = false
			case "zero":
				permit = Permit{}
			case "other-state":
				p = input(t)
			case "scope":
				ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "bob"})
			case "expired":
				permit.binding.DeadlineAt = time.Now().Add(-time.Second)
			case "step":
				permit.binding.Step++
			case "session":
				b := permit.binding
				b.SessionID = ""
				permit = TrustedPermit(permit.scope, m.value.ID, p, b, permit.fence)
			case "revision":
				b := permit.binding
				b.SessionRevision = 0
				permit = TrustedPermit(permit.scope, m.value.ID, p, b, permit.fence)
			case "model":
				m.value.CareerCredentialBinding = strings.Repeat("b", 64)
			case "pre-fence":
				permit.fence = func(context.Context, Binding) error { return errors.New("PRIVATE_DB") }
			case "post-fence":
				permit.fence = func(context.Context, Binding) error {
					checks++
					if checks == 2 {
						return errors.New("PRIVATE_REVOKED")
					}
					return nil
				}
			case "payload":
				permit.binding.PayloadDigest = strings.Repeat("f", 64)
			case "source-digest":
				permit.binding.EvidenceDigest = strings.Repeat("f", 64)
			case "protocol":
				permit.binding.ProtocolDigest = strings.Repeat("f", 64)
			}
			out, e := g.Generate(ctx, m.value.ID, p, permit)
			require.Nil(t, out)
			require.Error(t, e)
			require.NotContains(t, e.Error(), "PRIVATE_")
			if kind != "post-fence" {
				require.Zero(t, c.calls.Load())
			} else {
				require.EqualValues(t, 1, c.calls.Load())
			}
		})
	}
}
func TestResearchConcurrentCopiedPermitOneRequest(t *testing.T) {
	ctx, p, m, c, g, permit := fixture(t)
	var wg sync.WaitGroup
	var successes atomic.Int32
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if r, e := g.Generate(ctx, m.value.ID, p, permit); e == nil && r != nil {
				successes.Add(1)
			}
		}()
	}
	wg.Wait()
	require.EqualValues(t, 1, successes.Load())
	require.EqualValues(t, 1, c.calls.Load())
}

func TestResearchTurnErrorsNeverRetryLeakOrPublishLateOutput(t *testing.T) {
	for _, kind := range []string{"provider", "malformed", "wire-tool", "length", "nil", "timeout", "cancel", "credential-change"} {
		t.Run(kind, func(t *testing.T) {
			ctx, p, m, c, g, permit := fixture(t)
			c.fn = func(ctx context.Context, _ []chat.Message, _ *chat.ChatOptions) (*types.ChatResponse, error) {
				switch kind {
				case "provider":
					return nil, errors.New("PRIVATE_UPSTREAM_DIAGNOSTICS")
				case "malformed":
					return &types.ChatResponse{FinishReason: "stop", Content: "PRIVATE_MALFORMED_ACTION"}, nil
				case "wire-tool":
					return &types.ChatResponse{FinishReason: "tool_calls"}, nil
				case "length":
					return &types.ChatResponse{FinishReason: "length"}, nil
				case "nil":
					return nil, nil
				case "timeout":
					<-ctx.Done()
					return nil, ctx.Err()
				case "cancel":
					return nil, context.Canceled
				case "credential-change":
					m.value.CareerCredentialBinding = strings.Repeat("d", 64)
				}
				return &types.ChatResponse{FinishReason: "stop", Content: toolAction}, nil
			}
			if kind == "timeout" {
				g.timeout = 5 * time.Millisecond
			}
			r, e := g.Generate(ctx, m.value.ID, p, permit)
			require.Nil(t, r)
			require.Error(t, e)
			require.NotContains(t, e.Error(), "PRIVATE_")
			_, e = g.Generate(ctx, m.value.ID, p, permit)
			require.Error(t, e)
			require.EqualValues(t, 1, c.calls.Load())
		})
	}
}

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }
func TestResearchNativeProtocolsDiscloseExactTextAndNoWireToolsOrLogs(t *testing.T) {
	before := modelruntime.SnapshotCurrent()
	t.Cleanup(func() { modelruntime.RestoreSnapshot(before) })
	oldHTTP := api.HTTPClient
	t.Cleanup(func() { api.HTTPClient = oldHTTP })
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	secutils.ResetSSRFWhitelistForTest()
	t.Cleanup(secutils.ResetSSRFWhitelistForTest)
	var logs bytes.Buffer
	l := logger.GetLogger(context.Background()).Logger
	old := l.Out
	l.SetOutput(&logs)
	t.Cleanup(func() { l.SetOutput(old) })
	for _, protocol := range []api.API{api.APIOpenAICompletions, api.APIOpenAIResponses, api.APIAnthropicMessages, api.APIGoogleGenerativeAI} {
		t.Run(string(protocol), func(t *testing.T) {
			modelruntime.Register(&providers.Definition{ID: "research-controlled", Name: "Synthetic", API: protocol, Auth: providers.AuthBearer, ModelTypes: []types.ModelType{types.ModelTypeKnowledgeQA}})
			ctx, p, m, _, _, _ := fixture(t)
			m.value.Parameters.Provider = "research-controlled"
			g := New(m, Config{Enabled: true, AllowedModelIDs: []string{m.value.ID}})
			permit := permitFor(t, ctx, p, m, func(context.Context, Binding) error { return nil })
			calls := 0
			api.HTTPClient = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
				calls++
				require.True(t, api.IsPrivateModelCall(r.Context()))
				var req map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
				require.Nil(t, req["tools"])
				texts := []string{}
				var walk func(any)
				walk = func(v any) {
					switch v := v.(type) {
					case string:
						texts = append(texts, v)
					case map[string]any:
						for _, x := range v {
							walk(x)
						}
					case []any:
						for _, x := range v {
							walk(x)
						}
					}
				}
				walk(req)
				d, e := BuildDisclosure(p)
				require.NoError(t, e)
				for _, message := range d.Messages {
					count := 0
					for _, text := range texts {
						if text == message.Content {
							count++
						}
					}
					require.Equal(t, 1, count)
				}
				var body any
				switch protocol {
				case api.APIOpenAICompletions:
					body = map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": toolAction}, "finish_reason": "stop"}}}
				case api.APIOpenAIResponses:
					body = map[string]any{"status": "completed", "output": []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": toolAction}}}}}
				case api.APIAnthropicMessages:
					body = map[string]any{"type": "message", "content": []any{map[string]any{"type": "text", "text": toolAction}}, "stop_reason": "end_turn"}
				case api.APIGoogleGenerativeAI:
					body = map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"role": "model", "parts": []any{map[string]any{"text": toolAction}}}, "finishReason": "STOP"}}}
				}
				raw, _ := json.Marshal(body)
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(bytes.NewReader(raw)), Request: r}, nil
			})}
			out, e := g.Generate(ctx, m.value.ID, p, permit)
			require.NoError(t, e)
			require.Equal(t, toolAction, string(out.CopyRawOutput()))
			require.Equal(t, 1, calls)
		})
	}
	require.NotContains(t, logs.String(), "PRIVATE_SYNTHETIC")
	require.NotContains(t, logs.String(), "SYNTHETIC")
	require.NotContains(t, logs.String(), toolAction)
}
