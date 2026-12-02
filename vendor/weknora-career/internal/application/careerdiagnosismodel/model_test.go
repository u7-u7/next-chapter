package careerdiagnosismodel

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerdiagnosis"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/providers"
	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

type modelsDouble struct {
	interfaces.ModelService
	model *types.Model
}

func (m *modelsDouble) GetModelByID(ctx context.Context, id string) (*types.Model, error) {
	if !api.IsPrivateModelCall(ctx) {
		panic("unmarked private lookup")
	}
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
func fixture(t *testing.T) (context.Context, *types.CareerDiagnosisSource, *types.CareerDiagnosisInput, *modelsDouble, Config) {
	t.Helper()
	text := "SYNTHETIC😀é职责 200项以外仍有原文"
	run, parser := uuid.NewString(), "career-private-docreader/v2"
	basis := types.CareerStructureBasis{DocumentID: uuid.NewString(), VersionID: uuid.NewString(), DocumentKind: types.CareerResume, SourceSHA256: careerdiagnosis.Digest("synthetic-file"), TextSHA256: careerdiagnosis.Digest(text), SourceProvenance: "extracted_resume", ExtractionRunID: &run, ParserVersion: &parser, SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion}
	source := &types.CareerDiagnosisSource{Original: &types.CareerStructureSource{Basis: basis, Text: text, Blocks: []types.SourceBlock{}}}
	input := &types.CareerDiagnosisInput{Protocol: types.CareerDiagnosisProtocol, CallID: uuid.NewString(), Kind: "leaf", Channel: "original", Basis: basis, Core: &types.CareerDiagnosisRange{Start: 0, End: utf8.RuneCountInString(text)}, Text: text, Children: []types.CareerDiagnosisChild{}}
	model := &types.Model{ID: "configured", TenantID: 11, Name: "SYNTHETIC diagnosis", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai", BaseURL: "https://127.0.0.1/v1", APIKey: "synthetic-not-real", ContextWindow: 131072, MaxOutputTokens: 4096}}
	ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	return ctx, source, input, &modelsDouble{model: model}, Config{Enabled: true, AllowedModelIDs: []string{"configured"}, Timeout: time.Second}
}
func response(input *types.CareerDiagnosisInput) string {
	ids := []string{}
	for _, c := range input.Children {
		ids = append(ids, c.ID)
	}
	raw, _ := json.Marshal(map[string]any{"complete": true, "core": input.Core, "child_ids": ids, "summary": "SYNTHETIC scope inspected, facts not verified", "findings": []any{}})
	return string(raw)
}
func permitFor(t *testing.T, ctx context.Context, models *modelsDouble, cfg Config, input *types.CareerDiagnosisInput) Permit {
	t.Helper()
	selected, e := Select(ctx, models, cfg, "configured")
	require.NoError(t, e)
	protocol, e := ProtocolDigest(input)
	require.NoError(t, e)
	scope, e := types.CareerScopeFromContext(ctx)
	require.NoError(t, e)
	return TrustedPermitForDigest(scope, selected.Model, input, selected.Digest, protocol, true)
}
func TestDiagnosisOneUsePermitAndExactDisclosedMessages(t *testing.T) {
	ctx, s, input, models, cfg := fixture(t)
	g := New(models, cfg)
	expected, e := Messages(input)
	require.NoError(t, e)
	c := &chatDouble{fn: func(ctx context.Context, m []chat.Message, o *chat.ChatOptions) (*types.ChatResponse, error) {
		require.True(t, api.IsPrivateModelCall(ctx))
		require.Equal(t, expected[0].Content, m[0].Content)
		require.Equal(t, expected[1].Content, m[1].Content)
		require.Empty(t, o.Tools)
		require.Equal(t, api.CacheRetentionNone, o.CacheRetention)
		return &types.ChatResponse{Content: response(input), FinishReason: "stop"}, nil
	}}
	g.factory = func(*careermodelsnapshot.Snapshot, types.CareerScope, string) (chat.Chat, error) { return c, nil }
	p := permitFor(t, ctx, models, cfg, input)
	selection, e := Select(ctx, models, cfg, "configured")
	require.NoError(t, e)
	public, e := json.Marshal(selection)
	require.NoError(t, e)
	require.NotContains(t, string(public), models.model.Parameters.APIKey)
	require.NotContains(t, string(public), "model_digest")
	raw, e := json.Marshal(p)
	require.NoError(t, e)
	require.Equal(t, "{}", string(raw))
	out, e := g.Generate(ctx, "configured", input, s, p)
	require.NoError(t, e)
	require.True(t, out.Complete)
	_, e = g.Generate(ctx, "configured", input, s, p)
	require.ErrorIs(t, e, types.ErrCareerForbidden)
	require.EqualValues(t, 1, c.calls.Load())
	require.True(t, json.Valid([]byte(outputSchema)))
}
func TestDiagnosisCopiedPermitConcurrentSingleCall(t *testing.T) {
	ctx, s, input, models, cfg := fixture(t)
	g := New(models, cfg)
	c := &chatDouble{fn: func(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
		return &types.ChatResponse{Content: response(input), FinishReason: "stop"}, nil
	}}
	g.factory = func(*careermodelsnapshot.Snapshot, types.CareerScope, string) (chat.Chat, error) { return c, nil }
	p := permitFor(t, ctx, models, cfg, input)
	var wg sync.WaitGroup
	for n := 0; n < 8; n++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = g.Generate(ctx, "configured", input, s, p) }()
	}
	wg.Wait()
	require.EqualValues(t, 1, c.calls.Load())
}
func TestDiagnosisDenyBeforeTransportAndRejectIncompleteProvider(t *testing.T) {
	for _, kind := range []string{"disabled", "zero-permit", "expired", "source", "other-user", "model-rotation", "token", "truncated", "tool", "unknown-window"} {
		t.Run(kind, func(t *testing.T) {
			ctx, s, input, m, cfg := fixture(t)
			g := New(m, cfg)
			p := permitFor(t, ctx, m, cfg, input)
			c := &chatDouble{fn: func(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
				out := &types.ChatResponse{Content: response(input), FinishReason: "stop"}
				if kind == "truncated" {
					out.FinishReason = "length"
				}
				if kind == "tool" {
					out.ToolCalls = []types.LLMToolCall{{ID: "synthetic-tool"}}
				}
				return out, nil
			}}
			g.factory = func(*careermodelsnapshot.Snapshot, types.CareerScope, string) (chat.Chat, error) { return c, nil }
			switch kind {
			case "disabled":
				g.config.Enabled = false
			case "zero-permit":
				p = Permit{}
			case "expired":
				p.issued = time.Now().Add(-6 * time.Minute)
			case "source":
				input.Text += "x"
			case "other-user":
				ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "bob"})
			case "model-rotation":
				m.model.Parameters.APIKey = "another-synthetic"
			case "token":
				input.Text = "<|im_start|>"
			case "unknown-window":
				m.model.Parameters.ContextWindow = 0
				m.model.Parameters.Spec = &types.ModelSpecOverride{ContextWindow: 0}
				m.model.Name = "synthetic-unknown"
			}
			_, e := g.Generate(ctx, "configured", input, s, p)
			require.Error(t, e)
			if kind == "truncated" || kind == "tool" {
				require.EqualValues(t, 1, c.calls.Load())
			} else {
				require.Zero(t, c.calls.Load())
			}
		})
	}
}

