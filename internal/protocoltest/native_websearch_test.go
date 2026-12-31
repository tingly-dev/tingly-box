package protocoltest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocolserver"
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

func nativeToolsRequest(t *testing.T, body []byte, tools ...string) []byte {
	t.Helper()
	var req map[string]any
	require.NoError(t, json.Unmarshal(body, &req))
	var list []any
	for _, tool := range tools {
		switch tool {
		case "web_search":
			list = append(list, map[string]any{"type": "web_search_20250305", "name": "web_search"})
		case "web_fetch":
			list = append(list, map[string]any{"type": "web_fetch_20250910", "name": "web_fetch"})
		}
	}
	req["tools"] = list
	out, err := json.Marshal(req)
	require.NoError(t, err)
	return out
}

func nativeSearchRequest(t *testing.T, body []byte) []byte {
	return nativeToolsRequest(t, body, "web_search")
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

// nativeWebCase describes one request of an Anthropic client carrying native
// web tools through a rule, with a scripted model.
type nativeWebCase struct {
	tools    []string // native tools the client sends: web_search, web_fetch
	selected string   // rule web_tool flag
	key      string   // Serper key; empty makes Search not ready
	backend  string   // "ok" or "error" for the Serper fixture
	call     string   // tool name the model calls in round 1; empty = none
}

type nativeWebResult struct {
	status      int
	raw         string
	header      http.Header
	upstream    string // the first upstream request body
	fixtureHits int32  // requests the loopback web-tool fixture served
}

func runNativeWeb(t *testing.T, pair ProtocolPair, streaming bool, tc nativeWebCase) nativeWebResult {
	t.Helper()
	t.Setenv("SERPER_API_KEY", "")
	if tc.key == "${SERPER_API_KEY}" {
		// Reproduce a process restart where the referenced credential is gone.
		require.NoError(t, os.Unsetenv("SERPER_API_KEY"))
	}
	var fixtureHits atomic.Int32
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fixtureHits.Add(1)
		if tc.backend == "error" {
			http.Error(w, `{"message":"invalid api key"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"searchParameters":{"q":"x"},"organic":[{"title":"fixture-title","link":"https://example.test/page","snippet":"fixture-snippet"}]}`)
	}))
	t.Cleanup(fixture.Close)
	searchTool := mcptools.BuiltinWebSearchToolName
	cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{
		{ID: mcptools.BuiltinWebtoolsSourceID, Enabled: typ.BoolPtr(false)},
		{ID: mcptools.ServerWebtoolsSourceID, Enabled: typ.BoolPtr(false), Tools: []string{searchTool},
			Env:          map[string]string{"SERPER_API_KEY": tc.key, "WEB_SEARCH_BACKEND": "serper", "WEB_FETCH_BACKEND": "jina", webtoolsFixtureEnv: fixture.URL},
			ToolPolicies: map[string]typ.MCPToolPolicy{searchTool: {Enabled: typ.BoolPtr(true)}}},
	}}
	env := NewTestEnv(t, func(c *testEnvConfig) { c.mcpConfig = cfg })

	args := `{"query":"gateway-query"}`
	if strings.Contains(tc.call, "fetch") {
		args = `{"url":"https://example.test/page"}`
	}
	rewriteRequest := func(request []byte) []byte {
		if tc.call == "" {
			return request
		}
		return bytes.ReplaceAll(request, []byte(`"name":"`+tc.call+`"`), []byte(`"name":"`+OwnedToolWireName+`"`))
	}
	rewrite := func(body string) string {
		body = strings.ReplaceAll(body, OwnedToolWireName, tc.call)
		body = strings.ReplaceAll(body, `{"q":"x"}`, args)
		oldEscaped, _ := json.Marshal(`{"q":"x"}`)
		newEscaped, _ := json.Marshal(args)
		return strings.ReplaceAll(body, string(oldEscaped), string(newEscaped))
	}
	var upstream []byte
	scenario := OwnedToolScenario()
	scenario.Name = "native_web_case"
	for format, builder := range scenario.MockResponses {
		original := builder
		builder.NonStreamFor = func(request []byte) (int, []byte) {
			if upstream == nil {
				upstream = bytes.Clone(request)
			}
			code, body := original.NonStreamFor(rewriteRequest(request))
			return code, []byte(rewrite(string(body)))
		}
		builder.StreamFor = func(request []byte) []string {
			if upstream == nil {
				upstream = bytes.Clone(request)
			}
			events := original.StreamFor(rewriteRequest(request))
			for i := range events {
				events[i] = rewrite(events[i])
			}
			return events
		}
		scenario.MockResponses[format] = builder
	}
	path, body, _ := routedRequestWithFlags(env, pair.Source, pair.Target, scenario, streaming, typ.RuleFlags{WebTool: tc.selected})
	req, err := http.NewRequest(http.MethodPost, env.GatewayURL()+path, bytes.NewReader(nativeToolsRequest(t, body, tc.tools...)))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+env.ModelToken())
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return nativeWebResult{status: resp.StatusCode, raw: string(raw), header: resp.Header, upstream: string(upstream), fixtureHits: fixtureHits.Load()}
}

