package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/pkg/auth"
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
	assert.False(t, IsPredictableModelToken(cfg.GetModelToken()))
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
	// What older versions wrote on a fresh install: clock-derived secrets and
	// a model token signed with an empty key.
	legacy := map[string]any{
		"user_token":  constant.DefaultUserToken,
		"model_token": legacyModelToken(t),
		"jwt_secret":  "1796984676282459481",
		"multi_tenant": map[string]any{
			"enabled":          true,
			"api_token_secret": "1796984676380229120",
		},
	}
	raw, err := json.Marshal(legacy)
	require.NoError(t, err)
	path := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(path, raw, 0644))
	require.NoError(t, os.Chmod(path, 0644))

	logs := captureLogs(t)
	cfg := openConfig(t, dir)

	assert.Regexp(t, hex64, cfg.GetJWTSecret())
	assert.Regexp(t, hex64, cfg.GetAPITokenSecret())
	// Known or guessable tokens are no credential: replaced, and said so.
	assert.Regexp(t, `^tb-user-[0-9a-f]{64}$`, cfg.GetUserToken())
	assert.Regexp(t, `^tb-model-[0-9a-f]{64}$`, cfg.GetModelToken())
	assert.Contains(t, logs.String(), "replaced the well-known default UserToken")
	assert.Contains(t, logs.String(), "/login/"+cfg.GetUserToken())
	assert.Contains(t, logs.String(), "replaced the model token")
	assert.NotContains(t, logs.String(), cfg.GetModelToken())
	assert.Regexp(t, `^tb-mcp-[0-9a-f]{64}$`, cfg.GetMCPToken())
	for _, kind := range []string{TokenKindUser, TokenKindModel, TokenKindMCP} {
		assert.WithinDuration(t, time.Now(), cfg.TokenRotatedAtFor(kind), time.Minute, kind)
	}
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

func TestTokenAgeWarning(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-45 * 24 * time.Hour).UTC().Truncate(time.Second)
	fresh := time.Now().Add(-2 * 24 * time.Hour).UTC().Truncate(time.Second)
	writeConfig(t, dir, map[string]any{
		"user_token":  "tb-user-" + generateSecret(),
		"model_token": "tb-model-" + generateSecret(),
		"mcp_token":   "tb-mcp-" + generateSecret(),
		// The model token has no date: an older version wrote it.
		"token_rotated_at": map[string]any{"user": old, "mcp": fresh},
	})

	logs := captureLogs(t)
	cfg := openConfig(t, dir)
	assert.Contains(t, logs.String(), "the user token was last reset 45 days ago")
	assert.NotContains(t, logs.String(), "the mcp token was last reset")
	assert.NotContains(t, logs.String(), "the model token was last reset")
	assert.Equal(t, old, cfg.TokenRotatedAtFor(TokenKindUser))
	assert.WithinDuration(t, time.Now(), cfg.TokenRotatedAtFor(TokenKindModel), time.Minute, "undated token counts from the upgrade")

	// Resetting a token restarts its clock.
	require.NoError(t, cfg.SetUserToken("tb-user-"+generateSecret()))
	assert.WithinDuration(t, time.Now(), cfg.TokenRotatedAtFor(TokenKindUser), time.Minute)
}

func legacyModelToken(t *testing.T) string {
	t.Helper()
	token, err := auth.NewJWTManager("").GenerateToken("tingly-box")
	require.NoError(t, err)
	return "tingly-box-" + token
}

func writeConfig(t *testing.T, dir string, cfg map[string]any) {
	t.Helper()
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.json"), raw, 0600))
}

func TestIsPredictableModelToken(t *testing.T) {
	empty, err := auth.NewJWTManager("").GenerateToken("tingly-box")
	require.NoError(t, err)
	keyed, err := auth.NewJWTManager(generateSecret()).GenerateToken("tingly-box")
	require.NoError(t, err)
	random, err := GenerateModelToken()
	require.NoError(t, err)

	assert.True(t, IsPredictableModelToken("tingly-box-"+empty))
	assert.False(t, IsPredictableModelToken("tingly-box-"+keyed))
	assert.False(t, IsPredictableModelToken(empty), "only the tingly-box- form was ever written")
	assert.False(t, IsPredictableModelToken(random))
	assert.False(t, IsPredictableModelToken(""))
}

func TestIsWeakSecret(t *testing.T) {
	assert.True(t, isWeakSecret(""))
	assert.True(t, isWeakSecret("1796984676282459481"))
	assert.False(t, isWeakSecret(generateSecret()))
	assert.False(t, isWeakSecret("my-own-secret"))
}
