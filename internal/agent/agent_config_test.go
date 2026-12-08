package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func resolverConfig() *serverconfig.Config {
	return &serverconfig.Config{Rules: []typ.Rule{
		{UUID: serverconfig.BuiltinRuleUUID(typ.ScenarioClaudeCode, "cc"), Scenario: "claude_code", RequestModel: "my-default", Active: true},
		{UUID: serverconfig.BuiltinRuleUUID(typ.ScenarioClaudeCode, "sonnet"), Scenario: "claude_code", RequestModel: "my-sonnet", Active: true},
		{UUID: serverconfig.BuiltinRuleUUID(typ.RuleScenario("claude_code:p1"), "cc"), Scenario: "claude_code:p1", RequestModel: "p1-model", Active: true},
		{UUID: serverconfig.BuiltinRuleUUID(typ.RuleScenario("claude_code:p1"), "sonnet"), Scenario: "claude_code:p1", RequestModel: "p1-sonnet", Active: true},
	}}
}

// useHome points the resolver's settings and artifact paths at a fresh home.
func useHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return home
}

func writeMainSettings(t *testing.T, home, body string) {
	t.Helper()
	writeTestFile(t, filepath.Join(home, ".claude", "settings.json"), body)
}

// TestResolveAgentConfig_ProjectDefaultLayersMainSettings is the #2841 intent:
// a profile-less Projects launch seeds tb's defaults, then layers the user's
// settings env key-for-key (unknown keys included), then rule models and
// connection values.
func TestResolveAgentConfig_ProjectDefaultLayersMainSettings(t *testing.T) {
	home := useHome(t)
	writeMainSettings(t, home, `{"env":{
		"CLAUDE_CODE_MAX_OUTPUT_TOKENS":"64000",
		"SOME_USER_KEY":"kept",
		"ANTHROPIC_MODEL":"user-model"
	}}`)

	resolved, err := ResolveAgentConfig(resolverConfig(), AgentConfigRequest{
		Preset: AgentConfigProjectDefault, ScenarioPath: "claude_code",
		BaseURL: "http://localhost:9000", APIKey: "tok",
	})
	require.NoError(t, err)

	assert.Equal(t, "64000", resolved.Env["CLAUDE_CODE_MAX_OUTPUT_TOKENS"], "user value wins over the canonical default")
	assert.Equal(t, "kept", resolved.Env["SOME_USER_KEY"], "unknown keys are not filtered")
	assert.Equal(t, "my-default", resolved.Env["ANTHROPIC_MODEL"], "rule-derived model wins")
	assert.Equal(t, "http://localhost:9000/tingly/claude_code", resolved.Env["ANTHROPIC_BASE_URL"])
	assert.Equal(t, "tok", resolved.Env["ANTHROPIC_AUTH_TOKEN"])
	assert.Equal(t, "http://localhost:9000", resolved.Env["TINGLY_API_URL"])
	assert.Equal(t, "0", resolved.Env["CLAUDE_CODE_AUTO_MODE_SERVER"], "tb's auto-mode default survives")
	assert.Contains(t, resolved.Env["NO_PROXY"], "localhost")
}

func TestResolveAgentConfig_ProjectDefaultWithoutSettings(t *testing.T) {
	useHome(t) // no .claude/settings.json

	resolved, err := ResolveAgentConfig(resolverConfig(), AgentConfigRequest{
		Preset: AgentConfigProjectDefault, ScenarioPath: "claude_code",
		BaseURL: "http://localhost:9000", APIKey: "tok",
	})
	require.NoError(t, err)

	assert.Equal(t, "32000", resolved.Env["CLAUDE_CODE_MAX_OUTPUT_TOKENS"], "canonical default seeds a fresh setup")
	assert.Equal(t, "1", resolved.Env["DISABLE_TELEMETRY"])
	assert.Equal(t, "my-default", resolved.Env["ANTHROPIC_MODEL"])
}

