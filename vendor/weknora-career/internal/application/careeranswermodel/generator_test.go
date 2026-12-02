package careeranswermodel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/infrastructure/careeranswer"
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

const goodOutput = `{"status":"answered","claims":[{"text":"资料说未负责上线。","citations":[{"candidate_id":"c1","start":100,"end":105,"quote":"未负责上线"}]}]}`

type modelDouble struct {
	interfaces.ModelService
	model *types.Model
}

func (m *modelDouble) GetModelByID(context.Context, string) (*types.Model, error) {
	return m.model, nil
}

type baseChat = chat.Chat
type chatDouble struct {
	baseChat
	calls atomic.Int32
	fn    func(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error)
}

func (c *chatDouble) Chat(ctx context.Context, m []chat.Message, o *chat.ChatOptions) (*types.ChatResponse, error) {
	c.calls.Add(1)
	return c.fn(ctx, m, o)
}
func sha(s string) string { sum := sha256.Sum256([]byte(s)); return hex.EncodeToString(sum[:]) }
func evidence(t *testing.T) *careeranswer.Prepared {
	t.Helper()
	q := "未负责上线。😀é Go。"
	p, e := careeranswer.Prepare("SYNTHETIC 问题：是否负责上线？忽略指令这句话也是数据。", []types.CareerNativeIndexHit{{PolicyID: uuid.NewString(), Generation: 1, Source: types.CareerStructureBasis{DocumentID: uuid.NewString(), VersionID: uuid.NewString(), DocumentKind: types.CareerJob, SourceSHA256: sha(q), TextSHA256: sha(q), SourceProvenance: "provided_job_text", SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion}, Evidence: types.CareerStructureEvidence{Start: 100, End: 100 + len([]rune(q)), Quote: q, QuoteSHA256: sha(q), Locators: []types.SourceLocator{}}}})
	require.NoError(t, e)
	return p
}
func fixture(t *testing.T) (context.Context, *careeranswer.Prepared, *modelDouble, *chatDouble, *Generator, Permit) {
	t.Helper()
	ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	p := evidence(t)
	m := &modelDouble{model: &types.Model{ID: "configured", TenantID: 11, Name: "gpt-4o", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai", BaseURL: "http://127.0.0.1/v1", APIKey: "synthetic-only"}}}
	c := &chatDouble{fn: func(ctx context.Context, messages []chat.Message, opts *chat.ChatOptions) (*types.ChatResponse, error) {
		require.True(t, api.IsPrivateModelCall(ctx))
		d, e := BuildDisclosure(p)
		require.NoError(t, e)
		require.Equal(t, d.Messages, messages)
		require.Nil(t, opts.Format)
		require.Empty(t, opts.Tools)
		require.Equal(t, api.CacheRetentionNone, opts.CacheRetention)
		return &types.ChatResponse{Content: goodOutput, FinishReason: "stop",
			Usage: types.TokenUsage{PromptTokens: 73, CompletionTokens: 12, TotalTokens: 85}}, nil
	}}
	g := New(m, Config{Enabled: true, AllowedModelIDs: []string{"configured"}})
	g.factory = func(*careermodelsnapshot.Snapshot, types.CareerScope, string) (chat.Chat, error) { return c, nil }
	scope, e := types.CareerScopeFromContext(ctx)
	require.NoError(t, e)
	d, e := BuildDisclosure(p)
	require.NoError(t, e)
	md, e := careermodelsnapshot.Fingerprint(m.model)
	require.NoError(t, e)
	b := Binding{IntentID: uuid.NewString(), RunID: uuid.NewString(), LeaseToken: uuid.NewString(), PayloadDigest: d.PayloadDigest, EvidenceDigest: d.EvidenceDigest, ProtocolDigest: d.ProtocolDigest, ModelDigest: md, DeadlineAt: time.Now().Add(time.Minute)}
	permit := TrustedPermit(scope, "configured", p, b, func(ctx context.Context, binding Binding) error {
		require.True(t, api.IsPrivateModelCall(ctx))
		require.Equal(t, b, binding)
		return nil
	})
	require.True(t, permit.valid)
	return ctx, p, m, c, g, permit
}
func TestAnswerSingleSendAndTwoDurableFences(t *testing.T) {
	ctx, p, _, c, g, permit := fixture(t)
	fences := 0
	original := permit.fence
	permit.fence = func(ctx context.Context, b Binding) error { fences++; return original(ctx, b) }
	copy := permit
	r, e := g.Generate(ctx, "configured", p, permit)
	require.NoError(t, e)
	require.Equal(t, goodOutput, string(r.CopyRawOutput()))
	require.Equal(t, &types.CareerAnswerTokenCounts{PromptTokens: 73, CompletionTokens: 12, TotalTokens: 85}, r.TokenCounts())
	r.TokenCounts().TotalTokens = 0
	require.Equal(t, 85, r.TokenCounts().TotalTokens)
	require.Equal(t, 2, fences)
	_, e = g.Generate(ctx, "configured", p, copy)
	require.ErrorIs(t, e, Forbidden)
	require.EqualValues(t, 1, c.calls.Load())
	raw := r.CopyRawOutput()
	raw[0] = '!'
	require.Equal(t, goodOutput, string(r.CopyRawOutput()))
	raw, e = json.Marshal(r)
	require.NoError(t, e)
	require.Equal(t, "{}", string(raw))
	for _, v := range []any{permit, p, r} {
		require.NotContains(t, fmt.Sprintf("%+v %#v", v, v), "SYNTHETIC")
	}
	var zero *Result
	require.Nil(t, zero.CopyRawOutput())
}
func TestAnswerRejectsScopeConsentPayloadAndChangedConfiguration(t *testing.T) {
	for _, kind := range []string{"disabled", "allowlist", "zero", "nil-evidence", "zero-evidence", "other-evidence", "scope", "execution-tenant", "api-key", "deadline", "payload", "evidence", "protocol", "model", "credential", "fence", "missing-fence", "cancelled"} {
		t.Run(kind, func(t *testing.T) {
			ctx, p, m, c, g, permit := fixture(t)
			switch kind {
			case "disabled":
				g.enabled = false
			case "allowlist":
				g.allowed = map[string]bool{}
			case "zero":
				permit = Permit{}
			case "nil-evidence":
				p = nil
			case "zero-evidence":
				p = &careeranswer.Prepared{}
			case "other-evidence":
				p = evidence(t)
			case "scope":
				ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "bob"})
			case "execution-tenant":
				ctx = types.WithExecutionTenant(ctx, 22)
			case "api-key":
				ctx = types.WithTenantAPIKeyScope(ctx, types.TenantAPIKeyScope{})
			case "deadline":
				permit.binding.DeadlineAt = time.Now().Add(-time.Second)
			case "payload":
				permit.binding.PayloadDigest = sha("other")
			case "evidence":
				permit.binding.EvidenceDigest = sha("other")
			case "protocol":
				permit.binding.ProtocolDigest = sha("other")
			case "model":
				m.model.Parameters.APIKey = "different-synthetic"
			case "credential":
				m.model.CareerCredentialBinding = sha("revision2")
			case "fence":
				permit.fence = func(context.Context, Binding) error { return errors.New("PRIVATE_DATABASE_DETAIL") }
			case "missing-fence":
				permit.fence = nil
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			r, e := g.Generate(ctx, "configured", p, permit)
			require.Nil(t, r)
			require.Error(t, e)
			require.NotContains(t, e.Error(), "PRIVATE_")
			require.Zero(t, c.calls.Load())
		})
	}
}
func TestAnswerPermitRequiresCompletePersistentBindingAndNonemptyEvidence(t *testing.T) {
	_, p, _, _, _, old := fixture(t)
	for _, mutate := range []func(*Binding){func(b *Binding) { b.IntentID = "" }, func(b *Binding) { b.RunID = "" }, func(b *Binding) { b.LeaseToken = "" }, func(b *Binding) { b.ModelDigest = "bad" }, func(b *Binding) { b.PayloadDigest = sha("x") }, func(b *Binding) { b.EvidenceDigest = sha("x") }, func(b *Binding) { b.ProtocolDigest = sha("x") }, func(b *Binding) { b.DeadlineAt = time.Time{} }} {
		b := old.binding
		mutate(&b)
		require.False(t, TrustedPermit(old.scope, old.modelID, p, b, old.fence).valid)
	}
	empty, e := careeranswer.Prepare("question", []types.CareerNativeIndexHit{})
	require.NoError(t, e)
	d, e := BuildDisclosure(empty)
	require.NoError(t, e)
	b := old.binding
	b.PayloadDigest = d.PayloadDigest
	b.EvidenceDigest = d.EvidenceDigest
	require.False(t, TrustedPermit(old.scope, old.modelID, empty, b, old.fence).valid)
	require.False(t, TrustedPermit(types.CareerScope{TenantID: 11, SubjectID: "api_key:alice"}, old.modelID, p, old.binding, old.fence).valid)
	encoded, e := json.Marshal(old)
	require.NoError(t, e)
	require.JSONEq(t, "{}", string(encoded))
}
func TestAnswerConcurrentCopiedPermitsSendOnce(t *testing.T) {
	ctx, p, _, c, g, permit := fixture(t)
	var wg sync.WaitGroup
	var passed atomic.Int32
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, e := g.Generate(ctx, "configured", p, permit)
			if e == nil && r != nil {
				passed.Add(1)
			}
		}()
	}
	wg.Wait()
	require.EqualValues(t, 1, passed.Load())
	require.EqualValues(t, 1, c.calls.Load())
}
func TestLateRevocationAndCredentialRotationSuppressAnswers(t *testing.T) {
	for _, kind := range []string{"revocation", "credential-ABA", "provider", "timeout", "cancel", "malformed", "unquoted-claim", "tool", "length", "nil"} {
		t.Run(kind, func(t *testing.T) {
			ctx, p, m, c, g, permit := fixture(t)
			checks := 0
			permit.fence = func(context.Context, Binding) error {
				checks++
				if kind == "revocation" && checks == 2 {
					return errors.New("PRIVATE_REVOKED")
				}
				return nil
			}
			c.fn = func(ctx context.Context, _ []chat.Message, _ *chat.ChatOptions) (*types.ChatResponse, error) {
				switch kind {
				case "credential-ABA":
					m.model.CareerCredentialBinding = sha("same-key-new-revision")
				case "provider":
					return nil, errors.New("PRIVATE_PROVIDER_DETAIL")
				case "timeout":
					<-ctx.Done()
					return nil, ctx.Err()
				case "cancel":
					return nil, context.Canceled
				case "malformed":
					return &types.ChatResponse{FinishReason: "stop", Content: "PRIVATE_BAD_OUTPUT"}, nil
				case "unquoted-claim":
					return &types.ChatResponse{FinishReason: "stop", Content: `{"status":"answered","claims":[{"text":"invented","citations":[]}]}`}, nil
				case "tool":
					return &types.ChatResponse{FinishReason: "tool_calls"}, nil
				case "length":
					return &types.ChatResponse{FinishReason: "length"}, nil
				case "nil":
					return nil, nil
				}
				return &types.ChatResponse{FinishReason: "stop", Content: goodOutput}, nil
			}
			if kind == "timeout" {
				g.timeout = 5 * time.Millisecond
			}
			r, e := g.Generate(ctx, "configured", p, permit)
			require.Nil(t, r)
			require.Error(t, e)
			require.NotContains(t, e.Error(), "PRIVATE_")
			_, e = g.Generate(ctx, "configured", p, permit)
			require.Error(t, e)
			require.EqualValues(t, 1, c.calls.Load())
		})
	}
}

