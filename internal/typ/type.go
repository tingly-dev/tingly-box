package typ

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/protocol/thinking"
	"github.com/tingly-dev/tingly-box/internal/routing/smartrouting"
	coretool "github.com/tingly-dev/tingly-box/internal/tool"
)

// FlexibleBool is a boolean type that can unmarshal from both bool and int (0/1)
// This handles cases where JSON data may contain numeric values instead of booleans
type FlexibleBool bool

// UnmarshalJSON implements json.Unmarshaler for FlexibleBool
func (fb *FlexibleBool) UnmarshalJSON(data []byte) error {
	// Try to unmarshal as boolean first
	var b bool
	if err := json.Unmarshal(data, &b); err == nil {
		*fb = FlexibleBool(b)
		return nil
	}

	// Try to unmarshal as number (0 or 1)
	var n float64
	if err := json.Unmarshal(data, &n); err == nil {
		*fb = FlexibleBool(n != 0)
		return nil
	}

	// Try to unmarshal as string
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*fb = FlexibleBool(s == "true" || s == "1")
		return nil
	}

	// If all attempts fail, use false as default
	*fb = false
	return nil
}

// MarshalJSON implements json.Marshaler for FlexibleBool
func (fb FlexibleBool) MarshalJSON() ([]byte, error) {
	return json.Marshal(bool(fb))
}

// RuleScenario represents the scenario for a routing rule
type RuleScenario string

const (
	ScenarioOpenAI    RuleScenario = "openai"
	ScenarioAnthropic RuleScenario = "anthropic"
	ScenarioVModel    RuleScenario = "vmodel" // Virtual-model test routes through the normal gateway
	// ScenarioAgent is deprecated — renamed to ScenarioCustom. Kept only so
	// legacyScenarioAliases and the config migration can still reference it;
	// no longer in BuiltinScenarios() and never written by new code.
	ScenarioAgent         RuleScenario = "agent"
	ScenarioCustom        RuleScenario = "custom" // Generic bring-your-own-request-model catch-all (formerly "agent"/OpenClaw)
	ScenarioTeam          RuleScenario = "team"   // Centrally deployed model shared across a team; hidden by default in the UI
	ScenarioCodex         RuleScenario = "codex"
	ScenarioClaudeCode    RuleScenario = "claude_code"
	ScenarioOpenCode      RuleScenario = "opencode"
	ScenarioAmp           RuleScenario = "amp"       // Amp coding agent (https://ampcode.com), via its amp.url backend override
	ScenarioPi            RuleScenario = "pi"        // Pi agent (https://github.com/earendil-works/pi)
	ScenarioWorkBuddy     RuleScenario = "workbuddy" // Tencent WorkBuddy desktop agent, via its custom-model (OpenAI-compatible) setting
	ScenarioDsh           RuleScenario = "dsh"       // DeepSeek Harness (https://github.com/deepseek-ai/deepseek-harness)
	ScenarioXcode         RuleScenario = "xcode"
	ScenarioVSCode        RuleScenario = "vscode"
	ScenarioCursor        RuleScenario = "cursor"
	ScenarioClaudeDesktop RuleScenario = "claude_desktop"
	ScenarioSmartGuide    RuleScenario = "_smart_guide"
	ScenarioGlobal        RuleScenario = "_global"     // Global flags that apply to all scenarios
	ScenarioEmbed         RuleScenario = "embed"       // Embedding application scenario; only serves /embeddings
	ScenarioImageGen      RuleScenario = "imagegen"    // Image generation scenario; only serves /images/generations
	ScenarioImagePrompt   RuleScenario = "imageprompt" // Image to Prompt / Idea to Prompt pages: a chat model over /chat/completions
	ScenarioDecisions     RuleScenario = "decisions"   // Decisions application scenario; only serves /decisions
)

func BuiltinScenarios() []RuleScenario {
	return []RuleScenario{
		ScenarioOpenAI,
		ScenarioAnthropic,
		ScenarioVModel,
		ScenarioCustom,
		ScenarioTeam,
		ScenarioCodex,
		ScenarioClaudeCode,
		ScenarioOpenCode,
		ScenarioAmp,
		ScenarioPi,
		ScenarioWorkBuddy,
		ScenarioDsh,
		ScenarioXcode,
		ScenarioVSCode,
		ScenarioCursor,
		ScenarioClaudeDesktop,
		ScenarioSmartGuide,
		ScenarioGlobal,
		ScenarioEmbed,
		ScenarioImageGen,
		ScenarioImagePrompt,
		ScenarioDecisions,
	}
}

// ThinkingEffortLevel represents the thinking effort level for extended thinking
type ThinkingEffortLevel = string

// The canonical ladder, budget fallback mapping, and conversions live in the
// leaf package internal/protocol/thinking (so the protocol conversion layer can use
// them without an import cycle); the typ names below are re-exports.
const (
	// ThinkingEffortDefault is the "by client" sentinel: pass the client's
	// thinking config through unchanged. Empty string so omitempty hides it.
	ThinkingEffortDefault ThinkingEffortLevel = thinking.LevelDefault
	// ThinkingEffortOff is the "explicitly disabled" sentinel: strip thinking
	// from the outbound request regardless of what the client sent.
	// (OpenAI's "none" level maps here, not to a ladder entry.)
	ThinkingEffortOff     ThinkingEffortLevel = thinking.LevelOff
	ThinkingEffortMinimal ThinkingEffortLevel = thinking.LevelMinimal
	ThinkingEffortLow     ThinkingEffortLevel = thinking.LevelLow
	ThinkingEffortMedium  ThinkingEffortLevel = thinking.LevelMedium
	ThinkingEffortHigh    ThinkingEffortLevel = thinking.LevelHigh
	ThinkingEffortXHigh   ThinkingEffortLevel = thinking.LevelXHigh
	ThinkingEffortMax     ThinkingEffortLevel = thinking.LevelMax
)

