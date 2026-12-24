package typ

import (
	"fmt"
	"strings"

	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/protocol/thinking"
)

// FlagValueType describes how a rule flag is represented in storage and UI.
type FlagValueType string

const (
	FlagTypeBool   FlagValueType = "bool"
	FlagTypeString FlagValueType = "string"
	FlagTypeEnum   FlagValueType = "enum"
	// FlagTypeInt is a non-negative integer value. The UI renders a numeric
	// text field. Zero is treated as inactive (equivalent to omitempty).
	FlagTypeInt FlagValueType = "int"
	// FlagTypeServiceRef is a {provider, model} pair selected via the model
	// picker. The UI renders a service picker (provider + model); an empty
	// pair is treated as inactive. Backed by a typed struct on RuleFlags, not
	// a scalar.
	FlagTypeServiceRef FlagValueType = "service_ref"
	// FlagTypeHeaders is a name→value HTTP header map. The UI renders an
	// editable key/value row list (add/remove rows); an empty map is treated
	// as inactive. Backed by a map[string]string on the flags struct.
	FlagTypeHeaders FlagValueType = "headers"
	// FlagTypeMultiEnum is a multi-select over the spec's Options: the stored
	// value is a comma-separated list of the selected Option values, "" when
	// none selected (inactive). The UI renders a checkbox group. Unlike
	// FlagTypeEnum there is no "first option = default" rule — the empty set
	// is the inactive state.
	FlagTypeMultiEnum FlagValueType = "multi_enum"
)

// FlagCategory groups flags for presentation in the UI.
type FlagCategory string

const (
	// FlagCategoryApp — flags that target a specific client application (IDE, CLI tool, etc).
	FlagCategoryApp FlagCategory = "app"
	// FlagCategoryRequest — protocol-agnostic request-level adjustments that
	// apply regardless of the upstream's API style (e.g. extra HTTP headers).
	FlagCategoryRequest FlagCategory = "request"
	// FlagCategoryRequestOpenAI — request-level adjustments for OpenAI-compatible upstreams:
	// endpoint routing, field rewrites, tool blocking, user-agent overrides.
	FlagCategoryRequestOpenAI FlagCategory = "request_openai"
	// FlagCategoryRequestAnthropic — request-level adjustments for Anthropic-compatible upstreams:
	// message normalisation and other Anthropic-protocol-specific transforms.
	FlagCategoryRequestAnthropic FlagCategory = "request_anthropic"
	// FlagCategoryResponse — flags that modify the response body/stream.
	FlagCategoryResponse FlagCategory = "response"
	// FlagCategoryReasoning — extended-thinking / reasoning-effort controls.
	FlagCategoryReasoning FlagCategory = "reasoning"
	// FlagCategoryRouting — routing / load-balancing behavior (session
	// affinity, etc) that decides which upstream service a request lands on.
	FlagCategoryRouting FlagCategory = "routing"
	// FlagCategoryVision — image/vision handling (vision proxy describer).
	FlagCategoryVision FlagCategory = "vision"
	// FlagCategoryTools — builtin Server tool exposure (web search / fetch).
	FlagCategoryTools FlagCategory = "tools"
	// FlagCategoryObservability — recording / diagnostics that observe traffic
	// without changing it.
	FlagCategoryObservability FlagCategory = "observability"
)

// FlagOption is one selectable value for a FlagTypeEnum spec.
type FlagOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// FlagSpec describes a single rule-level flag's metadata for the UI catalog.
// Keys must match the JSON tag name on RuleFlags.
type FlagSpec struct {
	Key         string        `json:"key"`
	Label       string        `json:"label"`
	Description string        `json:"description"`
	Type        FlagValueType `json:"type"`
	Category    FlagCategory  `json:"category"`
	// Placeholder is the hint text shown in string-type input fields.
	Placeholder string `json:"placeholder,omitempty"`
	// Options enumerates the selectable values for FlagTypeEnum flags.
	// The first option is treated as the default when the stored value is empty.
	Options []FlagOption `json:"options,omitempty"`
	// Suggestions offers a non-exhaustive list of recommended values for a
	// FlagTypeString flag. Unlike Options (enum) these are not the only legal
	// values — the UI surfaces them as a quick-pick / autocomplete while still
	// allowing free-form input. Used by custom_user_agent to expose the common
	// CLI/agent User-Agent strings (see DefaultUserAgents).
	Suggestions []FlagOption `json:"suggestions,omitempty"`
	// AllowCustom lets a FlagTypeMultiEnum flag hold values outside Options:
	// the UI adds a free-text field for them next to the checkboxes. The
	// flag's own validator decides which custom values are legal.
	AllowCustom bool `json:"allow_custom,omitempty"`
	// Shared indicates this flag also exists at the scenario level
	// (ScenarioFlags) and participates in scenario→rule inheritance.
	Shared bool `json:"shared,omitempty"`
	// InheritanceMode describes how the scenario-level and rule-level values
	// combine when both are set:
	//   - "or":       bool OR — either level enabling it activates the flag
	//   - "override": rule non-zero/non-empty wins, else scenario default
	// Empty means the flag is rule-only (not shared).
	InheritanceMode string `json:"inheritance_mode,omitempty"`
}

