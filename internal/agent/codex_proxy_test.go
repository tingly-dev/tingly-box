package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	agentmodel "github.com/tingly-dev/tingly-box/internal/agent/model"
	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func readCodexFeatures(t *testing.T, home string) map[string]interface{} {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	require.NoError(t, err)
	cfg := map[string]interface{}{}
	require.NoError(t, toml.Unmarshal(data, &cfg))
	features, _ := cfg["features"].(map[string]interface{})
	return features
}

func codexBackups(t *testing.T, home string) []string {
	t.Helper()
	matches, _ := filepath.Glob(filepath.Join(home, ".codex", "backup", "config.toml.bak-*"))
	return matches
}

// The on/off rules themselves are tested in apply_config_codex_proxy_test.go. Here: the flag is
// applied after the mode's own step, both when that step merged config.toml
// (gateway) and when it had nothing to write (Direct); one apply makes at
// most one backup; nil leaves the flag alone.
func TestApplyCodex_RespectSystemProxy(t *testing.T) {
	on := true
	for _, mode := range []CodexAuthMode{CodexAuthAPIKey, CodexAuthChatGPT} {
		t.Run(string(mode), func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			cfg, err := serverconfig.NewConfig(serverconfig.WithConfigDir(t.TempDir()))
			require.NoError(t, err)
			cfg.Rules = []typ.Rule{{UUID: "a", Scenario: typ.ScenarioCodex, RequestModel: "gpt-5.6-luna", Active: true}}
			req := CodexApply{WriteCatalog: true, AuthMode: mode}
			if mode == CodexAuthChatGPT {
				req.ChatGPTTokens = &agentmodel.CodexChatGPTTokens{AccessToken: "a", RefreshToken: "r", IDToken: "i", AccountID: "acct"}
			}
			dir := filepath.Join(home, ".codex")
			require.NoError(t, os.MkdirAll(dir, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "config.toml"),
				[]byte("[features]\nweb_search_request = true\n"), 0o644))

			req.RespectSystemProxy = &on
			res, err := ApplyCodex(cfg, cfg.LocalBaseURL(), req)
			require.NoError(t, err)
			require.True(t, res.Config.Success, res.Config.Message)
			assert.Equal(t, map[string]interface{}{"web_search_request": true, "respect_system_proxy": true}, readCodexFeatures(t, home))
			assert.Len(t, codexBackups(t, home), 1, "one apply, one backup")

			req.RespectSystemProxy = nil
			res, err = ApplyCodex(cfg, cfg.LocalBaseURL(), req)
			require.NoError(t, err)
			require.True(t, res.Config.Success, res.Config.Message)
			assert.Equal(t, true, readCodexFeatures(t, home)["respect_system_proxy"], "nil keeps the flag")
		})
	}
}