// ThinkingBudgetMapping defines fallback budget_tokens for each effort level,
// used only when the target speaks budgets instead of effort levels.
// "off" / "" are intentionally absent — they signal disabled / pass-through,
// not a budget value, and are handled out-of-band by the transform layer.
var ThinkingBudgetMapping = thinking.BudgetMapping

// ThinkingEffortFromBudget is the inverse of ThinkingBudgetMapping: it tiers
// an explicit budget_tokens value back onto the effort ladder.
func ThinkingEffortFromBudget(budget int64) ThinkingEffortLevel {
	return thinking.EffortFromBudget(budget)
}

// ThinkingMode is retained for backward compatibility with the deprecated
// per-scenario / per-rule "thinking_mode" flag. New code should use
// ThinkingEffortLevel (with "off" / level / "" semantics) instead.
type ThinkingMode string

const (
	ThinkingModeDefault  ThinkingMode = "default"  // Use client request config
	ThinkingModeEnable   ThinkingMode = "enable"   // Force extended thinking on
	ThinkingModeDisable  ThinkingMode = "disable"  // Force extended thinking off
	ThinkingModeAdaptive ThinkingMode = "adaptive" // Convert existing thinking config to enabled
	ThinkingModeForce    ThinkingMode = "force"    // Deprecated alias for ThinkingModeEnable
)

// ScenarioFlags represents configuration flags for a scenario
type ScenarioFlags struct {
	Unified  bool `json:"unified" yaml:"unified"`   // Single configuration for all models
	Separate bool `json:"separate" yaml:"separate"` // Separate configuration for each model

	// Experimental feature flags (scenario-based opt-in)
	SmartCompact bool `json:"smart_compact,omitempty" yaml:"smart_compact,omitempty"` // Deprecated: smart compact is offline; field kept only so persisted configs still parse
	// RecordingV2 is the scenario-wide recording default: a comma-separated
	// set of capture points (see RecordingPoint; legacy enum values still
	// accepted). Individual rules override it via RuleFlags.Recording.
	RecordingV2 RecordingMode `json:"recording_v2,omitempty" yaml:"recording_v2,omitempty"`
	// SkipUsage strips usage fields from streaming chunks and responses.
	// Use for clients that cannot handle usage data (e.g. Xcode). Equivalent
	// to the rule-level skip_usage flag but applied as a scenario-wide default.
	SkipUsage bool `json:"skip_usage,omitempty" yaml:"skip_usage,omitempty"`

	// ThinkingEffort is the unified extended-thinking control. Recognized
	// values: "" (by client, default), "off" (force disabled), or one of
	// "minimal"/"low"/"medium"/"high"/"xhigh"/"max" (force enabled at that level).
	ThinkingEffort ThinkingEffortLevel `json:"thinking_effort,omitempty" yaml:"thinking_effort,omitempty"`

	// CustomUserAgent overrides the outbound User-Agent header for every rule
	// under this scenario. Acts as a scenario-wide default; individual rules can
	// override it via RuleFlags.CustomUserAgent (rule value wins when non-empty).
	// Empty value means do not override. Same effect and injection path as the
	// rule-level flag — see internal/client/custom_ua_transport.go.
	CustomUserAgent string `json:"custom_user_agent,omitempty" yaml:"custom_user_agent,omitempty"`

	// ClaudeCodeCompat rewrites any "system" role in the messages array to "user"
	// before forwarding. Claude Code sends system-role entries inside the messages
	// list (a non-standard extension); this flag normalizes them so third-party
	// providers that reject that role do not error out.
	ClaudeCodeCompat bool `json:"claude_code_compat,omitempty" yaml:"claude_code_compat,omitempty"`

	// ClaudeCodeVersion is the scenario-wide default for
	// RuleFlags.ClaudeCodeVersion (the rule value wins when non-empty).
	ClaudeCodeVersion string `json:"claude_code_version,omitempty" yaml:"claude_code_version,omitempty"`

	// WebTool is the scenario-wide default for RuleFlags.WebTool: a
	// comma-separated set of builtin web tool names (mcp_web_search /
	// mcp_web_fetch). It is the "Web Tool" quick toggle in the agent's Plugins
	// strip — a global/composer-level on-demand enable of the gateway's builtin
	// web tools for every rule of this scenario. A rule's own web_tool flag wins
	// when non-empty (subset narrowing); empty here leaves the global Server
	// Tools switch in charge. See .design/rule-flags.md §4.1.
	WebTool string `json:"web_tool,omitempty" yaml:"web_tool,omitempty"`

	// MCPProfile is the MCP profile this scenario's agent connects to, as an
	// ordinary MCP server; empty means none. It is the "MCP" choice in the
	// agent's Plugins strip. A Claude Code profile stores its choice on
	// ProfileMeta.MCPProfile instead (its launches read it from there), and
	// the scenario flag endpoints bridge the two for the profiled name.
	MCPProfile string `json:"mcp_profile,omitempty" yaml:"mcp_profile,omitempty"`
}