// TestResolveAgentConfig_CLIDefaultGolden pins today's `tb cc` default: routing
// plus the historical canonical switches, and it does not layer the user's
// settings env (Claude Code reads that file itself for this surface).
func TestResolveAgentConfig_CLIDefaultGolden(t *testing.T) {
	home := useHome(t)
	writeMainSettings(t, home, `{"env":{"SOME_USER_KEY":"not-layered","CLAUDE_CODE_MAX_OUTPUT_TOKENS":"64000"}}`)

	resolved, err := ResolveAgentConfig(resolverConfig(), AgentConfigRequest{
		Preset: AgentConfigCLIDefault, ScenarioPath: "claude_code",
		BaseURL: "http://localhost:9000", APIKey: "tok",
	})
	require.NoError(t, err)

	assert.Equal(t, "http://localhost:9000/tingly/claude_code", resolved.Env["ANTHROPIC_BASE_URL"])
	assert.Equal(t, "tok", resolved.Env["ANTHROPIC_AUTH_TOKEN"])
	assert.Equal(t, "1", resolved.Env["DISABLE_TELEMETRY"])
	assert.Equal(t, "3000000", resolved.Env["API_TIMEOUT_MS"])
	assert.Equal(t, "my-default", resolved.Env["ANTHROPIC_MODEL"])
	assert.NotContains(t, resolved.Env, "SOME_USER_KEY", "the CLI default does not layer the settings env")
	assert.NotContains(t, resolved.Env, "CLAUDE_CODE_MAX_OUTPUT_TOKENS", "the CLI keeps Claude Code's own output default")
}

// TestResolveAgentConfig_ProfileGolden pins the named-profile composition and
// its precedence: user settings, then routing, then profile overrides, then
// connection values. Rule-owned model slots and connection values cannot be
// overridden; unknown keys survive; an explicit unset removes a key.
func TestResolveAgentConfig_ProfileGolden(t *testing.T) {
	home := useHome(t)
	writeMainSettings(t, home, `{
		"env":{"CLAUDE_CODE_MAX_OUTPUT_TOKENS":"64000","SOME_USER_KEY":"u","ANTHROPIC_MODEL":"user-model","ANTHROPIC_DEFAULT_OPUS_MODEL":"user-opus"},
		"defaultMode":"acceptEdits"
	}`)
	profile := typ.ProfileMeta{
		ID:   "p1",
		Name: "One",
		ClaudeCode: &typ.ClaudeCodeProfileConfig{
			Env: map[string]string{
				"CLAUDE_CODE_MAX_OUTPUT_TOKENS": "128000",
				"ANTHROPIC_MODEL":               "hax", // rule-owned: ignored
			},
			UnsetEnv:    []string{"SOME_USER_KEY"},
			DefaultMode: "plan",
		},
	}

	resolved, err := ResolveAgentConfig(resolverConfig(), AgentConfigRequest{
		Preset: AgentConfigProfile, ScenarioPath: "claude_code:p1", Profile: &profile,
		BaseURL: "http://localhost:9000", APIKey: "tok",
	})
	require.NoError(t, err)

	assert.Equal(t, "128000", resolved.Env["CLAUDE_CODE_MAX_OUTPUT_TOKENS"], "profile override wins")
	assert.Equal(t, "p1-model", resolved.Env["ANTHROPIC_MODEL"], "rule model wins over a rule-owned override")
	assert.Equal(t, "p1-model", resolved.Env["ANTHROPIC_DEFAULT_OPUS_MODEL"], "a slot without its own profile rule follows the default model")
	assert.NotContains(t, resolved.Env, "SOME_USER_KEY", "an explicit unset removes the key")
	assert.Equal(t, "http://localhost:9000/tingly/claude_code:p1", resolved.Env["ANTHROPIC_BASE_URL"])
	assert.Equal(t, "tok", resolved.Env["ANTHROPIC_AUTH_TOKEN"])
	assert.Equal(t, "0", resolved.Env["CLAUDE_CODE_AUTO_MODE_SERVER"])

	assert.Equal(t, "acceptEdits", resolved.InheritedDefaultMode)
	assert.Equal(t, "plan", resolved.DefaultMode)
	assert.Equal(t, []string{"CLAUDE_CODE_MAX_OUTPUT_TOKENS", "SOME_USER_KEY", "defaultMode"}, resolved.OverrideKeys)
	assert.True(t, resolved.HasOverrides)

	// The base env is what the API shows as inherited: after routing, before
	// the profile delta.
	assert.Equal(t, "64000", resolved.BaseEnv["CLAUDE_CODE_MAX_OUTPUT_TOKENS"])
	assert.Equal(t, "u", resolved.BaseEnv["SOME_USER_KEY"])
}

