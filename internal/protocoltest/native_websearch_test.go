package protocoltest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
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

func nativeSearchRequest(t *testing.T, body []byte) []byte {
	t.Helper()
	var req map[string]any
	require.NoError(t, json.Unmarshal(body, &req))
	req["tools"] = []any{map[string]any{"type": "web_search_20250305", "name": "web_search"}}
	out, err := json.Marshal(req)
	require.NoError(t, err)
	return out
}

// Anthropic client on an OpenAI-family upstream with no Web Tool selected:
// the native tool cannot be converted, so the request fails with an error
// that names tingly-box and is never sent upstream (it used to be dropped
// silently and answered 200, shown by Claude Code as "Did 0 searches").
func TestNativeWebSearch_OpenAIUpstreamWithoutWebToolIsRejected(t *testing.T) {
	for _, target := range []protocol.APIType{protocol.TypeOpenAIChat, protocol.TypeOpenAIResponses} {
		for _, source := range []protocol.APIType{protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta} {
			t.Run(string(source)+"->"+string(target), func(t *testing.T) {
				env := NewTestEnv(t)
				sc := OwnedToolScenario()
				sc.Name = "native_search_rejected"
				path, body, _ := routedRequest(env, source, target, sc, false)
				status, raw := sendRaw(t, env, path, nativeSearchRequest(t, body))
				require.Equal(t, http.StatusBadRequest, status, raw)
				require.Contains(t, raw, "tingly_box_unsupported_server_tool")
				require.Contains(t, raw, "not the upstream provider")
				require.Zero(t, env.VirtualCallCount(), "the request must not reach the upstream")
			})
		}
	}
}

// An error the upstream itself returns for a native web_search passes through
// with its status and message.
func TestNativeWebSearch_UpstreamErrorPassesThrough(t *testing.T) {
	sc := Scenario{Name: "native_search_upstream_error", MockResponses: map[ResponseFormat]MockResponseBuilder{
		FormatAnthropic: {
			NonStream: func() (int, []byte) {
				return http.StatusBadRequest, []byte(`{"type":"error","error":{"type":"invalid_request_error","message":"web_search is not supported by upstream-x"}}`)
			},
		},
	}}
	env := NewTestEnv(t)
	path, body, _ := routedRequest(env, protocol.TypeAnthropicBeta, protocol.TypeAnthropicBeta, sc, false)
	status, raw := sendRaw(t, env, path, nativeSearchRequest(t, body))
	require.Equal(t, http.StatusBadRequest, status, raw)
	require.Contains(t, raw, "web_search is not supported by upstream-x")
	require.NotContains(t, raw, "tingly_box_unsupported_server_tool")
}

// searchGatewayResult sends an Anthropic client's native web_search through a
// rule that selects tingly-box's Web Search, backed by a Serper fixture. The
// model (OwnedToolScenario) calls the search once, then answers.
func searchGatewayResult(t *testing.T, pair ProtocolPair, streaming bool, backend string) (status int, raw string) {
	t.Helper()
	t.Setenv("SERPER_API_KEY", "")
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if backend == "error" {
			http.Error(w, `{"message":"invalid api key"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"searchParameters":{"q":"x"},"organic":[{"title":"fixture-title","link":"https://example.test/page","snippet":"fixture-snippet"}]}`)
	}))
	t.Cleanup(fixture.Close)
	key := "fixture-key-not-a-secret"
	if backend == "unconfigured" {
		key = ""
	}
	tool := mcptools.BuiltinWebSearchToolName
	cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{
		{ID: mcptools.BuiltinWebtoolsSourceID, Enabled: typ.BoolPtr(false)},
		{ID: mcptools.ServerWebtoolsSourceID, Enabled: typ.BoolPtr(false), Tools: []string{tool},
			Env:          map[string]string{"SERPER_API_KEY": key, "WEB_SEARCH_BACKEND": "serper", "WEB_FETCH_BACKEND": "jina", webtoolsFixtureEnv: fixture.URL},
			ToolPolicies: map[string]typ.MCPToolPolicy{tool: {Enabled: typ.BoolPtr(true)}}},
	}}
	env := NewTestEnv(t, func(c *testEnvConfig) { c.mcpConfig = cfg })
	wire := runtime.NormalizeToolName(mcptools.ServerWebtoolsSourceID, tool)
	args := `{"query":"gateway-query"}`
	rewrite := func(body string) string {
		body = strings.ReplaceAll(body, OwnedToolWireName, wire)
		body = strings.ReplaceAll(body, `{"q":"x"}`, args)
		oldEscaped, _ := json.Marshal(`{"q":"x"}`)
		newEscaped, _ := json.Marshal(args)
		return strings.ReplaceAll(body, string(oldEscaped), string(newEscaped))
	}
	scenario := OwnedToolScenario()
	scenario.Name = "native_search_gateway"
	for format, builder := range scenario.MockResponses {
		original := builder
		builder.NonStreamFor = func(request []byte) (int, []byte) {
			code, body := original.NonStreamFor(bytes.ReplaceAll(request, []byte(wire), []byte(OwnedToolWireName)))
			return code, []byte(rewrite(string(body)))
		}
		builder.StreamFor = func(request []byte) []string {
			events := original.StreamFor(bytes.ReplaceAll(request, []byte(wire), []byte(OwnedToolWireName)))
			for i := range events {
				events[i] = rewrite(events[i])
			}
			return events
		}
		scenario.MockResponses[format] = builder
	}
	path, body, _ := routedRequestWithFlags(env, pair.Source, pair.Target, scenario, streaming, typ.RuleFlags{WebTool: tool})
	status, raw = sendRaw(t, env, path, nativeSearchRequest(t, body))
	return status, raw
}

