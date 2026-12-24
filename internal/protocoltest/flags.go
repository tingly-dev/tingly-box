package protocoltest

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/constant"
	mcpruntime "github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/sse"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// This file is the rule-flag behavior suite, shared by both the go-test entry
// point (TestRuleFlags) and the CLI matrix (`harness matrix --mode=flags`). It
// is deliberately separate from the protocol matrix (which stays flag-free): the
// matrix tests conversion fidelity, while this suite drives one request per flag
// through the REAL gateway with rule.Flags set and asserts the observable effect
// on either the upstream request the provider received (CapturedRequest) or the
// client response. Each case maps to exactly one key in typ.RuleFlagRegistry().
//
// See .design/rule-flag-testing.md.

// flagTB is the tiny subset of testing.TB the flag cases use, so the same case
// bodies run under `go test` (a *testing.T) and the CLI (a recording shim).
type flagTB interface {
	Helper()
	Cleanup(func())
	Errorf(format string, args ...any)
	Error(args ...any)
	Fatalf(format string, args ...any)
	Fatal(args ...any)
}

// flagCase is one rule-flag behavior test. run performs the full setup → send →
// assert against a fresh gateway env.
type flagCase struct {
	key string // must equal a typ.RuleFlagRegistry() key
	run func(t flagTB, env *TestEnv)
}

// flagScenario is the single shared scenario every flag case routes through.
// One representative fixture is enough: rather than a trivial single-turn text
// exchange, it serves the multi-turn mocks (which advertise a usage block, so
// skip_usage has something to strip) paired with flagBaseRequest below. It
// carries no assertions of its own — the flag suite asserts directly on the
// captured upstream request / client response.
func flagScenario() Scenario {
	s := MultiTurnScenario()
	s.Name = "flags"
	s.Description = "Unified multi-turn fixture for rule-flag behavior tests"
	s.Assertions = nil
	return s
}

// flagBaseRequest is the unified inbound request the flag suite sends: one
// representative, multi-turn conversation that bakes in the material the various
// flags act on, so individual cases set only their flag and assert their slice
// rather than each crafting a bespoke request.
//
//   - OpenAI: a system turn + user/assistant history, array-shaped user content
//     (cursor flattening), a tool list (block_tools), and max_tokens
//     (max_tokens→max_completion_tokens rewrite).
//   - Anthropic: a system block carrying an injected billing header
//     (clean_header) plus a normal block, and a multi-turn message history
//     (thinking budget, etc).
//
// Flags whose test is inherently about a field/shape swap (use_max_tokens,
// claude_code_compat) still pass a small mutate to sendFlag.
func flagBaseRequest(source protocol.APIType, model string, streaming bool) (string, []byte) {
	switch source {
	case protocol.TypeOpenAIChat:
		return "/tingly/openai/v1/chat/completions", mustMarshal(map[string]any{
			"model":      model,
			"max_tokens": 64,
			"stream":     streaming,
			"messages": []map[string]any{
				{"role": "system", "content": "You are a helpful assistant."},
				{"role": "user", "content": []map[string]any{
					{"type": "text", "text": "Hello"},
					{"type": "text", "text": " world"},
				}},
				{"role": "assistant", "content": "Hi — how can I help?"},
				{"role": "user", "content": []map[string]any{
					{"type": "text", "text": "What is the capital of France?"},
				}},
			},
			"tools": []map[string]any{
				{"type": "function", "function": map[string]any{"name": "web_search", "parameters": map[string]any{"type": "object"}}},
				{"type": "function", "function": map[string]any{"name": "keep_me", "parameters": map[string]any{"type": "object"}}},
			},
		})
	case protocol.TypeAnthropicV1:
		return "/tingly/anthropic/v1/messages", mustMarshal(map[string]any{
			"model":      model,
			"max_tokens": 64,
			"stream":     streaming,
			"system": []map[string]any{
				{"type": "text", "text": "x-anthropic-billing-header: secret-token"},
				{"type": "text", "text": "You are a helpful assistant."},
			},
			"messages": []map[string]any{
				{"role": "user", "content": "What is the capital of France?"},
				{"role": "assistant", "content": "It is Paris."},
				{"role": "user", "content": "And the capital of Germany?"},
			},
		})
	default:
		return buildRequest(source, model, streaming)
	}
}

// sendFlag builds the unified flag request for source, applies an optional body
// mutation and extra headers, drives it through the gateway, and returns the
// parsed result. It fails the case on transport errors.
func sendFlag(t flagTB, env *TestEnv, source, target protocol.APIType, reqModel string, streaming bool, mutate func(map[string]any), headers map[string]string) *RoundTripResult {
	t.Helper()
	path, body := flagBaseRequest(source, reqModel, streaming)
	if mutate != nil {
		var m map[string]any
		if err := json.Unmarshal(body, &m); err != nil {
			t.Fatalf("unmarshal base request: %v", err)
		}
		mutate(m)
		body = mustMarshal(m)
	}
	res, err := env.dispatch(source, target, "text", path, body, headers, streaming)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	return res
}

// upstreamToolNames extracts the function/tool names from a captured OpenAI-style
// upstream request body.
func upstreamToolNames(body map[string]any) []string {
	var names []string
	tools, _ := body["tools"].([]any)
	for _, raw := range tools {
		tool, _ := raw.(map[string]any)
		if fn, ok := tool["function"].(map[string]any); ok {
			if name, ok := fn["name"].(string); ok {
				names = append(names, name)
			}
		}
	}
	return names
}

// messageRoles returns the role of each message in an Anthropic/OpenAI-style body.
func messageRoles(body map[string]any) []string {
	var roles []string
	msgs, _ := body["messages"].([]any)
	for _, raw := range msgs {
		if m, ok := raw.(map[string]any); ok {
			if r, ok := m["role"].(string); ok {
				roles = append(roles, r)
			}
		}
	}
	return roles
}

// setupBothModeRoute wires a route whose provider advertises EndpointModeBoth,
// so the openai_endpoint_override flag has a real choice to make (a chat- or
// responses-only provider would ignore the override).
func setupBothModeRoute(env *TestEnv, s Scenario, flags typ.RuleFlags) string {
	env.virtual.RegisterScenario(s)
	providerName := "flag-both-" + s.Name
	registerProvider(env, providerName, env.virtual.URL(), ai.EndpointModeBoth)

	reqModel := "pv-flag-both-" + s.Name
	providerModel := "virtual-model-" + s.Name
	rule := newHarnessRule(reqModel, typ.ScenarioOpenAI, reqModel, providerModel,
		harnessService(providerName, providerModel))
	rule.Flags = flags
	_ = env.appConfig.GetGlobalConfig().AddRequestConfig(rule)
	return reqModel
}

// newCountingServer starts an httptest provider that writes handler's response
// and counts the requests it received, so a test can tell which upstream a
// request was routed to. Unlike failover.go's vmodel-backed startFailingProvider,
// this returns a single canned response decoupled from the model registry — flag
// tests need a fixed body/header or an exact SSE description, not model lookups.
func newCountingServer(t flagTB, handler func(w http.ResponseWriter)) (baseURL string, hits *int64) {
	t.Helper()
	var n int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt64(&n, 1)
		handler(w)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &n
}

// newCountingChatServer is a counting provider that returns a fixed non-stream
// chat completion (assistant content == content).
func newCountingChatServer(t flagTB, content string) (baseURL string, hits *int64) {
	body := mustMarshal(map[string]any{
		"id": "chatcmpl-flag", "object": "chat.completion", "created": 0, "model": "m",
		"choices": []map[string]any{{
			"index":         0,
			"message":       map[string]any{"role": "assistant", "content": content},
			"finish_reason": "stop",
		}},
		"usage": map[string]any{"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2},
	})
	return newCountingServer(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	})
}