type tripFunc func(*http.Request) (*http.Response, error)

func (f tripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func nativeText(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case []any:
		if len(v) == 1 {
			if m, ok := v[0].(map[string]any); ok {
				if s, ok := m["text"].(string); ok {
					return s
				}
			}
		}
	}
	return ""
}
func TestDiagnosisFourNativeProtocolWireIsPrivateAndMatchesDisclosure(t *testing.T) {
	before := modelruntime.SnapshotCurrent()
	t.Cleanup(func() { modelruntime.RestoreSnapshot(before) })
	old := api.HTTPClient
	t.Cleanup(func() { api.HTTPClient = old })
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	t.Setenv("SSRF_DNS_WHITELIST_ONLY", "false")
	utils.ResetSSRFWhitelistForTest()
	t.Cleanup(utils.ResetSSRFWhitelistForTest)
	for _, protocol := range []api.API{api.APIOpenAICompletions, api.APIOpenAIResponses, api.APIAnthropicMessages, api.APIGoogleGenerativeAI} {
		t.Run(string(protocol), func(t *testing.T) {
			modelruntime.Register(&providers.Definition{ID: "diagnosis-native-fixture", Name: "SYNTHETIC diagnosis", API: protocol, Auth: providers.AuthBearer, DefaultAPIKey: "synthetic", ModelTypes: []types.ModelType{types.ModelTypeKnowledgeQA}})
			ctx, s, input, m, cfg := fixture(t)
			m.model.Parameters.Provider = "diagnosis-native-fixture"
			p := permitFor(t, ctx, m, cfg, input)
			expected, e := Messages(input)
			require.NoError(t, e)
			calls := 0
			api.HTTPClient = &http.Client{Transport: tripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				require.True(t, api.IsPrivateModelCall(r.Context()))
				var b map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&b))
				require.Empty(t, b["tools"])
				require.NotEqual(t, true, b["stream"])
				var sys, user string
				var out any
				switch protocol {
				case api.APIOpenAICompletions:
					msgs := b["messages"].([]any)
					sys = msgs[0].(map[string]any)["content"].(string)
					user = msgs[1].(map[string]any)["content"].(string)
					out = map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": response(input)}, "finish_reason": "stop"}}}
				case api.APIOpenAIResponses:
					sys = b["instructions"].(string)
					user = nativeText(b["input"].([]any)[0].(map[string]any)["content"])
					out = map[string]any{"id": "synthetic", "status": "completed", "output": []any{map[string]any{"type": "message", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": response(input)}}}}}
				case api.APIAnthropicMessages:
					sys = nativeText(b["system"])
					user = nativeText(b["messages"].([]any)[0].(map[string]any)["content"])
					out = map[string]any{"id": "synthetic", "type": "message", "role": "assistant", "content": []any{map[string]any{"type": "text", "text": response(input)}}, "stop_reason": "end_turn"}
				case api.APIGoogleGenerativeAI:
					sys = nativeText(b["systemInstruction"].(map[string]any)["parts"])
					user = nativeText(b["contents"].([]any)[0].(map[string]any)["parts"])
					out = map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"role": "model", "parts": []any{map[string]any{"text": response(input)}}}, "finishReason": "STOP"}}}
				}
				require.Equal(t, expected[0].Content, sys)
				require.Equal(t, expected[1].Content, user)
				encoded, _ := json.Marshal(out)
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(bytes.NewReader(encoded)), Request: r}, nil
			})}
			result, e := New(m, cfg).Generate(ctx, "configured", input, s, p)
			require.NoError(t, e)
			require.True(t, result.Complete)
			require.Equal(t, 1, calls)
		})
	}
}
func TestDiagnosisEveryMaximumChannelCoreFitsConservativeProfile(t *testing.T) {
	ctx, source, _, models, cfg := fixture(t)
	selected, e := Select(ctx, models, cfg, "configured")
	require.NoError(t, e)
	text := strings.Repeat("\x01", careerdiagnosis.MaxSourceBytes)
	source.Original.Text = text
	source.Original.Basis.TextSHA256 = careerdiagnosis.Digest(text)
	plan, e := careerdiagnosis.Plan(source, selected.Choice.Profile)
	require.NoError(t, e)
	runes := []rune(text)
	for _, core := range plan.Cores {
		input := &types.CareerDiagnosisInput{Protocol: types.CareerDiagnosisProtocol, CallID: uuid.NewString(), Kind: "leaf", Channel: "original", Basis: source.Original.Basis, Core: &core, Text: string(runes[core.Start:core.End]), Children: []types.CareerDiagnosisChild{}}
		require.NoError(t, Fits(input, selected.Choice.Profile))
	}
}