// RuleFlags represents per-rule feature flags.
type RuleFlags struct {
	// CursorCompat enables Cursor compatibility handling (rich content normalization, stream usage stripping, tool gating).
	CursorCompat bool `json:"cursor_compat,omitempty" yaml:"cursor_compat,omitempty"`

	// CursorCompatAuto enables Cursor auto-detection based on request headers.
	CursorCompatAuto bool `json:"cursor_compat_auto,omitempty" yaml:"cursor_compat_auto,omitempty"`

	// SkipUsage strips the `usage` field from both streaming and non-streaming responses.
	SkipUsage bool `json:"skip_usage,omitempty" yaml:"skip_usage,omitempty"`

	// CustomUserAgent overrides the User-Agent header sent to upstream providers.
	// Empty value means do not override.
	CustomUserAgent string `json:"custom_user_agent,omitempty" yaml:"custom_user_agent,omitempty"`

	// UseMaxCompletionTokens rewrites the `max_tokens` request field to `max_completion_tokens`
	// (OpenAI's newer field name for o1/o3/gpt-5 family models).
	UseMaxCompletionTokens bool `json:"use_max_completion_tokens,omitempty" yaml:"use_max_completion_tokens,omitempty"`

	// UseMaxTokens rewrites the `max_completion_tokens` request field back to the legacy
	// `max_tokens` field. Use this for providers or models that reject `max_completion_tokens`.
	UseMaxTokens bool `json:"use_max_tokens,omitempty" yaml:"use_max_tokens,omitempty"`

	// MaxOutputTokens is the rule-scoped output-token limit (0 = unset). When
	// set it replaces the request output budget in either direction, taking
	// precedence over the provider catalog limit and global unknown_model_max_tokens
	// fallback. It also fills Anthropic's required max_tokens when the client
	// omitted it. See .design/protocol-stage-pipeline.md.
	MaxOutputTokens int `json:"max_output_tokens,omitempty" yaml:"max_output_tokens,omitempty"`

	// OpenAIEndpointOverride forces the OpenAI endpoint selection (chat or
	// responses), overriding the capability-aware adaptive router. Empty or
	// "auto" preserves adaptive behavior. OpenAI providers only; Anthropic
	// and Google providers ignore this. On Codex OAuth providers, "chat"
	// is silently ignored (Codex has no Chat endpoint) and a warning is logged.
	OpenAIEndpointOverride string `json:"openai_endpoint_override,omitempty" yaml:"openai_endpoint_override,omitempty"`

	// AnthropicEndpointOverride forces the Anthropic endpoint selection.
	// Empty or "auto" preserves adaptive behavior (ResolveStyle by inbound
	// client style, then resolveAttemptTarget). Any other recognized value
	// ("anthropic") forces the Anthropic-style upstream — including dual-URL
	// providers that would otherwise serve the client's own style natively.
	// Providers that cannot serve the Anthropic style (per ResolveEndpoint:
	// no Anthropic primary style and no selectable APIBaseAnthropic) warn and
	// fall back to adaptive routing.
	AnthropicEndpointOverride string `json:"anthropic_endpoint_override,omitempty" yaml:"anthropic_endpoint_override,omitempty"`

	// BlockTools is a comma-separated list of tool names to strip from the
	// inbound request's tool list before it is forwarded upstream. Matching is
	// exact on the tool name as the client sent it. Empty means no blocking.
	BlockTools string `json:"block_tools,omitempty" yaml:"block_tools,omitempty"`

	// ThinkingEffort is the unified extended-thinking control. Recognized
	// values: "" (by client, default), "off" (force disabled), or one of
	// "minimal"/"low"/"medium"/"high"/"xhigh"/"max" (force enabled at that
	// level). Maps to reasoning_effort for OpenAI and output_config.effort +
	// budget_tokens for Anthropic (budget as fallback for budget-only models).
	ThinkingEffort ThinkingEffortLevel `json:"thinking_effort,omitempty" yaml:"thinking_effort,omitempty"`

	// DisableThinkingBudget removes thinking.budget_tokens on Anthropic-compatible requests.
	DisableThinkingBudget bool `json:"disable_thinking_budget,omitempty" yaml:"disable_thinking_budget,omitempty"`

	// CleanHeader strips x-anthropic-billing-header blocks from system messages.
	// Auto-enabled for billing scenarios (claude_code, claude_desktop) during protocol
	// transformation. Can be manually set to force enable/disable.
	CleanHeader bool `json:"clean_header,omitempty" yaml:"clean_header,omitempty"`

	// ClaudeCodeCompat rewrites any "system" role in the messages array to "user"
	// before forwarding. Claude Code sends system-role entries inside the messages
	// list (a non-standard extension); this flag normalizes them for third-party
	// providers that reject that role. Auto-applied when the scenario's
	// ClaudeCodeCompat flag is set.
	ClaudeCodeCompat bool `json:"claude_code_compat,omitempty" yaml:"claude_code_compat,omitempty"`

	// SessionAffinity pins a client session to the service it first landed on.
	// The value is the TTL in seconds (0 = disabled). Subsequent requests in
	// the same session keep hitting that service until the affinity entry
	// expires. This is a load-balancing concern and works independently of
	// smart routing.
	//
	// Rule-only: there is no scenario-level inheritance. The built-in Claude
	// Code / Claude Desktop / Codex rules default this to 1800s (30 min) via
	// init seeds + migration; any other rule is off unless explicitly set.
	SessionAffinity int `json:"session_affinity,omitempty" yaml:"session_affinity,omitempty"`

	// LimitOverflow decides what happens when every candidate of this rule is
	// at its concurrency/usage limit (ai.Limits on providers/services):
	// "queue" (default) waits up to LimitQueueTimeout for a free slot and then
	// answers 429, "reject" answers 429 at once, "ignore" routes anyway
	// (limits become advisory). See .design/routing-limits.md.
	LimitOverflow string `json:"limit_overflow,omitempty" yaml:"limit_overflow,omitempty"`

	// LimitQueueTimeout is the maximum queue wait in seconds for
	// LimitOverflow == "queue". 0 = default (DefaultLimitQueueTimeout).
	LimitQueueTimeout int `json:"limit_queue_timeout,omitempty" yaml:"limit_queue_timeout,omitempty"`

	// VisionProxyService enables the rule-scoped vision proxy when set. When a
	// request matched by this rule carries an image, the configured service
	// describes it and the image block is replaced with text before the
	// request reaches the downstream model. Same effect as the scenario-level
	// vision proxy (ScenarioConfig.Extensions["vision_proxy_service"]), only
	// narrower in scope; when both are set the rule-level service wins.
	VisionProxyService *VisionProxyService `json:"vision_proxy_service,omitempty" yaml:"vision_proxy_service,omitempty"`

	// AdvisorService selects the built-in Advisor for this rule's requests and
	// names the model it consults. The Advisor has no user-facing
	// configuration: no UI writes this flag yet, so in practice no request
	// selects it until the rule-flag UI ships. The request path is wired.
	AdvisorService *AdvisorService `json:"advisor,omitempty" yaml:"advisor,omitempty"`

	// Context1M enables Anthropic's 1M token context window for supported models
	// (Sonnet 4.6+, Opus 4.6+). When enabled, the gateway injects the
	// context-1m-2025-08-07 beta flag into the upstream request's
	// anthropic-beta header. The model name sent to Anthropic is unchanged —
	// only the beta header changes behavior.
	Context1M bool `json:"context_1m,omitempty" yaml:"context_1m,omitempty"`

	// CodexCompactPercent overrides, for this rule's model only, the share of
	// the context window at which Codex auto-compacts (50-100; 0 = follow the
	// shared Auto Config default). Config-only: it is written into the
	// generated Codex model catalog and never reaches the request pipeline,
	// so it is deliberately not in RuleFlagRegistry (the rule header's
	// Compact chip is its editor).
	CodexCompactPercent int `json:"codex_compact_percent,omitempty" yaml:"codex_compact_percent,omitempty"`

	// ExtraHeaders are appended to the outbound upstream request for requests
	// matched by this rule. Applied on api_key providers only (vendor/OAuth
	// chains keep their handshake headers untouched). Provider- and
	// model-level extra_headers with a provider < model < rule merge are
	// planned, not implemented (see .design/provider-flags.md).
	ExtraHeaders map[string]string `json:"extra_headers,omitempty" yaml:"extra_headers,omitempty"`

	// ClaudeOrgID controls the anthropic-organization-id header sent upstream
	// for Claude OAuth providers. Organization attribution is opt-in: empty
	// (default) sends no organization header at all. "auto"
	// (typ.ClaudeOrgIDAuto) sends the organization captured at OAuth login
	// (OAuthDetail.ExtraFields["organization_id"]), which org-bound
	// entitlements (e.g. Cyber Verification) rely on. Any other value sends
	// that organization id verbatim.
	ClaudeOrgID string `json:"claude_org_id,omitempty" yaml:"claude_org_id,omitempty"`

	// Recording selects which capture points along the pipeline are recorded
	// for requests matched by this rule: a comma-separated set of
	// RecordingPoint values (client_request / upstream_request /
	// upstream_response / final_response). Empty inherits the scenario-level
	// recording_v2 default; a non-empty rule value overrides it (see
	// EffectiveRecording).
	Recording string `json:"recording,omitempty" yaml:"recording,omitempty"`

	// ClaudeCodeVersion selects the Claude Code release the Claude OAuth chain
	// impersonates. Empty follows the default (ClaudeCodeVersionLatest);
	// "2.1.86" keeps the legacy emulation. See .design/claude-code-oauth-compat.md.
	ClaudeCodeVersion string `json:"claude_code_version,omitempty" yaml:"claude_code_version,omitempty"`

	// GrokCLIVersion overrides the CLI compatibility version and matching
	// User-Agent on Grok OAuth requests. Empty uses the client's built-in version.
	GrokCLIVersion string `json:"grok_cli_version,omitempty" yaml:"grok_cli_version,omitempty"`

	// WebTool selects which builtin web tools this rule offers the model on
	// demand — a proxy for web search/fetch, like the Vision Proxy: a
	// comma-separated subset of the supported tools (mcp_web_search /
	// mcp_web_fetch), or "none" (WebToolNone). This flag is the only switch for
	// them: a selection makes those tools available to this rule's requests,
	// gated by readiness; empty inherits the scenario's Web Tool toggle, else
	// none; "none" opts out. See .design/rule-flags.md §4.1.
	WebTool string `json:"web_tool,omitempty" yaml:"web_tool,omitempty"`
}

