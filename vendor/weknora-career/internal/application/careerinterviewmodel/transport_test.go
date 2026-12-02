package careerinterviewmodel

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/providers"
	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/stretchr/testify/require"
	"io"
	"net/http"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Controlled in-memory HTTP transport: no loopback or external socket is dialed.
// Checks native schema formatting, exact payload, private marker and frozen ABA.
func TestNativeFrozenTransportAndPrivateLogging(t *testing.T) {
	before := modelruntime.SnapshotCurrent()
	t.Cleanup(func() { modelruntime.RestoreSnapshot(before) })
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	secutils.ResetSSRFWhitelistForTest()
	t.Cleanup(secutils.ResetSSRFWhitelistForTest)
	definition := func(protocol api.API, key string) *providers.Definition {
		return &providers.Definition{ID: "interview-fixture", Name: "Synthetic", API: protocol, Auth: providers.AuthBearer, DefaultAPIKey: key, Headers: map[string]string{"X-Snapshot": key}, ModelTypes: []types.ModelType{types.ModelTypeKnowledgeQA}}
	}
	modelruntime.Register(definition(api.APIOpenAICompletions, "synthetic-A"))
	ctx, p, m, _, _, old := fixture(t)
	m.model.Parameters.Provider = "interview-fixture"
	b := old.binding
	var err error
	b.ModelDigest, err = SnapshotDigest(m.model)
	require.NoError(t, err)
	fenceCalls := 0
	permit := TrustedPermit(old.scope, old.modelID, p, b, func(context.Context, Binding) error { fenceCalls++; return nil })
	g := New(m, Config{Enabled: true, AllowedModelIDs: []string{"configured"}})
	g.factory = func(s *careermodelsnapshot.Snapshot, scope types.CareerScope, id string) (chat.Chat, error) {
		modelruntime.Register(definition(api.APIAnthropicMessages, "synthetic-B"))
		client, err := s.NewChat(scope, id)
		modelruntime.Register(definition(api.APIOpenAICompletions, "synthetic-A"))
		return client, err
	}
	var logs bytes.Buffer
	log := logger.GetLogger(context.Background()).Logger
	previousOut := log.Out
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previousOut) })
	oldClient := api.HTTPClient
	t.Cleanup(func() { api.HTTPClient = oldClient })
	calls := 0
	api.HTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, 1, fenceCalls)
		require.True(t, api.IsPrivateModelCall(r.Context()))
		require.Equal(t, "/v1/chat/completions", r.URL.Path)
		require.Equal(t, "Bearer synthetic-A", r.Header.Get("Authorization"))
		require.Equal(t, "synthetic-A", r.Header.Get("X-Snapshot"))
		var body struct {
			Model    string         `json:"model"`
			Messages []chat.Message `json:"messages"`
			Tools    []any          `json:"tools"`
			Stream   bool           `json:"stream"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		system, schema, err := prompt(p.ModelInput().Mode, p.ModelInput().Operation)
		require.NoError(t, err)
		raw, err := payload(p)
		require.NoError(t, err)
		// Native nonstream format appends this fixed schema instruction; all user
		// bytes remain exactly the disclosed payload, not a substring approximation.
		require.Equal(t, []chat.Message{{Role: "system", Content: system}, {Role: "user", Content: userPrefix + string(raw) + "\nUse this JSON schema: " + string(schema)}}, body.Messages)
		require.Empty(t, body.Tools)
		require.False(t, body.Stream)
		require.Equal(t, "gpt-4o", body.Model)
		output := `{"text":"具体职责是什么？","source_references":[{"source_id":"resume","start":0,"end":2,"quote":"参与"}],"answer_references":[]}`
		response, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": output}, "finish_reason": "stop"}}})
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(response)), Request: r}, nil
	})}
	result, err := g.Generate(ctx, "configured", p, permit)
	require.NoError(t, err)
	require.NotNil(t, result.Question)
	require.Equal(t, 1, calls)
	require.NotContains(t, logs.String(), "参与Go")
	require.NotContains(t, logs.String(), "具体职责")
	require.NotContains(t, logs.String(), "synthetic-A")
}