// DefaultUserAgents returns a curated, non-exhaustive list of recommended
// User-Agent strings for the custom_user_agent flag (both rule- and
// scenario-level). The values mirror the vendor-pinned User-Agents the built-in
// clients send (see internal/client/*.go) plus a few widely used CLI/SDK agents,
// so operators can impersonate a known client when an upstream gates on it.
// Label is a human-friendly name; Value is the literal User-Agent header.
func DefaultUserAgents() []FlagOption {
	return []FlagOption{
		{Label: "Claude Code (CLI)", Value: "claude-cli/2.1.86 (external, cli)"},
		{Label: "Codex CLI", Value: "codex_cli_rs/0.20.0"},
		{Label: "OpenClaw", Value: "openclaw/1.0.0"},
		{Label: "Hermes", Value: "hermes-agent/1.0.0"},
		{Label: "OpenAI Python SDK", Value: "OpenAI/Python 1.51.0"},
		// Sentinel preset: send no User-Agent at all (see typ.UserAgentNone).
		{Label: "None (no User-Agent)", Value: UserAgentNone},
	}
}

// WebToolFlagOptions returns the selectable values for the web_tool
// flag: the registered Tingly Box Server web tools (Search and Fetch). It is the
// single source of the option value domain, derived from the mcp tools package
// so the flag, the runtime, and the UI never drift.
func WebToolFlagOptions() []FlagOption {
	return []FlagOption{
		{Value: mcptools.BuiltinWebSearchToolName, Label: "Web Search"},
		{Value: mcptools.BuiltinWebFetchToolName, Label: "Web Fetch"},
	}
}

// WebToolNone is the web_tool value that turns every web tool off for one
// rule. An empty value instead inherits the agent / global setting, so this is
// how a rule opts out while those are on.
const WebToolNone = "none"

// ValidateWebTool rejects a web_tool selection naming a tool that is not a
// registered builtin web tool. An empty selection (inherit) and WebToolNone on
// its own are always valid.
func (f RuleFlags) ValidateWebTool() error {
	selection := f.WebToolSelection()
	if len(selection) == 0 || len(selection) == 1 && selection[0] == WebToolNone {
		return nil
	}
	allowed := make(map[string]struct{}, len(WebToolFlagOptions()))
	for _, opt := range WebToolFlagOptions() {
		allowed[opt.Value] = struct{}{}
	}
	for _, name := range selection {
		if _, ok := allowed[name]; !ok {
			return fmt.Errorf("web_tool: %q is not a supported Web Tool (currently: builtin web tools %s, %s)",
				name, mcptools.BuiltinWebSearchToolName, mcptools.BuiltinWebFetchToolName)
		}
	}
	return nil
}

// ValidateThinkingLevels rejects a thinking_levels value with a malformed
// level. Ladder levels and custom ones (thinking.IsLevelToken: lowercase
// letters, digits, "-", "_", at most 32 characters) are valid; empty (fall
// back to the catalog) is valid.
func (f RuleFlags) ValidateThinkingLevels() error {
	if strings.TrimSpace(f.ThinkingLevels) == "" {
		return nil
	}
	for _, raw := range strings.Split(f.ThinkingLevels, ",") {
		if level := strings.ToLower(strings.TrimSpace(raw)); !thinking.IsLevelToken(level) {
			return fmt.Errorf("thinking_levels: %q is not a valid level (letters, digits, - and _, at most 32 characters; e.g. %s)", raw, strings.Join(thinking.Ladder, ", "))
		}
	}
	return nil
}