// MaxOutputTokensCeiling is the largest max_output_tokens value a rule may
// carry. The largest context windows in the catalog are 1M tokens, so an
// output limit above 1,000,000 is a typo, not a real model capability.
const MaxOutputTokensCeiling = 1_000_000

// ValidateMaxOutputTokens rejects an out-of-range rule-level output limit.
// 0 means unset; a positive value must stay within MaxOutputTokensCeiling.
// Non-integer JSON/YAML fails in the decoder before this runs.
func (f RuleFlags) ValidateMaxOutputTokens() error {
	if f.MaxOutputTokens < 0 {
		return fmt.Errorf("max_output_tokens must be > 0 (0 leaves it unset), got %d", f.MaxOutputTokens)
	}
	if f.MaxOutputTokens > MaxOutputTokensCeiling {
		return fmt.Errorf("max_output_tokens must be <= %d, got %d", MaxOutputTokensCeiling, f.MaxOutputTokens)
	}
	return nil
}

// WebToolSelection returns the builtin web tool names selected by the web_tool
// flag, trimmed and de-duplicated, in the configured order. Returns nil when the
// flag is unset, so callers can loop over it directly. An unknown name is kept
// here and rejected by ValidateWebTool at the rule-save choke point.
func (f RuleFlags) WebToolSelection() []string {
	if strings.TrimSpace(f.WebTool) == "" {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	for _, part := range strings.Split(f.WebTool, ",") {
		name := strings.TrimSpace(part)
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}

// SelectsAnyWebTool reports whether the selection names at least one tool
// ("none" names none).
func (f RuleFlags) SelectsAnyWebTool() bool {
	selection := f.WebToolSelection()
	return len(selection) > 0 && !(len(selection) == 1 && selection[0] == WebToolNone)
}

// SelectsWebTool reports whether the web_tool flag names toolName.
func (f RuleFlags) SelectsWebTool(toolName string) bool {
	for _, name := range f.WebToolSelection() {
		if name == toolName {
			return true
		}
	}
	return false
}

// SelectsAdvisor reports whether the resolved flags turn the built-in Advisor
// on: a {provider, model} is set. No UI writes it yet.
func (f RuleFlags) SelectsAdvisor() bool {
	return f.AdvisorService.Configured()
}

// Values of the claude_code_version flag.
const (
	ClaudeCodeVersionDefault = ""        // follows ClaudeCodeVersionLatest
	ClaudeCodeVersionLegacy  = "2.1.86"  // legacy emulation
	ClaudeCodeVersion2_1_347 = "2.1.347" // native client profile
	// ClaudeCodeVersionLatest is the profile Anthropic currently accepts and
	// the one ClaudeCodeVersionDefault resolves to.
	ClaudeCodeVersionLatest = ClaudeCodeVersion2_1_347
)

// ResolveClaudeCodeVersion maps a configured claude_code_version to the
// concrete version to impersonate. Empty and unknown values follow the
// default (latest); only an explicit "2.1.86" selects the legacy emulation.
func ResolveClaudeCodeVersion(v string) string {
	switch v {
	case ClaudeCodeVersionLegacy, ClaudeCodeVersion2_1_347:
		return v
	default:
		return ClaudeCodeVersionLatest
	}
}

// ClaudeCodeVersionEnabled reports whether a resolved version selects a
// native profile (anything but legacy or unset).
func ClaudeCodeVersionEnabled(v string) bool {
	return v == ClaudeCodeVersion2_1_347
}

// IsZero reports whether no flag is set at all. RuleFlags stopped being
// comparable with == once it grew map fields (ExtraHeaders), so zero checks
// go through here.
func (f RuleFlags) IsZero() bool {
	return reflect.DeepEqual(f, RuleFlags{})
}

// VisionProxyService identifies the upstream used to describe images for the
// vision proxy: a provider UUID plus a model name (the system's standard
// two-element service identity).
type VisionProxyService struct {
	Provider string `json:"provider" yaml:"provider"`
	Model    string `json:"model" yaml:"model"`
}

// AdvisorService is the rule flag that selects the built-in Advisor: a provider
// UUID plus the consultation model. It is the only Advisor configuration the
// backend reads; the retired source and its settings are gone.
type AdvisorService struct {
	Provider string `json:"provider,omitempty" yaml:"provider,omitempty"`
	Model    string `json:"model,omitempty" yaml:"model,omitempty"`
}

// Configured reports whether this value names a usable {provider, model}.
func (a *AdvisorService) Configured() bool {
	return a != nil && a.Provider != "" && a.Model != ""
}

// ProfileMeta stores metadata for a scenario profile.
// Profiles allow multiple Rule + ScenarioFlags configurations per base scenario.
// A profile is identified by a short service-generated ID (e.g. "p1", "p2").
type ProfileMeta struct {
	ID         string                   `json:"id" yaml:"id"`                                       // Profile ID (e.g. "p1")
	Name       string                   `json:"name" yaml:"name"`                                   // Human-readable name (unique within base scenario)
	Unified    bool                     `json:"unified" yaml:"unified"`                             // true=unified mode (single model), false=separate mode (individual models, default)
	ClaudeCode *ClaudeCodeProfileConfig `json:"claude_code,omitempty" yaml:"claude_code,omitempty"` // Persistent overrides for generated Claude Code settings.
	// MCPProfile is the MCP profile this Claude Code profile's launches
	// connect to, as an ordinary MCP server; empty means none. Chosen by the
	// user, never inherited.
	MCPProfile string `json:"mcp_profile,omitempty" yaml:"mcp_profile,omitempty"`
}

// ClaudeCodeProfileConfig stores explicit overrides of inherited Claude Code
// settings. Env contains explicit values, UnsetEnv contains keys the profile
// removes, and an empty DefaultMode means inherit.
// Generated settings files remain disposable runtime artifacts.
type ClaudeCodeProfileConfig struct {
	Env         map[string]string `json:"env,omitempty" yaml:"env,omitempty"`
	UnsetEnv    []string          `json:"unset_env,omitempty" yaml:"unset_env,omitempty"`
	DefaultMode string            `json:"default_mode,omitempty" yaml:"default_mode,omitempty"`
}

// ScenarioConfig represents configuration for a specific scenario
type ScenarioConfig struct {
	Scenario   RuleScenario           `json:"scenario" yaml:"scenario"`
	Flags      ScenarioFlags          `json:"flags" yaml:"flags"`                               // Scenario configuration flags
	Extensions map[string]interface{} `json:"extensions,omitempty" yaml:"extensions,omitempty"` // Reserved for future extensions
}

// GetDefaultFlags returns the effective flags for a scenario.
// If no routing mode (Unified/Separate/Smart) is explicitly set, Unified
// defaults to true so callers that depend on exactly one mode being active
// always see a consistent value. All other flags are returned as stored.
func (sc *ScenarioConfig) GetDefaultFlags() ScenarioFlags {
	if sc.Flags.Unified || sc.Flags.Separate {
		return sc.Flags
	}
	result := sc.Flags
	result.Unified = true
	return result
}

func (sc *ScenarioConfig) IsRecordingEnable() bool {
	if sc == nil {
		return false
	}
	return sc.Flags.RecordingV2.Enabled()
}

// AuthType represents the authentication type for a provider
// Type alias for backward compatibility with common/provider
type AuthType = ai.AuthType

// AuthType constants - re-exported for backward compatibility
const (
	AuthTypeAPIKey    = ai.AuthTypeAPIKey
	AuthTypeOAuth     = ai.AuthTypeOAuth
	AuthTypeVirtual   = ai.AuthTypeVirtual
	AuthTypeAWSSigV4  = ai.AuthTypeAWSSigV4
	AuthTypeAzureKey  = ai.AuthTypeAzureKey
	AuthTypeGCPVertex = ai.AuthTypeGCPVertex
)

// ProviderSource constants - re-exported for backward compatibility
type ProviderSource = ai.ProviderSource

const (
	ProviderSourceUser    = ai.ProviderSourceUser
	ProviderSourceBuiltin = ai.ProviderSourceBuiltin
)

// OAuthDetail contains OAuth-specific authentication information
// Type alias for backward compatibility with common/provider
type OAuthDetail = ai.OAuthDetail

// VModelDetail contains virtual-model provider configuration
// Type alias for backward compatibility with common/provider
type VModelDetail = ai.VModelDetail

// CredentialBundle holds multi-field credentials for non-bearer auth types
// Type alias for backward compatibility with common/provider
type CredentialBundle = ai.CredentialBundle

// MCPMode defines MCP runtime mode
type MCPMode string

const (
	MCPModeServertool MCPMode = "servertool" // servertool mode: tingly-box connects to external MCP servers and injects tools into AI requests
	MCPModeClienttool MCPMode = "clienttool" // clienttool mode (default): external clients connect to tingly-box
)

// MCPConnectionType defines connection type
type MCPConnectionType string

const (
	MCPConnectionTypeSTDIO MCPConnectionType = "stdio"
	MCPConnectionTypeHTTP  MCPConnectionType = "http"
	MCPConnectionTypeSSE   MCPConnectionType = "sse"
)

// MCPAuthType defines authentication type
type MCPAuthType string

const (
	MCPAuthTypeNone   MCPAuthType = "none"
	MCPAuthTypeHeader MCPAuthType = "headers"
	MCPAuthTypeOAuth  MCPAuthType = "oauth"
)

type ToolVisibility = coretool.ToolVisibility

const (
	ToolVisibilityClient = coretool.ToolVisibilityClient
	ToolVisibilityServer = coretool.ToolVisibilityServer
)

type ToolImplementation string

const (
	ToolImplementationMCP     ToolImplementation = "mcp"
	ToolImplementationVirtual ToolImplementation = "virtual"
)

type ToolProvider string

const (
	ToolProviderBuiltin ToolProvider = "builtin"
	ToolProviderCustom  ToolProvider = "custom"
)

type ToolDescriptor struct {
	Name           string             `json:"name"`
	SourceID       string             `json:"source_id"`
	Visibility     ToolVisibility     `json:"visibility"`
	Implementation ToolImplementation `json:"implementation"`
	Provider       ToolProvider       `json:"provider"`
	Description    string             `json:"description,omitempty"`
}

// MCPClientState defines client connection state
type MCPClientState string

const (
	MCPClientStateConnected    MCPClientState = "connected"
	MCPClientStateConnecting   MCPClientState = "connecting"
	MCPClientStateDisconnected MCPClientState = "disconnected"
	MCPClientStateError        MCPClientState = "error"
)

// MCPRuntimeConfig contains global MCP runtime configuration.
type MCPRuntimeConfig struct {
	Mode                  MCPMode           `json:"mode,omitempty"` // deprecated: kept only for backward compatibility
	Sources               []MCPSourceConfig `json:"sources,omitempty"`
	Profiles              []MCPProfile      `json:"profiles,omitempty"`
	RequestTimeout        int               `json:"request_timeout,omitempty"`          // seconds, default: 30
	StripDisabledMCPTools bool              `json:"strip_disabled_mcp_tools,omitempty"` // dangerous: strip disabled MCP declarations/tool_calls

	// DefaultEndpointEnabled keeps the "/api/v1/mcp/default" endpoint switch
	// that used to live on the retired Default profile. nil/true = on.
	DefaultEndpointEnabled *bool `json:"default_endpoint_enabled,omitempty"`

	// DefaultRetirementConflicts lists tools that were switched off in the
	// retired Default profile but are still enabled in a custom profile. They
	// were kept globally available so no custom profile silently loses a tool;
	// the UI shows a one-time notice and clears this list when acknowledged.
	DefaultRetirementConflicts []string `json:"default_retirement_conflicts,omitempty"`
}

// MCPSourceConfig defines one MCP source connection.
type MCPSourceConfig struct {
	Origin       string                   `json:"origin,omitempty"`     // builtin or external; omitted preserves legacy detection
	ID           string                   `json:"id,omitempty"`         // unique source id for normalized tool names
	Name         string                   `json:"name,omitempty"`       // client name (unique, no spaces/hyphens)
	Enabled      *bool                    `json:"enabled,omitempty"`    // nil means enabled (backward-compatible default)
	Transport    string                   `json:"transport,omitempty"`  // "http", "stdio", or "sse"
	Endpoint     string                   `json:"endpoint,omitempty"`   // endpoint URL for HTTP/SSE transport
	Headers      map[string]string        `json:"headers,omitempty"`    // static headers for MCP calls
	Tools        []string                 `json:"tools,omitempty"`      // allow list, empty means all
	Command      string                   `json:"command,omitempty"`    // command for stdio transport
	Args         []string                 `json:"args,omitempty"`       // args for stdio command
	Cwd          string                   `json:"cwd,omitempty"`        // working directory for stdio command
	Env          map[string]string        `json:"env,omitempty"`        // extra env vars for stdio command
	ProxyURL     string                   `json:"proxy_url,omitempty"`  // HTTP proxy URL for outgoing requests
	Visibility   ToolVisibility           `json:"visibility,omitempty"` // "client" or "server"
	Usage        *MCPToolUsage            `json:"usage,omitempty"`      // independent client and gateway exposure
	ToolPolicies map[string]MCPToolPolicy `json:"tool_policies,omitempty"`
	Preset       string                   `json:"preset,omitempty"` // "github": fixed curated subset of the official GitHub MCP server

	// Local mode specific fields
	ConnectionType      MCPConnectionType `json:"connection_type,omitempty"`       // stdio/http/sse
	AuthType            MCPAuthType       `json:"auth_type,omitempty"`             // headers/oauth
	AllowedExtraHeaders []string          `json:"allowed_extra_headers,omitempty"` // allowed request headers to forward
	StdioConfig         *MCPStdioConfig   `json:"stdio_config,omitempty"`
	OAuthConfig         *MCPOAuthConfig   `json:"oauth_config,omitempty"`
	ToolsToExecute      []string          `json:"tools_to_execute,omitempty"`      // available tools
	ToolsAutoExec       []string          `json:"tools_to_auto_execute,omitempty"` // auto-execute tools (agent mode)
	IsPingAvailable     *bool             `json:"is_ping_available,omitempty"`     // health check method
	AutoRegistered      bool              `json:"auto_registered,omitempty"`       // true if auto-registered on first connect
}

// AdvisorConfig configures the in-process advisor tool source.
type AdvisorConfig struct {
	// ProviderUUID references a configured provider by UUID.
	ProviderUUID string `json:"provider_uuid,omitempty" yaml:"provider_uuid,omitempty"`
	Model        string `json:"model,omitempty" yaml:"model,omitempty"`

	// ProviderResolver is a function that resolves a provider by UUID at call time.
	// It is not persisted to JSON/YAML and must be set by the server before use.
	ProviderResolver func(string) (*Provider, error) `json:"-" yaml:"-"`

	MaxUsesPerRequest int `json:"max_uses_per_request,omitempty" yaml:"max_uses_per_request,omitempty"`
	// The max token output by adviser. Too much explodes worker's context. 4k is enough for pure suggestions.
	MaxTokens int `json:"max_tokens,omitempty" yaml:"max_tokens,omitempty"`
	// TimeoutSeconds overrides the default 60s per-call timeout. Set higher for slow/large models.
	TimeoutSeconds int `json:"timeout_seconds,omitempty" yaml:"timeout_seconds,omitempty"`
}

// MCPStdioConfig STDIO connection configuration
type MCPStdioConfig struct {
	Command string   `json:"command"`        // execution command
	Args    []string `json:"args,omitempty"` // command arguments
	Env     []string `json:"env,omitempty"`  // inherited environment variables
	Cwd     string   `json:"cwd,omitempty"`  // working directory
}

// MCPOAuthConfig OAuth 2.0 configuration
type MCPOAuthConfig struct {
	ClientID     string   `json:"client_id"`
	ClientSecret string   `json:"client_secret,omitempty"`
	AuthorizeURL string   `json:"authorize_url"`
	TokenURL     string   `json:"token_url"`
	Scopes       []string `json:"scopes,omitempty"`
}

// MCPTool represents an MCP tool definition
type MCPTool struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// MCPClient represents a registered MCP client
type MCPClient struct {
	ID     string          `json:"id"`
	Config MCPSourceConfig `json:"config"`
	Tools  []MCPTool       `json:"tools"`
	State  MCPClientState  `json:"state"`
}

// ApplyMCPRuntimeDefaults applies default values to MCP runtime config.
func ApplyMCPRuntimeDefaults(config *MCPRuntimeConfig) {
	if config == nil {
		return
	}
	if config.RequestTimeout == 0 {
		config.RequestTimeout = 30
	}
	for i := range config.Sources {
		if config.Sources[i].Enabled == nil {
			config.Sources[i].Enabled = BoolPtr(true)
		}
		if config.Sources[i].Visibility == "" {
			config.Sources[i].Visibility = ToolVisibilityClient
		}
	}
}

// BoolPtr returns a pointer to the given bool.
func BoolPtr(v bool) *bool {
	return &v
}

// IsMCPSourceEnabled returns whether a source is enabled.
// Nil means enabled for backward compatibility with existing configs.
func IsMCPSourceEnabled(source MCPSourceConfig) bool {
	return source.Enabled == nil || *source.Enabled
}

// Provider represents an AI model api key and provider configuration
// Type alias for backward compatibility with common/provider
type Provider = ai.Provider

// Rule represents a request/response configuration with load balancing support
type Rule struct {
	UUID          string                 `json:"uuid"`
	Scenario      RuleScenario           `json:"scenario,required" yaml:"scenario"` // openai, anthropic, claude_code; defaults to openai
	RequestModel  string                 `json:"request_model" yaml:"request_model"`
	ResponseModel string                 `json:"response_model" yaml:"response_model"`
	Description   string                 `json:"description"`
	Services      []*loadbalance.Service `json:"services" yaml:"services"`
	// Per-rule feature flags (e.g. cursor_compat / cursor_compat_auto).
	Flags RuleFlags `json:"flags,omitempty" yaml:"flags,omitempty"`
	// Unified Tactic Configuration
	LBTactic Tactic `json:"lb_tactic" yaml:"lb_tactic"`
	Active   bool   `json:"active" yaml:"active"`
	// Smart Routing Configuration
	SmartEnabled bool                        `json:"smart_enabled" yaml:"smart_enabled"`
	SmartRouting []smartrouting.SmartRouting `json:"smart_routing,omitempty" yaml:"smart_routing,omitempty"`
}

// Overflow policies for Rule.Flags.LimitOverflow.
const (
	LimitOverflowQueue  = "queue"
	LimitOverflowReject = "reject"
	LimitOverflowIgnore = "ignore"

	// DefaultLimitQueueTimeout is the queue wait when the flag is unset.
	DefaultLimitQueueTimeout = 15 * time.Second
)

// LimitOverflowPolicy returns the effective overflow policy (default queue).
func (r *Rule) LimitOverflowPolicy() string {
	switch r.Flags.LimitOverflow {
	case LimitOverflowReject, LimitOverflowIgnore:
		return r.Flags.LimitOverflow
	default:
		return LimitOverflowQueue
	}
}

// LimitQueueWait returns the effective maximum queue wait.
func (r *Rule) LimitQueueWait() time.Duration {
	if r.Flags.LimitQueueTimeout > 0 {
		return time.Duration(r.Flags.LimitQueueTimeout) * time.Second
	}
	return DefaultLimitQueueTimeout
}

// AffinityEnabled reports whether session affinity should be applied for this
// rule. Affinity is a load-balancing concern, independent of smart routing.
func (r *Rule) AffinityEnabled() bool {
	return r.Flags.SessionAffinity > 0
}

// AffinityTTL returns the rule's configured session-affinity TTL.
func (r *Rule) AffinityTTL() time.Duration {
	if r.Flags.SessionAffinity > 0 {
		return time.Duration(r.Flags.SessionAffinity) * time.Second
	}
	return 0
}

// ToJSON implementation
func (r *Rule) ToJSON() interface{} {
	// Ensure Services is populated
	services := r.GetServices()

	// Create the JSON representation
	jsonRule := map[string]interface{}{
		"uuid":           r.UUID,
		"scenario":       r.GetScenario(),
		"request_model":  r.RequestModel,
		"response_model": r.ResponseModel,
		"description":    r.Description,
		"services":       services,
		"lb_tactic":      r.LBTactic,
		"active":         r.Active,
		"smart_enabled":  r.SmartEnabled,
		"smart_routing":  r.SmartRouting,
	}

	return jsonRule
}

// GetServices returns the services to use for this rule
func (r *Rule) GetServices() []*loadbalance.Service {
	if r.Services == nil {
		r.Services = []*loadbalance.Service{}
	}
	return r.Services
}

// GetScenario returns the scenario, defaulting to openai if empty
func (r *Rule) GetScenario() RuleScenario {
	return r.Scenario
}

// GetDefaultProvider returns the provider from the currently selected service using load balancing tactic
func (r *Rule) GetDefaultProvider() string {
	service := r.GetCurrentService()
	if service != nil {
		return service.Provider
	}
	return ""
}

// GetDefaultModel returns the model from the currently selected service using load balancing tactic
func (r *Rule) GetDefaultModel() string {
	service := r.GetCurrentService()
	if service != nil {
		return service.Model
	}
	return ""
}

// GetActiveServices returns all active services with initialized stats
func (r *Rule) GetActiveServices() []*loadbalance.Service {
	var activeServices []*loadbalance.Service
	for i := range r.Services {
		if r.Services[i].Active {
			r.Services[i].InitializeStats()
			activeServices = append(activeServices, r.Services[i])
		}
	}
	return activeServices
}

// GetTacticType returns the load balancing tactic type
func (r *Rule) GetTacticType() loadbalance.TacticType {
	if r.LBTactic.Type != 0 {
		return r.LBTactic.Type
	}
	// Default to random
	return loadbalance.TacticRandom
}

// GetUUID returns the rule UUID
func (r *Rule) GetUUID() string {
	return r.UUID
}

// GetCurrentService returns the rule's default service: the first active one.
// (The per-rule CurrentServiceID pointer this used to consult was removed —
// it was never advanced at runtime, so "first active" was always the
// effective behavior.)
func (r *Rule) GetCurrentService() *loadbalance.Service {
	activeServices := r.GetActiveServices()
	if len(activeServices) == 0 {
		return nil
	}
	return activeServices[0]
}
