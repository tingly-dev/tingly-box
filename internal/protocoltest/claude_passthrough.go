package protocoltest

import (
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// This section is the end-to-end guard for the Claude Code pass-through
// contract a v2 SDK bump cannot be trusted to keep on its own:
//
//   - the inbound body arrives as raw bytes; the typed v2 params drop members
//     they do not model. The host restores only the sampling fields, so every
//     other unmodelled member must be replayed from those bytes;
//   - a replayed member follows its anthropic-beta: it is forwarded only when
//     the header the gateway sends carries the beta that enables it;
//   - gateway-only members (tags) never reach any upstream;
//   - typed members the SDK does model keep surviving.
//
// Each case boots the full gateway over HTTP (real decode, rule dispatch,
// client and transport) against the in-process VirtualServer, then asserts on
// the exact body the upstream received. The unit tests in internal/client pin
// the same rules at the client seam; this section proves them across the wire.
const (
	claudePassthroughScenario = "claude-passthrough"

	ptBetaResumption     = "resumption-2026-10-08"
	ptBetaProgramUseCase = "program-use-case-ids-2026-09-17"
	ptBetaMessageThreads = "message-threads-2026-08-12"
	ptBetaFallbackCredit = "fallback-credit-2026-06-01"
	ptBetaServerFallback = "server-side-fallback-2026-06-01"
	ptBetaCacheEvict     = "prompt-caching-evict-2026-05-12"
	// ptBetaRequestTags is the beta the CLI pairs with tags; both are addressed
	// to the gateway, so neither may be forwarded.
	ptBetaRequestTags = "request-tags-2026-08-21"
	// ptBetaDangerousToolUse pairs with safeguards (auto-mode server review).
	ptBetaDangerousToolUse = "dangerous-tool-use-2026-09-03"
	ptToolUseID            = "toolu_01AbC-xyz_123"
)

// safeguards as Claude Code 2.1.358 sends it (classifier_context trimmed) and
// as older clients sent it.
var (
	ptSafeguardsCurrent = []map[string]any{{"type": "dangerous_tool_use", "classifier_context": map[string]any{"v": 1, "permission_mode": "auto"}}}
	ptSafeguardsLegacy  = []map[string]any{{"type": "auto_mode"}}
)

// ptSafeguardsExtra is a safeguards request with one prior tool round, so the
// case can also check the tool-use id reaches the upstream untouched.
func ptSafeguardsExtra(safeguards []map[string]any) map[string]any {
	return map[string]any{
		"safeguards": safeguards,
		"tools":      []map[string]any{{"name": "Bash", "input_schema": map[string]any{"type": "object"}}},
		"messages": []map[string]any{
			{"role": "user", "content": []map[string]any{{"type": "text", "text": "run it"}}},
			{"role": "assistant", "content": []map[string]any{{"type": "tool_use", "id": ptToolUseID, "name": "Bash", "input": map[string]any{"command": "ls"}}}},
			{"role": "user", "content": []map[string]any{{"type": "tool_result", "tool_use_id": ptToolUseID, "content": "a.txt"}}},
		},
	}
}

// ptWantToolUseIDs asserts the ptSafeguardsExtra tool round kept its id.
func ptWantToolUseIDs(t flagTB, up *CapturedRequest) {
	t.Helper()
	ptWantString(t, up, "messages.1.content.0.id", ptToolUseID)
	ptWantString(t, up, "messages.2.content.0.tool_use_id", ptToolUseID)
}

// claudePassthroughKind selects the upstream chain a case drives: the native
// Claude Code profile (OAuth provider, claude_code rule, composed header) or
// the generic passthrough client (plain Anthropic provider, anthropic rule,
// only its pinned header).
type claudePassthroughKind string

const (
	claudePassthroughNative  claudePassthroughKind = "native"
	claudePassthroughGeneric claudePassthroughKind = "api-key"
)

type claudePassthroughCase struct {
	name  string
	kind  claudePassthroughKind
	extra map[string]any
	betas []string
	check func(flagTB, *CapturedRequest)
}

func claudePassthroughCases() []recorderCase {
	specs := []claudePassthroughCase{
		// Sampling: the v2 typed params no longer model these, so the decode
		// restore in internal/protocol is the only thing that keeps them; both
		// client chains must carry the restored values upstream.
		{
			name:  "sampling/native",
			kind:  claudePassthroughNative,
			extra: map[string]any{"temperature": 0.5, "top_p": 0.9, "top_k": 40},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantNumber(t, up, "temperature", 0.5)
				ptWantNumber(t, up, "top_p", 0.9)
				ptWantNumber(t, up, "top_k", 40)
			},
		},
		{
			name:  "sampling/api-key",
			kind:  claudePassthroughGeneric,
			extra: map[string]any{"temperature": 0.25, "top_p": 0.75, "top_k": 10},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantNumber(t, up, "temperature", 0.25)
				ptWantNumber(t, up, "top_p", 0.75)
				ptWantNumber(t, up, "top_k", 10)
			},
		},

		// resumption
		{
			name:  "resumption/native/with-beta",
			kind:  claudePassthroughNative,
			extra: map[string]any{"resumption": map[string]any{"type": "enabled"}},
			betas: []string{ptBetaResumption},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantString(t, up, "resumption.type", "enabled")
				ptWantBeta(t, up, ptBetaResumption, true)
			},
		},
		{
			name:  "resumption/native/without-beta",
			kind:  claudePassthroughNative,
			extra: map[string]any{"resumption": map[string]any{"type": "enabled"}},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantAbsent(t, up, "resumption")
				ptWantBeta(t, up, ptBetaResumption, false)
			},
		},

		// program_use_case_id
		{
			name:  "program_use_case_id/native/with-beta",
			kind:  claudePassthroughNative,
			extra: map[string]any{"program_use_case_id": "puc_1"},
			betas: []string{ptBetaProgramUseCase},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantString(t, up, "program_use_case_id", "puc_1")
			},
		},
		{
			name:  "program_use_case_id/native/without-beta",
			kind:  claudePassthroughNative,
			extra: map[string]any{"program_use_case_id": "puc_1"},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantAbsent(t, up, "program_use_case_id")
			},
		},

		// thread is a typed member in v2, so this also covers the send-time
		// clearing of the union rather than the extras strip.
		{
			name:  "thread/native/with-beta",
			kind:  claudePassthroughNative,
			extra: map[string]any{"thread": map[string]any{"type": "create"}},
			betas: []string{ptBetaMessageThreads},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantString(t, up, "thread.type", "create")
			},
		},
		{
			name:  "thread/native/without-beta",
			kind:  claudePassthroughNative,
			extra: map[string]any{"thread": map[string]any{"type": "create"}},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantAbsent(t, up, "thread")
			},
		},

		// fallback_credit_token is typed as well.
		{
			name:  "fallback_credit_token/native/with-beta",
			kind:  claudePassthroughNative,
			extra: map[string]any{"fallback_credit_token": "fct_123"},
			betas: []string{ptBetaFallbackCredit},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantString(t, up, "fallback_credit_token", "fct_123")
			},
		},
		{
			name:  "fallback_credit_token/native/without-beta",
			kind:  claudePassthroughNative,
			extra: map[string]any{"fallback_credit_token": "fct_123"},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantAbsent(t, up, "fallback_credit_token")
			},
		},

		// fallbacks is a union of a fallback array or "default".
		{
			name:  "fallbacks/native/with-beta",
			kind:  claudePassthroughNative,
			extra: map[string]any{"fallbacks": []map[string]any{{"model": "claude-opus-4-8"}}},
			betas: []string{ptBetaServerFallback},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantString(t, up, "fallbacks.0.model", "claude-opus-4-8")
			},
		},
		{
			name:  "fallbacks/native/without-beta",
			kind:  claudePassthroughNative,
			extra: map[string]any{"fallbacks": []map[string]any{{"model": "claude-opus-4-8"}}},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantAbsent(t, up, "fallbacks")
			},
		},

		// cache_control members the SDK type lacks, replayed per beta.
		{
			name: "cache_control/evict_on_complete/native/with-beta",
			kind: claudePassthroughNative,
			extra: map[string]any{"cache_control": map[string]any{
				"type": "ephemeral", "ttl": "1h", "evict_on_complete": true,
			}},
			betas: []string{ptBetaCacheEvict},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantBool(t, up, "cache_control.evict_on_complete", true)
				ptWantString(t, up, "cache_control.ttl", "1h")
			},
		},
		{
			name: "cache_control/evict_on_complete/native/without-beta",
			kind: claudePassthroughNative,
			extra: map[string]any{"cache_control": map[string]any{
				"type": "ephemeral", "ttl": "1h", "evict_on_complete": true,
			}},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantAbsent(t, up, "cache_control.evict_on_complete")
				ptWantString(t, up, "cache_control.ttl", "1h")
			},
		},
		{
			// prompt-caching-scope is in the native profile's model baseline,
			// so the member follows without an inbound beta of its own.
			name: "cache_control/scope/native",
			kind: claudePassthroughNative,
			extra: map[string]any{"cache_control": map[string]any{
				"type": "ephemeral", "scope": "session",
			}},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantString(t, up, "cache_control.scope", "session")
			},
		},

		// Gateway-only members: never upstream, with or without their beta.
		{
			name:  "gateway_only/tags/native",
			kind:  claudePassthroughNative,
			extra: map[string]any{"tags": map[string]any{"team": "a"}},
			betas: []string{ptBetaRequestTags},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantAbsent(t, up, "tags")
				ptWantBeta(t, up, ptBetaRequestTags, false)
			},
		},
		{
			name:  "gateway_only/tags/api-key",
			kind:  claudePassthroughGeneric,
			extra: map[string]any{"tags": map[string]any{"team": "a"}},
			betas: []string{ptBetaRequestTags},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantAbsent(t, up, "tags")
				ptWantBeta(t, up, ptBetaRequestTags, false)
			},
		},

		// safeguards (auto-mode server review): follows dangerous-tool-use like
		// any other paired member, in both the 2.1.358 and the legacy shape.
		// The generic upstream here is not Anthropic's own host, so the beta is
		// not forwarded and the member goes with it. Tool-use ids are never
		// rewritten.
		{
			name:  "safeguards/native/with-beta",
			kind:  claudePassthroughNative,
			extra: ptSafeguardsExtra(ptSafeguardsCurrent),
			betas: []string{ptBetaDangerousToolUse},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantString(t, up, "safeguards.0.type", "dangerous_tool_use")
				ptWantString(t, up, "safeguards.0.classifier_context.permission_mode", "auto")
				ptWantBeta(t, up, ptBetaDangerousToolUse, true)
				ptWantToolUseIDs(t, up)
			},
		},
		{
			name:  "safeguards/native/legacy-shape",
			kind:  claudePassthroughNative,
			extra: ptSafeguardsExtra(ptSafeguardsLegacy),
			betas: []string{ptBetaDangerousToolUse},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantString(t, up, "safeguards.0.type", "auto_mode")
				ptWantBeta(t, up, ptBetaDangerousToolUse, true)
			},
		},
		{
			name:  "safeguards/native/without-beta",
			kind:  claudePassthroughNative,
			extra: ptSafeguardsExtra(ptSafeguardsCurrent),
			check: func(t flagTB, up *CapturedRequest) {
				ptWantAbsent(t, up, "safeguards")
				ptWantBeta(t, up, ptBetaDangerousToolUse, false)
				ptWantToolUseIDs(t, up)
			},
		},
		{
			name:  "safeguards/api-key/third-party",
			kind:  claudePassthroughGeneric,
			extra: ptSafeguardsExtra(ptSafeguardsCurrent),
			betas: []string{ptBetaDangerousToolUse},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantAbsent(t, up, "safeguards")
				ptWantBeta(t, up, ptBetaDangerousToolUse, false)
				ptWantToolUseIDs(t, up)
			},
		},
		{
			name:  "safeguards/api-key/third-party/legacy-shape",
			kind:  claudePassthroughGeneric,
			extra: ptSafeguardsExtra(ptSafeguardsLegacy),
			betas: []string{ptBetaDangerousToolUse},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantAbsent(t, up, "safeguards")
				ptWantBeta(t, up, ptBetaDangerousToolUse, false)
			},
		},
		{
			// The generic chain only forwards betas it pins or the transport
			// adds (#3201); an inbound beta alone is not enough, so the member
			// stays off rather than leaving without its beta.
			name:  "resumption/api-key/without-transport-beta",
			kind:  claudePassthroughGeneric,
			extra: map[string]any{"resumption": map[string]any{"type": "enabled"}},
			betas: []string{ptBetaResumption},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantAbsent(t, up, "resumption")
				ptWantBeta(t, up, ptBetaResumption, false)
			},
		},

		// Typed members the SDK does model must keep surviving the round trip.
		{
			name: "typed_members/native",
			kind: claudePassthroughNative,
			extra: map[string]any{
				"output_config": map[string]any{
					"effort":      "high",
					"task_budget": map[string]any{"type": "tokens", "total": 1000},
				},
				"diagnostics": map[string]any{"previous_message_id": nil},
			},
			check: func(t flagTB, up *CapturedRequest) {
				ptWantNumber(t, up, "output_config.task_budget.total", 1000)
				if !gjson.GetBytes(up.Body, "diagnostics").Exists() {
					t.Errorf("typed diagnostics was dropped upstream; body=%s", truncate(string(up.Body), 1200))
				}
			},
		},
	}

	out := make([]recorderCase, 0, len(specs))
	for _, c := range specs {
		c := c
		out = append(out, recorderCase{
			name:     "claude_passthrough/" + c.name,
			scenario: claudePassthroughScenario,
			source:   protocol.TypeAnthropicBeta,
			target:   protocol.TypeAnthropicBeta,
			run: func(t flagTB, env *TestEnv) {
				runClaudePassthroughCase(t, env, c)
			},
		})
	}
	return out
}

