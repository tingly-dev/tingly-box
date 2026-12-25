package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	tomlpkg "github.com/pelletier/go-toml/v2"

	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/protocol/thinking"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// Codex config/auth application: render and merge the tingly-managed
// sections of Codex's config.toml, model catalog, and auth.json.

// codexGatewayProviderName is the tingly-box provider key written into
// config.toml's [model_providers] table by mergeCodexConfig and removed by
// ClearCodexGatewayConfig.
const codexGatewayProviderName = "tingly-box"

// codexGatewayTopLevelKeys are the top-level config.toml keys owned by
// tingly-box. Both mergeCodexConfig (writer) and ClearCodexGatewayConfig
// (eraser) reference this list so the two functions stay in sync.
var codexGatewayTopLevelKeys = []string{"model", "model_provider", "model_catalog_json"}

// codexModelCatalogFile is the basename of the tingly-managed Codex model
// catalog file written next to config.toml. config.toml's `model_catalog_json`
// is pointed at the absolute path of this file so `/model` can enumerate
// tingly-served models.
const codexModelCatalogFile = "tingly-model-catalog.json"

const codexModelCatalogSchema = "https://raw.githubusercontent.com/tingly-dev/tingly-box/main/internal/config/codex-model-catalog.schema.json"

// CodexPrefs is the typed, user-tunable surface of Codex's config.toml.
// JSON tags map 1:1 to the config.toml keys, so the frontend round-trips the
// same field names. Values are kept as strings so empty = omit (let Codex use
// its own default), avoiding the "0/false means unset" ambiguity.
//
// The struct itself is the whitelist: only these keys can ever be set from a
// request, so prefs can never clobber tingly-managed fields (model,
// model_provider, model_catalog_json, model_providers.*) or inject arbitrary
// TOML. Scope is deliberately limited to model/reasoning knobs (not
// approval_policy / sandbox_mode safety toggles).
type CodexPrefs struct {
	ModelReasoningEffort  string `json:"model_reasoning_effort,omitempty"`
	ModelReasoningSummary string `json:"model_reasoning_summary,omitempty"`
	ModelVerbosity        string `json:"model_verbosity,omitempty"`

	// Catalog-only tunables: they are not config.toml keys (toConfig skips
	// them) but shape the generated tingly-model-catalog.json. The percent
	// fields are decimal strings ("" or out of range = built-in default);
	// SupportsReasoningSummaries is "true" or "" and sets each catalog entry's
	// supports_reasoning_summaries (Codex's config.toml no longer has a
	// model_supports_reasoning_summaries key).
	SupportsReasoningSummaries    string `json:"supports_reasoning_summaries,omitempty"`
	EffectiveContextWindowPercent string `json:"effective_context_window_percent,omitempty"`
	AutoCompactPercent            string `json:"auto_compact_percent,omitempty"`

	// ModelAutoCompactPercent carries per-model overrides of AutoCompactPercent
	// (catalog slug -> percent), filled by the server from the rules'
	// codex_compact_percent flag. Never read from a request.
	ModelAutoCompactPercent map[string]int `json:"-"`
	// ModelThinkingLevels carries each model's thinking level set (catalog
	// slug -> levels), filled by the server from the rules
	// (BuildThinkingLevelsFromRules). Models absent keep the default presets.
	// json:"-" so a request can never set it.
	ModelThinkingLevels map[string][]string `json:"-"`
}

// codexLegacySupportsSummariesKey is the config.toml key older versions wrote;
// removed from Codex's config schema, now expressed per catalog entry.
const codexLegacySupportsSummariesKey = "model_supports_reasoning_summaries"

// Bounds for the catalog headroom percentages. Below the floor a session would
// compact almost immediately; above 100 is meaningless.
const (
	codexMinContextPercent = 50
	codexMaxContextPercent = 100
)

// contextHeadroom resolves the effective-window and auto-compact percentages,
// falling back to the defaults for empty or out-of-range input. Compaction is
// clamped to the effective window so it always fires before the usable window
// is exhausted.
func (p *CodexPrefs) contextHeadroom() (effective, compact int) {
	effective, compact = codexEffectiveContextWindowPercent, codexDefaultAutoCompactTokenLimitPct
	if p != nil {
		effective = codexParsePercent(p.EffectiveContextWindowPercent, effective)
		compact = codexParsePercent(p.AutoCompactPercent, compact)
	}
	return effective, min(compact, effective)
}

// modelCompactPercent resolves one model's auto-compact percentage: the
// rule-level override when it is in range, else the shared default. The result
// never exceeds the usable window (effective).
func (p *CodexPrefs) modelCompactPercent(model string, effective, fallback int) int {
	pct := fallback
	if p != nil {
		if v, ok := p.ModelAutoCompactPercent[model]; ok && v >= codexMinContextPercent && v <= codexMaxContextPercent {
			pct = v
		}
	}
	return min(pct, effective)
}

func codexParsePercent(raw string, fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < codexMinContextPercent || n > codexMaxContextPercent {
		return fallback
	}
	return n
}

// codexEnumValues lists the valid values for each enum-typed CodexPrefs field.
// Values outside the set are dropped during conversion (forward-compatible,
// injection-safe).
var codexEnumValues = map[string][]string{
	"model_reasoning_effort":  {"none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra"},
	"model_reasoning_summary": {"auto", "concise", "detailed", "none"},
	"model_verbosity":         {"low", "medium", "high"},
}