// TestResolveAgentConfig_CompactWindowFollows1M: every preset moves the
// auto-compact window the way the main apply does (followContext1MWindow).
// A window inherited from a main settings file applied while 1M was on drops
// back to 200000 when the launched rules have no 1M flag, and a window the
// user picked is kept even when they do.
func TestResolveAgentConfig_CompactWindowFollows1M(t *testing.T) {
	with1M := func(scenario string) *serverconfig.Config {
		cfg := resolverConfig()
		for i := range cfg.Rules {
			if cfg.Rules[i].Scenario == typ.RuleScenario(scenario) {
				cfg.Rules[i].Flags.Context1M = true
			}
		}
		return cfg
	}
	profile := typ.ProfileMeta{ID: "p1", Name: "One"}
	cases := []struct {
		name   string
		cfg    *serverconfig.Config
		preset AgentConfigPreset
		window string // in the main settings file
		want   string
	}{
		{"project default, 1M window left from an earlier apply", resolverConfig(), AgentConfigProjectDefault, "1000000", "200000"},
		{"project default, 1M on, user's window", with1M("claude_code"), AgentConfigProjectDefault, "700000", "700000"},
		{"project default, 1M on, tb's 200000", with1M("claude_code"), AgentConfigProjectDefault, "200000", "1000000"},
		{"profile, main has 1M on, profile rules do not", resolverConfig(), AgentConfigProfile, "1000000", "200000"},
		{"profile, 1M on, user's window", with1M("claude_code:p1"), AgentConfigProfile, "700000", "700000"},
		{"profile, 1M on, tb's 200000", with1M("claude_code:p1"), AgentConfigProfile, "200000", "1000000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := useHome(t)
			writeMainSettings(t, home, `{"env":{"CLAUDE_CODE_AUTO_COMPACT_WINDOW":"`+tc.window+`"}}`)
			req := AgentConfigRequest{Preset: tc.preset, ScenarioPath: "claude_code", BaseURL: "http://localhost:9000", APIKey: "tok"}
			if tc.preset == AgentConfigProfile {
				req.ScenarioPath, req.Profile = "claude_code:p1", &profile
			}
			resolved, err := ResolveAgentConfig(tc.cfg, req)
			require.NoError(t, err)
			assert.Equal(t, tc.want, resolved.Env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"])
		})
	}
}

// TestMaterializeAgentConfig_WritesTheResolvedSettings proves the one writer
// puts the resolved env and defaultMode into the settings document.
func TestMaterializeAgentConfig_WritesTheResolvedSettings(t *testing.T) {
	home := useHome(t)
	writeMainSettings(t, home, `{"env":{"SOME_USER_KEY":"u"}}`)
	profile := typ.ProfileMeta{ID: "p1", Name: "One", ClaudeCode: &typ.ClaudeCodeProfileConfig{DefaultMode: "plan"}}

	resolved, path, err := MaterializeAgentConfig(resolverConfig(), AgentConfigRequest{
		Preset: AgentConfigProfile, ScenarioPath: "claude_code:p1", Profile: &profile,
		BaseURL: "http://localhost:9000", APIKey: "tok",
	})
	require.NoError(t, err)
	require.FileExists(t, path)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var doc struct {
		Env         map[string]string `json:"env"`
		Permissions struct {
			DefaultMode string `json:"defaultMode"`
		} `json:"permissions"`
	}
	require.NoError(t, json.Unmarshal(data, &doc))
	assert.Equal(t, resolved.Env["ANTHROPIC_MODEL"], doc.Env["ANTHROPIC_MODEL"])
	assert.Equal(t, resolved.Env["ANTHROPIC_BASE_URL"], doc.Env["ANTHROPIC_BASE_URL"])
	assert.Equal(t, "plan", doc.Permissions.DefaultMode)
}

func TestResolvedAgentConfig_EnvListIsSorted(t *testing.T) {
	resolved := ResolvedAgentConfig{Env: map[string]string{"B": "2", "A": "1"}}
	assert.Equal(t, []string{"A=1", "B=2"}, resolved.EnvList())
}
