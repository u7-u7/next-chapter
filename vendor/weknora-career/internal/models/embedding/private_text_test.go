package embedding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/providers"
	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"
	"github.com/Tencent/WeKnora/internal/tracing/langfuse"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/stretchr/testify/require"
)

func privateEmbeddingContext(user string) context.Context {
	ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: user})
	return api.WithPrivateModelCall(ctx)
}
func privateEmbeddingModel(base string) *types.Model {
	return &types.Model{ID: "synthetic-embedding", TenantID: 11, Name: "text-embedding-3-small", Source: types.ModelSourceRemote, Type: types.ModelTypeEmbedding, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai", BaseURL: base, APIKey: "synthetic-key-A", EmbeddingParameters: types.EmbeddingParameters{Dimension: 2, SupportsDimensionOverride: true}}}
}
func privateEmbeddingClient(t *testing.T, base string) *PrivateTextClient {
	t.Helper()
	s, e := FreezePrivateText(privateEmbeddingModel(base))
	require.NoError(t, e)
	c, e := s.NewClient(types.CareerScope{TenantID: 11, SubjectID: "web_user:alice"}, "synthetic-embedding")
	require.NoError(t, e)
	return c
}

func TestCareerPrivateEmbeddingFrozenNativeWire(t *testing.T) {
	allowLoopback(t)
	registry := modelruntime.SnapshotCurrent()
	t.Cleanup(func() { modelruntime.RestoreSnapshot(registry) })
	definition := &providers.Definition{ID: "private-embedding-test", Name: "Synthetic", API: api.APIOpenAICompletions, EmbeddingAPI: api.EmbeddingOpenAI, Auth: providers.AuthBearer, ModelTypes: []types.ModelType{types.ModelTypeEmbedding}}
	field, doc, query, batch := "input_type", "passage", "query", 2
	definition.Compat.Embeddings.InputTypeField = &field
	definition.Compat.Embeddings.InputTypeValues = map[string]string{"document": doc, "query": query}
	definition.Compat.Embeddings.MaxBatchSize = &batch
	modelruntime.Register(definition)
	var kinds []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/embeddings", r.URL.Path)
		require.Empty(t, r.URL.RawQuery)
		require.Equal(t, "Bearer synthetic-key-A", r.Header.Get("Authorization"))
		var body struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
			Kind  string   `json:"input_type"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.Equal(t, "text-embedding-3-small", body.Model)
		kinds = append(kinds, body.Kind)
		if len(body.Input) == 2 {
			require.Equal(t, []string{"中文合成来源甲", "中文合成来源乙"}, body.Input)
			_, _ = w.Write([]byte(`{"data":[{"index":1,"embedding":[3,4]},{"index":0,"embedding":[1,2]}]}`))
		} else {
			require.Equal(t, []string{"合成查询"}, body.Input)
			_, _ = w.Write([]byte(`{"data":[{"index":0,"embedding":[5,6]}]}`))
		}
	}))
	t.Cleanup(server.Close)
	m := privateEmbeddingModel(server.URL + "/v1")
	m.Parameters.Provider = definition.ID
	s, e := FreezePrivateText(m)
	require.NoError(t, e)
	scope := types.CareerScope{TenantID: 11, SubjectID: "web_user:alice"}
	v, e := s.Disclosure(scope, m.ID)
	require.NoError(t, e)
	require.Equal(t, server.URL, v.Destination)
	require.Equal(t, 2, v.MaxBatchSize)
	// Mutate both source row and registry after preview, before client creation.
	m.Parameters.APIKey, m.Name, m.Parameters.BaseURL = "synthetic-key-B", "other", "https://invalid.example"
	definition.Auth = providers.AuthXAPIKey
	definition.Compat.Embeddings.InputTypeValues["document"] = "changed"
	modelruntime.Register(definition)
	c, e := s.NewClient(scope, "synthetic-embedding")
	require.NoError(t, e)
	got, e := c.Embed(privateEmbeddingContext("alice"), []string{"中文合成来源甲", "中文合成来源乙"}, api.EmbedDocument)
	require.NoError(t, e)
	require.Equal(t, [][]float32{{1, 2}, {3, 4}}, got)
	got, e = c.Embed(privateEmbeddingContext("alice"), []string{"合成查询"}, api.EmbedQuery)
	require.NoError(t, e)
	require.Equal(t, [][]float32{{5, 6}}, got)
	require.Equal(t, []string{"passage", "query"}, kinds)
	after, e := s.Disclosure(scope, "synthetic-embedding")
	require.NoError(t, e)
	require.Equal(t, v, after)
}

func TestCareerPrivateEmbeddingAliyunNativeRoute(t *testing.T) {
	allowLoopback(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		require.Equal(t, "/compatible-mode/v1/embeddings", r.URL.Path)
		require.Equal(t, "Bearer synthetic-key-A", r.Header.Get("Authorization"))
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.Equal(t, "text-embedding-v4", body["model"])
		require.Equal(t, float64(1024), body["dimensions"])
		vector := make([]float32, 1024)
		vector[0] = 1
		require.NoError(t, json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"index": 0, "embedding": vector}}}))
	}))
	t.Cleanup(server.Close)
	m := privateEmbeddingModel(server.URL + "/compatible-mode/v1")
	m.Name, m.Parameters.Provider, m.Parameters.EmbeddingParameters.Dimension = "text-embedding-v4", "aliyun", 1024
	s, e := FreezePrivateText(m)
	require.NoError(t, e)
	c, e := s.NewClient(types.CareerScope{TenantID: 11, SubjectID: "web_user:alice"}, m.ID)
	require.NoError(t, e)
	got, e := c.Embed(privateEmbeddingContext("alice"), []string{"百炼协议受控回归"}, api.EmbedQuery)
	require.NoError(t, e)
	require.Len(t, got[0], 1024)
	require.EqualValues(t, 1, calls.Load())
}

func TestCareerPrivateEmbeddingPinsEndpointHookAndRejectsDifferentOrigin(t *testing.T) {
	up := newUpstream(t)
	registry := modelruntime.SnapshotCurrent()
	t.Cleanup(func() { modelruntime.RestoreSnapshot(registry) })
	var hookCalls atomic.Int32
	route := up.url + "/pinned/embeddings"
	d := &providers.Definition{ID: "private-embedding-route", Name: "Synthetic", API: api.APIOpenAICompletions, EmbeddingAPI: api.EmbeddingOpenAI, Auth: providers.AuthBearer, ModelTypes: []types.ModelType{types.ModelTypeEmbedding}, Endpoint: func(providers.EndpointRequest) (string, map[string]string) { hookCalls.Add(1); return route, nil }}
	modelruntime.Register(d)
	m := privateEmbeddingModel(up.url)
	m.Parameters.Provider, m.Parameters.EmbeddingParameters.Dimension = d.ID, 1
	s, e := FreezePrivateText(m)
	require.NoError(t, e)
	route = "https://other.example/embeddings"
	c, e := s.NewClient(types.CareerScope{TenantID: 11, SubjectID: "web_user:alice"}, m.ID)
	require.NoError(t, e)
	_, e = c.Embed(privateEmbeddingContext("alice"), []string{"合成来源"}, api.EmbedDocument)
	require.NoError(t, e)
	require.EqualValues(t, 1, hookCalls.Load(), "client creation does not invoke the hook again")
	require.Equal(t, "/pinned/embeddings", up.requests[0].path)
	_, e = FreezePrivateText(m)
	require.ErrorIs(t, e, ErrPrivateEmbeddingUnavailable, "a new snapshot rejects cross-origin routing")
}

func TestCareerPrivateEmbeddingRejectsUnsupportedSnapshots(t *testing.T) {
	for name, change := range map[string]func(*types.Model){
		"local":            func(m *types.Model) { m.Source = types.ModelSourceLocal },
		"chat":             func(m *types.Model) { m.Type = types.ModelTypeKnowledgeQA },
		"inactive":         func(m *types.Model) { m.Status = "inactive" },
		"missing-key":      func(m *types.Model) { m.Parameters.APIKey = "" },
		"header-injection": func(m *types.Model) { m.Parameters.APIKey = "key\nsecret" },
		"missing-url":      func(m *types.Model) { m.Parameters.BaseURL = "" },
		"plain-http":       func(m *types.Model) { m.Parameters.BaseURL = "http://api.example/v1" },
		"url-userinfo":     func(m *types.Model) { m.Parameters.BaseURL = "https://name:password@api.example/v1" },
		"url-query":        func(m *types.Model) { m.Parameters.BaseURL = "https://api.example/v1?key=secret" },
		"url-fragment":     func(m *types.Model) { m.Parameters.BaseURL = "https://api.example/v1#secret" },
		"cloud":            func(m *types.Model) { m.Parameters.Provider = "weknoracloud" },
		"dynamic-route":    func(m *types.Model) { m.Parameters.Provider = "azure" },
		"signed-identity":  func(m *types.Model) { m.Parameters.AppID = "synthetic" },
		"custom-headers":   func(m *types.Model) { m.Parameters.CustomHeaders = map[string]string{"Authorization": "hidden"} },
		"multimodal":       func(m *types.Model) { m.Name, m.Parameters.Provider = "tongyi-embedding-vision-plus", "aliyun" },
		"zero-dimension":   func(m *types.Model) { m.Parameters.EmbeddingParameters.Dimension = 0 },
		"large-dimension":  func(m *types.Model) { m.Parameters.EmbeddingParameters.Dimension = 4097 },
		"truncate":         func(m *types.Model) { m.Parameters.EmbeddingParameters.TruncatePromptTokens = 20 },
		"invalid-binding":  func(m *types.Model) { m.CareerCredentialBinding = "not-a-binding" },
	} {
		t.Run(name, func(t *testing.T) {
			m := privateEmbeddingModel("https://api.openai.com/v1")
			change(m)
			s, e := FreezePrivateText(m)
			require.ErrorIs(t, e, ErrPrivateEmbeddingUnavailable)
			require.Nil(t, s)
		})
	}
}

func TestCareerPrivateEmbeddingInputAndIdentityFailBeforeSending(t *testing.T) {
	up := newUpstream(t)
	c := privateEmbeddingClient(t, up.url)
	ctx := privateEmbeddingContext("alice")
	for _, in := range []struct {
		texts []string
		kind  api.EmbedInputType
	}{
		{nil, api.EmbedDocument}, {[]string{" "}, api.EmbedQuery}, {[]string{"\x00"}, api.EmbedQuery}, {[]string{string([]byte{0xff})}, api.EmbedQuery}, {[]string{strings.Repeat("中", 8193)}, api.EmbedQuery},
		{[]string{"one", "two"}, api.EmbedQuery}, {texts(21), api.EmbedDocument}, {[]string{"one"}, "image"},
	} {
		got, e := c.Embed(ctx, in.texts, in.kind)
		require.ErrorIs(t, e, ErrPrivateEmbeddingInput)
		require.Nil(t, got)
	}
	for _, wrong := range []context.Context{context.Background(), privateEmbeddingContext("bob"), types.WithPrincipal(context.WithValue(ctx, types.TenantIDContextKey, uint64(12)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})} {
		got, e := c.Embed(wrong, []string{"private"}, api.EmbedQuery)
		require.ErrorIs(t, e, api.ErrPrivateModelUnsupported)
		require.Nil(t, got)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, e := c.Embed(cancelled, []string{"private"}, api.EmbedQuery)
	require.ErrorIs(t, e, context.Canceled)
	require.Empty(t, up.requests)
}

func TestCareerPrivateEmbeddingFailuresDoNotRetryOrExposeProviderBody(t *testing.T) {
	allowLoopback(t)
	for name, answer := range map[string]string{
		"http-error": `PRIVATE_PROVIDER_BODY`, "bad-json": `{"data":`,
		"duplicate":  `{"data":[{"index":0,"embedding":[1,2]},{"index":0,"embedding":[3,4]}]}`,
		"missing-index": `{"data":[{"embedding":[1,2]}]}`,
		"dimension":  `{"data":[{"index":0,"embedding":[1]}]}`,
		"zero":       `{"data":[{"index":0,"embedding":[0,0]}]}`,
		"overflow":   `{"data":[{"index":0,"embedding":[1e50,0]}]}`,
		"body-error": `{"error":{"message":"PRIVATE_PROVIDER_BODY"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if name == "http-error" {
					w.WriteHeader(503)
				}
				_, _ = w.Write([]byte(answer))
			}))
			defer server.Close()
			got, e := privateEmbeddingClient(t, server.URL).Embed(privateEmbeddingContext("alice"), []string{"PRIVATE_SOURCE"}, api.EmbedDocument)
			require.Error(t, e)
			require.Nil(t, got)
			require.NotContains(t, e.Error(), "PRIVATE_PROVIDER_BODY")
			require.Nil(t, errors.Unwrap(e))
			require.EqualValues(t, 1, calls.Load())
		})
	}
	// A cut-off reply is a transport error: ordinary ingestion retries it.
	var calls atomic.Int32
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte(`{"data":`))
	}))
	defer broken.Close()
	_, e := privateEmbeddingClient(t, broken.URL).Embed(privateEmbeddingContext("alice"), []string{"PRIVATE_SOURCE"}, api.EmbedQuery)
	require.ErrorIs(t, e, ErrPrivateEmbeddingFailed)
	require.EqualValues(t, 1, calls.Load())
}