// DefaultCodexPrefs returns the defaults for the CLI path and no-prefs fallback.
// The default leaves provider-specific summary and verbosity settings unset.
func DefaultCodexPrefs() *CodexPrefs {
	// Default reasoning effort to "medium" rather than leaving it unset — a
	// concrete, sensible default beats deferring to Codex's built-in default.
	return &CodexPrefs{ModelReasoningEffort: "medium"}
}

// toConfig returns only validated TOML preferences for the top-level merge and profiles.
func (p *CodexPrefs) toConfig() map[string]string {
	out := map[string]string{}
	if p == nil {
		return out
	}
	setEnum := func(key, val string) {
		if v, ok := codexEnumValue(key, val); ok {
			out[key] = v
		}
	}
	setEnum("model_reasoning_effort", p.ModelReasoningEffort)
	setEnum("model_reasoning_summary", p.ModelReasoningSummary)
	setEnum("model_verbosity", p.ModelVerbosity)
	return out
}

// codexEnumValue validates a value against the allowed set for an enum-typed
// CodexPrefs key (see codexEnumValues). It returns the trimmed value and true
// when it is a member, or ""/false otherwise (empty input also yields false).
// Shared by toConfig (write) and CodexPrefsFromConfig (read) so the two stay
// in lockstep — there is one definition of "what is a valid enum value".
func codexEnumValue(key, val string) (string, bool) {
	val = strings.TrimSpace(val)
	if val == "" {
		return "", false
	}
	if slices.Contains(codexEnumValues[key], val) {
		return val, true
	}
	return "", false
}

// CodexPrefsFromConfig is the inverse of (*CodexPrefs).toConfig: it extracts
// the typed, whitelisted CodexPrefs keys from a parsed config.toml top-level
// map. Only the three validated enum keys are read. Keys outside the
// whitelist are ignored — a hand-edited config.toml can never smuggle extra
// fields into the prefs surface.
func CodexPrefsFromConfig(cfg map[string]interface{}) *CodexPrefs {
	prefs := &CodexPrefs{}
	// Enum-typed keys: validate against codexEnumValues (shared with toConfig)
	// so an out-of-set value is dropped rather than surfaced in the form.
	if v, ok := cfg["model_reasoning_effort"].(string); ok {
		if val, ok := codexEnumValue("model_reasoning_effort", v); ok {
			prefs.ModelReasoningEffort = val
		}
	}
	if v, ok := cfg["model_reasoning_summary"].(string); ok {
		if val, ok := codexEnumValue("model_reasoning_summary", v); ok {
			prefs.ModelReasoningSummary = val
		}
	}
	if v, ok := cfg["model_verbosity"].(string); ok {
		if val, ok := codexEnumValue("model_verbosity", v); ok {
			prefs.ModelVerbosity = val
		}
	}
	// Legacy: older tingly-box versions wrote model_supports_reasoning_summaries
	// to config.toml (the key is no longer in Codex's schema). Read it so an
	// existing opt-in survives the move to the catalog; the next apply drops it.
	// true -> "true"; anything else leaves it unset. Accept both a native TOML
	// bool and the string form (older files / hand-edits).
	if v, ok := cfg[codexLegacySupportsSummariesKey]; ok {
		if b, ok := v.(bool); ok && b {
			prefs.SupportsReasoningSummaries = "true"
		} else if s, ok := v.(string); ok && strings.TrimSpace(s) == "true" {
			prefs.SupportsReasoningSummaries = "true"
		}
	}
	return prefs
}

// isTinglyManagedCodexConfig reports whether a parsed config.toml was written
// by tingly-box. The reliable signals are an explicit
// `model_provider = "tingly-box"` or a `[model_providers.tingly-box]` stanza.
// The generic `model`/`model_catalog_json` keys are deliberately NOT signals —
// a stock codex install always has `model`, so flagging on it would mark every
// codex config as tingly-owned. Both ReadCodexConfig (read) and
// ClearCodexGatewayConfig (mutate) route through this so the read/clear pair
// cannot drift on what "tingly owns" means.
func isTinglyManagedCodexConfig(cfg map[string]interface{}) bool {
	if provider, ok := cfg["model_provider"].(string); ok && provider == codexGatewayProviderName {
		return true
	}
	if providers, ok := cfg["model_providers"].(map[string]interface{}); ok {
		if _, ok := providers[codexGatewayProviderName]; ok {
			return true
		}
	}
	return false
}

// ReadCodexConfig reads ~/.codex/config.toml and returns the typed prefs, the
// inferred writeCatalog state (true when model_catalog_json is set), and
// whether a tingly-managed config exists. A missing or unparseable file yields
// empty prefs, writeCatalog=false, exists=false. exists is true only when the
// file is tingly-managed (see isTinglyManagedCodexConfig) so a
// never-configured machine reads as "not applied" and the form falls back to
// defaults.
func ReadCodexConfig() (prefs *CodexPrefs, writeCatalog bool, exists bool, err error) {
	cfg, ok, err := readCodexConfigTOML()
	if err != nil {
		return nil, false, false, err
	}
	if !ok {
		// Missing or unparseable file: no applied state, so the form falls
		// back to defaults rather than showing a blank state.
		return DefaultCodexPrefs(), false, false, nil
	}

	_, hasCatalog := cfg["model_catalog_json"]
	prefs = CodexPrefsFromConfig(cfg)
	restoreCodexCatalogHeadroom(prefs, cfg)
	return prefs, hasCatalog, isTinglyManagedCodexConfig(cfg), nil
}

