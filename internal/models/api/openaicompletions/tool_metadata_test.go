package openaicompletions

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/JORDYNing/KnowBase/internal/models/api"
	"github.com/JORDYNing/KnowBase/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenericGatewayToolSignatureHTTPRoundTrip(t *testing.T) {
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	for _, stream := range []bool{false, true} {
		t.Run(map[bool]string{false: "json", true: "sse_late_signature"}[stream], func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				var body map[string]any
				if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&body)) {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if requests == 2 {
					messages := body["messages"].([]any)
					call := messages[1].(map[string]any)["tool_calls"].([]any)[0].(map[string]any)
					assert.Equal(t, "call_1", call["id"])
					assert.Equal(t, map[string]any{"google": map[string]any{"thought_signature": "opaque-signature"}}, call["extra_content"])
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"done"},"finish_reason":"stop"}]}`))
					return
				}
				if stream {
					w.Header().Set("Content-Type", "text/event-stream")
					// Gateways may send the signature after all function arguments.
					_, _ = w.Write([]byte("data: " + `{"choices":[{"delta":{"tool_calls":[{"index":3,"id":"call_1","type":"function","function":{"name":"search","arguments":"{}"}}]}}]}` + "\n\n"))
					w.(http.Flusher).Flush()
					_, _ = w.Write([]byte("data: " + `{"choices":[{"delta":{"tool_calls":[{"index":3,"extra_content":{"google":{"thought_signature":"opaque-signature"}}}]}}]}` + "\n\n"))
					_, _ = w.Write([]byte("data: " + `{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}` + "\n\ndata: [DONE]\n\n"))
				} else {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"choices":[{"message":{"tool_calls":[{"id":"call_1","type":"function","function":{"name":"search","arguments":"{}"},"extra_content":{"google":{"thought_signature":"opaque-signature"}}}]},"finish_reason":"tool_calls"}]}`))
				}
			}))
			defer server.Close()
			c := New(Config{Endpoint: api.Endpoint{BaseURL: server.URL, Model: "gemini-via-generic"}, Settings: api.DefaultOpenAICompletions()})
			messages := []api.Message{{Role: "user", Content: "search"}}
			var calls []types.LLMToolCall
			if stream {
				ch, err := c.ChatStream(context.Background(), messages, nil)
				require.NoError(t, err)
				for chunk := range ch {
					require.NotEqual(t, types.ResponseTypeError, chunk.ResponseType, chunk.Content)
					if len(chunk.ToolCalls) > 0 {
						calls = chunk.ToolCalls
					}
				}
			} else {
				response, err := c.Chat(context.Background(), messages, nil)
				require.NoError(t, err)
				calls = response.ToolCalls
			}
			require.Len(t, calls, 1)
			require.JSONEq(t, `{"google":{"thought_signature":"opaque-signature"}}`, string(calls[0].ProviderMetadata["extra_content"]))
			messages = append(messages, api.Message{Role: "assistant", ToolCalls: []api.ToolCall{{ID: calls[0].ID, Type: calls[0].Type, Function: api.FunctionCall{Name: calls[0].Function.Name, Arguments: calls[0].Function.Arguments}, ProviderMetadata: calls[0].ProviderMetadata}}}, api.Message{Role: "tool", ToolCallID: "call_1", Content: "result"})
			response, err := c.Chat(context.Background(), messages, nil)
			require.NoError(t, err)
			assert.Equal(t, "done", response.Content)
			assert.Equal(t, 2, requests)
		})
	}
}

func TestToolMetadataCannotOverrideReservedFields(t *testing.T) {
	c := newClient(t, func(cfg *Config) {
		cfg.Settings.ToolCallExtraFields = []string{"id", "type", "function", "index", "vendor_extension", "extra_content"}
	})
	md := c.extractToolCallMetadata(json.RawMessage(`{"id":"evil","type":"evil","function":{},"index":99,"vendor_extension":{"v":1},"extra_content":null}`))
	require.Equal(t, types.ToolCallMetadata{"vendor_extension": json.RawMessage(`{"v":1}`)}, md)
	// Also guard replay of persisted metadata from older versions.
	md["id"] = json.RawMessage(`"evil"`)
	md["function"] = json.RawMessage(`{"name":"evil"}`)
	md["index"] = json.RawMessage(`99`)
	body := bodyJSON(t, c, []api.Message{{Role: "assistant", ToolCalls: []api.ToolCall{{ID: "real", Function: api.FunctionCall{Name: "search", Arguments: "{}"}, ProviderMetadata: md}}}}, nil, false)
	call := body["messages"].([]any)[0].(map[string]any)["tool_calls"].([]any)[0].(map[string]any)
	assert.Equal(t, "real", call["id"])
	assert.Equal(t, "search", call["function"].(map[string]any)["name"])
	assert.NotContains(t, call, "index")
	assert.Equal(t, map[string]any{"v": float64(1)}, call["vendor_extension"])
}