// RuleFlagRegistry returns the catalog of supported rule flags. The order is
// the recommended display order in the UI — categories are grouped implicitly
// by adjacent entries sharing the same Category value.
func RuleFlagRegistry() []FlagSpec {
	return []FlagSpec{
		// ── Request (protocol-agnostic) ────────────────────────────────────
		{
			Key:         "extra_headers",
			Label:       "Custom Headers",
			Description: "Append custom HTTP headers to the outbound upstream request for requests matched by this rule. Applies to API-key providers only — OAuth/vendor providers (Claude Code, Codex, Kimi, Gemini, Antigravity) keep their handshake headers and ignore this. Headers are sent as configured, including ones the gateway also sets (Authorization, User-Agent, …) — overriding those is your call and your responsibility.",
			Type:        FlagTypeHeaders,
			Category:    FlagCategoryRequest,
		},
		{
			Key:         "max_output_tokens",
			Label:       "Max output tokens",
			Description: "Rule-level output-token limit (0 = unset, maximum 1000000). When set, the outgoing output-token budget is set to this value (raised or lowered), overriding the provider catalog limit and the global unknown-model fallback. Optional omitted fields remain omitted. An Anthropic-compatible request that arrives without max_tokens (the protocol requires it) is filled with this value instead of the server default.",
			Type:        FlagTypeInt,
			Category:    FlagCategoryRequest,
			Placeholder: "e.g. 8192 (0 = unset, max 1000000)",
		},
		// ── Request (OpenAI) ───────────────────────────────────────────────
		{
			Key:             "custom_user_agent",
			Label:           "Custom User-Agent",
			Description:     "Override the outbound User-Agent header sent to the upstream provider, for generic OpenAI / Anthropic clients. Takes precedence over the inbound client's own User-Agent; vendor-specific clients (Claude Code OAuth, Codex, Kimi, Gemini, Antigravity) keep their dedicated handshake User-Agent and ignore this. Can also be set scenario-wide (the rule value wins when both are set). Pick a preset to impersonate a known CLI/agent, enter any value, or choose \"None\" to strip the User-Agent header entirely (send no User-Agent).",
			Type:            FlagTypeString,
			Category:        FlagCategoryRequestOpenAI,
			Placeholder:     "e.g. MyApp/1.0",
			Suggestions:     DefaultUserAgents(),
			Shared:          true,
			InheritanceMode: "override",
		},
		{
			Key:         "openai_endpoint_override",
			Label:       "OpenAI endpoint override",
			Description: "Choose the upstream OpenAI endpoint for this rule. Auto uses a matching model Catalog entry first, then the provider's declared mode, and defaults to Chat; a provider or model supporting both follows the incoming request. Force Chat and Force Responses override those defaults. Anthropic/Google providers ignore this flag.",
			Type:        FlagTypeEnum,
			Category:    FlagCategoryRequestOpenAI,
			Options: []FlagOption{
				{Value: "auto", Label: "Auto (Catalog, then provider default)"},
				{Value: "chat", Label: "Force Chat Completions"},
				{Value: "responses", Label: "Force Responses API"},
			},
		},
		{
			Key:         "use_max_completion_tokens",
			Label:       "OpenAI: Use max_completion_tokens",
			Description: "OpenAI only. Rewrite `max_tokens` → `max_completion_tokens` in the outgoing request. Required by the o1/o3/gpt-5 model family, which rejects the older field name.",
			Type:        FlagTypeBool,
			Category:    FlagCategoryRequestOpenAI,
		},
		{
			Key:         "use_max_tokens",
			Label:       "OpenAI: Use max_tokens (legacy)",
			Description: "OpenAI only. Rewrite `max_completion_tokens` → `max_tokens` in the outgoing request. Use for older OpenAI-compatible providers that do not yet accept the newer field name.",
			Type:        FlagTypeBool,
			Category:    FlagCategoryRequestOpenAI,
		},
		{
			Key:         "block_tools",
			Label:       "Block tools",
			Description: "Comma-separated list of tool names to remove from the request before it is forwarded upstream. Matches the tool name as the client sent it; works across OpenAI Chat, OpenAI Responses, Anthropic, and Google requests.",
			Type:        FlagTypeString,
			Category:    FlagCategoryRequestOpenAI,
			Placeholder: "e.g. web_search,run_terminal_cmd",
		},
		// ── Response ───────────────────────────────────────────────────────
		{
			Key:             "skip_usage",
			Label:           "Skip usage in response",
			Description:     "Strip the `usage` block from responses (both SSE deltas and the final body).",
			Type:            FlagTypeBool,
			Category:        FlagCategoryResponse,
			Shared:          true,
			InheritanceMode: "or",
		},
		// ── Reasoning ──────────────────────────────────────────────────────
		{
			Key:         "disable_thinking_budget",
			Label:       "Remove thinking budget",
			Description: "Remove thinking.budget_tokens from Anthropic-compatible upstream requests while retaining the thinking mode. Use for providers that reject a budget; Anthropic's enabled thinking requires one.",
			Type:        FlagTypeBool,
			Category:    FlagCategoryReasoning,
		},
		{
			Key:             "thinking_effort",
			Label:           "Thinking",
			Description:     "Thinking effort for this route. By Client inherits the scenario setting when configured. Off requests that the model disable thinking. Levels use the existing provider mappings, and upstreams may reject unsupported settings. On budget-based models, Low through Max target about 4K, 10K, 20K, 24K, and 32K tokens.",
			Type:            FlagTypeEnum,
			Category:        FlagCategoryReasoning,
			Shared:          true,
			InheritanceMode: "override",
			Options: []FlagOption{
				{Value: ThinkingEffortDefault, Label: "By Client"},
				{Value: ThinkingEffortOff, Label: "Off"},
				{Value: ThinkingEffortLow, Label: "Low"},
				{Value: ThinkingEffortMedium, Label: "Medium"},
				{Value: ThinkingEffortHigh, Label: "High"},
				{Value: ThinkingEffortXHigh, Label: "XHigh"},
				{Value: ThinkingEffortMax, Label: "Max"},
			},
		},
		{
			Key:         "thinking_levels",
			Label:       "Thinking levels",
			Description: "Thinking levels this route's model accepts, using the vendors' own names (Anthropic: low to max; OpenAI: none to max; Gemini: minimal to xhigh; Codex: ultra). Requests asking for another level are moved to the nearest allowed one (at or below, else above); with neither Off nor None the model always thinks. Other levels can be typed in: they are sent as written and only used when asked for by name. Also listed in /v1/models and in the Codex model catalog. Nothing selected uses the model catalog when it knows the model.",
			Type:        FlagTypeMultiEnum,
			Category:    FlagCategoryReasoning,
			AllowCustom: true,
			Options: []FlagOption{
				{Value: ThinkingEffortOff, Label: "Off (no thinking parameters)"},
				{Value: thinking.LevelNone, Label: "None (OpenAI)"},
				{Value: ThinkingEffortMinimal, Label: "Minimal (OpenAI, Gemini)"},
				{Value: ThinkingEffortLow, Label: "Low"},
				{Value: ThinkingEffortMedium, Label: "Medium"},
				{Value: ThinkingEffortHigh, Label: "High"},
				{Value: ThinkingEffortXHigh, Label: "XHigh"},
				{Value: ThinkingEffortMax, Label: "Max (Anthropic, OpenAI)"},
				{Value: thinking.LevelUltra, Label: "Ultra (Codex)"},
			},
		},
		// ── Vision ─────────────────────────────────────────────────────────
		{
			Key:         "vision_proxy_service",
			Label:       "Vision Proxy",
			Description: "Describe images via a vision-capable model so text-only downstream models can read them. Applies only to requests matched by this rule. Same effect as the scenario-level Vision Proxy but scoped to this rule; when both are configured, this rule-level service takes precedence.",
			Type:        FlagTypeServiceRef,
			Category:    FlagCategoryVision,
		},
		// ── Tools ──────────────────────────────────────────────────────────
		{
			Key:         "web_tool",
			Label:       "Web Tool",
			Description: "Use the gateway's built-in Web Tool (search/fetch) on demand — handy for Claude Code and more.",
			Type:        FlagTypeMultiEnum,
			Category:    FlagCategoryTools,
			Options:     WebToolFlagOptions(),
		},
		// ── Observability ──────────────────────────────────────────────────
		{
			Key:             "recording",
			Label:           "Recording",
			Description:     "Record this rule's traffic at the selected capture points, for debugging, replay and passive model fingerprinting. Multi-select: \"Client request\" is the inbound request exactly as the client sent it; \"Upstream request\" is the final request dispatched to the provider (after all transforms); \"Final response\" records the response sent back to the client (status, redacted headers, size-capped body) plus a compact fingerprint (usage, finish reason, response-id pattern, system_fingerprint, stream shape/timing). Can also be set scenario-wide (Recording in the scenario's plugin panel) — a rule-level selection overrides the scenario default. Records are written under the config directory's record/ folder, grouped by scenario, and pruned after 7 days or 1 GiB. Response bodies may contain user content: keep this scoped to rules you are debugging.",
			Type:            FlagTypeMultiEnum,
			Category:        FlagCategoryObservability,
			Shared:          true,
			InheritanceMode: "override",
			Options: []FlagOption{
				{Value: string(RecordClientRequest), Label: "Client request (inbound)"},
				{Value: string(RecordUpstreamRequest), Label: "Upstream request (outbound)"},
				{Value: string(RecordFinalResponse), Label: "Final response"},
				// upstream_response (provider raw response) is part of the value
				// domain (typ.RecordingPoint) but intentionally NOT offered yet —
				// nothing captures provider raw bytes/headers until the
				// wire-level recorder lands (.design/recording.md Phase 3):
				//     {Value: string(RecordUpstreamResponse), Label: "Upstream response (provider)"},
			},
		},
		// ── Routing ────────────────────────────────────────────────────────
		{
			Key:         "session_affinity",
			Label:       "Session affinity",
			Description: "TTL in seconds for session-to-service pinning. Pinning improves cache hit rate → faster responses + lower token costs. Once a session lands on a service, follow-up requests keep hitting that service until the entry expires. 0 disables affinity. Works with any load-balancing tactic; does not require smart routing. Session identity is resolved from Anthropic metadata.user_id, the X-Tingly-Session-ID header, or the client IP. On by default (1800s) for the built-in Claude Code / Claude Desktop / Codex rules and for newly created Team rules.",
			Type:        FlagTypeInt,
			Category:    FlagCategoryRouting,
			Placeholder: "e.g. 3600",
		},
		{
			Key:         "limit_overflow",
			Label:       "When accounts are at their limit",
			Description: "What to do when every account of this rule is at its concurrency/usage limit (limits are set on providers and on this rule's services). Queue (default) waits briefly for a free slot, then answers 429. Reject answers 429 at once with Retry-After. Ignore routes anyway — limits become advisory and only steer traffic when an alternative exists.",
			Type:        FlagTypeEnum,
			Category:    FlagCategoryRouting,
			Options: []FlagOption{
				{Value: "queue", Label: "Wait in queue, then 429 (default)"},
				{Value: "reject", Label: "Reject with 429 immediately"},
				{Value: "ignore", Label: "Ignore limits and route anyway"},
			},
		},
		{
			Key:         "limit_queue_timeout",
			Label:       "Queue wait (seconds)",
			Description: "How long a request may wait for a free account slot when the overflow policy is Queue. 0 uses the default (15 seconds). Only concurrency limits are waited on; exhausted usage budgets answer 429 immediately.",
			Type:        FlagTypeInt,
			Category:    FlagCategoryRouting,
			Placeholder: "e.g. 15",
		},
		// ── App ────────────────────────────────────────────────────────────
		{
			Key:         "cursor_compat",
			Label:       "Cursor compatibility",
			Description: "Normalize rich content, gate tools, and strip stream usage for Cursor clients.",
			Type:        FlagTypeBool,
			Category:    FlagCategoryApp,
		},
		{
			Key:         "cursor_compat_auto",
			Label:       "Auto-detect Cursor",
			Description: "Apply cursor compatibility automatically when request headers identify Cursor.",
			Type:        FlagTypeBool,
			Category:    FlagCategoryApp,
		},
		{
			Key:             "claude_code_compat",
			Label:           "Claude Code compatibility",
			Description:     "Normalize Claude Code's mid-conversation \"system\" role messages before forwarding. Claude Code sends system-role entries inside the messages list (a non-standard extension); third-party Anthropic-compatible providers reject that role. This folds each system message, in place, into a neighbouring user turn — backward into the preceding user, or forward into the following user when the previous turn is an assistant — so the request stays valid without producing the consecutive user messages that strict providers also reject. On by default for the built-in Claude Code rules; turn off for native Anthropic fidelity.",
			Type:            FlagTypeBool,
			Category:        FlagCategoryApp,
			Shared:          true,
			InheritanceMode: "or",
		},
		{
			Key:         "clean_header",
			Label:       "Clean Header",
			Description: "Strip x-anthropic-billing-header blocks from system messages and neutralize steganographic markers before forwarding. Claude Code injects billing headers for its own billing; they must not leak to third-party providers. Additionally, Claude Code embeds geolocation markers in the system prompt date string (look-alike apostrophes in \"Today's\" and date separator substitution for China timezone users). This flag normalizes both. On by default for the built-in Claude Code rules, and automatically suppressed when the rule routes to a Claude OAuth provider (whose billing backend consumes the header). Turn off only for native Anthropic fidelity.",
			Type:        FlagTypeBool,
			Category:    FlagCategoryApp,
		},
		{
			Key:         "anthropic_endpoint_override",
			Label:       "Anthropic endpoint override",
			Description: "Choose the upstream Anthropic endpoint style for this rule. Auto follows the inbound client's protocol (a dual-URL provider serves it natively without conversion). Force Anthropic style always sends the request in Anthropic form — an OpenAI client's request is converted, and a dual-URL provider serves its Anthropic URL. Only providers that support the Anthropic style can be forced; others fall back to Auto with a warning. OpenAI/Google-style providers without an Anthropic endpoint ignore this flag.",
			Type:        FlagTypeEnum,
			Category:    FlagCategoryRequestAnthropic,
			Options: []FlagOption{
				{Value: "auto", Label: "Auto (follow inbound client)"},
				{Value: "anthropic", Label: "Force Anthropic style"},
			},
		},
		{
			Key:         "claude_org_id",
			Label:       "Claude organization ID",
			Description: "Control the anthropic-organization-id header sent to Anthropic for this rule (Claude OAuth providers). Leave empty (default) to attach no organization header — the classic behavior, so existing setups are unaffected. Choose \"Login organization\" to attribute requests to the organization captured at OAuth login (org-bound entitlements such as Cyber Verification need this), or enter an organization UUID to attribute requests to that specific organization.",
			Type:        FlagTypeString,
			Category:    FlagCategoryRequestAnthropic,
			Placeholder: "e.g. 12345678-1234-1234-1234-123456789012",
			Suggestions: []FlagOption{
				// Sentinel preset — see typ.ClaudeOrgIDAuto.
				{Label: "Login organization (from OAuth)", Value: ClaudeOrgIDAuto},
			},
		},
		{
			Key:             "claude_code_version",
			Label:           "Claude Code version",
			Description:     "Which Claude Code release the Claude OAuth chain impersonates upstream (headers, anthropic-beta, billing header, metadata). \"Default\" follows the latest release Anthropic accepts (currently 2.1.347, the native client); \"2.1.86\" keeps the legacy emulation. Claude OAuth providers only.",
			Type:            FlagTypeEnum,
			Category:        FlagCategoryRequestAnthropic,
			Shared:          true,
			InheritanceMode: "override",
			Options: []FlagOption{
				{Value: ClaudeCodeVersionDefault, Label: "Default (latest: " + ClaudeCodeVersionLatest + ")"},
				{Value: ClaudeCodeVersion2_1_347, Label: "2.1.347 (native client)"},
				{Value: ClaudeCodeVersionLegacy, Label: "2.1.86 (legacy emulation)"},
			},
		},
		{
			Key:         "grok_cli_version",
			Label:       "Grok CLI version",
			Description: "Override the Grok CLI compatibility version sent in x-grok-client-version and the matching User-Agent for this rule. Use this when Grok rejects an older CLI version with HTTP 426. Enter a numeric release such as 1.0.98; leave empty to use the built-in version. Grok OAuth providers only; API-key providers and background quota reads are unaffected.",
			Type:        FlagTypeString,
			Category:    FlagCategoryRequestOpenAI,
			Placeholder: "e.g. 1.0.98",
		},
		{
			Key:         "context_1m",
			Label:       "1M Context Window",
			Description: "When enabled, always request Anthropic's 1M token context window for supported models by adding the context-1m-2025-08-07 beta flag upstream. When unset, leave requests unchanged; clients that request 1M themselves are still honored. The model name sent to the provider is unchanged.",
			Type:        FlagTypeBool,
			Category:    FlagCategoryRequestAnthropic,
		},
	}
}