// newDescriberServer is a counting provider that answers with an SSE stream (the
// vision adapter always uses the streaming OpenAI endpoint), whose assistant
// content is description.
func newDescriberServer(t flagTB, description string) (baseURL string, hits *int64) {
	delta := mustMarshal(map[string]any{
		"id": "desc", "object": "chat.completion.chunk", "created": 0, "model": "vision-model",
		"choices": []map[string]any{{"index": 0, "delta": map[string]any{"role": "assistant", "content": description}, "finish_reason": nil}},
	})
	done := mustMarshal(map[string]any{
		"id": "desc", "object": "chat.completion.chunk", "created": 0, "model": "vision-model",
		"choices": []map[string]any{{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}},
	})
	lines := []string{"data: " + string(delta), "data: " + string(done), "data: [DONE]"}
	return newCountingServer(t, func(w http.ResponseWriter) {
		sse.WriteSSEResponse(w, lines)
	})
}

// registerProvider registers an OpenAI-style provider pointing at the /v1 root of
// base, with the given endpoint mode.
func registerProvider(env *TestEnv, uuid, base string, mode ai.OpenAIEndpointMode) {
	_ = env.appConfig.AddProvider(&typ.Provider{
		UUID:               uuid,
		Name:               uuid,
		APIBase:            base + "/v1",
		APIStyle:           protocol.APIStyleOpenAI,
		OpenAIEndpointMode: mode,
		Token:              "virtual-token",
		Enabled:            true,
		Timeout:            int64(constant.DefaultRequestTimeout),
	})
}

// registerOpenAIProvider registers a default (chat) OpenAI provider.
func registerOpenAIProvider(env *TestEnv, uuid, base string) {
	registerProvider(env, uuid, base, ai.EndpointModeUnknown)
}

// assertFlattenedContent verifies cursor compatibility flattened every message's
// rich (array) content down to a plain string in the upstream request.
func assertFlattenedContent(t flagTB, body map[string]any) {
	t.Helper()
	msgs, _ := body["messages"].([]any)
	if len(msgs) == 0 {
		t.Fatalf("no upstream messages; body keys=%v", keysOf(body))
	}
	for i, raw := range msgs {
		m, _ := raw.(map[string]any)
		if _, isString := m["content"].(string); !isString {
			t.Errorf("cursor compat left message[%d] content un-flattened; got %T", i, m["content"])
		}
	}
}

func keysOf(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// readRecordedLines walks recordDir for the gzip JSONL session files the
// scenario sinks write ({dir}/{scenario}/sessions/{date}/{session}.jsonl.gz)
// and decodes every record line into a generic map.
func readRecordedLines(t flagTB, recordDir string) []map[string]any {
	t.Helper()
	var records []map[string]any
	_ = filepath.WalkDir(recordDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".jsonl.gz") {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			t.Errorf("open record file %s: %v", path, err)
			return nil
		}
		defer f.Close()
		zr, err := gzip.NewReader(f)
		if err != nil {
			t.Errorf("gzip open %s: %v", path, err)
			return nil
		}
		zr.Multistream(true)
		sc := bufio.NewScanner(zr)
		sc.Buffer(make([]byte, 0, 1<<20), 1<<24)
		for sc.Scan() {
			var m map[string]any
			if err := json.Unmarshal(sc.Bytes(), &m); err == nil {
				records = append(records, m)
			}
		}
		return nil
	})
	return records
}

func ruleFlagCases() []flagCase {
	return append(limitFlagCases(), baseRuleFlagCases()...)
}

