package toolconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// `[features] respect_system_proxy`: tb owns that one key. Other feature keys
// survive, off removes only the key, and tb's own applies never drop it.

func writeCodexConfigForTest(t *testing.T, home, content string) string {
	t.Helper()
	dir := filepath.Join(home, ".codex")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	path := filepath.Join(dir, "config.toml")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

func TestApplyCodexSystemProxy_OnCreatesFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	res, err := ApplyCodexSystemProxy(true, true)
	require.NoError(t, err)
	require.True(t, res.Success, res.Message)
	assert.True(t, res.Created)

	cfg := loadCodexConfigForTest(t, filepath.Join(home, ".codex", "config.toml"))
	assert.Equal(t, map[string]interface{}{"respect_system_proxy": true}, cfg["features"])
	on, err := ReadCodexRespectSystemProxy()
	require.NoError(t, err)
	assert.True(t, on)
}

func TestApplyCodexSystemProxy_OffWithoutFileWritesNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	res, err := ApplyCodexSystemProxy(false, true)
	require.NoError(t, err)
	require.True(t, res.Success, res.Message)
	assert.False(t, res.Created || res.Updated)
	_, statErr := os.Stat(filepath.Join(home, ".codex", "config.toml"))
	assert.True(t, os.IsNotExist(statErr), "off must not create config.toml")
}

func TestApplyCodexSystemProxy_KeepsOtherFeatureKeys(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := writeCodexConfigForTest(t, home, `
model = "gpt-5"

[features]
web_search_request = true
unified_exec = false
`)

	res, err := ApplyCodexSystemProxy(true, true)
	require.NoError(t, err)
	require.True(t, res.Success, res.Message)
	assert.True(t, res.Updated)
	assert.NotEmpty(t, res.BackupPath, "a changed user file is backed up")

	cfg := loadCodexConfigForTest(t, path)
	assert.Equal(t, "gpt-5", cfg["model"])
	assert.Equal(t, map[string]interface{}{
		"web_search_request":   true,
		"unified_exec":         false,
		"respect_system_proxy": true,
	}, cfg["features"])

	// Off removes only our key.
	res, err = ApplyCodexSystemProxy(false, true)
	require.NoError(t, err)
	require.True(t, res.Success, res.Message)
	cfg = loadCodexConfigForTest(t, path)
	assert.Equal(t, map[string]interface{}{
		"web_search_request": true,
		"unified_exec":       false,
	}, cfg["features"])
}

func TestApplyCodexSystemProxy_OffDropsEmptyFeaturesTable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := writeCodexConfigForTest(t, home, "model = \"m\"\n\n[features]\nrespect_system_proxy = true\n")

	res, err := ApplyCodexSystemProxy(false, true)
	require.NoError(t, err)
	require.True(t, res.Success, res.Message)
	cfg := loadCodexConfigForTest(t, path)
	_, has := cfg["features"]
	assert.False(t, has, "an emptied [features] table is removed")
	assert.Equal(t, "m", cfg["model"])
}

func TestApplyCodexSystemProxy_UnchangedFileIsNotRewritten(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	// A comment would be lost by a TOML round trip, so its survival shows the
	// file was left alone.
	content := "# mine\n[features]\nrespect_system_proxy = true\n"
	path := writeCodexConfigForTest(t, home, content)

	res, err := ApplyCodexSystemProxy(true, true)
	require.NoError(t, err)
	require.True(t, res.Success, res.Message)
	assert.False(t, res.Updated)
	assert.Empty(t, res.BackupPath)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, content, string(data))
}

func TestApplyCodexSystemProxy_NoBackupWhenAsked(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeCodexConfigForTest(t, home, "model = \"m\"\n")

	res, err := ApplyCodexSystemProxy(true, false)
	require.NoError(t, err)
	require.True(t, res.Success, res.Message)
	assert.True(t, res.Updated)
	assert.Empty(t, res.BackupPath)
}

// tb's gateway apply merges, so a flag the user (or the switch) set survives
// an apply that doesn't mention it — the page's one-click Apply and the CLI.
func TestApplyCodexConfig_KeepsFeaturesTable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := writeCodexConfigForTest(t, home, "[features]\nrespect_system_proxy = true\nweb_search_request = true\n")

	_, err := ApplyCodexConfig("http://h/tingly/codex", []string{"tingly-codex"}, DefaultCodexPrefs(), true)
	require.NoError(t, err)
	cfg := loadCodexConfigForTest(t, path)
	assert.Equal(t, map[string]interface{}{
		"respect_system_proxy": true,
		"web_search_request":   true,
	}, cfg["features"])
	assert.Equal(t, "tingly-box", cfg["model_provider"])
}

func TestReadCodexRespectSystemProxy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	on, err := ReadCodexRespectSystemProxy()
	require.NoError(t, err)
	assert.False(t, on, "missing file reads as off")

	writeCodexConfigForTest(t, home, "[features]\nrespect_system_proxy = false\n")
	on, err = ReadCodexRespectSystemProxy()
	require.NoError(t, err)
	assert.False(t, on)

	// Not a tb-managed file: still read, so a hand-set flag shows as on.
	writeCodexConfigForTest(t, home, "model = \"o3\"\n[features]\nrespect_system_proxy = true\n")
	on, err = ReadCodexRespectSystemProxy()
	require.NoError(t, err)
	assert.True(t, on)

	writeCodexConfigForTest(t, home, "not = [valid")
	on, err = ReadCodexRespectSystemProxy()
	require.NoError(t, err)
	assert.False(t, on, "unparseable file reads as off")
}

func TestRenderCodexConfigTOML_RespectSystemProxy(t *testing.T) {
	on, err := RenderCodexConfigTOML("http://h/tingly/codex", []string{"m"}, DefaultCodexPrefs(), false, "", true)
	require.NoError(t, err)
	assert.Contains(t, string(on), "[features]")
	assert.Contains(t, string(on), "respect_system_proxy = true")

	off, err := RenderCodexConfigTOML("http://h/tingly/codex", []string{"m"}, DefaultCodexPrefs(), false, "", false)
	require.NoError(t, err)
	assert.False(t, strings.Contains(string(off), "features"), "off renders no [features] table:\n%s", off)
}