func TestCareerPrivateEmbeddingInFlightCancellation(t *testing.T) {
	allowLoopback(t)
	started, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		close(started)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer server.Close()
	defer close(release)
	c := privateEmbeddingClient(t, server.URL)
	ctx, cancel := context.WithCancel(privateEmbeddingContext("alice"))
	defer cancel()
	done := make(chan error, 1)
	go func() {
		v, e := c.Embed(ctx, []string{"PRIVATE_SOURCE"}, api.EmbedQuery)
		if v != nil {
			done <- errors.New("cancelled call returned vectors")
			return
		}
		done <- e
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("controlled provider did not receive request")
	}
	cancel()
	select {
	case e := <-done:
		require.ErrorIs(t, e, context.Canceled)
	case <-time.After(3 * time.Second):
		t.Fatal("cancellation did not unblock client")
	}
}

func TestCareerPrivateEmbeddingRedirectAndSSRF(t *testing.T) {
	allowLoopback(t)
	var targetCalls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { targetCalls.Add(1) }))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, 307) }))
	defer redirect.Close()
	_, e := privateEmbeddingClient(t, redirect.URL).Embed(privateEmbeddingContext("alice"), []string{"PRIVATE_SOURCE"}, api.EmbedQuery)
	require.ErrorIs(t, e, ErrPrivateEmbeddingFailed)
	require.Zero(t, targetCalls.Load())
	t.Setenv("SSRF_WHITELIST", "")
	secutils.ResetSSRFWhitelistForTest()
	s, e := FreezePrivateText(privateEmbeddingModel(target.URL))
	require.NoError(t, e, "freeze itself performs no network access")
	_, e = s.NewClient(types.CareerScope{TenantID: 11, SubjectID: "web_user:alice"}, "synthetic-embedding")
	require.ErrorIs(t, e, ErrPrivateEmbeddingUnavailable)
	require.Zero(t, targetCalls.Load())
}