// ExecuteAllClaudePassthrough runs the pass-through contract suite without
// testing.T (CLI sections).
func (m *Matrix) ExecuteAllClaudePassthrough() []TestResult {
	return m.runRecorderCases(claudePassthroughCases())
}

func runClaudePassthroughCase(t flagTB, env *TestEnv, c claudePassthroughCase) {
	t.Helper()

	s := TextScenario()
	s.Name = claudePassthroughScenario
	s.Assertions = nil
	env.virtual.RegisterScenario(s)

	const providerName = "passthrough"
	provider := &typ.Provider{
		UUID:     providerName,
		Name:     providerName,
		APIBase:  env.virtual.URL(),
		APIStyle: protocol.APIStyleAnthropic,
		Enabled:  true,
		Timeout:  30000,
	}
	ruleScenario := typ.ScenarioAnthropic
	path := "/tingly/anthropic/v1/messages?beta=true"
	if c.kind == claudePassthroughNative {
		provider.AuthType = ai.AuthTypeOAuth
		provider.OAuthDetail = &ai.OAuthDetail{
			Issuer:      ai.IssuerClaudeCode,
			AccessToken: "sk-ant-oat01-passthrough",
		}
		ruleScenario = typ.ScenarioClaudeCode
		path = "/tingly/claude_code/v1/messages?beta=true"
	}
	if err := env.appConfig.AddProvider(provider); err != nil {
		t.Fatalf("add provider: %v", err)
	}

	const reqModel = "claude-opus-4-8"
	providerModel := "virtual-model-" + s.Name
	rule := newHarnessRule(reqModel, ruleScenario, reqModel, providerModel,
		harnessService(providerName, providerModel))
	if err := env.appConfig.GetGlobalConfig().AddRequestConfig(rule); err != nil {
		t.Fatalf("add rule: %v", err)
	}

	headers := map[string]string{}
	if len(c.betas) > 0 {
		headers["anthropic-beta"] = strings.Join(c.betas, ",")
	}

	before := env.virtual.EndpointHits(EndpointAnthropic)
	res, err := env.dispatch(protocol.TypeAnthropicBeta, protocol.TypeAnthropicBeta, s.Name,
		path, claudePassthroughBody(reqModel, c.extra), headers, false)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if res.HTTPStatus != 200 {
		t.Fatalf("client got HTTP %d: %s", res.HTTPStatus, truncate(string(res.RawBody), 300))
	}
	if got := env.virtual.EndpointHits(EndpointAnthropic) - before; got != 1 {
		t.Fatalf("expected one upstream anthropic request, got %d", got)
	}
	up := env.virtual.LastRequest(EndpointAnthropic)
	if up == nil {
		t.Fatal("no upstream request captured")
	}
	c.check(t, up)
}

