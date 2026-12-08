package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"

	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

type ccProfileBuildLock struct {
	mu   sync.Mutex
	refs int
}

var ccProfileBuildLocks = struct {
	sync.Mutex
	byPath map[string]*ccProfileBuildLock
}{
	byPath: make(map[string]*ccProfileBuildLock),
}

func acquireCCProfileBuildLock(path string) func() {
	ccProfileBuildLocks.Lock()
	entry := ccProfileBuildLocks.byPath[path]
	if entry == nil {
		entry = &ccProfileBuildLock{}
		ccProfileBuildLocks.byPath[path] = entry
	}
	entry.refs++
	ccProfileBuildLocks.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()

		ccProfileBuildLocks.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(ccProfileBuildLocks.byPath, path)
		}
		ccProfileBuildLocks.Unlock()
	}
}

// ccSlotEnvKeys maps each single model slot to the env var Claude Code reads.
var ccSlotEnvKeys = map[string]string{
	"haiku":    "ANTHROPIC_DEFAULT_HAIKU_MODEL",
	"sonnet":   "ANTHROPIC_DEFAULT_SONNET_MODEL",
	"opus":     "ANTHROPIC_DEFAULT_OPUS_MODEL",
	"fable":    "ANTHROPIC_DEFAULT_FABLE_MODEL",
	"subagent": "CLAUDE_CODE_SUBAGENT_MODEL",
}

// ClaudeCodeSlotModels resolves the model id Claude Code sends for each model
// slot, keyed by env var, and reports whether any of them carries the 1M
// context marker. It is the one place that maps the Claude Code rules onto the
// env, shared by the settings file (GenerateCCEnv) and the tbclient env.
//
// scenarioPath is "claude_code" for the main scenario or "claude_code:p1" for
// a profile. isProfile=true → slot models resolved from profile-scoped built-in
// UUIDs; isProfile=false → resolved from main-scenario built-in UUIDs (with
// legacy-UUID fallback for pre-migration configs).
//
// Reading the rule's request_model (instead of assuming the seeded name) keeps
// the env aligned when a user renames a rule's model; the seeded name is the
// fallback when the rule is missing or inactive.
func ClaudeCodeSlotModels(cfg *serverconfig.Config, scenarioPath string, isProfile bool) (models map[string]string, context1M bool) {
	ruleModel := func(fallback string, uuids ...string) string {
		if cfg != nil {
			for _, uuid := range uuids {
				if uuid == "" {
					continue
				}
				if r := cfg.GetRuleByUUID(uuid); r != nil && r.Active {
					if m := strings.TrimSpace(r.RequestModel); m != "" {
						// A rule with the 1M context flag advertises itself to
						// Claude Code via the [1m] suffix (the client strips it
						// back and sends the context-1m beta header).
						if r.Flags.Context1M {
							context1M = true
							if !strings.HasSuffix(m, serverconfig.Context1MSuffix) {
								m += serverconfig.Context1MSuffix
							}
						}
						return m
					}
				}
			}
		}
		return fallback
	}

	// tierModel resolves one tier slot: profile rules by canonical profiled UUID
	// with the short tier name as fallback, main-scenario rules by the modern
	// built-in UUID (legacy UUID as a compat fallback) with canonical tingly/*
	// name as the final fallback.
	tierModel := func(tier, legacyUUID, legacyFallback string) string {
		if isProfile {
			return ruleModel(tier, serverconfig.BuiltinRuleUUID(typ.RuleScenario(scenarioPath), tier))
		}
		return ruleModel(legacyFallback, serverconfig.BuiltinRuleUUID(typ.ScenarioClaudeCode, tier), legacyUUID)
	}

	models = map[string]string{}
	model := tierModel("cc", serverconfig.RuleUUIDBuiltinCC, "cc")
	models["ANTHROPIC_MODEL"] = model
	// A slot with a rule of its own (config.SetClaudeCodeSlot) requests that
	// rule; every other slot follows the default slot.
	for slot, key := range ccSlotEnvKeys {
		own := ruleModel("", serverconfig.BuiltinRuleUUID(typ.RuleScenario(scenarioPath), slot))
		if own == "" && !isProfile {
			own = ruleModel("", serverconfig.LegacyCCRuleUUID(slot))
		}
		if own != "" {
			models[key] = own
		} else {
			models[key] = model
		}
	}
	return models, context1M
}

