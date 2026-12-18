package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func readCodexFeatures(t *testing.T, home string) (map[string]interface{}, bool) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	require.NoError(t, err)
	cfg := map[string]interface{}{}
	require.NoError(t, toml.Unmarshal(data, &cfg))
	features, ok := cfg["features"].(map[string]interface{})
	return features, ok
}

func codexBackups(t *testing.T, home string) []string {
	t.Helper()
	matches, _ := filepath.Glob(filepath.Join(home, ".codex", "backup", "config.toml.bak-*"))
	return matches
}

// The switch works in every auth mode, nil leaves the flag alone, and one
// apply backs the file up at most once.
func TestApplyCodex_RespectSystemProxy(t *testing.T) {
	on, off := true, false
	for _, mode := range []serverconfig.CodexAuthMode{serverconfig.CodexAuthAPIKey, serverconfig.CodexAuthHybrid, serverconfig.CodexAuthChatGPT} {
		t.Run(string(mode), func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			cfg, err := serverconfig.NewConfig(serverconfig.WithConfigDir(t.TempDir()))
			require.NoError(t, err)
			cfg.Rules = []typ.Rule{{UUID: "a", Scenario: typ.ScenarioCodex, RequestModel: "gpt-5.6-luna", Active: true}}
			var tokens *serverconfig.CodexChatGPTTokens
			if mode == serverconfig.CodexAuthChatGPT {
				tokens = &serverconfig.CodexChatGPTTokens{AccessToken: "a", RefreshToken: "r", IDToken: "i", AccountID: "acct"}
			}
			dir := filepath.Join(home, ".codex")
			require.NoError(t, os.MkdirAll(dir, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "config.toml"),
				[]byte("[features]\nweb_search_request = true\n"), 0o644))

			res, err := ApplyCodex(cfg, cfg.LocalBaseURL(), CodexApply{
				WriteCatalog: true, AuthMode: mode, ChatGPTTokens: tokens, RespectSystemProxy: &on,
			})
			require.NoError(t, err)
			require.True(t, res.Config.Success, res.Config.Message)
			features, _ := readCodexFeatures(t, home)
			assert.Equal(t, map[string]interface{}{"web_search_request": true, "respect_system_proxy": true}, features)
			assert.LessOrEqual(t, len(codexBackups(t, home)), 1, "one apply, at most one backup: %v", codexBackups(t, home))

			// nil keeps it.
			res, err = ApplyCodex(cfg, cfg.LocalBaseURL(), CodexApply{WriteCatalog: true, AuthMode: mode, ChatGPTTokens: tokens})
			require.NoError(t, err)
			require.True(t, res.Config.Success, res.Config.Message)
			features, _ = readCodexFeatures(t, home)
			assert.Equal(t, true, features["respect_system_proxy"])

			// Off removes only the flag.
			res, err = ApplyCodex(cfg, cfg.LocalBaseURL(), CodexApply{
				WriteCatalog: true, AuthMode: mode, ChatGPTTokens: tokens, RespectSystemProxy: &off,
			})
			require.NoError(t, err)
			require.True(t, res.Config.Success, res.Config.Message)
			features, _ = readCodexFeatures(t, home)
			assert.Equal(t, map[string]interface{}{"web_search_request": true}, features)
		})
	}
}