var searchGatewayPairs = []ProtocolPair{
	{Source: protocol.TypeAnthropicV1, Target: protocol.TypeAnthropicBeta},
	{Source: protocol.TypeAnthropicBeta, Target: protocol.TypeAnthropicBeta},
	{Source: protocol.TypeAnthropicV1, Target: protocol.TypeOpenAIChat},
	{Source: protocol.TypeAnthropicBeta, Target: protocol.TypeOpenAIChat},
}

// With the rule's web_tool on, a search tingly-box ran is shown to the client
// as Anthropic shows its own: server_tool_use, web_search_tool_result and the
// usage counter Claude Code reads for "Did N searches".
func TestNativeWebSearch_WebToolShowsExecutedSearch(t *testing.T) {
	for _, pair := range searchGatewayPairs {
		for _, streaming := range []bool{false, true} {
			t.Run(string(pair.Source)+"->"+string(pair.Target)+map[bool]string{true: "/stream"}[streaming], func(t *testing.T) {
				status, raw := searchGatewayResult(t, pair, streaming, "ok")
				require.Equal(t, http.StatusOK, status, raw)
				require.Contains(t, raw, OwnedToolFinalText)
				require.Contains(t, raw, `"server_tool_use"`)
				require.Contains(t, raw, `"web_search_tool_result"`)
				require.Contains(t, raw, "fixture-title")
				require.Contains(t, raw, "https://example.test/page")
				require.Contains(t, raw, `"web_search_requests":1`)
				require.Contains(t, raw, `"id":"srvtoolu_`)
				require.NotContains(t, raw, "mcp_web_search", "the replacement tool must not reach the client")
			})
		}
	}
}

// A search tingly-box could not run fails the request, naming tingly-box as
// the source, instead of answering as if nothing was searched.
func TestNativeWebSearch_WebToolFailureIsReported(t *testing.T) {
	for _, pair := range searchGatewayPairs {
		for _, streaming := range []bool{false, true} {
			t.Run(string(pair.Source)+"->"+string(pair.Target)+map[bool]string{true: "/stream"}[streaming], func(t *testing.T) {
				status, raw := searchGatewayResult(t, pair, streaming, "error")
				require.NotContains(t, raw, OwnedToolFinalText)
				require.Contains(t, raw, "tingly-box web search failed")
				require.Contains(t, raw, "not by the upstream model provider")
				if !streaming {
					require.GreaterOrEqual(t, status, 400, raw)
				}
			})
		}
	}
}

// Selected but not ready (no key) on an OpenAI upstream is the same
// tingly-box error as an unselected tool, not a silent drop.
func TestNativeWebSearch_WebToolNotReadyIsRejected(t *testing.T) {
	status, raw := searchGatewayResult(t, searchGatewayPairs[3], false, "unconfigured")
	require.Equal(t, http.StatusBadRequest, status, raw)
	require.Contains(t, raw, "not ready")
	require.Contains(t, raw, "tingly_box_unsupported_server_tool")
}