// GenerateCCEnv builds the env map for Claude Code settings.json; the model
// slots come from ClaudeCodeSlotModels, plus the historical canonical defaults
// for the synthetic main profile.
func GenerateCCEnv(cfg *serverconfig.Config, baseURL, apiKey, scenarioPath string, isProfile bool) map[string]string {
	env := GenerateRoutingEnv(cfg, baseURL, apiKey, scenarioPath, isProfile)
	// Named profiles inherit tunables from the main settings file. The main
	// synthetic profile keeps the historical canonical defaults.
	if !isProfile {
		applyLegacyDefaultEnv(env)
	}
	return env
}

// GenerateRoutingEnv builds only the parts of the env tingly-box owns: the
// scenario-aware gateway URL, the model slot, and the 1M-context auto-compact
// window. It never adds the canonical preference defaults, so a caller that
// layers the user's own settings (the resolver) can do so without the
// defaults overriding them.
func GenerateRoutingEnv(cfg *serverconfig.Config, baseURL, apiKey, scenarioPath string, isProfile bool) map[string]string {
	env, context1M := routingEnv(cfg, baseURL, apiKey, scenarioPath, isProfile)
	followContext1MWindow(env, context1M)
	return env
}

// routingEnv is GenerateRoutingEnv without the auto-compact window, and
// whether a slot has the 1M flag: a caller layering it over the user's env
// moves their window with followContext1MWindow instead.
func routingEnv(cfg *serverconfig.Config, baseURL, apiKey, scenarioPath string, isProfile bool) (map[string]string, bool) {
	env := map[string]string{
		"ANTHROPIC_BASE_URL":   baseURL + "/tingly/" + scenarioPath,
		"ANTHROPIC_AUTH_TOKEN": apiKey,
		"TINGLY_API_URL":       baseURL,
	}
	models, context1M := ClaudeCodeSlotModels(cfg, scenarioPath, isProfile)
	maps.Copy(env, models)
	OmitFollowedDefaultModel(env)
	return env, context1M
}

// Auto-compact windows tb writes for a model slot without and with the 1M
// context flag.
const (
	claudeCodeCompactWindow   = "200000"
	claudeCodeCompactWindow1M = "1000000"
)

// ApplyMainClaudeCodeRouting makes the main Claude Code env route the way the
// rules do now, whatever the caller assembled: the six model slots come from
// the claude_code rules (their request_model, with the [1m] suffix when the
// rule has the 1M flag), not from the client, so a renamed rule or a 1M toggle
// is written even when the page that applied had stale rules. The
// auto-compact window follows the 1M flag when it holds one of tb's two
// defaults (or nothing); a window the user picked is kept.
func ApplyMainClaudeCodeRouting(cfg *serverconfig.Config, env map[string]string) {
	models, context1M := ClaudeCodeSlotModels(cfg, string(typ.ScenarioClaudeCode), false)
	delete(env, "ANTHROPIC_MODEL")
	maps.Copy(env, models)
	OmitFollowedDefaultModel(env)
	followContext1MWindow(env, context1M)
}

// followContext1MWindow moves the auto-compact window to tb's default for the
// 1M state when it holds the other state's default (or nothing, with 1M on).
// Any other value is the user's own and is kept. It is the one window policy:
// the main apply, the status check, Projects launches and profiles all use it.
func followContext1MWindow(env map[string]string, context1M bool) {
	switch window := env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"]; {
	case context1M && (window == "" || window == claudeCodeCompactWindow):
		env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"] = claudeCodeCompactWindow1M
	case !context1M && window == claudeCodeCompactWindow1M:
		env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"] = claudeCodeCompactWindow
	}
}

// applyLegacyDefaultEnv adds the canonical defaults the synthetic main profile
// has always carried. They are also in DefaultClaudeCodePrefs; this exists for
// paths (the CLI default) that do not seed those preferences.
func applyLegacyDefaultEnv(env map[string]string) {
	env["DISABLE_TELEMETRY"] = "1"
	env["DISABLE_ERROR_REPORTING"] = "1"
	env["CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC"] = "1"
	env["API_TIMEOUT_MS"] = "3000000"
}

