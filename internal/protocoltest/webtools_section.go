package protocoltest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// This file is the builtin web-tools execution section of the harness
// (`harness matrix --mode=webtools`). It complements the rule-flag `web_tool`
// case (which proves injection only) and the generic servertool section (which
// uses the in-process echo tool): here the request crosses a real `mcp-builtin`
// stdio subprocess whose outbound HTTP is redirected at a loopback fixture, so
// Serper/Jina request building, the tool round, and result formatting all run
// through the real gateway. Two states are covered:
//
//   - ready: the Server Tools source is globally enabled.
//   - on-demand: Server Tools is globally OFF (and the MCP feature flag is off),
//     but the rule's web_tool flag selects the tool — it must still be injected
//     AND executed end-to-end. This is the #2859 on-demand contract.
//
// The go-test gold standard is TestServerWebtoolsGatewayE2E; this section is the
// CLI-visible equivalent so the harness reports web-tool execution too. The two
// share the fixture runner in webtools_fixture.go (MaybeRunWebtoolsFixture).

// webtoolsCase is one webtools-section row: display metadata plus a body that
// returns the violated expectations (empty = pass) and a detail dump.
type webtoolsCase struct {
	name      string
	scenario  string
	source    protocol.APIType
	target    protocol.APIType
	streaming bool
	run       func(t flagTB) (failures []string, detail string)
}

// webtoolsSectionCases lists the cases for `harness matrix --mode=webtools`.
func webtoolsSectionCases() []webtoolsCase {
	pairs := []ProtocolPair{
		{Source: protocol.TypeOpenAIChat, Target: protocol.TypeOpenAIChat},
		{Source: protocol.TypeAnthropicV1, Target: protocol.TypeAnthropicBeta},
	}
	tools := []string{mcptools.BuiltinWebSearchToolName, mcptools.BuiltinWebFetchToolName}
	var cases []webtoolsCase
	add := func(pair ProtocolPair, streaming bool, tool, state string) {
		cases = append(cases, webtoolsCase{
			name:      fmt.Sprintf("%s->%s/stream=%v/%s/%s", pair.Source, pair.Target, streaming, tool, state),
			scenario:  "webtools_" + strings.ReplaceAll(state, "-", "_"),
			source:    pair.Source,
			target:    pair.Target,
			streaming: streaming,
			run: func(t flagTB) ([]string, string) {
				return runWebtoolsExecutionCase(t, pair, streaming, tool, state)
			},
		})
	}
	for _, pair := range pairs {
		for _, tool := range tools {
			for _, state := range []string{"ready", "on-demand"} {
				add(pair, false, tool, state)
			}
		}
	}
	// One streaming row proves the streamed tool-continuation path too.
	add(pairs[0], true, mcptools.BuiltinWebSearchToolName, "ready")
	return cases
}

// ExecuteAllWebtools runs the builtin web-tools execution section without a
// testing.T and returns one TestResult per case. Name format:
// "webtools/<case name>".
func (m *Matrix) ExecuteAllWebtools() []TestResult {
	cases := webtoolsSectionCases()
	results := make([]TestResult, len(cases))
	runIndexed(len(cases), m.sectionParallelism(), func(i int) {
		results[i] = runWebtoolsCaseCLI(cases[i])
	})
	return results
}

// runWebtoolsCaseCLI executes one webtools case under a flagRecorder.
func runWebtoolsCaseCLI(c webtoolsCase) TestResult {
	res := TestResult{
		Name:      "webtools/" + c.name,
		Scenario:  c.scenario,
		Source:    c.source,
		Target:    c.target,
		Streaming: c.streaming,
	}
	start := time.Now()

	rec := &flagRecorder{}
	var failures []string
	var detail string
	func() {
		defer func() {
			rec.runCleanups()
			if r := recover(); r != nil && r != flagAbort {
				panic(r)
			}
		}()
		failures, detail = c.run(rec)
	}()
	for _, e := range rec.errs {
		failures = append(failures, e.Error)
	}
	for _, f := range failures {
		res.Errors = append(res.Errors, AssertionError{Assertion: "webtools", Error: f, Context: detail})
	}
	res.Passed = len(failures) == 0
	res.Duration = time.Since(start)
	return res
}

