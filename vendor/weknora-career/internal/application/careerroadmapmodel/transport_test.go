package careerroadmapmodel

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

// Actual native client with an in-memory HTTP transport; no sockets or paid calls.
func TestRoadmapNativeFrozenTransportExactFinalMessages(t *testing.T) {
	before := modelruntime.SnapshotCurrent()
	t.Cleanup(func() { modelruntime.RestoreSnapshot(before) })
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	secutils.ResetSSRFWhitelistForTest()
	t.Cleanup(secutils.ResetSSRFWhitelistForTest)
	definition := func(protocol api.API, key string) *providers.Definition {
		return &providers.Definition{ID: "roadmap-fixture", Name: "Synthetic", API: protocol, Auth: providers.AuthBearer, DefaultAPIKey: key, Headers: map[string]string{"X-Snapshot": key}, ModelTypes: []types.ModelType{types.ModelTypeKnowledgeQA}}
	}
	modelruntime.Register(definition(api.APIOpenAICompletions, "synthetic-A"))
	ctx, in, m, _, _, old := nativeFixture(t)
	m.model.Parameters.Provider = "roadmap-fixture"
	b := old.binding
	var e error
	b.ModelDigest, e = SnapshotDigest(m.model)
	require.NoError(t, e)
	p := TrustedPermit(old.scope, old.modelID, in, b, func(context.Context) (bool, error) { return true, nil })
	g := New(m, Config{Enabled: true, AllowedModelIDs: []string{"configured"}})
	g.factory = func(s *careermodelsnapshot.Snapshot, scope types.CareerScope, id string) (chat.Chat, error) {
		modelruntime.Register(definition(api.APIAnthropicMessages, "synthetic-B"))
		client, e := s.NewChat(scope, id)
		modelruntime.Register(definition(api.APIOpenAICompletions, "synthetic-A"))
		return client, e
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
		require.True(t, api.IsPrivateModelCall(r.Context()))
		require.Equal(t, "/v1/chat/completions", r.URL.Path)
		require.Equal(t, "Bearer synthetic-A", r.Header.Get("Authorization"))
		require.Equal(t, "synthetic-A", r.Header.Get("X-Snapshot"))
		var body struct {
			Messages []chat.Message `json:"messages"`
			Tools    []any          `json:"tools"`
			Stream   bool           `json:"stream"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		want, e := Messages(in)
		require.NoError(t, e)
		require.Len(t, body.Messages, len(want))
		for i := range want {
			require.Equal(t, want[i].Content, body.Messages[i].Content)
			require.Equal(t, want[i].Role, body.Messages[i].Role)
		}
		require.Empty(t, body.Tools)
		require.False(t, body.Stream)
		response := encoded(t, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": string(encoded(t, in.Snapshot.CareerRoadmapPlanContent))}, "finish_reason": "stop"}}})
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(response)), Request: r}, nil
	})}
	result, e := g.Generate(ctx, "configured", in, p)
	require.NoError(t, e)
	require.NotNil(t, result.Proposal)
	require.Equal(t, 1, calls)
	require.NotContains(t, logs.String(), "合成学习目标")
	require.NotContains(t, logs.String(), "synthetic-A")
}