// ApplyCodexConfig merges tingly-box Codex settings into ~/.codex/config.toml
// and writes ~/.codex/tingly-model-catalog.json with one entry per supplied
// model so Codex's `/model` picker can see them.
//
// This is the backward-compatible version that uses default context windows.
// For context window support, use ApplyCodexConfigWithContextWindows.
func ApplyCodexConfig(baseURL string, models []string, prefs *CodexPrefs, writeCatalog bool) (*ApplyResult, error) {
	return ApplyCodexConfigWithContextWindows(baseURL, models, prefs, writeCatalog, nil, "")
}

// ApplyCodexConfigWithContextWindows merges tingly-box Codex settings into ~/.codex/config.toml
// and writes ~/.codex/tingly-model-catalog.json with one entry per supplied
// model so Codex's `/model` picker can see them.
//
// The contextWindows parameter overrides the catalog's default context window
// for specific models (e.g., 1M for models with the context_1m flag); nil uses
// defaults.
//
// MERGE semantics: only fields tingly-box manages are overwritten. Everything
// else the user put in config.toml — other top-level keys, other entries under
// `[model_providers.*]`, and unrelated `[profiles.*]` blocks — is left alone.
//
// Managed fields:
//   - top-level `model` (set to models[0] when models is non-empty)
//   - top-level `model_provider = "tingly-box"`
//   - top-level `model_catalog_json` (set to the absolute path of the
//     catalog file when models is non-empty; cleared otherwise so we don't
//     point at a missing file)
//   - `[model_providers.tingly-box]` (always re-pinned to the supplied base URL)
//   - `[profiles.<sanitized(model)>]` for each model — overwritten unconditionally
//     under that key; `agent restore codex` recovers the previous file if needed
//   - the whitelisted user prefs (see codexPrefSpec, e.g.
//     `model_reasoning_effort`, `model_reasoning_summary`, `model_verbosity`) at the top level
//     and inside each managed profile
//
// Note: Codex's `model_catalog_json` REPLACES the bundled catalog (it does not
// merge), and is read on startup only — switching via `/model` doesn't reload
// it. Users wanting native OpenAI entries in `/model` should keep the bundled
// catalog (i.e. not run apply) or merge by hand.
//
// Orphan tingly profiles from earlier applies are NOT garbage-collected; if
// the user has trimmed their rules they can remove stale profiles by hand.
//
// The previous config.toml and catalog (if any) are backed up before being
// rewritten.
//
// bearerToken (hybrid mode) is embedded into the tingly-box provider stanza as
// experimental_bearer_token; pass "" for the classic gateway path where the key
// is written to auth.json instead.
func ApplyCodexConfigWithContextWindows(baseURL string, models []string, prefs *CodexPrefs, writeCatalog bool, contextWindows map[string]int, bearerToken string) (*ApplyResult, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get home directory: %w", err)
	}
	if homeDir == "" {
		// os.UserHomeDir can succeed and return "" in odd container setups
		// where neither $HOME nor /etc/passwd resolves the current user.
		// We refuse to proceed because filepath.Join would emit "/.codex/..."
		// which Codex rejects as a non-absolute catalog path.
		return nil, fmt.Errorf("home directory resolved to empty path")
	}

	configDir := filepath.Join(homeDir, ".codex")
	targetPath := filepath.Join(configDir, "config.toml")
	catalogPath := filepath.Join(configDir, codexModelCatalogFile)
	result := &ApplyResult{}

	if err := os.MkdirAll(configDir, 0755); err != nil {
		result.Message = fmt.Sprintf("Failed to create directory: %v", err)
		return result, nil
	}

	existing := map[string]interface{}{}
	if data, err := os.ReadFile(targetPath); err == nil {
		if err := tomlpkg.Unmarshal(data, &existing); err != nil {
			result.Message = fmt.Sprintf("Failed to parse existing TOML: %v", err)
			return result, nil
		}
		backupPath, err := backupFile(targetPath)
		if err != nil {
			result.Message = fmt.Sprintf("Failed to create backup: %v", err)
			return result, nil
		}
		result.BackupPath = backupPath
		result.Updated = true
	} else {
		result.Created = true
	}

	catalogPathForConfig := ""
	if len(models) > 0 && writeCatalog {
		catalogPathForConfig = catalogPath
	}
	mergeCodexConfig(existing, baseURL, models, catalogPathForConfig, prefs, bearerToken)

	out, err := tomlpkg.Marshal(existing)
	if err != nil {
		result.Message = fmt.Sprintf("Failed to marshal TOML: %v", err)
		return result, nil
	}
	if err := os.WriteFile(targetPath, out, 0644); err != nil {
		result.Message = fmt.Sprintf("Failed to write file: %v", err)
		return result, nil
	}

	if len(models) > 0 && writeCatalog {
		if _, err := os.Stat(catalogPath); err == nil {
			if _, err := backupFile(catalogPath); err != nil {
				result.Message = fmt.Sprintf("Failed to back up catalog: %v", err)
				return result, nil
			}
		}
		catalogBytes, err := RenderCodexModelCatalogWithPrefs(models, contextWindows, prefs)
		if err != nil {
			result.Message = fmt.Sprintf("Failed to render model catalog: %v", err)
			return result, nil
		}
		if err := os.WriteFile(catalogPath, catalogBytes, 0644); err != nil {
			result.Message = fmt.Sprintf("Failed to write catalog: %v", err)
			return result, nil
		}
	}

	result.Success = true
	if result.Created {
		result.Message = fmt.Sprintf("Created %s", targetPath)
	} else if result.BackupPath != "" {
		result.Message = fmt.Sprintf("Updated %s (backup: %s)", targetPath, result.BackupPath)
	} else {
		result.Message = fmt.Sprintf("Updated %s", targetPath)
	}
	return result, nil
}

