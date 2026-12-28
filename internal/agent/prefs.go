package agent

import (
	"encoding/json"
	"maps"
	"reflect"
	"strings"
)

const DefaultClaudeCodeDefaultMode = "auto"

// DefaultClaudeCodeShowThinkingSummaries mirrors Claude Code's own built-in
// default for the top-level showThinkingSummaries setting.
const DefaultClaudeCodeShowThinkingSummaries = true

// DefaultClaudeCodeCoAuthoredBy is Tingly's default for crediting Claude in
// commits and PRs. Unlike Claude Code's own default (on), tb leaves the
// Co-Authored-By trailer out unless the user turns it on.
const DefaultClaudeCodeCoAuthoredBy = false

var validClaudeCodeDefaultModes = map[string]struct{}{
	"acceptEdits":       {},
	"bypassPermissions": {},
	"default":           {},
	"delegate":          {},
	"dontAsk":           {},
	"manual":            {},
	"plan":              {},
	"auto":              {},
}

// NormalizeClaudeCodeDefaultMode applies the Tingly default for an empty value
// and rejects values Claude Code does not recognize.
func NormalizeClaudeCodeDefaultMode(mode string) (string, bool) {
	if mode == "" {
		return DefaultClaudeCodeDefaultMode, true
	}
	_, ok := validClaudeCodeDefaultModes[mode]
	return mode, ok
}

// NormalizeClaudeCodeShowThinkingSummaries applies the Tingly default when the
// setting has never been written (nil), and passes an explicit value through
// unchanged.
func NormalizeClaudeCodeShowThinkingSummaries(v *bool) bool {
	if v == nil {
		return DefaultClaudeCodeShowThinkingSummaries
	}
	return *v
}

// NormalizeClaudeCodeCoAuthoredBy applies the Tingly default (off) when the
// settings file has never said, and passes an explicit value through.
func NormalizeClaudeCodeCoAuthoredBy(v *bool) bool {
	if v == nil {
		return DefaultClaudeCodeCoAuthoredBy
	}
	return *v
}

// EnvClaudeCodeAutoModeServer asks Claude Code to have the server review
// auto-mode actions inside its own model requests. tb's gateway can't pass
// that review through (see .design/claude-code.md), so "0" is the default:
// classifier calls then go through the gateway like any other request and the
// "session isn't eligible" notice stays away. The user's choice (the
// ClaudeCodePrefs field, Extra, a profile) wins; "1" turns the review back on.
//
// EXPIRY: the local classifier stops working on 2027-02-16 18:00 UTC, when
// Claude Code ignores CLAUDE_CODE_AUTO_MODE_SERVER=0 and always asks the
// server. CLAUDE_CODE_AUTO_MODE_MODEL (Claude Code >= 2.1.302) picks the
// model of that local classifier; tb sets it by default to the request model
// of the "classifier" slot, which follows the default rule unless the user
// gave it routing of its own. Both become dead after that date.
const (
	EnvClaudeCodeAutoModeModel      = "CLAUDE_CODE_AUTO_MODE_MODEL"
	EnvClaudeCodeAutoModeServer     = "CLAUDE_CODE_AUTO_MODE_SERVER"
	DefaultClaudeCodeAutoModeServer = "0"
)

// withAutoModeServerDefault adds the auto-mode server default to env unless
// env already carries the variable.
func withAutoModeServerDefault(env map[string]string) {
	if _, ok := env[EnvClaudeCodeAutoModeServer]; !ok {
		env[EnvClaudeCodeAutoModeServer] = DefaultClaudeCodeAutoModeServer
	}
}