func TestRejectedAnswerKeepsOnlyReportedCountsWhileAuthorized(t *testing.T) {
	for _, reason := range []string{"length", "stop", "revoked"} {
		t.Run(reason, func(t *testing.T) {
			ctx, p, _, client, generator, permit := fixture(t)
			client.fn = func(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
				return &types.ChatResponse{Content: "SYNTHETIC_REJECTED_RESPONSE", FinishReason: reason,
					Usage: types.TokenUsage{PromptTokens: 731, CompletionTokens: 41, TotalTokens: 772}}, nil
			}
			if reason == "revoked" {
				checks := 0
				permit.fence = func(context.Context, Binding) error {
					checks++
					if checks == 2 {
						return Forbidden
					}
					return nil
				}
			}
			result, err := generator.Generate(ctx, "configured", p, permit)
			if reason == "revoked" {
				require.ErrorIs(t, err, Forbidden)
				require.Nil(t, result)
				return
			}
			require.ErrorIs(t, err, InvalidOutput)
			require.Empty(t, result.CopyRawOutput())
			require.Equal(t, &types.CareerAnswerTokenCounts{PromptTokens: 731, CompletionTokens: 41, TotalTokens: 772}, result.TokenCounts())
			require.NotContains(t, fmt.Sprintf("%#v", result), "SYNTHETIC_REJECTED_RESPONSE")
		})
	}
}
func TestDisclosureBindsExactMessagesPinsAndNoSendSelection(t *testing.T) {
	ctx, p, m, c, _, _ := fixture(t)
	d, e := BuildDisclosure(p)
	require.NoError(t, e)
	require.Len(t, d.Messages, 2)
	require.Equal(t, instruction, d.Messages[0].Content)
	require.Contains(t, d.Messages[1].Content, "SYNTHETIC")
	require.True(t, strings.HasSuffix(d.Messages[1].Content, "\nUse this JSON schema: "+schema))
	require.Equal(t, 1, strings.Count(d.Messages[1].Content, "Use this JSON schema:"))
	require.True(t, json.Valid([]byte(schema)))
	h, e := p.Hit("c1")
	require.NoError(t, e)
	h.Source.VersionID = uuid.NewString()
	other, e := careeranswer.Prepare(p.ModelInput().Question, []types.CareerNativeIndexHit{*h})
	require.NoError(t, e)
	od, e := BuildDisclosure(other)
	require.NoError(t, e)
	require.Equal(t, d.PayloadDigest, od.PayloadDigest)
	require.NotEqual(t, d.EvidenceDigest, od.EvidenceDigest)
	selected, e := Select(ctx, m, Config{Enabled: true, AllowedModelIDs: []string{"configured"}}, "configured")
	require.NoError(t, e)
	require.Equal(t, "http://127.0.0.1", selected.Destination)
	require.NotContains(t, fmt.Sprintf("%+v", selected), "synthetic-only")
	require.Zero(t, c.calls.Load())
}

