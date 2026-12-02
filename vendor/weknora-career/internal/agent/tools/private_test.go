package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestPrivateRegistryRequiresSealedRouteAndMandatoryFence(t *testing.T) {
	ctx := api.WithPrivateModelCall(context.Background())
	r := NewToolRegistry()
	calls, guards := 0, 0
	tool := NewPrivateReadTool("private_read", "Read server-bound data", json.RawMessage(`{"type":"object"}`), func(json.RawMessage) error { return nil }, func(context.Context, json.RawMessage) (*types.ToolResult, error) {
		calls++
		return &types.ToolResult{Success: true, Output: "PRIVATE_RESULT"}, nil
	})
	r.RegisterTool(tool)
	for _, call := range []func() (*types.ToolResult, error){func() (*types.ToolResult, error) {
		return r.ExecuteTool(context.Background(), "private_read", json.RawMessage(`{}`))
	}, func() (*types.ToolResult, error) { return r.ExecuteTool(ctx, "private_read", json.RawMessage(`{}`)) }, func() (*types.ToolResult, error) { return tool.Execute(ctx, json.RawMessage(`{}`)) }, func() (*types.ToolResult, error) {
		return r.ExecutePrivateTool(ctx, "private_read", json.RawMessage(`{}`))
	}} {
		v, e := call()
		require.Nil(t, v)
		require.ErrorIs(t, e, ErrPrivateToolUnavailable)
	}
	require.Zero(t, calls)
	r.SetExecutionGuard(func(context.Context, types.Tool) error { guards++; return nil })
	v, e := r.ExecutePrivateTool(ctx, "private_read", json.RawMessage(`{}`))
	require.NoError(t, e)
	require.Equal(t, "PRIVATE_RESULT", v.Output)
	require.Equal(t, 1, calls)
	require.Equal(t, 2, guards)
	_, e = r.ExecutePrivateTool(context.Background(), "private_read", json.RawMessage(`{}`))
	require.ErrorIs(t, e, ErrPrivateToolUnavailable)
	r.RegisterTool(NewPrivateReadTool("inert", "", nil, nil, nil))
	_, e = r.ExecutePrivateTool(ctx, "inert", json.RawMessage(`{}`))
	require.Error(t, e)
}
func TestPrivateRegistryNoCastingNoTruncationAndDetachedSchema(t *testing.T) {
	r := NewToolRegistry()
	r.SetExecutionGuard(func(context.Context, types.Tool) error { return nil })
	r.SetMaxToolOutputSize(1)
	schema := json.RawMessage(`{"type":"object","required":["limit"],"properties":{"limit":{"type":"integer"}}}`)
	original := string(schema)
	payload := strings.Repeat("合成PRIVATE", 3000)
	calls := 0
	tool := NewPrivateReadTool("private_read", "Read", schema, func(raw json.RawMessage) error {
		var v struct {
			Limit int `json:"limit"`
		}
		if json.Unmarshal(raw, &v) != nil || v.Limit != 2 {
			return errors.New("PRIVATE_INVALID")
		}
		return nil
	}, func(_ context.Context, raw json.RawMessage) (*types.ToolResult, error) {
		calls++
		require.Equal(t, `{"limit":2}`, string(raw))
		return &types.ToolResult{Success: true, Output: payload}, nil
	})
	r.RegisterTool(tool)
	schema[0] = '!'
	exported := tool.Parameters()
	exported[0] = '!'
	require.Equal(t, original, string(tool.Parameters()))
	ctx := api.WithPrivateModelCall(context.Background())
	_, e := r.ExecutePrivateTool(ctx, tool.Name(), json.RawMessage(`{"limit":"2"}`))
	require.Error(t, e)
	require.Zero(t, calls)
	v, e := r.ExecutePrivateTool(ctx, tool.Name(), json.RawMessage(`{"limit":2}`))
	require.NoError(t, e)
	require.Equal(t, payload, v.Output)
	require.Empty(t, v.Data)
}
func TestPrivateRegistryErrorsPanicsRevocationAndUnsafeOutputsAreRedacted(t *testing.T) {
	var logs bytes.Buffer
	loggerInstance := logger.GetLogger(context.Background()).Logger
	old := loggerInstance.Out
	loggerInstance.SetOutput(&logs)
	t.Cleanup(func() { loggerInstance.SetOutput(old) })
	oldStd := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(oldStd) })
	for _, kind := range []string{"panic", "provider", "pre-guard", "post-guard", "metadata", "image", "files", "suspend", "oversize", "utf8", "nil", "failed", "cancelled"} {
		t.Run(kind, func(t *testing.T) {
			r := NewToolRegistry()
			checks := 0
			r.SetExecutionGuard(func(context.Context, types.Tool) error {
				checks++
				if kind == "pre-guard" || kind == "post-guard" && checks == 2 {
					return errors.New("PRIVATE_DATABASE_CONTENT")
				}
				return nil
			})
			tool := NewPrivateReadTool("private_read", "", nil, func(json.RawMessage) error { return nil }, func(context.Context, json.RawMessage) (*types.ToolResult, error) {
				v := &types.ToolResult{Success: true, Output: "PRIVATE_SOURCE_CONTENT"}
				switch kind {
				case "panic":
					panic("PRIVATE_PANIC_CONTENT")
				case "provider":
					return nil, errors.New("PRIVATE_UPSTREAM_CONTENT")
				case "metadata":
					v.Data = map[string]interface{}{"private": "PRIVATE_METADATA"}
				case "image":
					v.Images = []string{"PRIVATE_IMAGE"}
				case "files":
					v.OutputFiles = []string{"PRIVATE_PATH"}
				case "suspend":
					v.Suspend = &types.PromptSuspension{}
				case "oversize":
					v.Output = strings.Repeat("x", PrivateToolMaxOutputBytes+1)
				case "utf8":
					v.Output = string([]byte{0xff})
				case "nil":
					return nil, nil
				case "failed":
					v.Success = false
					v.Error = "PRIVATE_DETAIL"
				}
				return v, nil
			})
			r.RegisterTool(tool)
			ctx := api.WithPrivateModelCall(context.Background())
			if kind == "cancelled" {
				var stop context.CancelFunc
				ctx, stop = context.WithCancel(ctx)
				stop()
			}
			v, e := r.ExecutePrivateTool(ctx, "private_read", json.RawMessage(`{"canary":"PRIVATE_ARGS"}`))
			require.Nil(t, v)
			require.ErrorIs(t, e, ErrPrivateToolUnavailable)
			require.NotContains(t, e.Error(), "PRIVATE_")
		})
	}
	require.Empty(t, logs.String(), "private tool route must not call parameter/error/panic loggers")
}
