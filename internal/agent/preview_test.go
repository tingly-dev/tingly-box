package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/config"
)

func TestOpenCodePreviewMatchesApplyAndScripts(t *testing.T) {
	home := useHome(t)
	cfg := &config.Config{ModelToken: "test-$key-'quoted'-\"value\""}
	const baseURL = "http://localhost:12580"
	preview, err := PreviewOpenCode(cfg, baseURL)
	require.NoError(t, err)
	result, err := ApplyOpenCode(cfg, baseURL)
	require.NoError(t, err)
	require.True(t, result.Success, result.Message)
	data, err := os.ReadFile(filepath.Join(home, ".config", "opencode", "opencode.json"))
	require.NoError(t, err)
	require.JSONEq(t, preview.ConfigJSON, string(data))
	require.Contains(t, preview.ConfigJSON, baseURL+"/tingly/opencode")
	require.Contains(t, preview.ConfigJSON, "test-$key")

	require.Contains(t, preview.ScriptWin, "# PowerShell")
	require.Contains(t, preview.ScriptWin, "node -e @'\n")
	require.Contains(t, preview.ScriptWin, "const generated = "+preview.ConfigJSON+";")
	require.Contains(t, preview.ScriptUnix, "# Bash")
	require.Contains(t, preview.ScriptUnix, "node -e '")
	unescaped := strings.ReplaceAll(preview.ScriptUnix, "'\\''", "'")
	require.Contains(t, unescaped, "const generated = "+preview.ConfigJSON+";")
}

func TestCodexAPIKeyPreviewMatchesApply(t *testing.T) {
	home := useHome(t)
	cfg := &config.Config{ModelToken: "test-key"}
	preview, err := PreviewCodex(cfg, "http://localhost:12580", CodexApply{AuthMode: CodexAuthAPIKey})
	require.NoError(t, err)
	result, err := ApplyCodexAuth(CodexAuthAPIKey, cfg.GetModelToken(), nil)
	require.NoError(t, err)
	require.True(t, result.Success, result.Message)
	data, err := os.ReadFile(filepath.Join(home, ".codex", "auth.json"))
	require.NoError(t, err)
	require.JSONEq(t, preview.AuthJSON, string(data))
	require.JSONEq(t, `{"OPENAI_API_KEY":"test-key"}`, preview.AuthJSON)
}