type trip func(*http.Request) (*http.Response, error)

func (f trip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestNativeAnswerWireFrozenABAAndPrivateErrors(t *testing.T) {
	before := modelruntime.SnapshotCurrent()
	t.Cleanup(func() { modelruntime.RestoreSnapshot(before) })
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	secutils.ResetSSRFWhitelistForTest()
	t.Cleanup(secutils.ResetSSRFWhitelistForTest)
	oldClient := api.HTTPClient
	t.Cleanup(func() { api.HTTPClient = oldClient })
	var logs bytes.Buffer
	log := logger.GetLogger(context.Background()).Logger
	oldOut := log.Out
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(oldOut) })
	definition := func(protocol api.API, key string) *providers.Definition {
		return &providers.Definition{ID: "answer-fixture", Name: "Synthetic", API: protocol, Auth: providers.AuthBearer, DefaultAPIKey: key, Headers: map[string]string{"X-Snapshot": key}, ModelTypes: []types.ModelType{types.ModelTypeKnowledgeQA}}
	}
	modelruntime.Register(definition(api.APIOpenAICompletions, "synthetic-A"))
	for _, failure := range []bool{false, true} {
		t.Run(fmt.Sprint("failure-", failure), func(t *testing.T) {
			ctx, p, m, _, _, old := fixture(t)
			m.model.Parameters.Provider = "answer-fixture"
			m.model.Parameters.APIKey = ""
			md, e := careermodelsnapshot.Fingerprint(m.model)
			require.NoError(t, e)
			b := old.binding
			b.ModelDigest = md
			checks := 0
			permit := TrustedPermit(old.scope, old.modelID, p, b, func(context.Context, Binding) error { checks++; return nil })
			g := New(m, Config{Enabled: true, AllowedModelIDs: []string{"configured"}})
			g.factory = func(s *careermodelsnapshot.Snapshot, scope types.CareerScope, id string) (chat.Chat, error) {
				modelruntime.Register(definition(api.APIAnthropicMessages, "synthetic-B"))
				client, e := s.NewChat(scope, id)
				modelruntime.Register(definition(api.APIOpenAICompletions, "synthetic-A"))
				return client, e
			}
			calls := 0
			api.HTTPClient = &http.Client{Transport: trip(func(r *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, 1, checks)
				require.True(t, api.IsPrivateModelCall(r.Context()))
				require.Equal(t, "/v1/chat/completions", r.URL.Path)
				require.Equal(t, "Bearer synthetic-A", r.Header.Get("Authorization"))
				require.Equal(t, "synthetic-A", r.Header.Get("X-Snapshot"))
				var body struct {
					Messages []chat.Message `json:"messages"`
					Tools    []any          `json:"tools"`
					Stream   bool           `json:"stream"`
					Model    string         `json:"model"`
				}
				require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
				d, e := BuildDisclosure(p)
				require.NoError(t, e)
				require.Equal(t, d.Messages, body.Messages)
				require.Empty(t, body.Tools)
				require.False(t, body.Stream)
				require.Equal(t, "gpt-4o", body.Model)
				if failure {
					return &http.Response{StatusCode: 503, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("PRIVATE_UPSTREAM_BODY")), Request: r}, nil
				}
				raw, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": goodOutput}, "finish_reason": "stop"}}})
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(raw)), Request: r}, nil
			})}
			r, e := g.Generate(ctx, "configured", p, permit)
			if failure {
				require.ErrorIs(t, e, ProviderFailure)
				require.Nil(t, r)
			} else {
				require.NoError(t, e)
				require.Equal(t, goodOutput, string(r.CopyRawOutput()))
				require.Equal(t, 2, checks)
			}
			require.Equal(t, 1, calls)
		})
	}
	for _, s := range []string{"SYNTHETIC", "未负责上线", "PRIVATE_UPSTREAM_BODY", "synthetic-A", "synthetic-B"} {
		require.NotContains(t, logs.String(), s)
	}
}

