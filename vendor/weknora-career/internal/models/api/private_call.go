package api

import (
	"context"
	"errors"
)

// privateModelCallKey cannot be populated by JSON, headers or external context
// string keys. Only trusted application code may opt into private model calls.
type privateModelCallKey struct{}

// WithPrivateModelCall disables payload observability for a model call. It does
// not grant data access, authorize transmission to a provider, configure a model,
// sanitize returned provider errors, or disable the provider's own retention.
// Workers must explicitly reapply it after rebuilding their trusted context.
// This is a model-layer boundary, not a global logger/tracer filter: callers
// must also protect their own request handlers, agent spans and task records.
// The chat factory supports this path for its four remote protocols; Ollama
// rejects marked calls before discovery or inference. Text embeddings require
// embedding.FreezePrivateText and its dedicated single-request client; ordinary
// embedding factories reject marked calls. Speech, vision and reranking are not
// approved by this marker. No marker alone authorizes a provider transmission.
func WithPrivateModelCall(ctx context.Context) context.Context {
	return context.WithValue(ctx, privateModelCallKey{}, true)
}

func IsPrivateModelCall(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	value, _ := ctx.Value(privateModelCallKey{}).(bool)
	return value
}

// ErrPrivateModelUnsupported is a safe static error, never containing source paths.
var ErrPrivateModelUnsupported = errors.New("private model call input or provider is unsupported")

// ValidatePrivateTextInput must run before request construction/image resolution.
// Private mode supports plain text only, not tool replay or multimodal paths.
func ValidatePrivateTextInput(ctx context.Context, messages []Message, opts *Options) error {
	if !IsPrivateModelCall(ctx) {
		return nil
	}
	if opts != nil && (len(opts.Tools) > 0 || opts.ToolChoice != "" || opts.ParallelToolCalls != nil) {
		return ErrPrivateModelUnsupported
	}
	for _, m := range messages {
		if len(m.MultiContent) > 0 || len(m.Images) > 0 || len(m.ToolCalls) > 0 || m.ToolCallID != "" || m.Name != "" || m.Role == "tool" || m.Role == "function" || len(m.ReasoningMetadata) > 0 {
			return ErrPrivateModelUnsupported
		}
	}
	return nil
}