// ClaudeCodePrefs is the user-tunable surface of Claude Code's env config.
// JSON tags map 1:1 to the env var names Claude Code reads, so marshaling
// produces exactly what should go under "env" in ~/.claude/settings.json.
// Empty fields are omitted — meaning "don't write this env, let Claude Code
// fall back to its own default".
type ClaudeCodePrefs struct {
	// Model routing
	AnthropicModel              string `json:"ANTHROPIC_MODEL,omitempty"`
	AnthropicDefaultHaikuModel  string `json:"ANTHROPIC_DEFAULT_HAIKU_MODEL,omitempty"`
	AnthropicDefaultSonnetModel string `json:"ANTHROPIC_DEFAULT_SONNET_MODEL,omitempty"`
	AnthropicDefaultOpusModel   string `json:"ANTHROPIC_DEFAULT_OPUS_MODEL,omitempty"`
	AnthropicDefaultFableModel  string `json:"ANTHROPIC_DEFAULT_FABLE_MODEL,omitempty"`
	ClaudeCodeSubagentModel     string `json:"CLAUDE_CODE_SUBAGENT_MODEL,omitempty"`
	// The model auto mode's local classifier calls (see EnvClaudeCodeAutoModeModel).
	ClaudeCodeAutoModeModel string `json:"CLAUDE_CODE_AUTO_MODE_MODEL,omitempty"`

	// Limits — kept as strings so empty = omit (avoids the "0 means unset"
	// ambiguity that a *int would force callers to deal with).
	APITimeoutMs              string `json:"API_TIMEOUT_MS,omitempty"`
	ClaudeCodeMaxOutputTokens string `json:"CLAUDE_CODE_MAX_OUTPUT_TOKENS,omitempty"`
	MaxThinkingTokens         string `json:"MAX_THINKING_TOKENS,omitempty"`
	BashDefaultTimeoutMs      string `json:"BASH_DEFAULT_TIMEOUT_MS,omitempty"`
	BashMaxTimeoutMs          string `json:"BASH_MAX_TIMEOUT_MS,omitempty"`
	McpTimeout                string `json:"MCP_TIMEOUT,omitempty"`
	McpToolTimeout            string `json:"MCP_TOOL_TIMEOUT,omitempty"`
	MaxMcpOutputTokens        string `json:"MAX_MCP_OUTPUT_TOKENS,omitempty"`

	// Subagent concurrency — how many subagents Claude Code runs at once and
	// how it handles long-running or stalled background work. Names verified
	// against the Claude Code 2.1.289 binary.
	ClaudeCodeMaxConcurrentSubagents  string `json:"CLAUDE_CODE_MAX_CONCURRENT_SUBAGENTS,omitempty"`
	ClaudeCodeAutoBackgroundTimeoutMs string `json:"CLAUDE_CODE_AUTO_BACKGROUND_TIMEOUT_MS,omitempty"`
	ClaudeAutoBackgroundTasks         string `json:"CLAUDE_AUTO_BACKGROUND_TASKS,omitempty"`
	ClaudeAsyncAgentStallTimeoutMs    string `json:"CLAUDE_ASYNC_AGENT_STALL_TIMEOUT_MS,omitempty"`

	// Auto-compact settings — control context window compaction
	ClaudeCodeAutoCompactWindow  string `json:"CLAUDE_CODE_AUTO_COMPACT_WINDOW,omitempty"`
	ClaudeAutocompactPctOverride string `json:"CLAUDE_AUTOCOMPACT_PCT_OVERRIDE,omitempty"`

	// Privacy / behavior switches — "1" to enable, "" to omit.
	DisableTelemetry                     string `json:"DISABLE_TELEMETRY,omitempty"`
	DisableErrorReporting                string `json:"DISABLE_ERROR_REPORTING,omitempty"`
	ClaudeCodeDisableNonessentialTraffic string `json:"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC,omitempty"`
	DisableAutoupdater                   string `json:"DISABLE_AUTOUPDATER,omitempty"`
	UseBuiltinRipgrep                    string `json:"USE_BUILTIN_RIPGREP,omitempty"`

	// Auto mode's server-side classifier review — "1" to ask the server,
	// "0" (tb's default, see EnvClaudeCodeAutoModeServer) to keep it off.
	// Empty is filled with the default by ToEnv, not omitted.
	ClaudeCodeAutoModeServer string `json:"CLAUDE_CODE_AUTO_MODE_SERVER,omitempty"`
	// Network proxy. Backend accepts these; the current UI does not surface
	// them (too niche for the form, and they overlap with system-level proxy
	// settings managed elsewhere). Wire them up if/when a user asks.
	HTTPProxy  string `json:"HTTP_PROXY,omitempty"`
	HTTPSProxy string `json:"HTTPS_PROXY,omitempty"`
	NoProxy    string `json:"NO_PROXY,omitempty"`

	// Extra is an escape hatch for env vars not modeled above. Merged in
	// after marshaling; values here override the typed fields if keys collide.
	Extra map[string]string `json:"-"`
}

// Values returns only the typed, user-tunable env values. Unlike ToEnv it does
// not inject server-owned connection values.
func (p ClaudeCodePrefs) Values() (map[string]string, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	if err := json.Unmarshal(b, &values); err != nil {
		return nil, err
	}
	maps.Copy(values, p.Extra)
	return values, nil
}

// ClaudeCodeManagedEnvKeys are the settings.json env keys an apply owns: every
// typed preference (an empty one is removed, so clearing a field in the form
// clears it in the file) and the server-owned connection values. Any other
// key in the user's env is theirs and survives an apply.
func ClaudeCodeManagedEnvKeys() []string {
	keys := []string{"ANTHROPIC_BASE_URL", "ANTHROPIC_AUTH_TOKEN", "TINGLY_API_URL"}
	t := reflect.TypeFor[ClaudeCodePrefs]()
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name != "" && name != "-" {
			keys = append(keys, name)
		}
	}
	return keys
}

// ClaudeCodePrefsFromEnv selects the typed preference keys from an env map.
// Unknown and server-owned keys are ignored.
func ClaudeCodePrefsFromEnv(env map[string]string) (ClaudeCodePrefs, error) {
	env = upgradeLegacyCCEnv(env)
	b, err := json.Marshal(env)
	if err != nil {
		return ClaudeCodePrefs{}, err
	}
	var prefs ClaudeCodePrefs
	if err := json.Unmarshal(b, &prefs); err != nil {
		return ClaudeCodePrefs{}, err
	}
	return prefs, nil
}