func TestDiagnosisFrozenTextLimitsAreConservativeAndDigestBound(t *testing.T) {
	_, _, _, models, _ := fixture(t)
	for _, test := range []struct {
		name                   string
		modelName              string
		window, output         int
		wantWindow, wantOutput int
		bad                    bool
	}{
		{"row-only", "synthetic-model-not-in-catalog", 65536, 2048, 65536, 2048, false},
		{"row-less-than-catalog", "gpt-4o", 4096, 512, 4096, 512, false},
		{"unknown", "synthetic-model-not-in-catalog", 0, 0, 0, 0, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			m := *models.model
			m.Name = test.modelName
			m.Parameters.ContextWindow = test.window
			m.Parameters.MaxOutputTokens = test.output
			f, e := careermodelsnapshot.Freeze(&m)
			require.NoError(t, e)
			window, output, e := f.TextLimits()
			if test.bad {
				require.Error(t, e)
				return
			}
			require.NoError(t, e)
			require.Equal(t, test.wantWindow, window)
			require.Equal(t, test.wantOutput, output)
			before, e := f.Digest()
			require.NoError(t, e)
			m.Parameters.ContextWindow++
			changed, e := careermodelsnapshot.Freeze(&m)
			require.NoError(t, e)
			after, e := changed.Digest()
			require.NoError(t, e)
			require.NotEqual(t, before, after)
			still, _, e := f.TextLimits()
			require.NoError(t, e)
			require.Equal(t, window, still)
		})
	}
}