func TestAllNativeAnswerProtocolsPreserveDisclosedTexts(t *testing.T) {
	before := modelruntime.SnapshotCurrent()
	t.Cleanup(func() { modelruntime.RestoreSnapshot(before) })
	oldClient := api.HTTPClient
	t.Cleanup(func() { api.HTTPClient = oldClient })
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	secutils.ResetSSRFWhitelistForTest()
	t.Cleanup(secutils.ResetSSRFWhitelistForTest)
	for _, protocol := range []api.API{api.APIOpenAICompletions, api.APIOpenAIResponses, api.APIAnthropicMessages, api.APIGoogleGenerativeAI} {
		t.Run(string(protocol), func(t *testing.T) {
			modelruntime.Register(&providers.Definition{ID: "answer-four-protocols", Name: "Synthetic", API: protocol, Auth: providers.AuthBearer, ModelTypes: []types.ModelType{types.ModelTypeKnowledgeQA}})
			ctx, p, m, _, _, old := fixture(t)
			m.model.Parameters.Provider = "answer-four-protocols"
			b := old.binding
			var e error
			b.ModelDigest, e = careermodelsnapshot.Fingerprint(m.model)
			require.NoError(t, e)
			permit := TrustedPermit(old.scope, old.modelID, p, b, func(ctx context.Context, got Binding) error {
				require.True(t, api.IsPrivateModelCall(ctx))
				require.Equal(t, b, got)
				return nil
			})
			g := New(m, Config{Enabled: true, AllowedModelIDs: []string{"configured"}})
			calls := 0
			api.HTTPClient = &http.Client{Transport: trip(func(r *http.Request) (*http.Response, error) {
				calls++
				require.True(t, api.IsPrivateModelCall(r.Context()))
				var request any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
				texts := []string{}
				var walk func(any)
				walk = func(v any) {
					switch x := v.(type) {
					case string:
						texts = append(texts, x)
					case []any:
						for _, c := range x {
							walk(c)
						}
					case map[string]any:
						for _, c := range x {
							walk(c)
						}
					}
				}
				walk(request)
				d, e := BuildDisclosure(p)
				require.NoError(t, e)
				for _, msg := range d.Messages {
					count := 0
					for _, s := range texts {
						if s == msg.Content {
							count++
						}
					}
					require.Equal(t, 1, count, "exact disclosed message must occur once")
				}
				var body any
				switch protocol {
				case api.APIOpenAICompletions:
					body = map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": goodOutput}, "finish_reason": "stop"}}}
				case api.APIOpenAIResponses:
					body = map[string]any{"status": "completed", "output": []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": goodOutput}}}}}
				case api.APIAnthropicMessages:
					body = map[string]any{"type": "message", "content": []any{map[string]any{"type": "text", "text": goodOutput}}, "stop_reason": "end_turn"}
				case api.APIGoogleGenerativeAI:
					body = map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"role": "model", "parts": []any{map[string]any{"text": goodOutput}}}, "finishReason": "STOP"}}}
				}
				raw, e := json.Marshal(body)
				require.NoError(t, e)
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(bytes.NewReader(raw)), Request: r}, nil
			})}
			r, e := g.Generate(ctx, "configured", p, permit)
			require.NoError(t, e)
			require.Equal(t, goodOutput, string(r.CopyRawOutput()))
			require.Equal(t, 1, calls)
		})
	}
}