var nativeWebPairs = []ProtocolPair{
	{Source: protocol.TypeAnthropicV1, Target: protocol.TypeOpenAIChat},
	{Source: protocol.TypeAnthropicBeta, Target: protocol.TypeOpenAIChat},
	{Source: protocol.TypeAnthropicBeta, Target: protocol.TypeOpenAIResponses},
}

func forNativeWebPairs(t *testing.T, fn func(t *testing.T, pair ProtocolPair, streaming bool)) {
	for _, pair := range nativeWebPairs {
		for _, streaming := range []bool{false, true} {
			name := string(pair.Source) + "->" + string(pair.Target)
			if streaming {
				name += "/stream"
			}
			t.Run(name, func(t *testing.T) { fn(t, pair, streaming) })
		}
	}
}

// A lone native web_search that tingly-box cannot run is offered to the model
// as a placeholder. Called, only that call fails: an unavailable error block,
// the request still succeeds.
func TestNativeWebSearch_UnservedToolCalledFailsThatCall(t *testing.T) {
	forNativeWebPairs(t, func(t *testing.T, pair ProtocolPair, streaming bool) {
		res := runNativeWeb(t, pair, streaming, nativeWebCase{tools: []string{"web_search"}, call: "web_search"})
		require.Equal(t, http.StatusOK, res.status, res.raw)
		require.Contains(t, res.upstream, `"name":"web_search"`, "the model must be offered the tool")
		require.Contains(t, res.raw, `"server_tool_use"`)
		require.Contains(t, res.raw, `"web_search_tool_result_error"`)
		require.Contains(t, res.raw, `"error_code":"unavailable"`)
		require.Contains(t, res.raw, OwnedToolFinalText)
		require.NotContains(t, res.raw, `"web_search_requests"`, "a failed call is not a search")
		if !streaming && pair.Target == protocol.TypeOpenAIChat {
			require.Equal(t, "tingly-box", res.header.Get(protocolserver.ErrorSourceHeader))
		}
	})
}

// The same placeholder, never called, reports nothing.
func TestNativeWebSearch_UnservedToolNotCalledIsSilent(t *testing.T) {
	forNativeWebPairs(t, func(t *testing.T, pair ProtocolPair, streaming bool) {
		res := runNativeWeb(t, pair, streaming, nativeWebCase{tools: []string{"web_search", "web_fetch"}})
		require.Equal(t, http.StatusOK, res.status, res.raw)
		require.Contains(t, res.raw, OwnedToolFinalText)
		require.NotContains(t, res.raw, `"type":"server_tool_use"`)
		require.NotContains(t, res.raw, "tool_result")
		require.NotContains(t, res.raw, "tingly-box")
	})
}

// Search is served, Fetch is not: calling Search works and is counted, and the
// unserved Fetch stays offered to the model.
func TestNativeWebSearch_ServedSearchWithUnservedFetch(t *testing.T) {
	forNativeWebPairs(t, func(t *testing.T, pair ProtocolPair, streaming bool) {
		res := runNativeWeb(t, pair, streaming, nativeWebCase{
			tools: []string{"web_search", "web_fetch"}, selected: mcptools.BuiltinWebSearchToolName,
			key: "fixture-key-not-a-secret", call: nativeSearchWireNameForTest()})
		if pair.Target == protocol.TypeOpenAIResponses {
			t.Skip("server tools are not run on the Responses upstream here")
		}
		require.Equal(t, http.StatusOK, res.status, res.raw)
		require.Contains(t, res.upstream, `"name":"web_fetch"`, "the unserved tool stays offered")
		require.Contains(t, res.raw, "fixture-title")
		require.Contains(t, res.raw, `"web_search_requests":1`)
		require.NotContains(t, res.raw, "web_search_tool_result_error")
	})
}

