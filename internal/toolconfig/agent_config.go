package toolconfig

import (
	"fmt"
	"maps"
	"slices"
	"sort"

	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// AgentConfigPreset selects which layers ResolveAgentConfig reads. The
// composition order is the same for every preset; the preset only decides
// which sources participate. This is the single pipeline behind
// `tingly-box profile`, Projects threads, folder sessions, the coordinator,
// remote chats (Projects threads) and the tbclient env.
//
// See .design/agent-config-ssot.md.
type AgentConfigPreset int

const (
	// AgentConfigDefault is a launch with no named profile: `tingly-box
	// profile default`, and a Projects thread, folder session or coordinator
	// without one. A sandboxed thread cannot read ~/.claude/settings.json, so
	// the launch carries it: tb's canonical defaults, then the user's settings
	// env key-for-key, then routing (PR #2841).
	AgentConfigDefault AgentConfigPreset = iota
	// AgentConfigProfile is a named Claude Code profile: the user's settings
	// env (or tb's defaults when the file is absent), routing, then the
	// profile's stored overrides.
	AgentConfigProfile
)

// AgentConfigRequest is the input to the resolver. ScenarioPath is
// "claude_code" or "claude_code:<profileID>"; Profile is required for
// AgentConfigProfile.
type AgentConfigRequest struct {
	Preset       AgentConfigPreset
	ScenarioPath string
	Profile      *typ.ProfileMeta
	BaseURL      string
	APIKey       string
}

// ResolvedAgentConfig is the single output of the resolver. Env is the
// effective environment; BaseEnv is the pre-override env (profile preset only,
// for the API's base-vs-effective view). DefaultMode is "" when the preset
// leaves the user's settings-file mode untouched.
type ResolvedAgentConfig struct {
	Env     map[string]string
	BaseEnv map[string]string
	// PreferencesEnv is Env before the server-owned connection values are
	// forced in, i.e. what the profile's typed preferences represent.
	PreferencesEnv       map[string]string
	DefaultModel         string
	DefaultMode          string
	InheritedDefaultMode string
	OverrideKeys         []string
	HasOverrides         bool
}

// ResolveAgentConfig is the one explicit resolution pipeline. Every launch
// starts from what `agent apply` writes to the main settings
// (mainClaudeCodeBaseEnv); precedence, low to high:
//
//	the main settings as applied (the user's keys, the applied preferences)
//	< rule-derived model slots/routing (the profile's own rules for a profile)
//	< profile overrides (profile preset) < connection values
//
// The connection values (gateway URL, token, NO_PROXY) always win so the
// launch reaches this server. Unknown env keys in the user's settings survive
// untouched (no whitelist).
func ResolveAgentConfig(cfg *serverconfig.Config, req AgentConfigRequest) (ResolvedAgentConfig, error) {
	snapshot, err := ReadMainClaudeCodeSettings()
	if err != nil {
		return ResolvedAgentConfig{}, err
	}
	base, applied, err := mainClaudeCodeBaseEnv(snapshot)
	if err != nil {
		return ResolvedAgentConfig{}, err
	}

	switch req.Preset {
	case AgentConfigDefault:
		return ResolvedAgentConfig{
			Env:          defaultLaunchEnv(cfg, req, base),
			DefaultModel: defaultModelFor(cfg, req.ScenarioPath, false),
		}, nil

	case AgentConfigProfile:
		return profileAgentConfig(cfg, req, base, applied.DefaultMode)

	default:
		return ResolvedAgentConfig{}, fmt.Errorf("unknown agent config preset %d", req.Preset)
	}
}

// defaultLaunchEnv is a launch without a profile: the main settings exactly
// as `agent apply` writes them (BuildMainClaudeCodeEnv: the rules' slots and
// 1M window, the connection), and the user's other keys.
func defaultLaunchEnv(cfg *serverconfig.Config, req AgentConfigRequest, base map[string]string) map[string]string {
	env := maps.Clone(base)
	ApplyMainClaudeCodeRouting(cfg, env)
	ApplyConnectionEnv(env, req.BaseURL, req.APIKey)
	env["TINGLY_API_URL"] = req.BaseURL
	return env
}

// profileAgentConfig composes a named profile: the main settings as applied,
// the profile's own rules (slots, 1M window), its stored overrides, then the
// connection. Its plugins (MCP profile and the rest) are its own as well, on
// its scenario.
func profileAgentConfig(cfg *serverconfig.Config, req AgentConfigRequest, base map[string]string, inheritedDefaultMode string) (ResolvedAgentConfig, error) {
	if req.Profile == nil {
		return ResolvedAgentConfig{}, fmt.Errorf("agent config profile preset requires a profile")
	}
	profile := *req.Profile

	baseEnv := maps.Clone(base)

	generated, context1M := routingEnv(cfg, req.BaseURL, req.APIKey, req.ScenarioPath, true)
	maps.Copy(baseEnv, generated)
	// The window inherited from the main settings follows this profile's
	// rules, not the main ones.
	followContext1MWindow(baseEnv, context1M)
	if _, ok := generated["ANTHROPIC_MODEL"]; !ok {
		// An earlier apply may have left it in the main settings file.
		delete(baseEnv, "ANTHROPIC_MODEL")
	}

	effectiveEnv := maps.Clone(baseEnv)
	overrideKeys := []string{}
	if profile.ClaudeCode != nil {
		for key, value := range upgradeLegacyCCEnv(profile.ClaudeCode.Env) {
			if isCCProfileRuleOwnedEnvKey(key) {
				continue
			}
			effectiveEnv[key] = value
			overrideKeys = append(overrideKeys, key)
		}
		for _, key := range profile.ClaudeCode.UnsetEnv {
			if current, legacy := legacyCCEnvKeys[key]; legacy {
				key = current // the stored unset predates the rename
			}
			if isCCProfileRuleOwnedEnvKey(key) {
				continue
			}
			delete(effectiveEnv, key)
			overrideKeys = append(overrideKeys, key)
		}
	}

	// PreferencesEnv is what the profile's typed preferences represent: the
	// env after profile overrides but before the server-owned connection
	// values are forced in. The API diffs against this, not the final env.
	preferencesEnv := maps.Clone(effectiveEnv)

	// Connection values are owned by the current server context and always win.
	for _, key := range []string{"ANTHROPIC_BASE_URL", "ANTHROPIC_AUTH_TOKEN", "TINGLY_API_URL"} {
		effectiveEnv[key] = generated[key]
	}
	effectiveEnv["NO_PROXY"] = appendNoProxy(effectiveEnv["NO_PROXY"], "localhost", "127.0.0.1", "::1")

	if inheritedDefaultMode == "" {
		inheritedDefaultMode = DefaultClaudeCodeDefaultMode
	}
	effectiveDefaultMode := inheritedDefaultMode
	if profile.ClaudeCode != nil && profile.ClaudeCode.DefaultMode != "" {
		if normalized, valid := NormalizeClaudeCodeDefaultMode(profile.ClaudeCode.DefaultMode); valid {
			effectiveDefaultMode = normalized
			overrideKeys = append(overrideKeys, "defaultMode")
		}
	}
	slices.Sort(overrideKeys)
	overrideKeys = slices.Compact(overrideKeys)

	return ResolvedAgentConfig{
		Env:                  effectiveEnv,
		BaseEnv:              baseEnv,
		PreferencesEnv:       preferencesEnv,
		DefaultModel:         defaultModelFor(cfg, req.ScenarioPath, true),
		DefaultMode:          effectiveDefaultMode,
		InheritedDefaultMode: inheritedDefaultMode,
		OverrideKeys:         overrideKeys,
		HasOverrides:         len(overrideKeys) > 0,
	}, nil
}

// defaultModelFor is the request model the default tier resolves to. It is
// read from the slots, never from the post-Omit env, because Omit removes
// ANTHROPIC_MODEL when the sonnet tier is the same model.
func defaultModelFor(cfg *serverconfig.Config, scenarioPath string, isProfile bool) string {
	models, _ := ClaudeCodeSlotModels(cfg, scenarioPath, isProfile)
	return models["ANTHROPIC_MODEL"]
}

// EnvList renders the resolved env as sorted KEY=VALUE entries, so callers that
// hand it to a process (and the launch signature) see a stable order.
func (r ResolvedAgentConfig) EnvList() []string {
	keys := make([]string, 0, len(r.Env))
	for key := range r.Env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	list := make([]string, 0, len(keys))
	for _, key := range keys {
		list = append(list, key+"="+r.Env[key])
	}
	return list
}

// MaterializeAgentConfig resolves and writes the launch's settings file (the
// "default" one for AgentConfigDefault, the profile's own otherwise), which
// `claude --settings` reads. It is the only writer: `tingly-box profile` and
// Projects both call it (or BuildCCProfileSettings through it). A Projects
// launch without a profile passes the resolved env instead (a sandbox cannot
// read the file's home).
func MaterializeAgentConfig(cfg *serverconfig.Config, req AgentConfigRequest) (ResolvedAgentConfig, string, error) {
	resolved, err := ResolveAgentConfig(cfg, req)
	if err != nil {
		return resolved, "", err
	}
	profileID, name := "default", ""
	if req.Preset == AgentConfigProfile && req.Profile != nil {
		profileID, name = req.Profile.ID, req.Profile.Name
	}
	var opts []serverconfig.ApplyOption
	if req.Preset == AgentConfigProfile && resolved.DefaultMode != "" {
		opts = append(opts, serverconfig.WithDefaultMode(resolved.DefaultMode))
	}
	path, err := BuildCCProfileSettings(profileID, req.ScenarioPath, name, resolved.Env, opts...)
	if err != nil {
		return resolved, "", err
	}
	return resolved, path, nil
}