func TestCareerPrivateEmbeddingBindingRedactionAndVectorValidation(t *testing.T) {
	m := privateEmbeddingModel("https://api.openai.com/v1")
	s, e := FreezePrivateText(m)
	require.NoError(t, e)
	m.CareerCredentialBinding = strings.Repeat("a", 64)
	rotated, e := FreezePrivateText(m)
	require.NoError(t, e)
	require.NotEqual(t, s.digest, rotated.digest)
	for _, value := range []any{s, *s, PrivateTextClient{}} {
		raw, e := json.Marshal(value)
		require.NoError(t, e)
		require.Equal(t, "{}", string(raw))
		require.NotContains(t, fmt.Sprintf("%+v %#v", value, value), "synthetic-key")
	}
	for _, v := range [][][]float32{nil, {{1}}, {{0, 0}}, {{float32(math.NaN()), 1}}, {{float32(math.Inf(1)), 1}}} {
		require.False(t, privateTextVectors(v, 1, 2))
	}
	var zero PrivateTextSnapshot
	_, e = zero.Disclosure(types.CareerScope{TenantID: 11, SubjectID: "web_user:alice"}, "synthetic-embedding")
	require.ErrorIs(t, e, ErrPrivateEmbeddingUnavailable)
}

func TestCareerPrivateEmbeddingObserversDisabledAndNativeUnaffected(t *testing.T) {
	var exports atomic.Int32
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { exports.Add(1); _, _ = w.Write([]byte(`{}`)) }))
	defer collector.Close()
	cfg := langfuse.Config{Enabled: true, Host: collector.URL, PublicKey: "synthetic-public", SecretKey: "synthetic-secret", FlushAt: 1, FlushInterval: time.Millisecond, QueueSize: 16, RequestTimeout: time.Second, SampleRate: 1}
	mgr, e := langfuse.Init(cfg)
	require.NoError(t, e)
	t.Cleanup(func() { _, _ = langfuse.Init(langfuse.Config{}) })
	up := newUpstream(t)
	// Native test upstream returns a one-dimensional vector for each input.
	m := privateEmbeddingModel(up.url)
	m.Parameters.EmbeddingParameters.Dimension = 1
	s, e := FreezePrivateText(m)
	require.NoError(t, e)
	c, e := s.NewClient(types.CareerScope{TenantID: 11, SubjectID: "web_user:alice"}, m.ID)
	require.NoError(t, e)
	_, e = c.Embed(privateEmbeddingContext("alice"), []string{"PRIVATE_SOURCE"}, api.EmbedQuery)
	require.NoError(t, e)
	native, e := NewEmbedder(ConfigFromModel(m, "", ""), nil, nil)
	require.NoError(t, e)
	_, e = native.BatchEmbed(privateEmbeddingContext("alice"), []string{"PRIVATE_SOURCE"})
	require.ErrorIs(t, e, api.ErrPrivateModelUnsupported)
	require.NoError(t, mgr.Shutdown(context.Background()))
	require.Zero(t, exports.Load())
	require.Len(t, up.requests, 1)
	// Positive control: same native wrapper still exports ordinary public calls.
	mgr, e = langfuse.Init(cfg)
	require.NoError(t, e)
	_, e = native.BatchEmbed(context.Background(), []string{"PUBLIC_CONTROL"})
	require.NoError(t, e)
	require.NoError(t, mgr.Shutdown(context.Background()))
	require.Positive(t, exports.Load())
	require.Len(t, up.requests, 2)
	_, e = (&OllamaEmbedder{}).BatchEmbed(privateEmbeddingContext("alice"), []string{"PRIVATE_SOURCE"})
	require.ErrorIs(t, e, api.ErrPrivateModelUnsupported, "nil local service is never reached")
}