// RenderCodexConfigTOML returns the TOML that would be written to a fresh
// ~/.codex/config.toml — i.e. the merge applied to an empty starting point.
// Used by the preview endpoint so the UI can show exactly what's pending.
// respectSystemProxy adds `[features] respect_system_proxy = true`.
func RenderCodexConfigTOML(baseURL string, models []string, prefs *CodexPrefs, writeCatalog bool, bearerToken string, respectSystemProxy bool) ([]byte, error) {
	catalogPathForConfig := ""
	if len(models) > 0 && writeCatalog {
		// Guard against environments where UserHomeDir returns "" with no
		// error (rare, but it makes filepath.Join emit "/.codex/..." which
		// Codex then fails to parse as AbsolutePathBuf). Better to omit the
		// field entirely than to write a broken path.
		if homeDir, err := os.UserHomeDir(); err == nil && homeDir != "" {
			catalogPathForConfig = filepath.Join(homeDir, ".codex", codexModelCatalogFile)
		}
	}
	cfg := map[string]interface{}{}
	mergeCodexConfig(cfg, baseURL, models, catalogPathForConfig, prefs, bearerToken)
	if respectSystemProxy {
		setCodexRespectSystemProxy(cfg, true)
	}
	return tomlpkg.Marshal(cfg)
}

type codexProvider struct {
	BaseURL            string `toml:"base_url"`
	BearerToken        string `toml:"experimental_bearer_token,omitempty"`
	Name               string `toml:"name"`
	RequiresOpenAIAuth bool   `toml:"requires_openai_auth"`
	WireAPI            string `toml:"wire_api"`
}

type codexProfile struct {
	Model            string `toml:"model"`
	Provider         string `toml:"model_provider"`
	ReasoningEffort  string `toml:"model_reasoning_effort,omitempty"`
	ReasoningSummary string `toml:"model_reasoning_summary,omitempty"`
	Verbosity        string `toml:"model_verbosity,omitempty"`
}

// mergeCodexConfig mutates cfg in place, applying tingly-managed fields while
// preserving everything else. See ApplyCodexConfig for the contract.
//
// catalogPath is the absolute path to write into `model_catalog_json`. Pass
// "" to not write one (e.g. when no models are configured — we don't want to
// point Codex at a file we never wrote); a pointer to tingly's own catalog
// left by an earlier apply is then dropped, any other path is left alone.
//
// bearerToken, when non-empty, is written into the tingly-box provider stanza
// as `experimental_bearer_token` (with `requires_openai_auth = true`). This is
// the hybrid-mode path: it keeps the gateway credential provider-scoped inside
// config.toml so ~/.codex/auth.json can retain a native ChatGPT login instead.
// Pass "" for the classic gateway path where the key lives in auth.json's
// OPENAI_API_KEY.
func mergeCodexConfig(cfg map[string]interface{}, baseURL string, models []string, catalogPath string, prefs *CodexPrefs, bearerToken string) {
	// User-tunable, whitelist-validated keys. Applied at the top level (global
	// default) and stamped into each generated profile so profiles are
	// self-contained. Converted first so it can never carry a managed key.
	coerced := prefs.toConfig()
	for k, v := range coerced {
		cfg[k] = v
	}
	delete(cfg, codexLegacySupportsSummariesKey)

	// Managed fields — written after prefs so they always win, guaranteeing
	// prefs cannot clobber them (defense in depth on top of the whitelist).
	if len(models) > 0 {
		cfg["model"] = models[0]
	}
	cfg["model_provider"] = codexGatewayProviderName
	if catalogPath != "" {
		cfg["model_catalog_json"] = catalogPath
	} else if cur, _ := cfg["model_catalog_json"].(string); filepath.Base(cur) == codexModelCatalogFile {
		// Not writing the catalog now: stop pointing at the one an earlier
		// apply left, which would go stale as the rules change. A catalog the
		// user set up themselves is not ours to remove.
		delete(cfg, "model_catalog_json")
	}

	providers, _ := cfg["model_providers"].(map[string]interface{})
	if providers == nil {
		providers = map[string]interface{}{}
	}
	// Hybrid keeps the gateway token scoped to this provider. In API key
	// mode Codex reads it from auth.json. Both require OpenAI auth.
	providers[codexGatewayProviderName] = codexProvider{
		Name: "OpenAI using Tingly Box", BaseURL: baseURL, WireAPI: "responses",
		RequiresOpenAIAuth: true, BearerToken: bearerToken,
	}
	cfg["model_providers"] = providers

	profiles, _ := cfg["profiles"].(map[string]interface{})
	if profiles == nil {
		profiles = map[string]interface{}{}
	}
	for _, model := range models {
		profiles[sanitizeCodexProfileKey(model)] = codexProfile{
			Model: model, Provider: codexGatewayProviderName,
			ReasoningEffort:  coerced["model_reasoning_effort"],
			ReasoningSummary: coerced["model_reasoning_summary"],
			Verbosity:        coerced["model_verbosity"],
		}
	}
	if len(profiles) > 0 {
		cfg["profiles"] = profiles
	}
}

const (
	// The gateway only knows model slugs from routing rules, not provider-native
	// capabilities. Keep tingly-managed catalog entries conservative and
	// internally consistent until richer per-model metadata is available.
	codexDefaultContextWindow            = 200000
	codexDefaultMaxContextWindow         = 200000
	codexEffectiveContextWindowPercent   = 82
	codexDefaultAutoCompactTokenLimitPct = 75

	// 1M context window for models that support it (Sonnet 4.6+, Opus 4.6+)
	codex1MContextWindow = 1000000
)

