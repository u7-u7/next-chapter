package careercompositionmodel

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/api/openaicompletions"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/providers"
	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/stretchr/testify/require"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestNativeProtocolTransportAndPrivateLogs(t *testing.T) {
	ctx, p, svc, _, permit := fixture(t)
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	var logs bytes.Buffer
	log := logger.GetLogger(context.Background()).Logger
	old := log.Out
	log.SetOutput(&logs)
	defer log.SetOutput(old)
	order := []string{}
	for _, g := range p.ModelInput().Groups {
		order = append(order, g.ID)
	}
	content, _ := json.Marshal(map[string]any{"group_order": order, "requirement_links": []any{}})
	calls := 0
	fail := false
	endpoint := api.Endpoint{BaseURL: "http://127.0.0.1", Model: "synthetic", Client: &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		require.True(t, api.IsPrivateModelCall(r.Context()))
		data, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.Contains(t, string(data), "未独立负责")
		var body map[string]any
		require.NoError(t, json.Unmarshal(data, &body))
		require.Nil(t, body["tools"])
		require.NotEqual(t, true, body["stream"])
		code := 200
		out, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": string(content)}, "finish_reason": "stop"}}})
		if fail {
			code = 400
			out = []byte("SECRET_PROVIDER_ERROR image unsupported")
		}
		return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(out)), Request: r}, nil
	})}}
	svc.client = openaicompletions.New(openaicompletions.Config{Endpoint: endpoint, Settings: api.DefaultOpenAICompletions()})
	result, err := configured(svc).Generate(ctx, "configured", p, permit)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, 1, calls)
	fail = true
	scope, _ := types.CareerScopeFromContext(ctx)
	permit = TrustedPermit(scope, svc.model, p, true)
	_, err = configured(svc).Generate(ctx, "configured", p, permit)
	require.ErrorIs(t, err, ProviderFailure)
	require.Equal(t, 2, calls)
	require.False(t, strings.Contains(logs.String(), "未独立负责"))
	require.NotContains(t, logs.String(), "SECRET_PROVIDER_ERROR")
}

// Catalog reloads during factory construction must not change the wire
// protocol/authentication of the already hashed consent snapshot. All HTTP is
// intercepted in memory; the synthetic loopback address is never dialed.
func TestNativeFactoryUsesConsentSnapshotAcrossCatalogABA(t *testing.T) {
	before := modelruntime.SnapshotCurrent()
	t.Cleanup(func() { modelruntime.RestoreSnapshot(before) })
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	secutils.ResetSSRFWhitelistForTest()
	t.Cleanup(secutils.ResetSSRFWhitelistForTest)
	definition := func(protocol api.API, key, header string) *providers.Definition {
		return &providers.Definition{ID: "career-aba", Name: "Synthetic", API: protocol, Auth: providers.AuthBearer, DefaultAPIKey: key, Headers: map[string]string{"X-Snapshot": header}, ModelTypes: []types.ModelType{types.ModelTypeKnowledgeQA}}
	}
	modelruntime.Register(definition(api.APIOpenAICompletions, "synthetic-A", "A"))
	ctx, p, svc, _, _ := fixture(t)
	svc.model.Parameters.Provider = "career-aba"
	svc.model.Parameters.BaseURL = "http://127.0.0.1/v1"
	svc.model.Parameters.APIKey = ""
	scope, _ := types.CareerScopeFromContext(ctx)
	permit := TrustedPermit(scope, svc.model, p, true)
	g := New(svc, Config{Enabled: true, AllowedModelIDs: []string{"configured"}})
	g.factory = func(frozen *careermodelsnapshot.Snapshot, gotScope types.CareerScope, gotID string) (chat.Chat, error) {
		digest, err := frozen.Digest()
		require.NoError(t, err)
		require.Equal(t, permit.modelDigest, digest)
		modelruntime.Register(definition(api.APIAnthropicMessages, "synthetic-B", "B"))
		// Same frozen config/resolution used in production, despite registry B.
		client, err := frozen.NewChat(gotScope, gotID)
		modelruntime.Register(definition(api.APIOpenAICompletions, "synthetic-A", "A"))
		return client, err
	}
	oldClient := api.HTTPClient
	t.Cleanup(func() { api.HTTPClient = oldClient })
	calls := 0
	api.HTTPClient = &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, "/v1/chat/completions", r.URL.Path)
		require.Equal(t, "Bearer synthetic-A", r.Header.Get("Authorization"))
		require.Equal(t, "A", r.Header.Get("X-Snapshot"))
		require.True(t, api.IsPrivateModelCall(r.Context()))
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.Equal(t, "gpt-4o", body["model"])
		order := []string{}
		for _, group := range p.ModelInput().Groups {
			order = append(order, group.ID)
		}
		content, _ := json.Marshal(map[string]any{"group_order": order, "requirement_links": []any{}})
		out, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": string(content)}, "finish_reason": "stop"}}})
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(out)), Request: r}, nil
	})}
	_, err := g.Generate(ctx, "configured", p, permit)
	require.NoError(t, err)
	require.Equal(t, 1, calls)
}

func TestResolvedNativeFactoryRetainsSSRFCheck(t *testing.T) {
	t.Setenv("SSRF_WHITELIST", "")
	secutils.ResetSSRFWhitelistForTest()
	t.Cleanup(secutils.ResetSSRFWhitelistForTest)
	cfg := &chat.ChatConfig{Provider: "openai", ModelName: "synthetic", BaseURL: "http://127.0.0.1/v1"}
	resolved, err := chat.Resolve(cfg)
	require.NoError(t, err)
	_, err = chat.NewRemoteChatResolved(cfg, resolved)
	require.ErrorContains(t, err, "SSRF")
}