func TestCareerPrivateEmbeddingDebugEnabledDoesNotWrite(t *testing.T) {
	if os.Getenv("CAREER_EMBEDDING_DEBUG_CHILD") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestCareerPrivateEmbeddingDebugEnabledDoesNotWrite$")
		cmd.Env = append(os.Environ(), "CAREER_EMBEDDING_DEBUG_CHILD=1", "LLM_DEBUG_LOG="+t.TempDir())
		output, e := cmd.CombinedOutput()
		require.NoError(t, e, string(output))
		return
	}
	require.True(t, logger.LLMDebugEnabled())
	dir := os.Getenv("LLM_DEBUG_LOG")
	up := newUpstream(t)
	m := privateEmbeddingModel(up.url)
	m.Parameters.EmbeddingParameters.Dimension = 1
	s, e := FreezePrivateText(m)
	require.NoError(t, e)
	c, e := s.NewClient(types.CareerScope{TenantID: 11, SubjectID: "web_user:alice"}, m.ID)
	require.NoError(t, e)
	_, e = c.Embed(privateEmbeddingContext("alice"), []string{"PRIVATE_SOURCE"}, api.EmbedQuery)
	require.NoError(t, e)
	logEmbeddingDebug(privateEmbeddingContext("alice"), "synthetic", []string{"PRIVATE_SOURCE"}, [][]float32{{1, 2}}, errors.New("PRIVATE_ERROR"), time.Second)
	entries, e := os.ReadDir(dir)
	require.NoError(t, e)
	require.Empty(t, entries)
	logEmbeddingDebug(context.Background(), "synthetic", []string{"PUBLIC_CONTROL"}, [][]float32{{1, 2}}, nil, time.Second)
	entries, e = os.ReadDir(dir)
	require.NoError(t, e)
	require.NotEmpty(t, entries)
}