// RenderCodexModelCatalog produces the JSON payload for
// ~/.codex/tingly-model-catalog.json. Each model becomes one ModelInfo entry
// with the required fields populated using conservative defaults that match
// the OpenAI Responses API surface (text-in/text-out, optional reasoning summaries,
// no verbosity knob). Codex 0.124+ deserializes this into
// `protocol::openai_models::ModelsResponse`; field names and value types must
// stay in sync with that struct.
//
// The contextWindows parameter allows overriding the default context window
// for specific models (e.g., 1M context window models). If nil, uses default.
func RenderCodexModelCatalog(models []string, contextWindows map[string]int) ([]byte, error) {
	return RenderCodexModelCatalogWithPrefs(models, contextWindows, nil)
}

type codexModelCatalog struct {
	Schema string              `json:"$schema"`
	Models []codexCatalogModel `json:"models"`
}

type codexReasoningLevel struct {
	Description string `json:"description"`
	Effort      string `json:"effort"`
}

type codexTruncationPolicy struct {
	Limit int    `json:"limit"`
	Mode  string `json:"mode"`
}

type codexCatalogModel struct {
	ApplyPatchToolType            string                `json:"apply_patch_tool_type"`
	AutoCompactTokenLimit         int                   `json:"auto_compact_token_limit"`
	BaseInstructions              string                `json:"base_instructions"`
	ContextWindow                 int                   `json:"context_window"`
	DefaultReasoningLevel         string                `json:"default_reasoning_level"`
	DefaultReasoningSummary       string                `json:"default_reasoning_summary"`
	Description                   string                `json:"description"`
	DisplayName                   string                `json:"display_name"`
	EffectiveContextWindowPercent int                   `json:"effective_context_window_percent"`
	ExperimentalSupportedTools    []string              `json:"experimental_supported_tools"`
	InputModalities               []string              `json:"input_modalities"`
	MaxContextWindow              int                   `json:"max_context_window"`
	Priority                      int                   `json:"priority"`
	ShellType                     string                `json:"shell_type"`
	Slug                          string                `json:"slug"`
	SupportVerbosity              bool                  `json:"support_verbosity"`
	SupportedInAPI                bool                  `json:"supported_in_api"`
	SupportedReasoningLevels      []codexReasoningLevel `json:"supported_reasoning_levels"`
	SupportsParallelToolCalls     bool                  `json:"supports_parallel_tool_calls"`
	SupportsReasoningSummaries    bool                  `json:"supports_reasoning_summaries"`
	TruncationPolicy              codexTruncationPolicy `json:"truncation_policy"`
	Visibility                    string                `json:"visibility"`
}

// RenderCodexModelCatalogWithPrefs is RenderCodexModelCatalog with the
// effective-window and auto-compact percentages taken from prefs (nil = defaults).
func RenderCodexModelCatalogWithPrefs(models []string, contextWindows map[string]int, prefs *CodexPrefs) ([]byte, error) {
	effectivePct, compactPct := prefs.contextHeadroom()
	supportsSummaries := prefs != nil && strings.TrimSpace(prefs.SupportsReasoningSummaries) == "true"
	entries := make([]codexCatalogModel, 0, len(models))
	for _, model := range models {
		// Per-model override (e.g. 1M context); indexing a nil map is safe.
		contextWindow := codexDefaultContextWindow
		maxContextWindow := codexDefaultMaxContextWindow
		if cw, ok := contextWindows[model]; ok {
			contextWindow = cw
			maxContextWindow = cw
		}

		presets, defaultLevel := codexReasoningLevels(prefs, model)
		entries = append(entries, codexCatalogModel{
			ApplyPatchToolType:            "freeform",
			AutoCompactTokenLimit:         contextWindow * prefs.modelCompactPercent(model, effectivePct, compactPct) / 100,
			BaseInstructions:              "",
			ContextWindow:                 contextWindow,
			DefaultReasoningLevel:         defaultLevel,
			DefaultReasoningSummary:       "none",
			Description:                   "Tingly Box managed model",
			DisplayName:                   model,
			EffectiveContextWindowPercent: effectivePct,
			ExperimentalSupportedTools:    []string{},
			InputModalities:               []string{"text", "image"},
			MaxContextWindow:              maxContextWindow,
			Priority:                      0,
			ShellType:                     "shell_command",
			Slug:                          model,
			SupportVerbosity:              false,
			SupportedInAPI:                true,
			SupportedReasoningLevels:      presets,
			SupportsParallelToolCalls:     true,
			SupportsReasoningSummaries:    supportsSummaries,
			TruncationPolicy:              codexTruncationPolicy{Mode: "tokens", Limit: 10000},
			Visibility:                    "list",
		})
	}
	payload := codexModelCatalog{Schema: codexModelCatalogSchema, Models: entries}
	return json.MarshalIndent(payload, "", "  ")
}

// codexDefaultReasoningLevels is the level list a catalog entry gets when the
// model's thinking levels are unknown. It mirrors Codex's bundled catalog for
// GPT-5 so /model shows the familiar presets.
var codexDefaultReasoningLevels = []string{thinking.LevelMinimal, thinking.LevelLow, thinking.LevelMedium, thinking.LevelHigh}

