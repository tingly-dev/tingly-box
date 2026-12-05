package protocoltest

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/protocol"
)

// Anthropic native web_search: the model-side search runs upstream, and the
// response carries server_tool_use + web_search_tool_result blocks and
// usage.server_tool_use.web_search_requests. Claude Code derives "Did N
// searches" from them.

const nativeSearchText = "native-search-final"

func nativeSearchNonStream() map[string]any {
	return map[string]any{
		"id": "msg-ws", "type": "message", "role": "assistant", "model": "worker-model",
		"content": []map[string]any{
			{"type": "server_tool_use", "id": "srvtoolu_ws1", "name": "web_search", "input": map[string]any{"query": "a-share close"}},
			{"type": "web_search_tool_result", "tool_use_id": "srvtoolu_ws1", "content": []map[string]any{
				{"type": "web_search_result", "url": "https://example.test/a", "title": "result-title", "encrypted_content": "enc", "page_age": "1 day"},
			}},
			{"type": "text", "text": nativeSearchText},
		},
		"stop_reason": "end_turn",
		"usage": map[string]any{"input_tokens": 12, "output_tokens": 5,
			"server_tool_use": map[string]any{"web_search_requests": 1}},
	}
}

func nativeSearchStream() []string {
	return []string{
		`event: message_start`,
		`data: {"type":"message_start","message":{"id":"msg-ws","type":"message","role":"assistant","model":"worker-model","content":[],"stop_reason":null,"usage":{"input_tokens":12,"output_tokens":0}}}`,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","id":"srvtoolu_ws1","name":"web_search","input":{}}}`,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"a-share close\"}"}}`,
		`event: content_block_stop`,
		`data: {"type":"content_block_stop","index":0}`,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":1,"content_block":{"type":"web_search_tool_result","tool_use_id":"srvtoolu_ws1","content":[{"type":"web_search_result","url":"https://example.test/a","title":"result-title","encrypted_content":"enc","page_age":"1 day"}]}}`,
		`event: content_block_stop`,
		`data: {"type":"content_block_stop","index":1}`,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":2,"content_block":{"type":"text","text":""}}`,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":2,"delta":{"type":"text_delta","text":"` + nativeSearchText + `"}}`,
		`event: content_block_stop`,
		`data: {"type":"content_block_stop","index":2}`,
		`event: message_delta`,
		`data: {"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":5,"server_tool_use":{"web_search_requests":1}}}`,
		`event: message_stop`,
		`data: {"type":"message_stop"}`,
	}
}

func nativeSearchScenario() Scenario {
	return Scenario{
		Name: "native_web_search",
		MockResponses: map[ResponseFormat]MockResponseBuilder{
			FormatAnthropic: {
				NonStream: func() (int, []byte) { return http.StatusOK, mustMarshal(nativeSearchNonStream()) },
				Stream:    nativeSearchStream,
			},
		},
	}
}

func sendNativeSearch(t *testing.T, source, target protocol.APIType, streaming bool) (upstream, raw string) {
	t.Helper()
	env := NewTestEnv(t)
	path, body, _ := routedRequest(env, source, target, nativeSearchScenario(), streaming)
	var req map[string]any
	require.NoError(t, json.Unmarshal(body, &req))
	req["tools"] = []any{map[string]any{"type": "web_search_20250305", "name": "web_search", "max_uses": 8}}
	body, err := json.Marshal(req)
	require.NoError(t, err)
	status, raw := sendRaw(t, env, path, body)
	require.Equal(t, http.StatusOK, status, raw)
	return string(env.virtual.LastRequest(cacheControlEndpoint(target)).Body), raw
}

// Same-protocol passthrough: the search blocks and the usage counter must
// reach the client untouched.
func TestNativeWebSearch_AnthropicPassthroughKeepsServerBlocks(t *testing.T) {
	pairs := []ProtocolPair{
		{Source: protocol.TypeAnthropicV1, Target: protocol.TypeAnthropicV1},
		{Source: protocol.TypeAnthropicBeta, Target: protocol.TypeAnthropicBeta},
		{Source: protocol.TypeAnthropicV1, Target: protocol.TypeAnthropicBeta},
		{Source: protocol.TypeAnthropicBeta, Target: protocol.TypeAnthropicV1},
	}
	for _, pair := range pairs {
		for _, streaming := range []bool{false, true} {
			name := string(pair.Source) + "->" + string(pair.Target)
			if streaming {
				name += "/stream"
			}
			t.Run(name, func(t *testing.T) {
				upstream, raw := sendNativeSearch(t, pair.Source, pair.Target, streaming)
				require.Contains(t, upstream, "web_search_20250305", "native tool definition must reach the upstream")
				require.Contains(t, raw, `"server_tool_use"`)
				require.Contains(t, raw, `"web_search_tool_result"`)
				require.Contains(t, raw, `"web_search_requests":1`)
				require.Contains(t, raw, "result-title")
			})
		}
	}
}

// Anthropic client on an OpenAI-compatible upstream: the native server tool
// has no OpenAI equivalent, so conversion drops it and the request still
// succeeds with no search, which Claude Code shows as "Did 0 searches". This
// pins today's behavior; flip it once the unsupported-upstream policy
// (passthrough / local search / explicit error) is decided.
func TestNativeWebSearch_OpenAIUpstreamDropsToolSilently(t *testing.T) {
	for _, source := range []protocol.APIType{protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta} {
		t.Run(string(source), func(t *testing.T) {
			env := NewTestEnv(t)
			sc := OwnedToolScenario()
			sc.Name = "native_search_openai_upstream"
			path, body, _ := routedRequest(env, source, protocol.TypeOpenAIChat, sc, false)
			var req map[string]any
			require.NoError(t, json.Unmarshal(body, &req))
			req["tools"] = []any{map[string]any{"type": "web_search_20250305", "name": "web_search"}}
			body, _ = json.Marshal(req)
			status, raw := sendRaw(t, env, path, body)
			require.Equal(t, http.StatusOK, status, raw)
			require.NotContains(t, string(env.virtual.LastRequest(EndpointChat).Body), "web_search")
			require.NotContains(t, raw, "server_tool_use\":{\"web_search_requests")
		})
	}
}
