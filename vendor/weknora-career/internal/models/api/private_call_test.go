package api

import (
	"bytes"
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPrivateModelCallContextCannotBeForgedByString(t *testing.T) {
	ctx := context.WithValue(context.Background(), "privateModelCall", true)
	require.False(t, IsPrivateModelCall(ctx))
	require.False(t, IsPrivateModelCall(nil))
	marked := WithPrivateModelCall(ctx)
	child, cancel := context.WithTimeout(marked, time.Second)
	defer cancel()
	require.True(t, IsPrivateModelCall(child))
	require.False(t, IsPrivateModelCall(ctx))
}
func TestPrivateModelCallSuppressesRequestAndRawPackets(t *testing.T) {
	var out bytes.Buffer
	log := logger.GetLogger(context.Background()).Logger
	old := log.Out
	log.SetOutput(&out)
	defer log.SetOutput(old)
	dir := t.TempDir()
	t.Setenv("WEKNORA_LLM_STREAM_RAW_DUMP_DIR", dir)
	marker := "PRIVATE_SYNTHETIC_SOURCE_9182"
	ctx := WithPrivateModelCall(context.Background())
	LogRequest(ctx, "https://example.com/private?source="+marker, "m", []byte(`{"messages":"`+marker+`"}`), false)
	d := NewStreamPacketDumperForContext(ctx, "m", marker)
	require.Nil(t, d)
	d.WritePacketRaw([]byte(marker))
	d.Close()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Empty(t, entries)
	require.NotContains(t, out.String(), marker)
	LogRequest(context.Background(), "https://example.com", "m", []byte(`{"ordinary":"VISIBLE_CONTROL"}`), false)
	require.Contains(t, out.String(), "VISIBLE_CONTROL")
	d = NewStreamPacketDumperForContext(context.Background(), "m", "VISIBLE_CONTROL")
	require.NotNil(t, d)
	d.WritePacketRaw([]byte(`{"text":"VISIBLE_CONTROL"}`))
	d.Close()
	entries, err = os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	raw, err := os.ReadFile(d.Path())
	require.NoError(t, err)
	require.True(t, strings.Contains(string(raw), "VISIBLE_CONTROL"))
}

func TestPrivateModelSuppressesStreamErrorsUsageAndRetryLogs(t *testing.T) {
	var out bytes.Buffer
	log := logger.GetLogger(context.Background()).Logger
	old := log.Out
	log.SetOutput(&out)
	defer log.SetOutput(old)
	marker := "PRIVATE_ERROR_98231"
	ctx := WithPrivateModelCall(context.Background())
	a := NewStreamAssembler(ctx, "synthetic")
	ch := make(chan types.StreamResponse, 32)
	a.Process(ch, Delta{Reasoning: marker, Content: marker, ToolCalls: []ToolCallDelta{{Index: 0, ID: marker, Name: marker}}})
	a.Fail(ch, errors.New(marker))
	require.NotEmpty(t, ch) // returned events are preserved, not silently discarded
	LogUsage(ctx, marker, &types.TokenUsage{PromptTokens: 1})
	require.Empty(t, SanitizeReasoningEffort(ctx, marker, marker))
	calls := 0
	failure := &TransportError{Err: errors.New(marker)}
	err := withRetry(ctx, RetryPolicy{MaxRetries: 1}, marker, func() error { calls++; return failure })
	require.ErrorIs(t, err, failure)
	require.Equal(t, 2, calls)
	require.NotContains(t, out.String(), marker)
	// Ordinary error logging remains observable.
	NewStreamAssembler(context.Background(), "synthetic").Fail(make(chan types.StreamResponse, 8), errors.New("PUBLIC_CONTROL"))
	require.Contains(t, out.String(), "PUBLIC_CONTROL")
}