// codexReasoningDescriptions describes each preset in Codex's /model picker,
// keyed by ladder level.
var codexReasoningDescriptions = map[string]string{
	thinking.LevelOff:     "No reasoning, for the fastest responses",
	thinking.LevelNone:    "No reasoning, for the fastest responses",
	thinking.LevelMinimal: "Minimal reasoning for the fastest responses",
	thinking.LevelLow:     "Fast responses with lighter reasoning",
	thinking.LevelMedium:  "Balances speed and reasoning depth for everyday tasks",
	thinking.LevelHigh:    "Greater reasoning depth for complex problems",
	thinking.LevelXHigh:   "Extra reasoning depth for the hardest problems",
	thinking.LevelMax:     "Maximum reasoning depth",
	thinking.LevelUltra:   "Beyond maximum reasoning depth",
}

// codexEffort spells a level the way Codex's ReasoningEffort does: "off" is
// Codex's "none"; every other level (custom ones included) is sent as is.
func codexEffort(level string) string {
	if level == thinking.LevelOff {
		return thinking.LevelNone
	}
	return level
}

// codexReasoningLevels builds one catalog entry's supported_reasoning_levels
// and default_reasoning_level. The levels are the model's own set from the
// rules (ModelThinkingLevels), else the default presets; "off" and "none"
// become one "none" entry, and custom levels get a generic description. The
// default is the Quick form's model_reasoning_effort ("medium" when unset)
// clamped into the list, so it is always one of the listed levels.
//
// supported_reasoning_levels is Vec<ReasoningEffortPreset>, not a bare string
// list — each element is an {effort, description} object.
func codexReasoningLevels(prefs *CodexPrefs, model string) ([]codexReasoningLevel, string) {
	levels := codexDefaultReasoningLevels
	if prefs != nil {
		if own := thinking.NormalizeLevels(prefs.ModelThinkingLevels[model]); len(own) > 0 {
			levels = own
		}
	}
	presets := make([]codexReasoningLevel, 0, len(levels))
	listed := map[string]bool{}
	for _, l := range levels {
		effort := codexEffort(l)
		if listed[effort] {
			continue
		}
		listed[effort] = true
		desc, ok := codexReasoningDescriptions[l]
		if !ok {
			desc = "Custom reasoning level"
		}
		presets = append(presets, codexReasoningLevel{Effort: effort, Description: desc})
	}
	want := thinking.LevelMedium
	if prefs != nil && prefs.ModelReasoningEffort != "" {
		want = prefs.ModelReasoningEffort
	}
	def := thinking.Clamp(want, levels)
	if !slices.Contains(levels, def) {
		// A custom effort the model doesn't list: take medium's place instead.
		def = thinking.Clamp(thinking.LevelMedium, levels)
	}
	if !slices.Contains(levels, def) {
		// Only custom levels: nothing to clamp to, take the first.
		def = levels[0]
	}
	return presets, codexEffort(def)
}

// restoreCodexCatalogHeadroom reads the headroom percentages back from the
// applied catalog so the form shows what was written. Values equal to the
// defaults stay empty (= follow the default).
func restoreCodexCatalogHeadroom(prefs *CodexPrefs, cfg map[string]interface{}) {
	path, _ := cfg["model_catalog_json"].(string)
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var catalog struct {
		Models []struct {
			ContextWindow     int  `json:"context_window"`
			AutoCompactLimit  int  `json:"auto_compact_token_limit"`
			EffectivePercent  int  `json:"effective_context_window_percent"`
			SupportsSummaries bool `json:"supports_reasoning_summaries"`
		} `json:"models"`
	}
	if json.Unmarshal(raw, &catalog) != nil || len(catalog.Models) == 0 {
		return
	}
	m := catalog.Models[0]
	if m.SupportsSummaries {
		prefs.SupportsReasoningSummaries = "true"
	}
	if m.EffectivePercent != codexEffectiveContextWindowPercent && m.EffectivePercent >= codexMinContextPercent && m.EffectivePercent <= codexMaxContextPercent {
		prefs.EffectiveContextWindowPercent = strconv.Itoa(m.EffectivePercent)
	}
	// Individual models can carry their own compact percent (rule override), so
	// the shared default is the most common value, first entry winning ties.
	counts := map[int]int{}
	compact, best := 0, 0
	for _, e := range catalog.Models {
		if e.ContextWindow <= 0 {
			continue
		}
		pct := e.AutoCompactLimit * 100 / e.ContextWindow
		counts[pct]++
		if counts[pct] > best {
			compact, best = pct, counts[pct]
		}
	}
	if compact != codexDefaultAutoCompactTokenLimitPct && compact >= codexMinContextPercent && compact <= codexMaxContextPercent {
		prefs.AutoCompactPercent = strconv.Itoa(compact)
	}
}

func codexAutoCompactTokenLimit(contextWindow int) int {
	return contextWindow * codexDefaultAutoCompactTokenLimitPct / 100
}

// BuildContextWindowsFromRules maps each active Codex rule carrying the
// context_1m flag to the 1M context window. Keys are the rules' request
// models verbatim — exactly the names ScenarioRuleModels feeds into the
// catalog — so the override always lands on its catalog entry.
func BuildContextWindowsFromRules(cfg *config.Config) map[string]int {
	contextWindows := make(map[string]int)
	for _, rule := range cfg.GetRequestConfigs() {
		if rule.GetScenario() != typ.ScenarioCodex || !rule.Active || !rule.Flags.Context1M {
			continue
		}
		if model := strings.TrimSpace(rule.RequestModel); model != "" {
			contextWindows[model] = codex1MContextWindow
		}
	}
	return contextWindows
}