// claudePassthroughBody is a minimal Claude Code request: the metadata shape
// the native client's guard requires, one user turn, and the case's members.
func claudePassthroughBody(model string, extra map[string]any) []byte {
	body := map[string]any{
		"model":      model,
		"max_tokens": 64,
		"stream":     false,
		"metadata": map[string]any{
			"user_id": `{"device_id":"d","account_uuid":"a","session_id":"11111111-2222-3333-4444-555555555555"}`,
		},
		"messages": []map[string]any{{
			"role":    "user",
			"content": []map[string]any{{"type": "text", "text": "hi"}},
		}},
	}
	for k, v := range extra {
		body[k] = v
	}
	return mustMarshal(body)
}

// ptWantString asserts an upstream JSON path holds want.
func ptWantString(t flagTB, up *CapturedRequest, path, want string) {
	t.Helper()
	if got := gjson.GetBytes(up.Body, path); got.String() != want {
		t.Errorf("%s upstream = %q, want %q; body=%s", path, got.String(), want, truncate(string(up.Body), 1200))
	}
}

// ptWantNumber asserts an upstream JSON path holds want.
func ptWantNumber(t flagTB, up *CapturedRequest, path string, want float64) {
	t.Helper()
	if got := gjson.GetBytes(up.Body, path); got.Float() != want {
		t.Errorf("%s upstream = %v, want %v", path, got.Value(), want)
	}
}

// ptWantBool asserts an upstream JSON path holds want.
func ptWantBool(t flagTB, up *CapturedRequest, path string, want bool) {
	t.Helper()
	if got := gjson.GetBytes(up.Body, path); got.Bool() != want {
		t.Errorf("%s upstream = %v, want %v", path, got.Value(), want)
	}
}

// ptWantAbsent asserts an upstream JSON path is not present at all.
func ptWantAbsent(t flagTB, up *CapturedRequest, path string) {
	t.Helper()
	if gjson.GetBytes(up.Body, path).Exists() {
		t.Errorf("%s reached the upstream body: %s", path, truncate(string(up.Body), 300))
	}
}

// ptWantBeta asserts the upstream anthropic-beta header carries (or omits) beta.
func ptWantBeta(t flagTB, up *CapturedRequest, beta string, want bool) {
	t.Helper()
	got := up.Headers.Get("anthropic-beta")
	if contains := betaInHeader(got, beta); contains != want {
		t.Errorf("upstream anthropic-beta=%q carries %s=%v, want %v", got, beta, contains, want)
	}
}

func betaInHeader(header, beta string) bool {
	for _, flag := range strings.Split(header, ",") {
		if strings.TrimSpace(flag) == beta {
			return true
		}
	}
	return false
}
