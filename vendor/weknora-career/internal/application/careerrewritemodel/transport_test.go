package careerrewritemodel

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/providers"
	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/stretchr/testify/require"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func nativeText(t *testing.T, value any) string {
	t.Helper()
	switch v := value.(type) {
	case string:
		return v
	case []any:
		require.Len(t, v, 1)
		return v[0].(map[string]any)["text"].(string)
	default:
		t.Fatalf("unsupported private text representation")
		return ""
	}
}

// Actual native assemblers and HTTP body paths, intercepted before sockets.
func TestRewriteFinalWireAcrossFourNativeTextProtocols(t *testing.T) {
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
			modelruntime.Register(&providers.Definition{ID: "rewrite-native-fixture", Name: "Synthetic rewrite", API: protocol, Auth: providers.AuthBearer, DefaultAPIKey: "synthetic-rewrite-only", ModelTypes: []types.ModelType{types.ModelTypeKnowledgeQA}})
			ctx, p, models, _, _, oldPermit := fixture(t)
			models.model.Parameters.Provider = "rewrite-native-fixture"
			md, e := SnapshotDigest(models.model)
			require.NoError(t, e)
			pd, e := ProtocolDigest(p)
			require.NoError(t, e)
			permit := TrustedPermitForDigest(oldPermit.scope, models.model, p, true, md, pd)
			require.True(t, permit.valid)
			expected, e := Messages(p)
			require.NoError(t, e)
			calls := 0
			output := responseText(t, p)
			api.HTTPClient = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				calls++
				require.True(t, api.IsPrivateModelCall(request.Context()))
				var body map[string]any
				require.NoError(t, json.NewDecoder(request.Body).Decode(&body))
				require.Empty(t, body["tools"])
				require.NotEqual(t, true, body["stream"])
				var system, user string
				var response any
				switch protocol {
				case api.APIOpenAICompletions:
					messages := body["messages"].([]any)
					require.Len(t, messages, 2)
					system = messages[0].(map[string]any)["content"].(string)
					user = messages[1].(map[string]any)["content"].(string)
					require.Nil(t, body["response_format"])
					response = map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": output}, "finish_reason": "stop"}}}
				case api.APIOpenAIResponses:
					system = body["instructions"].(string)
					input := body["input"].([]any)
					require.Len(t, input, 1)
					user = nativeText(t, input[0].(map[string]any)["content"])
					response = map[string]any{"id": "synthetic-response", "status": "completed", "output": []any{map[string]any{"type": "message", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": output}}}}}
				case api.APIAnthropicMessages:
					system = nativeText(t, body["system"])
					messages := body["messages"].([]any)
					require.Len(t, messages, 1)
					user = nativeText(t, messages[0].(map[string]any)["content"])
					response = map[string]any{"id": "synthetic-message", "type": "message", "role": "assistant", "content": []any{map[string]any{"type": "text", "text": output}}, "stop_reason": "end_turn"}
				case api.APIGoogleGenerativeAI:
					system = nativeText(t, body["systemInstruction"].(map[string]any)["parts"])
					contents := body["contents"].([]any)
					require.Len(t, contents, 1)
					user = nativeText(t, contents[0].(map[string]any)["parts"])
					response = map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"role": "model", "parts": []any{map[string]any{"text": output}}}, "finishReason": "STOP"}}}
				}
				require.Equal(t, expected[0].Content, system)
				require.Equal(t, expected[1].Content, user)
				require.Equal(t, 1, strings.Count(user, "\nUse this JSON schema: "))
				raw, e := json.Marshal(response)
				require.NoError(t, e)
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(bytes.NewReader(raw)), Request: request}, nil
			})}
			generator := New(models, Config{Enabled: true, AllowedModelIDs: []string{"configured"}})
			result, e := generator.Generate(ctx, "configured", p, permit)
			require.NoError(t, e)
			require.Len(t, result.Suggestions(), 1)
			require.Equal(t, "not_verified", result.Suggestions()[0].SemanticSupport)
			require.Equal(t, 1, calls)
			_, e = generator.Generate(ctx, "configured", p, permit)
			require.ErrorIs(t, e, Forbidden)
			require.Equal(t, 1, calls)
		})
	}
}