// BuildCompactPercentsFromRules maps each active Codex rule that sets its own
// codex_compact_percent to that value, keyed like BuildContextWindowsFromRules.
// Rules without the flag are absent: they follow the shared default.
func BuildCompactPercentsFromRules(cfg *config.Config) map[string]int {
	percents := make(map[string]int)
	for _, rule := range cfg.GetRequestConfigs() {
		if rule.GetScenario() != typ.ScenarioCodex || !rule.Active || rule.Flags.CodexCompactPercent == 0 {
			continue
		}
		if model := strings.TrimSpace(rule.RequestModel); model != "" {
			percents[model] = rule.Flags.CodexCompactPercent
		}
	}
	return percents
}

// BuildThinkingLevelsFromRules maps each active Codex rule to its thinking
// level set (rule thinking_levels flag, else the catalog entry of the model
// its first active service sends to), keyed like BuildContextWindowsFromRules.
// Rules with no known set are absent: they keep the default presets.
func BuildThinkingLevelsFromRules(cfg *config.Config) map[string][]string {
	out := make(map[string][]string)
	tm := cfg.GetTemplateManager()
	for _, rule := range cfg.GetRequestConfigs() {
		if rule.GetScenario() != typ.ScenarioCodex || !rule.Active {
			continue
		}
		model := strings.TrimSpace(rule.RequestModel)
		if model == "" {
			continue
		}
		provider, target := cfg.PrimaryRuleService(rule)
		if levels := tm.EffectiveThinkingLevels(rule.Flags.ThinkingLevels, provider, target); len(levels) > 0 {
			out[model] = levels
		}
	}
	return out
}

var codexProfileKeyInvalid = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// sanitizeCodexProfileKey keeps alphanumerics, `_`, `-`; turns anything else
// into `-`; trims edge dashes. Empty result falls back to "tingly".
func sanitizeCodexProfileKey(name string) string {
	out := strings.Trim(codexProfileKeyInvalid.ReplaceAllString(name, "-"), "-")
	if out == "" {
		return "tingly"
	}
	return out
}

// CodexAuthMode selects how `~/.codex/auth.json` is populated.
type CodexAuthMode string

const (
	// CodexAuthAPIKey writes only `OPENAI_API_KEY` — used when codex CLI
	// should talk to tingly-box as a gateway.
	CodexAuthAPIKey CodexAuthMode = "apikey"
	// CodexAuthChatGPT exports a native ChatGPT-login auth.json so codex CLI
	// can talk to OpenAI directly using OAuth tokens previously obtained by
	// tingly-box. tingly-box does NOT refresh these tokens afterwards —
	// codex CLI owns their lifecycle from that point on.
	CodexAuthChatGPT CodexAuthMode = "chatgpt"
	// CodexAuthHybrid keeps requests flowing through the tingly-box gateway
	// (the gateway token lives in config.toml's provider stanza as
	// experimental_bearer_token) WHILE preserving a native ChatGPT login in
	// auth.json so Codex App still recognizes the official account (remote
	// control, plugins, account display). When ChatGPT tokens are supplied
	// they are materialized into auth.json; when absent, auth.json is left
	// untouched so an existing `codex login` survives.
	CodexAuthHybrid CodexAuthMode = "hybrid"
)

// ClearCodexGatewayConfig removes tingly-managed top-level keys from
// ~/.codex/config.toml so that when a user switches to native ChatGPT OAuth
// mode the codex CLI falls back to its own defaults rather than trying to
// route requests through the (now-unused) tingly-box gateway.
//
// Only the tingly-managed top-level fields are removed; everything else
// (other provider entries, profiles, user prefs) is left intact. The previous
// config.toml is backed up before modification.
func ClearCodexGatewayConfig() (*ApplyResult, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get home directory: %w", err)
	}
	targetPath := filepath.Join(homeDir, ".codex", "config.toml")
	result := &ApplyResult{}

	data, err := os.ReadFile(targetPath)
	if err != nil {
		// Nothing to clear — treat as success.
		result.Success = true
		result.Message = "no config.toml found, nothing to clear"
		return result, nil
	}

	// Fast path: if the file does not even mention the tingly provider name,
	// skip the unmarshal/marshal round-trip entirely. Re-marshaling user TOML
	// loses comments and reorders keys, so avoiding it in the common no-op case
	// is also a correctness win. isTinglyManagedCodexConfig below is the real
	// authority on whether to act; this is just a cheap bytes-level pre-filter.
	if !bytes.Contains(data, []byte(codexGatewayProviderName)) {
		result.Success = true
		result.Message = "config.toml has no tingly gateway keys, nothing to clear"
		return result, nil
	}

	cfg := map[string]interface{}{}
	if err := tomlpkg.Unmarshal(data, &cfg); err != nil {
		result.Message = fmt.Sprintf("Failed to parse config.toml: %v", err)
		return result, nil
	}

	// Only a tingly-managed config has anything to clear. This shares the exact
	// ownership definition with ReadCodexConfig so the read/clear pair cannot
	// disagree on what "tingly owns".
	if !isTinglyManagedCodexConfig(cfg) {
		result.Success = true
		result.Message = "config.toml has no tingly gateway keys, nothing to clear"
		return result, nil
	}

	changed := false
	for _, k := range codexGatewayTopLevelKeys {
		if _, ok := cfg[k]; ok {
			delete(cfg, k)
			changed = true
		}
	}
	// Also remove the tingly-box provider stanza if present.
	if providers, ok := cfg["model_providers"].(map[string]interface{}); ok {
		if _, ok := providers[codexGatewayProviderName]; ok {
			delete(providers, codexGatewayProviderName)
			if len(providers) == 0 {
				delete(cfg, "model_providers")
			}
			changed = true
		}
	}

	if !changed {
		result.Success = true
		result.Message = "config.toml has no tingly gateway keys, nothing to clear"
		return result, nil
	}

	backupPath, err := backupFile(targetPath)
	if err != nil {
		result.Message = fmt.Sprintf("Failed to create backup: %v", err)
		return result, nil
	}
	result.BackupPath = backupPath

	out, err := tomlpkg.Marshal(cfg)
	if err != nil {
		result.Message = fmt.Sprintf("Failed to marshal TOML: %v", err)
		return result, nil
	}
	if err := os.WriteFile(targetPath, out, 0644); err != nil {
		result.Message = fmt.Sprintf("Failed to write config.toml: %v", err)
		return result, nil
	}

	result.Success = true
	result.Updated = true
	result.Message = fmt.Sprintf("Cleared tingly gateway keys from %s (backup: %s)", targetPath, backupPath)
	return result, nil
}

