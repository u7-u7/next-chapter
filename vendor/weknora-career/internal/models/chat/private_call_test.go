package chat

import (
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/tracing/langfuse"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"
)

type privateChatDouble struct {
	ctx       context.Context
	messages  []Message
	stream    chan types.StreamResponse
	calls     int
	nameReads int
	err       error
}

func (d *privateChatDouble) GetModelName() string { d.nameReads++; return "synthetic" }
func (d *privateChatDouble) GetModelID() string   { return "synthetic" }
func (d *privateChatDouble) Chat(ctx context.Context, m []Message, _ *ChatOptions) (*types.ChatResponse, error) {
	d.ctx = ctx
	d.messages = m
	d.calls++
	return &types.ChatResponse{Content: "PRIVATE_OUTPUT"}, d.err
}
func (d *privateChatDouble) ChatStream(ctx context.Context, m []Message, _ *ChatOptions) (<-chan types.StreamResponse, error) {
	d.ctx = ctx
	d.messages = m
	d.calls++
	return d.stream, d.err
}
func TestPrivateModelWrappersPreserveProviderCallWithoutObservers(t *testing.T) {
	ctx := api.WithPrivateModelCall(context.Background())
	failure := errors.New("PRIVATE_PROVIDER_ERROR")
	for _, kind := range []string{"debug", "langfuse", "both"} {
		t.Run(kind, func(t *testing.T) {
			d := &privateChatDouble{stream: make(chan types.StreamResponse), err: failure}
			var c Chat = d
			switch kind {
			case "debug":
				c = &debugChat{inner: c}
			case "langfuse":
				c = &langfuseChat{inner: c}
			case "both":
				c = &langfuseChat{inner: &debugChat{inner: c}}
			}
			m := []Message{{Role: "user", Content: "PRIVATE_INPUT"}}
			r, e := c.Chat(ctx, m, nil)
			require.ErrorIs(t, e, failure)
			require.Equal(t, "PRIVATE_OUTPUT", r.Content)
			require.True(t, api.IsPrivateModelCall(d.ctx))
			require.Equal(t, m, d.messages)
			require.Zero(t, d.nameReads)
			ch, e := c.ChatStream(ctx, m, nil)
			require.ErrorIs(t, e, failure)
			require.Equal(t, (<-chan types.StreamResponse)(d.stream), ch)
			require.Zero(t, d.nameReads)
			require.Equal(t, 2, d.calls)
			close(d.stream)
		})
	}
}
func TestPrivateModelLangfuseEnabledDoesNotExport(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	cfg := langfuse.Config{Enabled: true, Host: server.URL, PublicKey: "synthetic-public", SecretKey: "synthetic-secret", FlushAt: 1, FlushInterval: time.Millisecond, QueueSize: 16, RequestTimeout: time.Second, SampleRate: 1}
	manager, err := langfuse.Init(cfg)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = langfuse.Init(langfuse.Config{}) })
	d := &privateChatDouble{}
	c := &langfuseChat{inner: d}
	_, err = c.Chat(api.WithPrivateModelCall(context.Background()), []Message{{Role: "user", Content: "PRIVATE_INPUT"}}, nil)
	require.NoError(t, err)
	require.NoError(t, manager.Shutdown(context.Background()))
	require.Zero(t, calls.Load())
	require.Zero(t, d.nameReads)
	// Positive control: ordinary calls still produce a trace with the same setup.
	manager, err = langfuse.Init(cfg)
	require.NoError(t, err)
	_, err = c.Chat(context.Background(), []Message{{Role: "user", Content: "PUBLIC_CONTROL"}}, nil)
	require.NoError(t, err)
	require.NoError(t, manager.Shutdown(context.Background()))
	require.Positive(t, calls.Load())
}

// Run with debug enabled at process init, as in production, without mutating
// logger internals. Only synthetic text is ever written by the positive control.
func TestPrivateModelDebugEnabledDoesNotWrite(t *testing.T) {
	if os.Getenv("CAREER_PRIVATE_DEBUG_CHILD") != "1" {
		dir := t.TempDir()
		cmd := exec.Command(os.Args[0], "-test.run=^TestPrivateModelDebugEnabledDoesNotWrite$")
		cmd.Env = append(os.Environ(), "CAREER_PRIVATE_DEBUG_CHILD=1", "LLM_DEBUG_LOG="+dir)
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, string(output))
		return
	}
	require.True(t, logger.LLMDebugEnabled())
	dir := os.Getenv("LLM_DEBUG_LOG")
	ctx := api.WithPrivateModelCall(context.Background())
	messages := []Message{{Role: "user", Content: "PRIVATE_INPUT"}}
	logLLMDebugCall(ctx, "synthetic", messages, nil, &types.ChatResponse{Content: "PRIVATE_OUTPUT"}, errors.New("PRIVATE_ERROR"), time.Second)
	logLLMDebugStream(ctx, "synthetic", messages, nil, "PRIVATE_OUTPUT", nil, nil, errors.New("PRIVATE_ERROR"), time.Second)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Empty(t, entries)
	logLLMDebugCall(context.Background(), "synthetic", []Message{{Role: "user", Content: "PUBLIC_CONTROL"}}, nil, nil, nil, time.Second)
	entries, err = os.ReadDir(dir)
	require.NoError(t, err)
	require.NotEmpty(t, entries)
}

func TestPrivateModelOllamaFailsBeforeProviderAccess(t *testing.T) {
	// Nil service would panic if either method tried model discovery or network.
	c := &OllamaChat{}
	ctx := api.WithPrivateModelCall(context.Background())
	response, err := c.Chat(ctx, nil, nil)
	require.Nil(t, response)
	require.ErrorIs(t, err, ErrPrivateModelUnsupported)
	stream, err := c.ChatStream(ctx, nil, nil)
	require.Nil(t, stream)
	require.ErrorIs(t, err, ErrPrivateModelUnsupported)
}
