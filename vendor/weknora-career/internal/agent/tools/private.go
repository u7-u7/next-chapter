package tools

import (
	"context"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/infrastructure/careerjson"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
)

var ErrPrivateToolUnavailable = errors.New("private tool unavailable")

const PrivateToolMaxOutputBytes = 128 * 1024

type privateExecutionKey struct{}

// privateReadTool is sealed to this package. Its callbacks are trusted server
// configuration, not HTTP capabilities. Source ACL remains the callback's job.
type privateReadTool struct {
	BaseTool
	validate func(json.RawMessage) error
	run      func(context.Context, json.RawMessage) (*types.ToolResult, error)
}

func (*privateReadTool) privateReadOnly() {}
func (t *privateReadTool) Parameters() json.RawMessage {
	return append(json.RawMessage(nil), t.BaseTool.Parameters()...)
}
func (t *privateReadTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	if ctx == nil || !api.IsPrivateModelCall(ctx) || ctx.Value(privateExecutionKey{}) != t || t.validate == nil || t.run == nil {
		return nil, ErrPrivateToolUnavailable
	}
	return t.run(ctx, args)
}

// NewPrivateReadTool is for server-owned local read adapters. It does not make
// an arbitrary callback safe, authenticate a user or authorize a model send.
func NewPrivateReadTool(name, description string, schema json.RawMessage, validate func(json.RawMessage) error, run func(context.Context, json.RawMessage) (*types.ToolResult, error)) types.Tool {
	return &privateReadTool{BaseTool: NewBaseTool(name, description, append(json.RawMessage(nil), schema...)), validate: validate, run: run}
}
func privateRegistered(t types.Tool) bool            { _, ok := t.(*privateReadTool); return ok }
func privateToolFailure() (*types.ToolResult, error) { return nil, ErrPrivateToolUnavailable }

// ExecutePrivateTool is a separate, non-observable route for explicitly sealed
// local reads. There is no parameter casting, output truncation, raw error/panic
// logging, MCP resolution or implicit fallback to ordinary execution.
// A guard is mandatory before AND after a result, including current source ACL.
func (r *ToolRegistry) ExecutePrivateTool(ctx context.Context, name string, args json.RawMessage) (result *types.ToolResult, err error) {
	defer func() {
		if recover() != nil {
			result = nil
			err = ErrPrivateToolUnavailable
		}
	}()
	if r == nil || ctx == nil || ctx.Err() != nil || !api.IsPrivateModelCall(ctx) || r.executionGuard == nil || len(args) == 0 || len(args) > 16384 {
		return privateToolFailure()
	}
	t, ok := r.tools[name].(*privateReadTool)
	if !ok || t == nil || t.validate == nil || t.run == nil {
		return privateToolFailure()
	}
	if e := r.executionGuard(ctx, t); e != nil {
		return privateToolFailure()
	}
	owned := append(json.RawMessage(nil), args...)
	if careerjson.Check(owned, 16384) != nil {
		return privateToolFailure()
	}
	if e := t.validate(owned); e != nil {
		return privateToolFailure()
	}
	out, e := t.Execute(context.WithValue(ctx, privateExecutionKey{}, t), owned)
	if e != nil || out == nil || !out.Success || out.Error != "" || out.Data != nil || len(out.Images) > 0 || len(out.ImageDescriptions) > 0 || len(out.OutputFiles) > 0 || out.Suspend != nil || len(out.Output) > PrivateToolMaxOutputBytes || !utf8.ValidString(out.Output) {
		return privateToolFailure()
	}
	if e = r.executionGuard(ctx, t); e != nil || ctx.Err() != nil {
		return privateToolFailure()
	}
	// Return an owned text-only value: neither mutable metadata nor caller-held
	// slices may add images/files after the authorization check.
	return &types.ToolResult{Success: true, Output: out.Output}, nil
}