// ClaudeCodeSettingsSnapshot is the relevant subset of a Claude Code settings
// file. Env may contain keys outside the typed preference surface; callers that
// expose data through the API must convert it with ClaudeCodePrefsFromEnv.
type ClaudeCodeSettingsSnapshot struct {
	Exists                bool
	Env                   map[string]string
	DefaultMode           string
	StatusLine            bool
	ShowThinkingSummaries *bool
	SkipWebFetchPreflight *bool
	// CoAuthoredBy is whether Claude credits itself in commits; nil when the
	// file sets neither attribution nor includeCoAuthoredBy.
	CoAuthoredBy *bool
}

// ReadMainClaudeCodeSettings reads the user's source-of-truth settings file.
func ReadMainClaudeCodeSettings() (ClaudeCodeSettingsSnapshot, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return ClaudeCodeSettingsSnapshot{}, fmt.Errorf("failed to get home directory: %w", err)
	}
	return readClaudeCodeSettings(filepath.Join(homeDir, ".claude", "settings.json"))
}

func readClaudeCodeSettings(path string) (ClaudeCodeSettingsSnapshot, error) {
	snapshot := ClaudeCodeSettingsSnapshot{Env: map[string]string{}}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return snapshot, nil
	}
	if err != nil {
		return snapshot, err
	}
	snapshot.Exists = true
	var raw struct {
		Env                   map[string]any  `json:"env"`
		DefaultMode           string          `json:"defaultMode"` // legacy location, pre-dates the permissions.defaultMode move
		Permissions           json.RawMessage `json:"permissions"`
		StatusLine            json.RawMessage `json:"statusLine"`
		ShowThinkingSummaries *bool           `json:"showThinkingSummaries"`
		SkipWebFetchPreflight *bool           `json:"skipWebFetchPreflight"`
		IncludeCoAuthoredBy   *bool           `json:"includeCoAuthoredBy"`
		Attribution           json.RawMessage `json:"attribution"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return snapshot, fmt.Errorf("failed to parse Claude Code settings: %w", err)
	}
	for key, value := range raw.Env {
		if text, ok := value.(string); ok {
			snapshot.Env[key] = text
		}
	}
	// Claude Code's settings-reference documents defaultMode as nested under
	// "permissions"; prefer it and fall back to the legacy top-level key for
	// files written before the move. Permissions is decoded loosely (not into
	// the snapshot's top-level struct) so a hand-edited or third-party file
	// with a malformed "permissions" value (e.g. an array) doesn't fail the
	// whole read — it just falls back to the legacy key, like before this key
	// was modeled at all.
	snapshot.DefaultMode = raw.DefaultMode
	if len(raw.Permissions) > 0 {
		var permissions struct {
			DefaultMode string `json:"defaultMode"`
		}
		if err := json.Unmarshal(raw.Permissions, &permissions); err == nil && permissions.DefaultMode != "" {
			snapshot.DefaultMode = permissions.DefaultMode
		}
	}
	snapshot.StatusLine = len(raw.StatusLine) > 0 && string(raw.StatusLine) != "null"
	snapshot.ShowThinkingSummaries = raw.ShowThinkingSummaries
	snapshot.SkipWebFetchPreflight = raw.SkipWebFetchPreflight
	snapshot.CoAuthoredBy = readCoAuthoredBy(raw.IncludeCoAuthoredBy, raw.Attribution)
	return snapshot, nil
}

// readCoAuthoredBy resolves the Co-Authored-By choice the way Claude Code
// does: attribution.commit wins when present (an empty string hides the
// trailer, a missing key keeps Claude Code's default credit), otherwise the
// legacy includeCoAuthoredBy. A malformed attribution falls back the same way.
func readCoAuthoredBy(include *bool, attribution json.RawMessage) *bool {
	if len(attribution) > 0 && string(attribution) != "null" {
		var parsed struct {
			Commit *string `json:"commit"`
		}
		if err := json.Unmarshal(attribution, &parsed); err == nil {
			on := parsed.Commit == nil || *parsed.Commit != ""
			return &on
		}
	}
	return include
}

// CCProfileSettingsResolution contains both the inherited profile base and the
// effective result after persistent overrides. Env includes server-owned keys
// and is ready to materialize; the preference fields are safe for API output.
type CCProfileSettingsResolution struct {
	BasePreferences      ClaudeCodePrefs
	EffectivePreferences ClaudeCodePrefs
	InheritedDefaultMode string
	EffectiveDefaultMode string
	Env                  map[string]string
	OverrideKeys         []string
	HasOverrides         bool
}

// Profile model slots are derived from the profile's Model Rules. Treating
// them as ordinary env overrides would create a second source of truth and
// could make a rule edit appear to have no effect.
var ccProfileRuleOwnedEnvKeys = []string{
	"ANTHROPIC_MODEL",
	"ANTHROPIC_DEFAULT_HAIKU_MODEL",
	"ANTHROPIC_DEFAULT_SONNET_MODEL",
	"ANTHROPIC_DEFAULT_OPUS_MODEL",
	"ANTHROPIC_DEFAULT_FABLE_MODEL",
	"CLAUDE_CODE_SUBAGENT_MODEL",
}

func isCCProfileRuleOwnedEnvKey(key string) bool {
	return slices.Contains(ccProfileRuleOwnedEnvKeys, key)
}

// Read the JSON names once so validation includes typed preferences whose
// empty values are omitted by ClaudeCodePrefs.Values.
var ccProfilePreferenceKeys = func() map[string]bool {
	fields := reflect.TypeFor[ClaudeCodePrefs]()
	keys := make(map[string]bool, fields.NumField())
	for i := range fields.NumField() {
		name, _, _ := strings.Cut(fields.Field(i).Tag.Get("json"), ",")
		if name != "" && name != "-" {
			keys[name] = true
		}
	}
	return keys
}()

// ResolveCCProfileSettings composes main settings, rule-derived profile model
// slots, stored runtime overrides, and protected connection values in that
// order. Legacy stored model-slot overrides are ignored. It is a thin view over
// ResolveAgentConfig (AgentConfigProfile), the single resolution pipeline.
func ResolveCCProfileSettings(cfg *serverconfig.Config, baseURL, apiKey, scenarioPath string, profile typ.ProfileMeta) (CCProfileSettingsResolution, error) {
	resolved, err := ResolveAgentConfig(cfg, AgentConfigRequest{
		Preset:       AgentConfigProfile,
		ScenarioPath: scenarioPath,
		Profile:      &profile,
		BaseURL:      baseURL,
		APIKey:       apiKey,
	})
	if err != nil {
		return CCProfileSettingsResolution{}, err
	}
	basePreferences, err := ClaudeCodePrefsFromEnv(resolved.BaseEnv)
	if err != nil {
		return CCProfileSettingsResolution{}, err
	}
	effectivePreferences, err := ClaudeCodePrefsFromEnv(resolved.PreferencesEnv)
	if err != nil {
		return CCProfileSettingsResolution{}, err
	}
	return CCProfileSettingsResolution{
		BasePreferences:      basePreferences,
		EffectivePreferences: effectivePreferences,
		InheritedDefaultMode: resolved.InheritedDefaultMode,
		EffectiveDefaultMode: resolved.DefaultMode,
		Env:                  resolved.Env,
		OverrideKeys:         resolved.OverrideKeys,
		HasOverrides:         resolved.HasOverrides,
	}, nil
}

// BuildCCProfileOverrides stores selected values and explicit unsets regardless
// of the current base settings.
func BuildCCProfileOverrides(desired ClaudeCodePrefs, defaultMode string, keys []string) (*typ.ClaudeCodeProfileConfig, error) {
	values, err := desired.Values()
	if err != nil {
		return nil, err
	}
	overrides := &typ.ClaudeCodeProfileConfig{Env: map[string]string{}}
	for _, key := range keys {
		switch {
		case key == "defaultMode":
			mode, valid := NormalizeClaudeCodeDefaultMode(defaultMode)
			if !valid || defaultMode == "" {
				return nil, fmt.Errorf("invalid defaultMode: %q", defaultMode)
			}
			overrides.DefaultMode = mode
		case isCCProfileRuleOwnedEnvKey(key):
			return nil, fmt.Errorf("%s is derived from Model Rules and cannot be overridden by a profile", key)
		case !ccProfilePreferenceKeys[key]:
			return nil, fmt.Errorf("invalid Claude Code profile override key: %q", key)
		case values[key] == "":
			overrides.UnsetEnv = append(overrides.UnsetEnv, key)
		default:
			overrides.Env[key] = values[key]
		}
	}
	slices.Sort(overrides.UnsetEnv)
	overrides.UnsetEnv = slices.Compact(overrides.UnsetEnv)
	return overrides, nil
}

// DiffCCProfileConfig keeps the full-configuration update semantics for callers
// that omit the explicit override selection.
func DiffCCProfileConfig(base ClaudeCodePrefs, inheritedDefaultMode string, desired ClaudeCodePrefs, desiredDefaultMode string) (*typ.ClaudeCodeProfileConfig, error) {
	baseValues, err := base.Values()
	if err != nil {
		return nil, err
	}
	desiredValues, err := desired.Values()
	if err != nil {
		return nil, err
	}
	for _, key := range ccProfileRuleOwnedEnvKeys {
		if desiredValue, present := desiredValues[key]; present && desiredValue != baseValues[key] {
			return nil, fmt.Errorf("%s is derived from Model Rules and cannot be overridden by a profile", key)
		}
	}
	overrides := &typ.ClaudeCodeProfileConfig{Env: map[string]string{}}
	for key, value := range desiredValues {
		if isCCProfileRuleOwnedEnvKey(key) {
			continue
		}
		if baseValues[key] != value {
			overrides.Env[key] = value
		}
	}
	for key := range baseValues {
		if isCCProfileRuleOwnedEnvKey(key) {
			continue
		}
		if _, present := desiredValues[key]; !present {
			overrides.UnsetEnv = append(overrides.UnsetEnv, key)
		}
	}
	slices.Sort(overrides.UnsetEnv)
	if desiredDefaultMode != inheritedDefaultMode {
		overrides.DefaultMode = desiredDefaultMode
	}
	if len(overrides.Env) == 0 && len(overrides.UnsetEnv) == 0 && overrides.DefaultMode == "" {
		return nil, nil
	}
	return overrides, nil
}

// MaterializeCCProfileSettings resolves and writes one named profile using its
// persisted override delta. It is the shared path for HTTP mutations and CLI
// launch, preventing either surface from generating a different artifact.
func MaterializeCCProfileSettings(cfg *serverconfig.Config, baseURL, apiKey, scenarioPath string, profile typ.ProfileMeta) (string, error) {
	_, path, err := MaterializeAgentConfig(cfg, AgentConfigRequest{
		Preset:       AgentConfigProfile,
		ScenarioPath: scenarioPath,
		Profile:      &profile,
		BaseURL:      baseURL,
		APIKey:       apiKey,
	})
	return path, err
}

// BuildCCProfileSettings materializes one derived Claude Code profile under
// ~/.tingly-box/claude/. The local/default profile lives at default/, while a
// named profile lives at <profileID>--<profileName>/ so both its stable identity
// and human name are visible without aliases or platform-specific links.
//
// Config remains the source of truth. The directory contains only rebuildable
// runtime artifacts: settings.json and its statusline.sh wrapper.
func BuildCCProfileSettings(profileID, scenarioPath, profileName string, env map[string]string, opts ...serverconfig.ApplyOption) (string, error) {
	destPath, err := CCProfileSettingsPath(profileID, profileName)
	if err != nil {
		return "", err
	}
	release := acquireCCProfileBuildLock(destPath)
	defer release()

	artifactDir := filepath.Dir(destPath)
	rootDir := filepath.Dir(artifactDir)

	if err := ensureCCProfileArtifactDir(artifactDir); err != nil {
		return "", fmt.Errorf("failed to create profile directory: %w", err)
	}

	// Copy user's ~/.claude/settings.json as the base (if it exists).
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to get home directory: %w", err)
	}
	srcPath := filepath.Join(homeDir, ".claude", "settings.json")
	baseSettings := []byte("{}")
	if data, readErr := os.ReadFile(srcPath); readErr == nil {
		baseSettings = data
	} else if !os.IsNotExist(readErr) {
		return "", fmt.Errorf("failed to read user settings: %w", readErr)
	}
	// Install the base status line script (shared across profiles).
	if _, _, err := serverconfig.InstallStatusLineScript(); err != nil {
		return "", fmt.Errorf("failed to install status line script: %w", err)
	}

	// Generate per-profile wrapper script that sets TINGLY_SCENARIO.
	wrapperPath, err := buildCCProfileStatusLineScript(artifactDir, profileID, scenarioPath)
	if err != nil {
		return "", fmt.Errorf("failed to create status line wrapper: %w", err)
	}

	statusLine := map[string]any{
		"type":    "command",
		"command": wrapperPath,
	}
	applyOpts := []serverconfig.ApplyOption{serverconfig.WithBackup(false), serverconfig.WithExtra("statusLine", statusLine)}
	applyOpts = append(applyOpts, opts...)
	output, err := serverconfig.BuildClaudeSettings(baseSettings, env, applyOpts...)
	if err != nil {
		return "", fmt.Errorf("failed to build settings: %w", err)
	}
	if _, err := writeGeneratedFileIfChanged(destPath, output, 0644); err != nil {
		return "", fmt.Errorf("failed to publish settings: %w", err)
	}

	removeLegacyCCProfileArtifacts(rootDir, profileID, profileName)

	return destPath, nil
}

// CCProfileSettingsPath derives the canonical generated settings path from
// current profile metadata. The path is never persisted; callers recompute it
// so profile renames and legacy-name fallbacks cannot leave stale locations.
func CCProfileSettingsPath(profileID, profileName string) (string, error) {
	rootDir := filepath.Join(constant.GetTinglyConfDir(), "claude")
	artifactDir, err := ccProfileArtifactDir(rootDir, profileID, profileName)
	if err != nil {
		return "", err
	}
	return filepath.Join(artifactDir, "settings.json"), nil
}

// InspectCCProfileSettings derives the canonical path and reports whether the
// generated settings file currently exists as a regular file.
func InspectCCProfileSettings(profileID, profileName string) (string, bool, error) {
	settingsPath, err := CCProfileSettingsPath(profileID, profileName)
	if err != nil {
		return "", false, err
	}
	info, err := os.Lstat(settingsPath)
	if os.IsNotExist(err) {
		return settingsPath, false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("failed to inspect Claude Code profile settings: %w", err)
	}
	return settingsPath, info.Mode().IsRegular(), nil
}

func ccProfileArtifactDir(rootDir, profileID, profileName string) (string, error) {
	if profileID == "default" {
		return filepath.Join(rootDir, "default"), nil
	}
	if !typ.IsSimpleProfileAlias(profileID) {
		return "", fmt.Errorf("invalid Claude Code profile ID %q", profileID)
	}
	if err := typ.ValidateProfileName(profileName); err != nil {
		// Legacy names created before validation remain runnable from config, but
		// use the stable ID-only directory until the user gives them a safe name.
		return filepath.Join(rootDir, profileID), nil
	}
	return filepath.Join(rootDir, profileID+"--"+profileName), nil
}

func ensureCCProfileArtifactDir(artifactDir string) error {
	info, err := os.Lstat(artifactDir)
	if os.IsNotExist(err) {
		return os.MkdirAll(artifactDir, 0755)
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("profile artifact path is not a managed directory: %s", artifactDir)
	}
	return nil
}

// RemoveCCProfileArtifacts removes only files generated by Tingly-Box for the
// selected profile. If users added anything else to the directory, it is left
// in place rather than recursively deleted.
func RemoveCCProfileArtifacts(profileID, profileName string) error {
	rootDir := filepath.Join(constant.GetTinglyConfDir(), "claude")
	return removeCCProfileArtifacts(rootDir, profileID, profileName)
}

// RemoveRenamedCCProfileArtifacts removes the old derived directory after the
// new one has been materialized. os.SameFile protects case-only renames on
// case-insensitive filesystems, where both spellings identify the same path.
func RemoveRenamedCCProfileArtifacts(profileID, oldName, newName string) error {
	rootDir := filepath.Join(constant.GetTinglyConfDir(), "claude")
	return removeRenamedCCProfileArtifacts(rootDir, profileID, oldName, newName)
}

func removeRenamedCCProfileArtifacts(rootDir, profileID, oldName, newName string) error {
	oldDir, oldErr := ccProfileArtifactDir(rootDir, profileID, oldName)
	newDir, newErr := ccProfileArtifactDir(rootDir, profileID, newName)
	if oldErr == nil && newErr == nil {
		oldInfo, oldStatErr := os.Stat(oldDir)
		newInfo, newStatErr := os.Stat(newDir)
		if oldStatErr == nil && newStatErr == nil && os.SameFile(oldInfo, newInfo) {
			return nil
		}
	}
	return removeCCProfileArtifacts(rootDir, profileID, oldName)
}

func removeCCProfileArtifacts(rootDir, profileID, profileName string) error {
	artifactDir, err := ccProfileArtifactDir(rootDir, profileID, profileName)
	if err == nil {
		if info, statErr := os.Lstat(artifactDir); statErr == nil && (info.Mode()&os.ModeSymlink != 0 || !info.IsDir()) {
			return fmt.Errorf("refusing to clean unmanaged Claude Code profile path: %s", artifactDir)
		} else if statErr != nil && !os.IsNotExist(statErr) {
			return fmt.Errorf("failed to inspect Claude Code profile directory: %w", statErr)
		}
		for _, name := range []string{"settings.json", "statusline.sh", ccProfileMCPConfigFile} {
			if removeErr := os.Remove(filepath.Join(artifactDir, name)); removeErr != nil && !os.IsNotExist(removeErr) {
				return fmt.Errorf("failed to remove Claude Code profile artifact %s: %w", name, removeErr)
			}
		}
		if removeErr := os.Remove(artifactDir); removeErr != nil && !os.IsNotExist(removeErr) {
			// A non-empty directory contains user files; preserving it is expected.
			if entries, readErr := os.ReadDir(artifactDir); readErr != nil || len(entries) == 0 {
				return fmt.Errorf("failed to remove Claude Code profile directory: %w", removeErr)
			}
		}
	}

	removeLegacyCCProfileArtifacts(rootDir, profileID, profileName)
	return nil
}

func removeLegacyCCProfileArtifacts(rootDir, profileID, profileName string) {
	_ = os.Remove(filepath.Join(rootDir, profileID+".json"))
	_ = os.Remove(filepath.Join(rootDir, "statusline-"+profileID+".sh"))

	if profileName == "" || !typ.IsSimpleProfileAlias(profileName) {
		return
	}
	aliasPath := filepath.Join(rootDir, profileName+".json")
	info, err := os.Lstat(aliasPath)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return
	}
	if target, readErr := os.Readlink(aliasPath); readErr == nil && target == profileID+".json" {
		_ = os.Remove(aliasPath)
	}
}

func buildCCProfileStatusLineScript(profileDir, profileID, scenarioPath string) (string, error) {
	wrapperPath := filepath.Join(profileDir, "statusline.sh")

	content := fmt.Sprintf("#!/bin/bash\n"+
		"# Per-profile status line wrapper for Claude Code\n"+
		"# Profile: %s → %s\n"+
		"export TINGLY_SCENARIO=\"%s\"\n"+
		"exec ~/.claude/tingly-statusline.sh \"$@\"\n",
		profileID, scenarioPath, scenarioPath)

	if _, err := writeGeneratedFileIfChanged(wrapperPath, []byte(content), 0755); err != nil {
		return "", fmt.Errorf("failed to write wrapper script: %w", err)
	}

	return wrapperPath, nil
}

func writeGeneratedFileIfChanged(path string, content []byte, perm fs.FileMode) (bool, error) {
	info, err := os.Lstat(path)
	switch {
	case err == nil && info.Mode().IsRegular():
		current, readErr := os.ReadFile(path)
		if readErr != nil {
			return false, readErr
		}
		if bytes.Equal(current, content) {
			if info.Mode().Perm() != perm.Perm() {
				if chmodErr := os.Chmod(path, perm); chmodErr != nil {
					return false, chmodErr
				}
				return true, nil
			}
			return false, nil
		}
	case err == nil && info.IsDir():
		return false, fmt.Errorf("generated file path is a directory: %s", path)
	case err != nil && !os.IsNotExist(err):
		return false, err
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return false, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return false, err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return false, err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return false, err
	}
	if err := tmp.Close(); err != nil {
		return false, err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return false, err
	}
	return true, nil
}
