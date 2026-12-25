package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	aiagent "github.com/tingly-dev/tingly-box/ai/agent"
	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// `tingly-box agent apply claude-code` writes ~/.claude/settings.json through
// its own writer (ai/agent). Like the Web UI apply it must keep the user's
// own env keys and follow the rules' 1M flag.
func TestApplyAgentClaudeCode_KeepsUserEnvAndFollows1M(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	settingsPath := filepath.Join(home, ".claude", "settings.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(settingsPath), 0o755))
	require.NoError(t, os.WriteFile(settingsPath, []byte(`{"env":{"MY_TOOL_TOKEN":"keep-me","ANTHROPIC_MODEL":"stale"},"model":"opus"}`), 0o644))

	cfg, err := serverconfig.NewConfig(serverconfig.WithConfigDir(filepath.Join(home, ".tingly-box")))
	require.NoError(t, err)
	t.Cleanup(func() { _ = cfg.CloseStores() })
	rule := cfg.GetRuleByUUID(serverconfig.BuiltinRuleUUID(typ.ScenarioClaudeCode, "cc"))
	require.NotNil(t, rule)
	updated := *rule
	updated.RequestModel = "team-route"
	updated.Flags.Context1M = true
	require.NoError(t, cfg.UpdateRule(updated.UUID, updated))

	_, err = NewAgentApply(cfg, cfg.LocalBaseURL()).ApplyAgent(&aiagent.ApplyAgentRequest{AgentType: aiagent.AgentTypeClaudeCode})
	require.NoError(t, err)

	raw, err := os.ReadFile(settingsPath)
	require.NoError(t, err)
	var settings struct {
		Env   map[string]string `json:"env"`
		Model string            `json:"model"`
	}
	require.NoError(t, json.Unmarshal(raw, &settings))
	assert.Equal(t, "keep-me", settings.Env["MY_TOOL_TOKEN"])
	assert.Equal(t, "opus", settings.Model)
	assert.NotContains(t, settings.Env, "ANTHROPIC_MODEL", "follows the sonnet slot, so it is left unset")
	assert.Equal(t, "team-route[1m]", settings.Env["ANTHROPIC_DEFAULT_SONNET_MODEL"])
	assert.Equal(t, "1000000", settings.Env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"])
}

// `agent apply claude-code` is the same apply as the Web UI's: the values the
// user tuned stay, and the connection keys (TINGLY_API_URL, NO_PROXY) are
// written as well.
func TestApplyAgentClaudeCode_KeepsTunedValuesAndWritesConnection(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	settingsPath := filepath.Join(home, ".claude", "settings.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(settingsPath), 0o755))
	require.NoError(t, os.WriteFile(settingsPath, []byte(`{"env":{"CLAUDE_CODE_MAX_OUTPUT_TOKENS":"64000","API_TIMEOUT_MS":"600000","NO_PROXY":"corp.local"},"defaultMode":"plan"}`), 0o644))

	cfg, err := serverconfig.NewConfig(serverconfig.WithConfigDir(filepath.Join(home, ".tingly-box")))
	require.NoError(t, err)
	t.Cleanup(func() { _ = cfg.CloseStores() })
	require.NoError(t, cfg.SetServerPort(23580))

	_, err = NewAgentApply(cfg, cfg.LocalBaseURL()).ApplyAgent(&aiagent.ApplyAgentRequest{AgentType: aiagent.AgentTypeClaudeCode})
	require.NoError(t, err)

	raw, err := os.ReadFile(settingsPath)
	require.NoError(t, err)
	var settings struct {
		Env         map[string]string `json:"env"`
		DefaultMode string            `json:"defaultMode"`
	}
	require.NoError(t, json.Unmarshal(raw, &settings))
	assert.Equal(t, "64000", settings.Env["CLAUDE_CODE_MAX_OUTPUT_TOKENS"])
	assert.Equal(t, "600000", settings.Env["API_TIMEOUT_MS"])
	assert.Equal(t, "plan", settings.DefaultMode)
	assert.Equal(t, "http://localhost:23580", settings.Env["TINGLY_API_URL"])
	assert.Equal(t, "corp.local,localhost,127.0.0.1,::1", settings.Env["NO_PROXY"])
}
