package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/constant"
)

var hex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)

func openConfig(t *testing.T, dir string) *Config {
	t.Helper()
	cfg, err := NewConfigWithDir(dir)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cfg.CloseStores() })
	return cfg
}

// captureLogs collects logrus output for the rest of the test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prevOut, prevLevel := logrus.StandardLogger().Out, logrus.GetLevel()
	logrus.SetOutput(&buf)
	logrus.SetLevel(logrus.DebugLevel)
	t.Cleanup(func() {
		logrus.SetOutput(prevOut)
		logrus.SetLevel(prevLevel)
	})
	return &buf
}

func fileMode(t *testing.T, path string) os.FileMode {
	t.Helper()
	st, err := os.Stat(path)
	require.NoError(t, err)
	return st.Mode().Perm()
}

func TestFreshInstallGeneratesRandomSecrets(t *testing.T) {
	logs := captureLogs(t)
	dir := t.TempDir()
	cfg := openConfig(t, dir)

	assert.Regexp(t, `^tb-user-[0-9a-f]{64}$`, cfg.GetUserToken())
	assert.Regexp(t, `^tb-model-[0-9a-f]{64}$`, cfg.GetModelToken())
	assert.Regexp(t, `^tb-mcp-[0-9a-f]{64}$`, cfg.GetMCPToken())
	assert.Regexp(t, hex64, cfg.GetJWTSecret())
	assert.Regexp(t, hex64, cfg.GetAPITokenSecret())
	assert.NotEqual(t, constant.DefaultUserToken, cfg.GetUserToken())
	assert.NotEqual(t, constant.DefaultModelToken, cfg.GetModelToken())
	assert.NotEqual(t, cfg.GetJWTSecret(), cfg.GetAPITokenSecret())

	// Two installs share nothing.
	other := openConfig(t, t.TempDir())
	assert.NotEqual(t, cfg.GetUserToken(), other.GetUserToken())
	assert.NotEqual(t, cfg.GetModelToken(), other.GetModelToken())
	assert.NotEqual(t, cfg.GetMCPToken(), other.GetMCPToken())
	assert.NotEqual(t, cfg.GetJWTSecret(), other.GetJWTSecret())

	assert.Equal(t, os.FileMode(0600), fileMode(t, filepath.Join(dir, "config.json")))

	// Only the user token is printed (the first-run login link); the model
	// and MCP tokens and the signing secrets never reach the log.
	for _, secret := range []string{cfg.GetModelToken(), cfg.GetMCPToken(), cfg.GetJWTSecret(), cfg.GetAPITokenSecret()} {
		assert.NotContains(t, logs.String(), secret)
	}
}

// A restart must not rotate anything: a new token would log out every open tab
// and break every configured client.
func TestSecretsSurviveRestart(t *testing.T) {
	dir := t.TempDir()
	first, err := NewConfigWithDir(dir)
	require.NoError(t, err)
	user, model, mcp, jwt, api := first.GetUserToken(), first.GetModelToken(), first.GetMCPToken(), first.GetJWTSecret(), first.GetAPITokenSecret()
	require.NoError(t, first.CloseStores())

	second := openConfig(t, dir)
	assert.Equal(t, user, second.GetUserToken())
	assert.Equal(t, model, second.GetModelToken())
	assert.Equal(t, mcp, second.GetMCPToken())
	assert.Equal(t, jwt, second.GetJWTSecret())
	assert.Equal(t, api, second.GetAPITokenSecret())
}

func TestUpgradeFromLegacyConfig(t *testing.T) {
	dir := t.TempDir()
	// The well-known defaults older versions shipped, and missing secrets.
	writeConfig(t, dir, map[string]any{
		"user_token":  constant.DefaultUserToken,
		"model_token": constant.DefaultModelToken,
	})
	path := filepath.Join(dir, "config.json")
	require.NoError(t, os.Chmod(path, 0644))

	logs := captureLogs(t)
	cfg := openConfig(t, dir)

	// A known token is no credential: replaced, and the log says why.
	assert.Regexp(t, `^tb-user-[0-9a-f]{64}$`, cfg.GetUserToken())
	assert.Regexp(t, `^tb-model-[0-9a-f]{64}$`, cfg.GetModelToken())
	assert.Contains(t, logs.String(), "replaced the well-known default UserToken")
	assert.Contains(t, logs.String(), "/login/"+cfg.GetUserToken())
	assert.Contains(t, logs.String(), "replaced the well-known default model token")
	assert.NotContains(t, logs.String(), cfg.GetModelToken())
	// Empty means generate.
	assert.Regexp(t, `^tb-mcp-[0-9a-f]{64}$`, cfg.GetMCPToken())
	assert.Regexp(t, hex64, cfg.GetJWTSecret())
	// And the file holding them is no longer world-readable.
	assert.Equal(t, os.FileMode(0600), fileMode(t, path))
}

// Test harnesses that need a known token pre-seed a strong one in
// config.json (tests/test_automation.py does): startup keeps it, since only
// defaults and guessable values are replaced.
func TestPreseededStrongTokensAreKept(t *testing.T) {
	dir := t.TempDir()
	user, model, mcp := "tb-user-"+generateSecret(), "fixture-model-"+generateSecret(), "tb-mcp-"+generateSecret()
	writeConfig(t, dir, map[string]any{"user_token": user, "model_token": model, "mcp_token": mcp})

	logs := captureLogs(t)
	cfg := openConfig(t, dir)
	assert.Equal(t, user, cfg.GetUserToken())
	assert.Equal(t, model, cfg.GetModelToken())
	assert.Equal(t, mcp, cfg.GetMCPToken())
	assert.NotContains(t, logs.String(), "SECURITY")
}

func writeConfig(t *testing.T, dir string, cfg map[string]any) {
	t.Helper()
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.json"), raw, 0600))
}