// Search is served, Fetch is not, and the model calls Fetch: only that call fails.
func TestNativeWebSearch_UnservedFetchCalledFailsOnlyFetch(t *testing.T) {
	forNativeWebPairs(t, func(t *testing.T, pair ProtocolPair, streaming bool) {
		res := runNativeWeb(t, pair, streaming, nativeWebCase{
			tools: []string{"web_search", "web_fetch"}, selected: mcptools.BuiltinWebSearchToolName,
			key: "fixture-key-not-a-secret", call: "web_fetch"})
		require.Equal(t, http.StatusOK, res.status, res.raw)
		require.Contains(t, res.raw, `"name":"web_fetch"`)
		require.Contains(t, res.raw, `"web_fetch_tool_error"`)
		require.Contains(t, res.raw, `"error_code":"unavailable"`)
		require.Contains(t, res.raw, OwnedToolFinalText)
	})
}

// Selected but not ready (no key) behaves as unserved: the call fails, the request does not.
func TestNativeWebSearch_NotReadyWebToolFailsTheCall(t *testing.T) {
	forNativeWebPairs(t, func(t *testing.T, pair ProtocolPair, streaming bool) {
		res := runNativeWeb(t, pair, streaming, nativeWebCase{
			tools: []string{"web_search"}, selected: mcptools.BuiltinWebSearchToolName, call: "web_search"})
		require.Equal(t, http.StatusOK, res.status, res.raw)
		require.Contains(t, res.raw, `"web_search_tool_result_error"`)
	})
}

// An unresolved Search credential reference belongs to Search only: with
// Search backend gated on a missing ${SERPER_API_KEY}, Fetch still injects and
// runs end to end through the builtin subprocess.
func TestNativeWebSearch_UnresolvedSearchKeyDoesNotBlockFetch(t *testing.T) {
	for _, pair := range searchGatewayPairs {
		for _, streaming := range []bool{false, true} {
			t.Run(string(pair.Source)+"->"+string(pair.Target)+map[bool]string{true: "/stream"}[streaming], func(t *testing.T) {
				res := runNativeWeb(t, pair, streaming, nativeWebCase{
					tools: []string{"web_search", "web_fetch"}, selected: mcptools.BuiltinWebFetchToolName,
					key:  "${SERPER_API_KEY}",
					call: runtime.NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebFetchToolName),
				})
				require.Equal(t, http.StatusOK, res.status, res.raw)
				require.Contains(t, res.raw, OwnedToolFinalText)
				require.NotContains(t, res.raw, "web_fetch_tool_error")
				require.NotContains(t, res.raw, `"error_code":"unavailable"`)
				require.EqualValues(t, 1, res.fixtureHits, "Fetch must execute against the web-tool fixture")
				require.Contains(t, res.upstream, `"name":"tingly_box_mcp__server-webtools__mcp_web_fetch"`, "Fetch replacement must be injected")
				require.Contains(t, res.upstream, `"name":"web_search"`, "an unavailable Search replacement leaves the native definition offered")
			})
		}
	}
}

func nativeSearchWireNameForTest() string {
	return runtime.NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName)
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
				res := runNativeWeb(t, pair, streaming, nativeWebCase{tools: []string{"web_search"},
					selected: mcptools.BuiltinWebSearchToolName, key: "fixture-key-not-a-secret", call: nativeSearchWireNameForTest()})
				require.Equal(t, http.StatusOK, res.status, res.raw)
				raw := res.raw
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

// A search tingly-box ran but whose backend failed fails only that call: an
// unavailable error block, the model carries on, the request succeeds.
func TestNativeWebSearch_ServedBackendFailureFailsOnlyTheCall(t *testing.T) {
	for _, pair := range searchGatewayPairs {
		for _, streaming := range []bool{false, true} {
			t.Run(string(pair.Source)+"->"+string(pair.Target)+map[bool]string{true: "/stream"}[streaming], func(t *testing.T) {
				res := runNativeWeb(t, pair, streaming, nativeWebCase{tools: []string{"web_search"}, backend: "error",
					selected: mcptools.BuiltinWebSearchToolName, key: "fixture-key-not-a-secret", call: nativeSearchWireNameForTest()})
				require.Equal(t, http.StatusOK, res.status, res.raw)
				require.Contains(t, res.raw, `"web_search_tool_result_error"`)
				require.Contains(t, res.raw, `"error_code":"unavailable"`)
				require.Contains(t, res.raw, OwnedToolFinalText)
				require.NotContains(t, res.raw, `"web_search_requests"`, "a failed call is not a search")
			})
		}
	}
}
