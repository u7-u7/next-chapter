package api_test

import (
	"bytes"
	"context"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/api/anthropicmessages"
	"github.com/Tencent/WeKnora/internal/models/api/googlegenai"
	"github.com/Tencent/WeKnora/internal/models/api/openaicompletions"
	"github.com/Tencent/WeKnora/internal/models/api/openairesponses"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"io"
	stdlog "log"
	"net/http"
	"os"
	"strings"
	"testing"
)

type privateRoundTripper func(*http.Request) (*http.Response, error)

func (f privateRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type privateProtocol interface {
	Chat(context.Context, []api.Message, *api.Options) (*types.ChatResponse, error)
	ChatStream(context.Context, []api.Message, *api.Options) (<-chan types.StreamResponse, error)
}

func TestPrivateModelProtocolsSendButNeverLogOrDump(t *testing.T) {
	for _, protocol := range []string{"completions", "responses", "anthropic", "google"} {
		t.Run(protocol, func(t *testing.T) {
			marker := "PRIVATE_SOURCE_38493"
			var out bytes.Buffer
			log := logger.GetLogger(context.Background()).Logger
			old := log.Out
			log.SetOutput(&out)
			defer log.SetOutput(old)
			stdOld := stdlog.Writer()
			stdlog.SetOutput(&out)
			defer stdlog.SetOutput(stdOld)
			dir := t.TempDir()
			t.Setenv("WEKNORA_LLM_STREAM_RAW_DUMP_DIR", dir)
			calls := 0
			fail := false
			transport := privateRoundTripper(func(req *http.Request) (*http.Response, error) {
				calls++
				raw, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				require.Contains(t, string(raw), marker)
				require.True(t, api.IsPrivateModelCall(req.Context()))
				if fail {
					return &http.Response{StatusCode: 400, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("PRIVATE_PROVIDER_ERROR image unsupported")), Request: req}, nil
				}
				body := ""
				stream := req.Header.Get("Accept") == "text/event-stream"
				switch protocol {
				case "completions":
					body = `{"choices":[{"message":{"role":"assistant","content":"PRIVATE_OUTPUT"},"finish_reason":"stop"}]}`
					if stream {
						body = "data: {\"choices\":[{\"delta\":{\"content\":\"PRIVATE_OUTPUT\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
					}
				case "responses":
					body = `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"PRIVATE_OUTPUT"}]}]}`
					if stream {
						body = "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"PRIVATE_OUTPUT\"}\n\nevent: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[]}}\n\n"
					}
				case "anthropic":
					body = `{"type":"message","content":[{"type":"text","text":"PRIVATE_OUTPUT"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`
					if stream {
						body = "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"PRIVATE_OUTPUT\"}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
					}
				case "google":
					body = `{"candidates":[{"content":{"parts":[{"text":"PRIVATE_OUTPUT"}],"role":"model"},"finishReason":"STOP"}]}`
					if stream {
						body = "data: " + body + "\n\n"
					}
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
			})
			// Test-only endpoint whitelist; the in-memory transport never opens a socket.
			t.Setenv("SSRF_WHITELIST", "127.0.0.1")
			endpoint := api.Endpoint{BaseURL: "http://127.0.0.1", Model: "synthetic", Client: &http.Client{Transport: transport}}
			var client privateProtocol
			switch protocol {
			case "completions":
				client = openaicompletions.New(openaicompletions.Config{Endpoint: endpoint, Settings: api.DefaultOpenAICompletions()})
			case "responses":
				client = openairesponses.New(openairesponses.Config{Endpoint: endpoint})
			case "anthropic":
				client = anthropicmessages.New(anthropicmessages.Config{Endpoint: endpoint})
			case "google":
				client = googlegenai.New(googlegenai.Config{Endpoint: endpoint})
			}
			ctx := api.WithPrivateModelCall(context.Background())
			messages := []api.Message{{Role: "user", Content: marker}}
			bad := []api.Message{{Role: "user", Images: []string{"local://PRIVATE_RESOLVER_SENTINEL"}}}
			_, err := client.Chat(ctx, bad, nil)
			require.ErrorIs(t, err, api.ErrPrivateModelUnsupported)
			_, err = client.ChatStream(ctx, bad, nil)
			require.ErrorIs(t, err, api.ErrPrivateModelUnsupported)
			_, err = client.Chat(ctx, messages, &api.Options{Tools: []api.Tool{{}}})
			require.ErrorIs(t, err, api.ErrPrivateModelUnsupported)
			require.Zero(t, calls)
			require.Empty(t, out.String()) // includes the standard logger used by image resolution

			response, err := client.Chat(ctx, messages, &api.Options{MaxTokens: 32, CacheRetention: api.CacheRetentionNone})
			require.NoError(t, err)
			require.NotNil(t, response)
			require.Contains(t, response.Content, "PRIVATE_OUTPUT")
			ch, err := client.ChatStream(ctx, messages, &api.Options{MaxTokens: 32, CacheRetention: api.CacheRetentionNone})
			require.NoError(t, err)
			var streamed strings.Builder
			for event := range ch {
				streamed.WriteString(event.Content)
			}
			require.Contains(t, streamed.String(), "PRIVATE_OUTPUT")
			fail = true
			_, err = client.Chat(ctx, messages, &api.Options{MaxTokens: 32})
			require.Error(t, err)
			require.Contains(t, err.Error(), "PRIVATE_PROVIDER_ERROR") // Career boundary must sanitize this.
			require.NotContains(t, out.String(), "PRIVATE_PROVIDER_ERROR")
			_, err = client.ChatStream(ctx, messages, &api.Options{MaxTokens: 32})
			require.Error(t, err)
			require.Equal(t, 4, calls) // unsupported-image error never auto-retries a private call
			require.NotContains(t, out.String(), marker)
			require.NotContains(t, out.String(), "PRIVATE_OUTPUT")
			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			require.Empty(t, entries)
		})
	}
}