// ToEnv materializes prefs into an env map ready to be written under "env"
// in settings.json. baseURL and apiKey are sourced from the server context
// (not from prefs) and are always injected.
func (p ClaudeCodePrefs) ToEnv(baseURL, apiKey string) (map[string]string, error) {
	env, err := p.Values()
	if err != nil {
		return nil, err
	}
	ApplyConnectionEnv(env, baseURL, apiKey)
	withAutoModeServerDefault(env)
	return env, nil
}

// ApplyConnectionEnv sets the server-owned connection values on an already
// resolved env map, in place: the gateway base URL and model token (the
// claude_code scenario), and the loopback hosts added to NO_PROXY. It is the
// one place a Claude Code launch env gets its routing, shared by the typed
// preference path (ToEnv), the connection-default launch and the profile
// resolver, so the same rules apply however the env was assembled.
func ApplyConnectionEnv(env map[string]string, baseURL, apiKey string) {
	env["ANTHROPIC_BASE_URL"] = strings.TrimRight(baseURL, "/") + "/tingly/claude_code"
	env["ANTHROPIC_AUTH_TOKEN"] = apiKey

	// If ANTHROPIC_BASE_URL points at localhost the user's system proxy must not
	// intercept those calls — a proxy cannot reach loopback and will 502 every
	// request. Append localhost/127.0.0.1 to NO_PROXY (preserving any existing
	// entries the user may have set via the Extra or typed field).
	env["NO_PROXY"] = appendNoProxy(env["NO_PROXY"], "localhost", "127.0.0.1", "::1")
}

// appendNoProxy adds hosts to a NO_PROXY value, skipping duplicates.
func appendNoProxy(current string, hosts ...string) string {
	existing := make(map[string]bool)
	if current != "" {
		for h := range strings.SplitSeq(current, ",") {
			existing[strings.TrimSpace(h)] = true
		}
	}
	for _, h := range hosts {
		if !existing[h] {
			if current != "" {
				current += ","
			}
			current += h
			existing[h] = true
		}
	}
	return current
}

// DefaultClaudeCodePrefs returns tb's canonical defaults: every model slot on the
// default rule. Used by the CLI harness directly and as the seed value for the
// GUI quick-config form when no user customization exists yet.
func DefaultClaudeCodePrefs() ClaudeCodePrefs {
	p := ClaudeCodePrefs{
		APITimeoutMs:                         "3000000",
		ClaudeCodeMaxOutputTokens:            "32000",
		ClaudeCodeAutoCompactWindow:          "200000",
		ClaudeAutocompactPctOverride:         "80",
		DisableTelemetry:                     "1",
		DisableErrorReporting:                "1",
		ClaudeCodeDisableNonessentialTraffic: "1",
	}
	p.AnthropicModel = "cc"
	p.AnthropicDefaultHaikuModel = "cc"
	p.AnthropicDefaultSonnetModel = "cc"
	p.AnthropicDefaultOpusModel = "cc"
	p.AnthropicDefaultFableModel = "cc"
	p.ClaudeCodeSubagentModel = "cc"
	p.ClaudeCodeAutoModeModel = "cc"
	p.ClaudeCodeAutoModeServer = DefaultClaudeCodeAutoModeServer
	return p
}

// legacyCCEnvKeys maps env names earlier versions wrote but Claude Code never
// read to the variable that actually does the job. CLAUDE_CODE_MAX_ACTIVE_TASKS
// capped subagent concurrency; its real name is CLAUDE_CODE_MAX_CONCURRENT_SUBAGENTS.
var legacyCCEnvKeys = map[string]string{
	"CLAUDE_CODE_MAX_ACTIVE_TASKS": "CLAUDE_CODE_MAX_CONCURRENT_SUBAGENTS",
}

// deadCCEnvKeys were written by earlier versions but have no counterpart in
// Claude Code, so they never took effect and are dropped rather than carried.
var deadCCEnvKeys = []string{"CLAUDE_CODE_MAX_LONG_RUNNING_TASK_TIME_MS"}

// upgradeLegacyCCEnv returns env with a stored legacy value moved onto the
// real variable (an explicit value there wins) and the dead keys dropped. The
// input is never modified; it is returned as is, without a copy, when it holds
// no legacy key (the common case).
func upgradeLegacyCCEnv(env map[string]string) map[string]string {
	legacy := false
	for old := range legacyCCEnvKeys {
		if _, ok := env[old]; ok {
			legacy = true
		}
	}
	for _, key := range deadCCEnvKeys {
		if _, ok := env[key]; ok {
			legacy = true
		}
	}
	if !legacy {
		return env
	}
	out := maps.Clone(env)
	for old, current := range legacyCCEnvKeys {
		v, ok := out[old]
		if !ok {
			continue
		}
		if _, has := out[current]; !has {
			out[current] = v
		}
		delete(out, old)
	}
	for _, key := range deadCCEnvKeys {
		delete(out, key)
	}
	return out
}