func baseRuleFlagCases() []flagCase {
	return []flagCase{
		{key: "grok_cli_version", run: func(t flagTB, env *TestEnv) {
			s := flagScenario()
			env.virtual.RegisterScenario(s)
			const providerName = "flag-grok-version"
			if err := env.appConfig.AddProvider(&typ.Provider{
				UUID: providerName, Name: providerName, APIBase: env.virtual.URL() + "/v1",
				APIStyle: protocol.APIStyleOpenAI, AuthType: ai.AuthTypeOAuth,
				OAuthDetail: &ai.OAuthDetail{Issuer: ai.IssuerXAI, AccessToken: "virtual-token"},
				Enabled:     true, Timeout: int64(constant.DefaultRequestTimeout),
			}); err != nil {
				t.Fatal(err)
			}
			providerModel := "virtual-model-" + s.Name
			for _, version := range []string{"2.0.0", "3.1.2"} {
				reqModel := "pv-grok-" + version
				rule := newHarnessRule(reqModel, typ.ScenarioOpenAI, reqModel, providerModel, harnessService(providerName, providerModel))
				rule.Flags = typ.RuleFlags{GrokCLIVersion: version, CustomUserAgent: "unrelated-UA"}
				if err := env.appConfig.GetGlobalConfig().AddRequestConfig(rule); err != nil {
					t.Fatal(err)
				}
			}
			for _, streaming := range []bool{false, true} {
				for _, version := range []string{"2.0.0", "3.1.2", "2.0.0"} {
					sendFlag(t, env, protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, "pv-grok-"+version, streaming, nil, nil)
					up := env.virtual.LastRequest(EndpointChat)
					if up == nil {
						t.Fatal("no upstream request captured")
					}
					if got := up.Headers.Get("x-grok-client-version"); got != version {
						t.Errorf("version = %q, want %q", got, version)
					}
					if got := up.Headers.Get("User-Agent"); got != "grok-shell/"+version {
						t.Errorf("UA = %q for version %s", got, version)
					}
				}
			}
			model := env.SetupRouteWithFlags(protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, s,
				typ.RuleFlags{GrokCLIVersion: "2.0.0", CustomUserAgent: "GenericUA/1"})
			sendFlag(t, env, protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, model, false, nil, nil)
			if up := env.virtual.LastRequest(EndpointChat); up == nil || up.Headers.Get("x-grok-client-version") != "" || up.Headers.Get("User-Agent") != "GenericUA/1" {
				t.Error("Grok version flag affected an API-key provider")
			}
		}},
		// ── custom_user_agent ────────────────────────────────────────────────
		{key: "custom_user_agent", run: func(t flagTB, env *TestEnv) {
			const ua = "HarnessFlagUA/9.9"
			model := env.SetupRouteWithFlags(protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, flagScenario(), typ.RuleFlags{CustomUserAgent: ua})
			// The custom UA rides c.Request.Context() into the forward
			// context, which the OpenAI client's ruleFlagTransport reads —
			// on the streaming and non-streaming paths alike.
			for _, streaming := range []bool{true, false} {
				sendFlag(t, env, protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, model, streaming, nil, nil)
				up := env.virtual.LastRequest(EndpointChat)
				if up == nil {
					t.Fatal("no upstream request captured")
				}
				if got := up.Headers.Get("User-Agent"); got != ua {
					t.Errorf("streaming=%v: upstream User-Agent = %q, want %q", streaming, got, ua)
				}
			}

			// Anthropic chain: pins the ruleFlagTransport mount inside
			// anthropicTransport — a wire-level guard against a future edit
			// dropping the wrap from that constructor.
			model = env.SetupRouteWithFlags(protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta, flagScenario(), typ.RuleFlags{CustomUserAgent: ua})
			sendFlag(t, env, protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta, model, false, nil, nil)
			up := env.virtual.LastRequest(EndpointAnthropic)
			if up == nil {
				t.Fatal("no anthropic upstream request captured")
			}
			if got := up.Headers.Get("User-Agent"); got != ua {
				t.Errorf("anthropic chain: upstream User-Agent = %q, want %q", got, ua)
			}
		}},

		// ── extra_headers ────────────────────────────────────────────────────
		// Rule-level custom headers must reach the upstream request on an
		// api_key provider.
		{key: "extra_headers", run: func(t flagTB, env *TestEnv) {
			model := env.SetupRouteWithFlags(protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, flagScenario(),
				typ.RuleFlags{ExtraHeaders: map[string]string{
					"X-Team-Tag":   "research",
					"Http-Referer": "https://myapp.example",
				}})
			sendFlag(t, env, protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, model, false, nil, nil)
			up := env.virtual.LastRequest(EndpointChat)
			if up == nil {
				t.Fatal("no upstream request captured")
			}
			for header, want := range map[string]string{
				"X-Team-Tag":   "research",
				"Http-Referer": "https://myapp.example",
			} {
				if got := up.Headers.Get(header); got != want {
					t.Errorf("upstream %s = %q, want %q", header, got, want)
				}
			}

			// Anthropic chain: pins the ruleFlagTransport mount inside
			// anthropicTransport (see the custom_user_agent case).
			model = env.SetupRouteWithFlags(protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta, flagScenario(),
				typ.RuleFlags{ExtraHeaders: map[string]string{"X-Team-Tag": "research"}})
			sendFlag(t, env, protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta, model, false, nil, nil)
			if up := env.virtual.LastRequest(EndpointAnthropic); up == nil {
				t.Fatal("no anthropic upstream request captured")
			} else if got := up.Headers.Get("X-Team-Tag"); got != "research" {
				t.Errorf("anthropic chain: upstream X-Team-Tag = %q, want research", got)
			}
		}},

		// ── use_max_completion_tokens ────────────────────────────────────────
		{key: "use_max_completion_tokens", run: func(t flagTB, env *TestEnv) {
			model := env.SetupRouteWithFlags(protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, flagScenario(), typ.RuleFlags{UseMaxCompletionTokens: true})
			// The unified request already carries max_tokens.
			sendFlag(t, env, protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, model, false, nil, nil)
			body := env.virtual.LastRequest(EndpointChat).JSON()
			if _, ok := body["max_completion_tokens"]; !ok {
				t.Errorf("upstream missing max_completion_tokens; body keys=%v", keysOf(body))
			}
			if _, ok := body["max_tokens"]; ok {
				t.Error("upstream still carries max_tokens after rewrite")
			}
		}},

		// ── use_max_tokens ───────────────────────────────────────────────────
		{key: "use_max_tokens", run: func(t flagTB, env *TestEnv) {
			model := env.SetupRouteWithFlags(protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, flagScenario(), typ.RuleFlags{UseMaxTokens: true})
			// This rewrite is the inverse direction, so swap the unified request's
			// max_tokens for the newer field that the flag rewrites back.
			sendFlag(t, env, protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, model, false, func(m map[string]any) {
				delete(m, "max_tokens")
				m["max_completion_tokens"] = 555
			}, nil)
			body := env.virtual.LastRequest(EndpointChat).JSON()
			if _, ok := body["max_tokens"]; !ok {
				t.Errorf("upstream missing max_tokens; body keys=%v", keysOf(body))
			}
			if _, ok := body["max_completion_tokens"]; ok {
				t.Error("upstream still carries max_completion_tokens after rewrite")
			}
		}},

		// ── max_output_tokens ────────────────────────────────────────────────
		{key: "max_output_tokens", run: func(t flagTB, env *TestEnv) {
			// Fill: Anthropic requires max_tokens, so an omitted one is filled
			// from the rule value (ahead of the server default).
			model := env.SetupRouteWithFlags(protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta, flagScenario(),
				typ.RuleFlags{MaxOutputTokens: 1234})
			sendFlag(t, env, protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta, model, false, func(m map[string]any) {
				delete(m, "max_tokens")
			}, nil)
			body := env.virtual.LastRequest(EndpointAnthropic).JSON()
			if got, ok := body["max_tokens"].(float64); !ok || got != 1234 {
				t.Errorf("filled max_tokens = %v, want the rule value 1234", body["max_tokens"])
			}

			// Override: the explicit rule value wins in both directions.
			chat := env.SetupRouteWithFlags(protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, flagScenario(),
				typ.RuleFlags{MaxOutputTokens: 32})
			sendFlag(t, env, protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, chat, false, nil, nil)
			chatBody := env.virtual.LastRequest(EndpointChat).JSON()
			if got, ok := chatBody["max_tokens"].(float64); !ok || got != 32 {
				t.Errorf("max_tokens = %v, want the rule cap 32", chatBody["max_tokens"])
			}
			// Claude Code-shaped requests must preserve the upward override after
			// conversion as well as on native Anthropic routes.
			for _, tc := range []struct {
				target protocol.APIType
				field  string
			}{
				{protocol.TypeAnthropicBeta, "max_tokens"},
				{protocol.TypeOpenAIChat, "max_tokens"},
				{protocol.TypeOpenAIResponses, "max_output_tokens"},
			} {
				larger := env.SetupRouteWithFlags(protocol.TypeAnthropicBeta, tc.target, flagScenario(),
					typ.RuleFlags{MaxOutputTokens: 256000})
				sendFlag(t, env, protocol.TypeAnthropicBeta, tc.target, larger, false, func(m map[string]any) {
					m["max_tokens"] = 128000
					m["thinking"] = map[string]any{"type": "adaptive"}
					m["output_config"] = map[string]any{"effort": "high"}
				}, nil)
				upstream := requireLastRequest(t, env, tc.target, "max output override").JSON()
				if got, ok := upstream[tc.field].(float64); !ok || got != 256000 {
					t.Errorf("%s %s = %v, want the rule override 256000", tc.target, tc.field, upstream[tc.field])
				}
			}
		}},

		// ── block_tools ──────────────────────────────────────────────────────
		{key: "block_tools", run: func(t flagTB, env *TestEnv) {
			model := env.SetupRouteWithFlags(protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, flagScenario(), typ.RuleFlags{BlockTools: "web_search"})
			// The unified request already carries the web_search + keep_me tools.
			sendFlag(t, env, protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, model, false, nil, nil)
			names := upstreamToolNames(env.virtual.LastRequest(EndpointChat).JSON())
			if slices.Contains(names, "web_search") {
				t.Errorf("blocked tool web_search still forwarded; tools=%v", names)
			}
			if !slices.Contains(names, "keep_me") {
				t.Errorf("non-blocked tool keep_me missing; tools=%v", names)
			}
		}},

		// ── skip_usage ───────────────────────────────────────────────────────
		{key: "skip_usage", run: func(t flagTB, env *TestEnv) {
			model := env.SetupRouteWithFlags(protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, flagScenario(), typ.RuleFlags{SkipUsage: true})
			res := sendFlag(t, env, protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, model, false, nil, nil)
			if strings.Contains(string(res.RawBody), "\"usage\"") {
				t.Errorf("client response still contains usage block: %s", truncate(string(res.RawBody), 300))
			}
		}},

		{key: "disable_thinking_budget", run: func(t flagTB, env *TestEnv) {
			for _, target := range []protocol.APIType{protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta} {
				for _, enabled := range []bool{false, true} {
					scenario := flagScenario()
					scenario.Name = fmt.Sprintf("thinking-budget-%t", enabled)
					model := env.SetupRouteWithFlags(protocol.TypeAnthropicV1, target, scenario, typ.RuleFlags{DisableThinkingBudget: enabled})
					for _, streaming := range []bool{false, true} {
						sendFlag(t, env, protocol.TypeAnthropicV1, target, model, streaming, func(m map[string]any) {
							m["max_tokens"] = 8192
							m["thinking"] = map[string]any{"type": "enabled", "budget_tokens": 4096}
						}, nil)
						body := env.virtual.LastRequest(EndpointAnthropic).JSON()
						thinking, ok := body["thinking"].(map[string]any)
						if !ok || thinking["type"] != "enabled" {
							t.Errorf("%s flag=%v stream=%v: thinking mode changed: %v", target, enabled, streaming, body["thinking"])
						}
						budget, present := thinking["budget_tokens"]
						if enabled && present || !enabled && (!present || budget != float64(4096)) {
							t.Errorf("%s flag=%v stream=%v: budget_tokens = %v (present=%v)", target, enabled, streaming, budget, present)
						}
					}
				}
			}
			model := env.SetupRouteWithFlags(protocol.TypeOpenAIChat, protocol.TypeAnthropicV1, flagScenario(), typ.RuleFlags{DisableThinkingBudget: true})
			sendFlag(t, env, protocol.TypeOpenAIChat, protocol.TypeAnthropicV1, model, false, func(m map[string]any) {
				m["max_tokens"] = 8192
				m["reasoning_effort"] = "high"
			}, nil)
			body := env.virtual.LastRequest(EndpointAnthropic).JSON()
			thinking, ok := body["thinking"].(map[string]any)
			if !ok || thinking["type"] != "enabled" {
				t.Errorf("OpenAI to Anthropic: thinking mode changed: %v", body["thinking"])
			}
			if _, ok := thinking["budget_tokens"]; ok {
				t.Errorf("OpenAI to Anthropic: budget_tokens still forwarded: %v", thinking)
			}
			scenario := flagScenario()
			scenario.Name = "thinking-effort-without-budget"
			model = env.SetupRouteWithFlags(protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta, scenario, typ.RuleFlags{DisableThinkingBudget: true, ThinkingEffort: typ.ThinkingEffortHigh})
			sendFlag(t, env, protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta, model, false, func(m map[string]any) {
				m["max_tokens"] = 8192
			}, nil)
			body = env.virtual.LastRequest(EndpointAnthropic).JSON()
			thinking, ok = body["thinking"].(map[string]any)
			if !ok || thinking["type"] != "enabled" {
				t.Errorf("thinking_effort: thinking mode changed: %v", body["thinking"])
			}
			if _, ok := thinking["budget_tokens"]; ok {
				t.Errorf("thinking_effort: budget_tokens still forwarded: %v", thinking)
			}
		}},

		// ── thinking_effort ──────────────────────────────────────────────────
		{key: "thinking_effort", run: func(t flagTB, env *TestEnv) {
			model := env.SetupRouteWithFlags(protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta, flagScenario(), typ.RuleFlags{ThinkingEffort: typ.ThinkingEffortHigh})
			// The base request's max_tokens (64) is far below "high"'s mapped
			// budget (20480); fitAnthropicThinkingBudget requires max_tokens
			// to exceed the 1024 floor, so raise it here to keep this case
			// about thinking_effort, not an unrelated budget-fit rejection.
			sendFlag(t, env, protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta, model, false, func(m map[string]any) {
				m["max_tokens"] = 32000
			}, nil)
			body := env.virtual.LastRequest(EndpointAnthropic).JSON()
			thinking, ok := body["thinking"].(map[string]any)
			if !ok {
				t.Fatalf("upstream missing thinking block; body keys=%v", keysOf(body))
			}
			if thinking["type"] != "enabled" {
				t.Errorf("thinking.type = %v, want enabled", thinking["type"])
			}
		}},

		// ── thinking_levels ──────────────────────────────────────────────────
		{key: "thinking_levels", run: func(t flagTB, env *TestEnv) {
			model := env.SetupRouteWithFlags(protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, flagScenario(), typ.RuleFlags{ThinkingLevels: "low,high"})
			// medium is not allowed: the clamp picks the nearest allowed level
			// at or below it.
			sendFlag(t, env, protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, model, false, func(m map[string]any) {
				m["reasoning_effort"] = "medium"
			}, nil)
			body := env.virtual.LastRequest(EndpointChat).JSON()
			if body["reasoning_effort"] != "low" {
				t.Errorf("reasoning_effort = %v, want low (clamped into low,high)", body["reasoning_effort"])
			}
		}},

		// ── claude_code_compat ───────────────────────────────────────────────
		{key: "claude_code_compat", run: func(t flagTB, env *TestEnv) {
			model := env.SetupRouteWithFlags(protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta, flagScenario(), typ.RuleFlags{ClaudeCodeCompat: true})
			// Claude Code's non-standard quirk is a mid-conversation system-role
			// message inside the messages array; inject one for the fold to act on.
			sendFlag(t, env, protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta, model, false, func(m map[string]any) {
				m["messages"] = []map[string]any{
					{"role": "user", "content": "What is the capital of France?"},
					{"role": "system", "content": "Answer tersely."},
					{"role": "user", "content": "And of Germany?"},
				}
			}, nil)
			roles := messageRoles(env.virtual.LastRequest(EndpointAnthropic).JSON())
			if slices.Contains(roles, "system") {
				t.Errorf("system-role message survived claude_code_compat fold; roles=%v", roles)
			}
		}},

		// ── clean_header ─────────────────────────────────────────────────────
		{key: "clean_header", run: func(t flagTB, env *TestEnv) {
			model := env.SetupRouteWithFlags(protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta, flagScenario(), typ.RuleFlags{CleanHeader: true})
			// The unified request's system block already carries the injected
			// x-anthropic-billing-header that clean_header must strip.
			sendFlag(t, env, protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta, model, false, nil, nil)
			up := string(env.virtual.LastRequest(EndpointAnthropic).Body)
			if strings.Contains(up, "x-anthropic-billing-header") {
				t.Errorf("billing header not stripped from upstream system: %s", truncate(up, 300))
			}
		}},

		// ── cursor_compat ────────────────────────────────────────────────────
		{key: "cursor_compat", run: func(t flagTB, env *TestEnv) {
			model := env.SetupRouteWithFlags(protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, flagScenario(), typ.RuleFlags{CursorCompat: true})
			// The unified request already carries array-shaped user content.
			sendFlag(t, env, protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, model, false, nil, nil)
			assertFlattenedContent(t, env.virtual.LastRequest(EndpointChat).JSON())
		}},

		// ── cursor_compat_auto ───────────────────────────────────────────────
		{key: "cursor_compat_auto", run: func(t flagTB, env *TestEnv) {
			model := env.SetupRouteWithFlags(protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, flagScenario(), typ.RuleFlags{CursorCompatAuto: true})
			// cursor_compat_auto only fires when a Cursor client is detected.
			sendFlag(t, env, protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, model, false, nil,
				map[string]string{"User-Agent": "Cursor/1.2.3"})
			assertFlattenedContent(t, env.virtual.LastRequest(EndpointChat).JSON())
		}},

		// ── openai_endpoint_override ─────────────────────────────────────────
		{key: "openai_endpoint_override", run: func(t flagTB, env *TestEnv) {
			model := setupBothModeRoute(env, flagScenario(), typ.RuleFlags{OpenAIEndpointOverride: "responses"})
			sendFlag(t, env, protocol.TypeOpenAIChat, protocol.TypeOpenAIResponses, model, false, nil, nil)
			if hits := env.virtual.EndpointHits(EndpointResponses); hits == 0 {
				t.Errorf("override=responses did not force the Responses endpoint (responses hits=0, chat hits=%d)", env.virtual.EndpointHits(EndpointChat))
			}
		}},

		// ── anthropic_endpoint_override ──────────────────────────────────────
		// A dual-URL provider (OpenAI primary + Anthropic URL) would serve an
		// OpenAI Chat client natively from its OpenAI endpoint; the force flag
		// must instead send the request through the Anthropic endpoint
		// (converted). The endpoint hit counters can tell the two apart.
		{key: "anthropic_endpoint_override", run: func(t flagTB, env *TestEnv) {
			s := flagScenario()
			env.virtual.RegisterScenario(s)
			providerName := "flag-anth-ep-" + s.Name
			_ = env.appConfig.AddProvider(&typ.Provider{
				UUID:               providerName,
				Name:               providerName,
				APIBase:            env.virtual.URL() + "/v1",
				APIStyle:           protocol.APIStyleOpenAI,
				APIBaseAnthropic:   env.virtual.URL(),
				OpenAIEndpointMode: ai.EndpointModeChat,
				Token:              "virtual-token",
				Enabled:            true,
				Timeout:            int64(constant.DefaultRequestTimeout),
			})
			reqModel := "pv-flag-anth-ep-" + s.Name
			providerModel := "virtual-model-" + s.Name
			rule := newHarnessRule(reqModel, typ.ScenarioOpenAI, reqModel, providerModel,
				harnessService(providerName, providerModel))
			rule.Flags = typ.RuleFlags{AnthropicEndpointOverride: "anthropic"}
			_ = env.appConfig.GetGlobalConfig().AddRequestConfig(rule)

			sendFlag(t, env, protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, reqModel, false, nil, nil)
			if hits := env.virtual.EndpointHits(EndpointAnthropic); hits == 0 {
				t.Errorf("force anthropic did not route to the Anthropic endpoint (anthropic hits=0, chat hits=%d)", env.virtual.EndpointHits(EndpointChat))
			}
		}},

		// ── session_affinity ─────────────────────────────────────────────────
		// Two distinguishable upstreams behind one rule: with affinity on, every
		// request carrying the same session id must pin to the upstream the first
		// request landed on (all hits on one server, none on the other).
		{key: "session_affinity", run: func(t flagTB, env *TestEnv) {
			urlA, hitsA := newCountingChatServer(t, "from-A")
			urlB, hitsB := newCountingChatServer(t, "from-B")
			registerOpenAIProvider(env, "aff-A", urlA)
			registerOpenAIProvider(env, "aff-B", urlB)

			const reqModel = "pv-flag-affinity"
			rule := newHarnessRule(reqModel, typ.ScenarioOpenAI, reqModel, "affinity-model",
				harnessService("aff-A", "affinity-model"),
				harnessService("aff-B", "affinity-model"))
			rule.Flags = typ.RuleFlags{SessionAffinity: 3600}
			_ = env.appConfig.GetGlobalConfig().AddRequestConfig(rule)

			const n = 5
			for i := 0; i < n; i++ {
				res := sendFlag(t, env, protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, reqModel, false, nil,
					map[string]string{"X-Tingly-Session-ID": "flag-affinity-session"})
				if res.HTTPStatus != 200 {
					t.Fatalf("request %d failed: status=%d body=%s", i, res.HTTPStatus, truncate(string(res.RawBody), 200))
				}
			}
			a, b := atomic.LoadInt64(hitsA), atomic.LoadInt64(hitsB)
			if a+b != n {
				t.Fatalf("expected %d upstream hits total, got A=%d B=%d", n, a, b)
			}
			if a != n && b != n {
				t.Errorf("session affinity did not pin: hits split A=%d B=%d (want all %d on one)", a, b, n)
			}
		}},

		// ── claude_org_id ────────────────────────────────────────────────────
		// Asserted on the real Claude OAuth path (pool → NewClaudeClient). The
		// flag is tri-state: unset sends no anthropic-organization-id header
		// (classic default — the login-time capture is opt-in), "auto" sends
		// the organization captured in OAuthDetail.ExtraFields, and a custom
		// value sends exactly that. All three states are driven through rules
		// on the same provider below.
		{key: "claude_org_id", run: func(t flagTB, env *TestEnv) {
			s := flagScenario()
			env.virtual.RegisterScenario(s)
			const providerName = "flag-orgid-claude"
			const loginOrg = "11111111-2222-3333-4444-555555555555"
			const orgID = "99999999-8888-7777-6666-555555555555"
			_ = env.appConfig.AddProvider(&typ.Provider{
				UUID:     providerName,
				Name:     providerName,
				APIBase:  env.virtual.URL(),
				APIStyle: protocol.APIStyleAnthropic,
				AuthType: ai.AuthTypeOAuth,
				OAuthDetail: &ai.OAuthDetail{
					Issuer:      ai.IssuerClaudeCode,
					AccessToken: "sk-ant-oat01-virtual",
					ExtraFields: map[string]interface{}{"organization_id": loginOrg},
				},
				Enabled: true,
				Timeout: int64(constant.DefaultRequestTimeout),
			})

			providerModel := "virtual-model-" + s.Name
			addRule := func(reqModel, flagValue string) {
				rule := newHarnessRule(reqModel, typ.ScenarioClaudeCode, reqModel, providerModel,
					harnessService(providerName, providerModel))
				rule.Flags = typ.RuleFlags{ClaudeOrgID: flagValue}
				_ = env.appConfig.GetGlobalConfig().AddRequestConfig(rule)
			}
			addRule("pv-flag-orgid-default", "")
			addRule("pv-flag-orgid-auto", typ.ClaudeOrgIDAuto)
			addRule("pv-flag-orgid", orgID)

			send := func(reqModel string) *CapturedRequest {
				// Claude Code always sends metadata.user_id; ClaudeClient's
				// Guard requires it, so mirror the real client here.
				_, body := flagBaseRequest(protocol.TypeAnthropicV1, reqModel, false)
				var m map[string]any
				if err := json.Unmarshal(body, &m); err != nil {
					t.Fatalf("unmarshal base request: %v", err)
				}
				m["metadata"] = map[string]any{
					"user_id": `{"device_id":"d","account_uuid":"a","session_id":"flag-orgid-session"}`,
				}
				body = mustMarshal(m)

				res, err := env.dispatch(protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta, s.Name,
					"/tingly/claude_code/v1/messages", body, nil, false)
				if err != nil {
					t.Fatalf("dispatch: %v", err)
				}
				if res.HTTPStatus != 200 {
					t.Fatalf("request failed: status=%d body=%s", res.HTTPStatus, truncate(string(res.RawBody), 300))
				}
				up := env.virtual.LastRequest(EndpointAnthropic)
				if up == nil {
					t.Fatal("no upstream request captured")
				}
				return up
			}

			if got := send("pv-flag-orgid-default").Headers.Get("anthropic-organization-id"); got != "" {
				t.Errorf("unset flag must send no anthropic-organization-id upstream; got %q", got)
			}
			if got := send("pv-flag-orgid-auto").Headers.Get("anthropic-organization-id"); got != loginOrg {
				t.Errorf("auto did not send the login-time organization upstream; got %q, want %q", got, loginOrg)
			}
			if got := send("pv-flag-orgid").Headers.Get("anthropic-organization-id"); got != orgID {
				t.Errorf("custom value did not reach anthropic-organization-id upstream; got %q, want %q", got, orgID)
			}
		}},

		// ── claude_code_version ──────────────────────────────────────────────
		// On the real Claude OAuth path: unset follows the default (latest
		// native client); "2.1.86" keeps the legacy emulation; "2.1.347"
		// re-signs the request as the native client (.design/claude-code-oauth-compat.md
		// §B0–§B8).
		{key: "claude_code_version", run: func(t flagTB, env *TestEnv) {
			s := flagScenario()
			env.virtual.RegisterScenario(s)
			const providerName = "flag-ccver-claude"
			_ = env.appConfig.AddProvider(&typ.Provider{
				UUID:     providerName,
				Name:     providerName,
				APIBase:  env.virtual.URL(),
				APIStyle: protocol.APIStyleAnthropic,
				AuthType: ai.AuthTypeOAuth,
				OAuthDetail: &ai.OAuthDetail{
					Issuer:      ai.IssuerClaudeCode,
					AccessToken: "sk-ant-oat01-virtual",
				},
				Enabled: true,
				Timeout: int64(constant.DefaultRequestTimeout),
			})
			providerModel := "virtual-model-" + s.Name
			addRule := func(reqModel, version string) {
				rule := newHarnessRule(reqModel, typ.ScenarioClaudeCode, reqModel, providerModel,
					harnessService(providerName, providerModel))
				rule.Flags = typ.RuleFlags{ClaudeCodeVersion: version}
				_ = env.appConfig.GetGlobalConfig().AddRequestConfig(rule)
			}
			addRule("pv-flag-ccver-legacy", typ.ClaudeCodeVersionLegacy)
			addRule("pv-flag-ccver-328", typ.ClaudeCodeVersion2_1_347)
			addRule("pv-flag-ccver-default", typ.ClaudeCodeVersionDefault)

			type upstream struct {
				headers http.Header
				system  []string
				meta    map[string]string
			}
			send := func(reqModel string) upstream {
				body := mustMarshal(map[string]any{
					"model":      reqModel,
					"max_tokens": 64,
					"stream":     false,
					"system": []map[string]any{
						{"type": "text", "text": "x-anthropic-billing-header: cc_version=2.1.86.d9e; cc_entrypoint=sdk-cli; cch=00000; cc_is_subagent=true;"},
						{"type": "text", "text": "You are Claude Code, Anthropic's official CLI for Claude."},
					},
					"messages": []map[string]any{
						{"role": "user", "content": []map[string]any{
							{"type": "text", "text": "<system-reminder>\nToday's date is 2026-09-02.\n</system-reminder>"},
							{"type": "text", "text": "say hi"},
						}},
					},
					"metadata": map[string]any{
						"user_id": `{"device_id":"client-device","account_uuid":"client-account","session_id":"11111111-2222-3333-4444-555555555555","parent_session_id":"99999999-8888-7777-6666-555555555555"}`,
					},
				})
				headers := map[string]string{
					"User-Agent":                    "claude-cli/2.1.86 (external, cli)",
					"anthropic-beta":                "claude-code-20250219,oauth-2025-04-20,per-turn-control-2026-07-01,message-batches-2024-09-24",
					"x-claude-code-agent-id":        "agent-7",
					"x-claude-code-parent-agent-id": "agent-main",
					"x-app":                         "cli-bg",
				}
				res, err := env.dispatch(protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta, s.Name,
					"/tingly/claude_code/v1/messages", body, headers, false)
				if err != nil {
					t.Fatalf("dispatch: %v", err)
				}
				if res.HTTPStatus != 200 {
					t.Fatalf("request failed: status=%d body=%s", res.HTTPStatus, truncate(string(res.RawBody), 300))
				}
				up := env.virtual.LastRequest(EndpointAnthropic)
				if up == nil {
					t.Fatal("no upstream request captured")
				}
				var parsed struct {
					System []struct {
						Text string `json:"text"`
					} `json:"system"`
					Metadata struct {
						UserID string `json:"user_id"`
					} `json:"metadata"`
				}
				if err := json.Unmarshal(up.Body, &parsed); err != nil {
					t.Fatalf("unmarshal upstream body: %v", err)
				}
				out := upstream{headers: up.Headers, meta: map[string]string{}}
				for _, blk := range parsed.System {
					out.system = append(out.system, blk.Text)
				}
				_ = json.Unmarshal([]byte(parsed.Metadata.UserID), &out.meta)
				return out
			}

			// "2.1.86": legacy chain, exactly as before the flag existed.
			legacy := send("pv-flag-ccver-legacy")
			if got := legacy.headers.Get("User-Agent"); got != "claude-cli/2.1.86 (external, cli)" {
				t.Errorf("legacy User-Agent = %q", got)
			}
			if got := legacy.headers.Get("X-Stainless-Helper-Method"); got != "stream" {
				t.Errorf("legacy chain must keep x-stainless-helper-method, got %q", got)
			}
			if got := legacy.headers.Get("X-Claude-Code-Agent-Id"); got != "" {
				t.Errorf("legacy chain must not forward agent headers, got %q", got)
			}
			if got := legacy.headers.Get("X-App"); got != "cli" {
				t.Errorf("legacy chain must keep x-app: cli even for a cli-bg client, got %q", got)
			}
			if len(legacy.system) == 0 || !regexp.MustCompile(`^x-anthropic-billing-header: cc_version=2\.1\.86\.[0-9a-f]{3}; cc_entrypoint=cli; cch=[0-9a-f]{5};$`).MatchString(legacy.system[0]) {
				t.Errorf("legacy billing header = %q", legacy.system)
			}
			if _, ok := legacy.meta["parent_session_id"]; ok {
				t.Errorf("legacy metadata must not carry parent_session_id: %v", legacy.meta)
			}

			// 2.1.347: native client identity.
			native := send("pv-flag-ccver-328")
			if got := native.headers.Get("User-Agent"); got != "claude-cli/2.1.347 (external, cli)" {
				t.Errorf("native User-Agent = %q", got)
			}
			// Inbound per-turn flag replayed, foreign message-batches dropped.
			if got := native.headers.Values("Anthropic-Beta"); len(got) != 1 {
				t.Errorf("anthropic-beta must be one header value, got %v", got)
			} else if want := "claude-code-20250219,oauth-2025-04-20,interleaved-thinking-2025-05-14,redact-thinking-2026-02-12,context-management-2025-06-27,prompt-caching-scope-2026-01-05,per-turn-control-2026-07-01,tool-provenance-2026-10-26,thinking-token-count-2026-05-13"; got[0] != want {
				t.Errorf("anthropic-beta =\n  %s\nwant\n  %s", got[0], want)
			}
			if got := native.headers.Get("X-Stainless-Package-Version"); got != "0.128.0" {
				t.Errorf("X-Stainless-Package-Version = %q", got)
			}
			if got := native.headers.Get("X-Stainless-Runtime-Version"); got != "v26.12.1" {
				t.Errorf("X-Stainless-Runtime-Version = %q", got)
			}
			if got := native.headers.Get("X-Stainless-Helper-Method"); got != "" {
				t.Errorf("x-stainless-helper-method must not be sent, got %q", got)
			}
			if got := native.headers.Get("X-Claude-Code-Session-Id"); got != "11111111-2222-3333-4444-555555555555" {
				t.Errorf("X-Claude-Code-Session-Id = %q", got)
			}
			if got := native.headers.Get("X-Claude-Code-Agent-Id"); got != "agent-7" {
				t.Errorf("x-claude-code-agent-id = %q", got)
			}
			if got := native.headers.Get("X-Claude-Code-Parent-Agent-Id"); got != "agent-main" {
				t.Errorf("x-claude-code-parent-agent-id = %q", got)
			}
			if got := native.headers.Get("X-App"); got != "cli-bg" {
				t.Errorf("native chain must replay the client's x-app: cli-bg, got %q", got)
			}
			if got := native.headers.Get("X-Claude-Code-Request-Class"); got != "main" {
				t.Errorf("x-claude-code-request-class = %q, want main", got)
			}
			if len(native.system) != 2 {
				t.Fatalf("system blocks = %d, want 2 (billing header rebuilt in place): %v", len(native.system), native.system)
			}
			// cch algorithm is pinned in internal/client/claude_cch_test.go.
			if want := regexp.MustCompile(`^x-anthropic-billing-header: cc_version=2\.1\.347\.c1c; cc_entrypoint=cli; cch=[0-9a-f]{5}; cc_is_subagent=true;$`); !want.MatchString(native.system[0]) {
				t.Errorf("native billing header = %q", native.system[0])
			}
			if strings.Contains(native.system[0], "cch=00000;") {
				t.Errorf("cch placeholder reached the wire unpatched: %s", native.system[0])
			}
			if !strings.HasPrefix(native.system[1], "You are Claude Code") {
				t.Errorf("system[1] preamble lost: %q", native.system[1])
			}
			if native.meta["device_id"] == "client-device" || native.meta["device_id"] == "" {
				t.Errorf("device_id must be rewritten to the gateway's device, got %q", native.meta["device_id"])
			}
			if native.meta["parent_session_id"] != "99999999-8888-7777-6666-555555555555" {
				t.Errorf("parent_session_id not preserved: %v", native.meta)
			}

			// Unset: the default resolves to the latest native client.
			def := send("pv-flag-ccver-default")
			if got, want := def.headers.Get("User-Agent"), "claude-cli/"+typ.ClaudeCodeVersionLatest+" (external, cli)"; got != want {
				t.Errorf("default User-Agent = %q, want %q", got, want)
			}
			if len(def.system) == 0 || !strings.HasPrefix(def.system[0], "x-anthropic-billing-header: cc_version="+typ.ClaudeCodeVersionLatest+".") {
				t.Errorf("default billing header = %q", def.system)
			}

			// count_tokens follows the same profile. The virtual upstream has
			// no count_tokens endpoint, so a local server captures it.
			var ctHeaders http.Header
			ctSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctHeaders = r.Header.Clone()
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"input_tokens":3}`))
			}))
			defer ctSrv.Close()
			const ctProvider = "flag-ccver-claude-ct"
			_ = env.appConfig.AddProvider(&typ.Provider{
				UUID: ctProvider, Name: ctProvider, APIBase: ctSrv.URL,
				APIStyle: protocol.APIStyleAnthropic, AuthType: ai.AuthTypeOAuth,
				OAuthDetail: &ai.OAuthDetail{Issuer: ai.IssuerClaudeCode, AccessToken: "sk-ant-oat01-virtual"},
				Enabled:     true, Timeout: int64(constant.DefaultRequestTimeout),
			})
			countTokens := func(reqModel, version string) http.Header {
				rule := newHarnessRule(reqModel, typ.ScenarioClaudeCode, reqModel, "claude-sonnet-4-6",
					harnessService(ctProvider, "claude-sonnet-4-6"))
				rule.Flags = typ.RuleFlags{ClaudeCodeVersion: version}
				_ = env.appConfig.GetGlobalConfig().AddRequestConfig(rule)
				ctHeaders = nil
				body := mustMarshal(map[string]any{
					"model":    reqModel,
					"messages": []map[string]any{{"role": "user", "content": "say hi"}},
				})
				res, err := env.dispatch(protocol.TypeAnthropicBeta, protocol.TypeAnthropicBeta, s.Name,
					"/tingly/claude_code/v1/messages/count_tokens", body, nil, false)
				if err != nil {
					t.Fatalf("count_tokens dispatch: %v", err)
				}
				if res.HTTPStatus != 200 || ctHeaders == nil {
					t.Fatalf("count_tokens did not reach upstream: status=%d body=%s", res.HTTPStatus, truncate(string(res.RawBody), 300))
				}
				return ctHeaders
			}
			if got := countTokens("pv-flag-ccver-ct-legacy", typ.ClaudeCodeVersionLegacy).Get("User-Agent"); got != "claude-cli/2.1.86 (external, cli)" {
				t.Errorf("legacy count_tokens User-Agent = %q", got)
			}
			if got, want := countTokens("pv-flag-ccver-ct-default", typ.ClaudeCodeVersionDefault).Get("User-Agent"), "claude-cli/"+typ.ClaudeCodeVersionLatest+" (external, cli)"; got != want {
				t.Errorf("default count_tokens User-Agent = %q, want %q", got, want)
			}
			ct := countTokens("pv-flag-ccver-ct-328", typ.ClaudeCodeVersion2_1_347)
			if got := ct.Get("User-Agent"); got != "claude-cli/2.1.347 (external, cli)" {
				t.Errorf("native count_tokens User-Agent = %q", got)
			}
			if got := ct.Values("Anthropic-Beta"); len(got) != 1 || got[0] != "claude-code-20250219,oauth-2025-04-20,interleaved-thinking-2025-05-14,context-management-2025-06-27" {
				t.Errorf("native count_tokens anthropic-beta = %v, want the CLI's four-flag subset", got)
			}
		}},

		// ── context_1m ───────────────────────────────────────────────────────
		// Asserted on the real claude_code path: (1) a [1m]-suffixed incoming
		// model still routes to its bare-named rule (suffix-normalized
		// matching), and (2) the rule flag alone — the client sends no beta
		// header here — gets the context-1m beta flag injected into the
		// upstream request (the Anthropic client's Beta methods read the
		// context hint and add it to the request Betas).
		{key: "context_1m", run: func(t flagTB, env *TestEnv) {
			s := flagScenario()
			env.virtual.RegisterScenario(s)
			const providerName = "flag-1m-anthropic"
			_ = env.appConfig.AddProvider(&typ.Provider{
				UUID:     providerName,
				Name:     providerName,
				APIBase:  env.virtual.URL(),
				APIStyle: protocol.APIStyleAnthropic,
				Token:    "virtual-token",
				Enabled:  true,
				Timeout:  int64(constant.DefaultRequestTimeout),
			})

			const reqModel = "pv-flag-1m"
			providerModel := "virtual-model-" + s.Name
			rule := newHarnessRule(reqModel, typ.ScenarioClaudeCode, reqModel, providerModel,
				harnessService(providerName, providerModel))
			rule.Flags = typ.RuleFlags{Context1M: true}
			_ = env.appConfig.GetGlobalConfig().AddRequestConfig(rule)

			_, body := flagBaseRequest(protocol.TypeAnthropicV1, reqModel+"[1m]", false)
			res, err := env.dispatch(protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta, s.Name,
				"/tingly/claude_code/v1/messages", body, nil, false)
			if err != nil {
				t.Fatalf("dispatch: %v", err)
			}
			if res.HTTPStatus != 200 {
				t.Fatalf("[1m]-suffixed model failed to route to its bare-named rule: status=%d body=%s",
					res.HTTPStatus, truncate(string(res.RawBody), 300))
			}
			up := env.virtual.LastRequest(EndpointAnthropic)
			if up == nil {
				t.Fatal("no upstream request captured")
			}
			if beta := up.Headers.Get("anthropic-beta"); !strings.Contains(beta, "context-1m") {
				t.Errorf("rule flag did not inject context-1m beta upstream; anthropic-beta=%q", beta)
			}
		}},

		// ── recording ────────────────────────────────────────────────────────
		// The rule-level flag alone (scenario recording_v2 stays off) must
		// produce obs records at exactly the selected capture points. Uses a
		// dedicated env with a record dir; the sink's batch pipeline is
		// force-flushed so the gzip JSONL lands before the assertions.
		{key: "recording", run: func(t flagTB, env *TestEnv) {
			dir, err := os.MkdirTemp("", "flag-recording-*")
			if err != nil {
				t.Fatalf("temp record dir: %v", err)
			}
			t.Cleanup(func() { os.RemoveAll(dir) })
			renv, err := NewTestEnvForCLI(NewTestEnvOptionWithRecordDir(dir))
			if err != nil {
				t.Fatalf("create recording env: %v", err)
			}
			t.Cleanup(renv.Close)

			// Select the two request points only — the emitted record must
			// carry OriginalRequest + TransformedRequest and no FinalResponse.
			model := renv.SetupRouteWithFlags(protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, flagScenario(),
				typ.RuleFlags{Recording: "client_request,upstream_request"})
			res := sendFlag(t, renv, protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, model, false, nil, nil)
			if res.HTTPStatus != 200 {
				t.Fatalf("request failed: status=%d body=%s", res.HTTPStatus, truncate(string(res.RawBody), 300))
			}
			renv.FlushRecordSinks(context.Background(), sourceToRuleScenario(protocol.TypeOpenAIChat))

			records := readRecordedLines(t, dir)
			if len(records) == 0 {
				t.Fatal("rule-level recording flag produced no obs records")
			}
			// Keys follow the exporter's slim schema (obs.FullRecord).
			rec := records[len(records)-1]
			if rec["original_request"] == nil {
				t.Error("record missing original_request (client_request point selected)")
			}
			if rec["transformed_request"] == nil {
				t.Error("record missing transformed_request (upstream_request point selected)")
			}
			if rec["final_response"] != nil {
				t.Error("record carries final_response though final_response was not selected")
			}

			// Response-side capture is enabled at the final_response point
			// (.design/recording.md §3.6): the record now carries the response
			// plus the passive fingerprint, in addition to the request points.
			// A fresh record dir keeps the assertion unambiguous.
			dir2, err := os.MkdirTemp("", "flag-recording-resp-*")
			if err != nil {
				t.Fatalf("temp record dir: %v", err)
			}
			t.Cleanup(func() { os.RemoveAll(dir2) })
			renv2, err := NewTestEnvForCLI(NewTestEnvOptionWithRecordDir(dir2))
			if err != nil {
				t.Fatalf("create recording env: %v", err)
			}
			t.Cleanup(renv2.Close)

			s2 := flagScenario()
			s2.Name = "flags-resp-enabled"
			model2 := renv2.SetupRouteWithFlags(protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, s2,
				typ.RuleFlags{Recording: "client_request,upstream_request,final_response"})
			res2 := sendFlag(t, renv2, protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, model2, false, nil, nil)
			if res2.HTTPStatus != 200 {
				t.Fatalf("request failed: status=%d body=%s", res2.HTTPStatus, truncate(string(res2.RawBody), 300))
			}
			renv2.FlushRecordSinks(context.Background(), sourceToRuleScenario(protocol.TypeOpenAIChat))
			records2 := readRecordedLines(t, dir2)
			if len(records2) == 0 {
				t.Fatal("no record for the final_response-enabled route")
			}
			rec2 := records2[len(records2)-1]
			if rec2["transformed_request"] == nil {
				t.Error("response-enabled record missing transformed_request")
			}
			if rec2["final_response"] == nil {
				t.Error("final_response not emitted though final_response point was selected")
			}
			if rec2["fingerprint"] == nil {
				t.Error("record missing the passive response fingerprint")
			}
		}},

		// ── vision_proxy_service ─────────────────────────────────────────────
		// A request whose latest turn carries an image must have that image
		// described by the configured describer service and replaced with text
		// before it reaches the downstream model — so the upstream request the
		// main provider receives carries no image block, but does carry the
		// describer's text.
		{key: "vision_proxy_service", run: func(t flagTB, env *TestEnv) {
			descURL, descHits := newDescriberServer(t, "a red bicycle leaning on a wall")
			registerOpenAIProvider(env, "vision-describer", descURL)
			model := env.SetupRouteWithFlags(protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, flagScenario(),
				typ.RuleFlags{VisionProxyService: &typ.VisionProxyService{Provider: "vision-describer", Model: "vision-model"}})

			sendFlag(t, env, protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, model, false, func(m map[string]any) {
				m["messages"] = []map[string]any{
					{"role": "user", "content": []map[string]any{
						{"type": "text", "text": "What is in this image?"},
						{"type": "image_url", "image_url": map[string]any{
							"url": "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==",
						}},
					}},
				}
			}, nil)

			up := string(env.virtual.LastRequest(EndpointChat).Body)
			if strings.Contains(up, "image_url") {
				t.Errorf("vision proxy left an image_url block in the upstream request: %s", truncate(up, 300))
			}
			if atomic.LoadInt64(descHits) == 0 {
				t.Error("vision proxy did not call the describer service")
			}
			if !strings.Contains(up, "red bicycle") {
				t.Errorf("describer output not spliced into the upstream text; body=%s", truncate(up, 400))
			}
		}},

		// ── web_tool ────────────────────────────────────────────────────────
		// A rule that selects a builtin web tool offers exactly that tool to
		// the model for its requests, with the MCP feature flag off (web tools
		// have no other switch). The default test env registers the builtin
		// Server web tools source disabled, which does not matter; Fetch
		// needs no credential so it is ready on demand, and the unselected
		// Search tool must not appear.
		{key: "web_tool", run: func(t flagTB, env *TestEnv) {
			wireFetch := mcpruntime.NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebFetchToolName)
			wireSearch := mcpruntime.NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName)
			model := env.SetupRouteWithFlags(protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, flagScenario(),
				typ.RuleFlags{WebTool: mcptools.BuiltinWebFetchToolName})
			res := sendFlag(t, env, protocol.TypeOpenAIChat, protocol.TypeOpenAIChat, model, false, nil, nil)
			if res.HTTPStatus != 200 {
				t.Fatalf("request failed: status=%d body=%s", res.HTTPStatus, truncate(string(res.RawBody), 300))
			}
			up := string(env.virtual.LastRequest(EndpointChat).Body)
			if !strings.Contains(up, wireFetch) {
				t.Errorf("rule-selected web tool not offered upstream; body=%s", truncate(up, 400))
			}
			if strings.Contains(up, wireSearch) {
				t.Errorf("unselected web tool leaked upstream; body=%s", truncate(up, 400))
			}
		}},
	}
}

// ─── CLI execution (harness matrix --mode=flags) ─────────────────────────────

// flagAbort is the sentinel panic raised by flagRecorder.Fatal{,f} to unwind a
// single case the way testing.T.Fatal does, without aborting the whole run.
var flagAbort = errors.New("flag case aborted")

// flagRecorder is the CLI-side flagTB: it records assertion failures as
// AssertionErrors and defers cleanups, so flag cases run without a *testing.T.
type flagRecorder struct {
	errs     []AssertionError
	cleanups []func()
}

func (r *flagRecorder) Helper()          {}
func (r *flagRecorder) Cleanup(f func()) { r.cleanups = append(r.cleanups, f) }
func (r *flagRecorder) Errorf(f string, a ...any) {
	r.errs = append(r.errs, AssertionError{Assertion: "flag", Error: fmt.Sprintf(f, a...)})
}
func (r *flagRecorder) Error(a ...any) {
	r.errs = append(r.errs, AssertionError{Assertion: "flag", Error: fmt.Sprint(a...)})
}
func (r *flagRecorder) Fatalf(f string, a ...any) { r.Errorf(f, a...); panic(flagAbort) }
func (r *flagRecorder) Fatal(a ...any)            { r.Error(a...); panic(flagAbort) }
func (r *flagRecorder) runCleanups() {
	for i := len(r.cleanups) - 1; i >= 0; i-- {
		r.cleanups[i]()
	}
}

// ExecuteAllFlags runs the rule-flag behavior suite without requiring testing.T.
// It is the CLI-compatible counterpart of TestRuleFlags, returning []TestResult.
// Name format: "flags/<flag key>".
func (m *Matrix) ExecuteAllFlags() []TestResult {
	var cases []recorderCase
	for _, fc := range ruleFlagCases() {
		cases = append(cases, recorderCase{name: "flags/" + fc.key, scenario: fc.key, run: fc.run})
	}
	return m.runRecorderCases(cases)
}