// CodexChatGPTTokens carries the OAuth credentials needed to materialize a
// native ChatGPT-login `auth.json`.
type CodexChatGPTTokens struct {
	AccessToken  string `json:"access_token"`
	AccountID    string `json:"account_id,omitempty"`
	IDToken      string `json:"id_token,omitempty"`
	RefreshToken string `json:"refresh_token"`
}

type codexAuthFile struct {
	APIKey      *string             `json:"OPENAI_API_KEY,omitempty"`
	AuthMode    string              `json:"auth_mode,omitempty"`
	LastRefresh string              `json:"last_refresh,omitempty"`
	Tokens      *CodexChatGPTTokens `json:"tokens,omitempty"`
}

// ApplyCodexAuth backs up and replaces auth.json so a mode switch clears old credentials.
//
// Mode semantics:
//   - CodexAuthAPIKey: sets `OPENAI_API_KEY` to the supplied key (gateway mode).
//   - CodexAuthChatGPT: writes `tokens` / `last_refresh` / `auth_mode: "chatgpt"`
//     and clears `OPENAI_API_KEY`. Tokens come from the caller; tingly-box does
//     not subsequently refresh them.
//   - CodexAuthHybrid: the gateway credential lives in config.toml (not here),
//     so auth.json only needs to carry the native ChatGPT login. With tokens
//     supplied it behaves like CodexAuthChatGPT; with tokens nil it is a no-op
//     that leaves any existing auth.json (e.g. a prior `codex login`) untouched.
func ApplyCodexAuth(mode CodexAuthMode, apiKey string, tokens *CodexChatGPTTokens) (*ApplyResult, error) {
	// Hybrid with no tokens: preserve whatever login already lives in auth.json.
	if mode == CodexAuthHybrid && tokens == nil {
		return &ApplyResult{Success: true, Message: "Left ~/.codex/auth.json untouched (kept existing ChatGPT login)"}, nil
	}
	// Validate inputs before touching disk so a malformed request can't leave
	// orphaned backups behind.
	var payload codexAuthFile
	switch mode {
	case CodexAuthChatGPT, CodexAuthHybrid:
		if tokens == nil || tokens.AccessToken == "" || tokens.RefreshToken == "" {
			return &ApplyResult{Message: "ChatGPT auth requires access_token and refresh_token"}, nil
		}
		payload.AuthMode = "chatgpt"
		payload.Tokens = tokens
		payload.LastRefresh = time.Now().UTC().Format(time.RFC3339)
	case "", CodexAuthAPIKey:
		payload.APIKey = &apiKey
	default:
		return &ApplyResult{Message: fmt.Sprintf("Unknown Codex auth mode: %q", mode)}, nil
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get home directory: %w", err)
	}

	configDir := filepath.Join(homeDir, ".codex")
	targetPath := filepath.Join(configDir, "auth.json")
	result := &ApplyResult{}

	if err := os.MkdirAll(configDir, 0755); err != nil {
		result.Message = fmt.Sprintf("Failed to create directory: %v", err)
		return result, nil
	}

	// Marshal before touching disk so a malformed payload can't leave an
	// orphan backup behind.
	output, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		result.Message = fmt.Sprintf("Failed to marshal JSON: %v", err)
		return result, nil
	}

	// Each mode writes a fresh file — no merging with the previous auth.json.
	// Switching apikey→chatgpt must not leave OPENAI_API_KEY behind, and
	// chatgpt→apikey must not leave the tokens block behind. The backup
	// preserves whatever the user had.
	if _, err := os.Stat(targetPath); err == nil {
		backupPath, err := backupFile(targetPath)
		if err != nil {
			result.Message = fmt.Sprintf("Failed to create backup: %v", err)
			return result, nil
		}
		result.BackupPath = backupPath
		result.Updated = true
	} else {
		result.Created = true
	}

	if err := os.WriteFile(targetPath, output, 0600); err != nil {
		result.Message = fmt.Sprintf("Failed to write file: %v", err)
		return result, nil
	}

	result.Success = true
	if result.Created {
		result.Message = fmt.Sprintf("Created %s", targetPath)
	} else if result.BackupPath != "" {
		result.Message = fmt.Sprintf("Updated %s (backup: %s)", targetPath, result.BackupPath)
	} else {
		result.Message = fmt.Sprintf("Updated %s", targetPath)
	}
	return result, nil
}