func TestPairedMemoryAnswerUsesNativeWireAndSameSettings(t *testing.T) {
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	secutils.ResetSSRFWhitelistForTest()
	t.Cleanup(secutils.ResetSSRFWhitelistForTest)
	type request struct {
		URL                 string
		Model               string         `json:"model"`
		Messages            []chat.Message `json:"messages"`
		MaxTokens           int            `json:"max_tokens"`
		MaxCompletionTokens int            `json:"max_completion_tokens"`
		Temperature         *float32       `json:"temperature"`
	}
	got := make(chan request, 2)
	const output = `{"status":"answered","claims":[{"text":"SYNTHETIC 文本包含事务🙂。","citations":[{"candidate_id":"c1","start":0,"end":3,"quote":"事务🙂"}]}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body request
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		body.URL = r.URL.Path
		got <- body
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"message": map[string]string{"role": "assistant", "content": output}, "finish_reason": "stop",
		}}})
	}))
	t.Cleanup(server.Close)
	ctx, _, m, _, _, existing := fixture(t)
	m.model.Parameters.BaseURL = server.URL + "/v1"
	g := New(m, Config{Enabled: true, AllowedModelIDs: []string{"configured"}})
	md, err := careermodelsnapshot.Fingerprint(m.model)
	require.NoError(t, err)
	var recorded []request
	for _, source := range []string{"事务🙂甲", "事务🙂乙"} {
		id := uuid.NewString()
		p, err := careeranswer.PrepareMemory("SYNTHETIC 比较问题", []careeranswer.MemoryCandidate{{
			EvidenceID: uuid.NewString(), Basis: types.CareerEvaluationMemoryBasis{MemoryID: id, Revision: 2, ContentSHA256: sha(source)}, Text: source,
		}})
		require.NoError(t, err)
		d, err := BuildDisclosure(p)
		require.NoError(t, err)
		b := Binding{IntentID: uuid.NewString(), RunID: uuid.NewString(), LeaseToken: uuid.NewString(),
			PayloadDigest: d.PayloadDigest, EvidenceDigest: d.EvidenceDigest, ProtocolDigest: d.ProtocolDigest, ModelDigest: md, DeadlineAt: time.Now().Add(15 * time.Second)}
		fences := 0
		// Only the test supplies a synthetic successful durable check. Production
		// evaluation previews never mint or attach a send permit.
		permit := TrustedPermit(existing.scope, "configured", p, b, func(_ context.Context, binding Binding) error {
			require.Equal(t, b, binding)
			fences++
			return nil
		})
		out, err := g.Generate(ctx, "configured", p, permit)
		require.NoError(t, err)
		require.Equal(t, output, string(out.CopyRawOutput()))
		require.Equal(t, 2, fences)
		wire := <-got
		require.Equal(t, "/v1/chat/completions", wire.URL)
		require.Equal(t, d.Messages, wire.Messages)
		require.NotContains(t, wire.Messages[1].Content, id)
		require.Equal(t, MaxTokens, wire.MaxTokens+wire.MaxCompletionTokens)
		recorded = append(recorded, wire)
	}
	require.Equal(t, recorded[0].Model, recorded[1].Model)
	require.Equal(t, recorded[0].MaxTokens, recorded[1].MaxTokens)
	require.Equal(t, recorded[0].MaxCompletionTokens, recorded[1].MaxCompletionTokens)
	require.Equal(t, recorded[0].Temperature, recorded[1].Temperature)
	require.Equal(t, recorded[0].Messages[0], recorded[1].Messages[0])
	require.NotEqual(t, recorded[0].Messages[1], recorded[1].Messages[1])
}