// runWebtoolsExecutionCase drives one request through the real gateway, the
// builtin stdio subprocess and the loopback Serper/Jina fixture, then checks the
// tool was discovered, executed once, its result spliced into the model
// continuation, and the server-owned call never leaked to the client.
func runWebtoolsExecutionCase(t flagTB, pair ProtocolPair, streaming bool, tool, state string) ([]string, string) {
	t.Helper()

	var calls atomic.Int32
	var fixMu sync.Mutex
	var fixErrs []string
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/google.serper.dev/search":
			if r.Method != http.MethodPost {
				fixMu.Lock()
				fixErrs = append(fixErrs, "serper method = "+r.Method)
				fixMu.Unlock()
			}
			if got := r.Header.Get("X-API-KEY"); got != "fixture-key-not-a-secret" {
				fixMu.Lock()
				fixErrs = append(fixErrs, "serper X-API-KEY = "+got)
				fixMu.Unlock()
			}
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			if q, _ := payload["q"].(string); q != "gateway-query (site:example.test) -site:blocked.test" {
				fixMu.Lock()
				fixErrs = append(fixErrs, fmt.Sprintf("serper q = %v", payload["q"]))
				fixMu.Unlock()
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"searchParameters":{"q":"gateway-query"},"organic":[{"title":"fixture-search-result","link":"https://example.test/page","snippet":"fixture-search-snippet"}]}`)
		case "/r.jina.ai/https://example.test/page/extract+facts":
			if r.Method != http.MethodGet {
				fixMu.Lock()
				fixErrs = append(fixErrs, "jina method = "+r.Method)
				fixMu.Unlock()
			}
			if got := r.Header.Get("User-Agent"); got != "Tingly-Box/1.0" {
				fixMu.Lock()
				fixErrs = append(fixErrs, "jina User-Agent = "+got)
				fixMu.Unlock()
			}
			_, _ = io.WriteString(w, "fixture-fetch-content")
		default:
			fixMu.Lock()
			fixErrs = append(fixErrs, "unexpected builtin HTTP path "+r.URL.Path)
			fixMu.Unlock()
			http.Error(w, "unexpected fixture path", http.StatusBadRequest)
		}
	}))
	defer fixture.Close()

	onDemand := state == "on-demand"
	sourceEnabled := !onDemand
	cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{
		{ID: mcptools.BuiltinWebtoolsSourceID, Enabled: typ.BoolPtr(false)},
		{ID: mcptools.ServerWebtoolsSourceID, Enabled: typ.BoolPtr(sourceEnabled),
			Tools: []string{tool}, Env: map[string]string{
				"SERPER_API_KEY": "fixture-key-not-a-secret", "WEB_SEARCH_BACKEND": "serper", "WEB_FETCH_BACKEND": "jina",
				webtoolsFixtureEnv: fixture.URL},
			ToolPolicies: map[string]typ.MCPToolPolicy{tool: {Enabled: typ.BoolPtr(true)}}},
	}}
	var flags typ.RuleFlags
	if onDemand {
		flags.WebTool = tool
	}

	env := newCaseEnv(t, func(c *testEnvConfig) { c.mcpConfig = cfg })
	var failures []string
	if env.appConfig.GetGlobalConfig().GetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionMCP) {
		failures = append(failures, "MCP feature flag must stay off for the on-demand/ready web-tool contract")
	}

	wire := runtime.NormalizeToolName(mcptools.ServerWebtoolsSourceID, tool)
	args := `{"query":"gateway-query","allowed_domains":["example.test"],"blocked_domains":["blocked.test"]}`
	marker, header := "fixture-search-snippet", "# Web Search Results for: gateway-query"
	if tool == mcptools.BuiltinWebFetchToolName {
		args = `{"url":"https://example.test/page","prompt":"extract facts"}`
		marker, header = "fixture-fetch-content", "# Fetched Content from: https://example.test/page"
	}

	var mu sync.Mutex
	var requests [][]byte
	capture := func(request []byte) []byte {
		mu.Lock()
		requests = append(requests, bytes.Clone(request))
		mu.Unlock()
		return bytes.ReplaceAll(request, []byte(wire), []byte(OwnedToolWireName))
	}
	rewrite := func(body string) string {
		body = strings.ReplaceAll(body, OwnedToolWireName, wire)
		body = strings.ReplaceAll(body, `{"q":"x"}`, args)
		oldEscaped, _ := json.Marshal(`{"q":"x"}`)
		newEscaped, _ := json.Marshal(args)
		return strings.ReplaceAll(body, string(oldEscaped), string(newEscaped))
	}
	scenario := OwnedToolScenario()
	scenario.Name = "builtin_webtools_harness"
	for format, builder := range scenario.MockResponses {
		original := builder
		builder.NonStreamFor = func(request []byte) (int, []byte) {
			code, body := original.NonStreamFor(capture(request))
			return code, []byte(rewrite(string(body)))
		}
		builder.StreamFor = func(request []byte) []string {
			events := original.StreamFor(capture(request))
			for i := range events {
				events[i] = rewrite(events[i])
			}
			return events
		}
		scenario.MockResponses[format] = builder
	}

	path, body, _ := routedRequestWithFlags(env, pair.Source, pair.Target, scenario, streaming, flags)
	var request map[string]any
	if err := json.Unmarshal(body, &request); err != nil {
		return append(failures, "decode request: "+err.Error()), ""
	}
	if pair.Source == protocol.TypeOpenAIChat {
		request["tools"] = []any{
			map[string]any{"type": "function", "function": map[string]any{"name": "web_search", "parameters": map[string]any{"type": "object"}}},
			map[string]any{"type": "function", "function": map[string]any{"name": "web_fetch", "parameters": map[string]any{"type": "object"}}},
		}
	} else {
		request["tools"] = []any{
			map[string]any{"type": "web_search_20250305", "name": "web_search"},
			map[string]any{"type": "web_fetch_20250910", "name": "web_fetch"},
		}
	}
	body, err := json.Marshal(request)
	if err != nil {
		return append(failures, "encode request: "+err.Error()), ""
	}

	status, raw := sendRaw(t, env, path, body)
	if status != http.StatusOK {
		failures = append(failures, fmt.Sprintf("status = %d", status))
	}
	if !strings.Contains(raw, OwnedToolFinalText) {
		failures = append(failures, "final answer missing from client response")
	}
	if strings.Contains(raw, wire) {
		failures = append(failures, "server-owned call leaked to client")
	}

	mu.Lock()
	captured := append([][]byte(nil), requests...)
	mu.Unlock()
	fixMu.Lock()
	failures = append(failures, fixErrs...)
	fixMu.Unlock()

	if len(captured) < 2 {
		failures = append(failures, fmt.Sprintf("model rounds = %d, want 2 (tool round + final round)", len(captured)))
		return failures, "client response:\n" + raw
	}
	if got := calls.Load(); got != 1 {
		failures = append(failures, fmt.Sprintf("builtin service calls = %d, want 1", got))
	}

	var first map[string]any
	if err := json.Unmarshal(captured[0], &first); err != nil {
		failures = append(failures, "decode captured request: "+err.Error())
		return failures, "client response:\n" + raw
	}
	toolsJSON, _ := json.Marshal(first["tools"])
	native, otherNative := "web_search", "web_fetch"
	if tool == mcptools.BuiltinWebFetchToolName {
		native, otherNative = otherNative, native
	}
	if !strings.Contains(string(toolsJSON), wire) {
		failures = append(failures, "rule-selected web tool not offered upstream")
	}
	if strings.Contains(string(toolsJSON), `"name":"`+native+`"`) {
		failures = append(failures, "native tool not stripped after server replacement")
	}
	if pair.Source == protocol.TypeOpenAIChat || pair.Target == protocol.TypeAnthropicBeta {
		if !strings.Contains(string(toolsJSON), `"name":"`+otherNative+`"`) {
			failures = append(failures, "the other native tool must remain")
		}
	}
	if !strings.Contains(string(captured[1]), marker) {
		failures = append(failures, "real builtin output did not reach the model continuation")
	}
	if !strings.Contains(string(captured[1]), header) {
		failures = append(failures, "builtin result header missing from continuation")
	}
	callID := "call-owned-tool"
	if pair.Target == protocol.TypeAnthropicBeta {
		callID = "toolu-owned-tool"
	}
	if !strings.Contains(string(captured[1]), callID) {
		failures = append(failures, "server tool call id missing from continuation")
	}
	return failures, "client response:\n" + raw
}
