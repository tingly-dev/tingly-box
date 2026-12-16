package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Amp's amp.url override copies the user's Amp API key (sgamp_...) to the
// local URL. These tests write into a throwaway HOME.

func isolateAmpHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return home
}

func readJSONFile(t *testing.T, path string) map[string]interface{} {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	doc := map[string]interface{}{}
	require.NoError(t, json.Unmarshal(data, &doc))
	return doc
}

func seedAmpSecrets(t *testing.T, home, content string) string {
	t.Helper()
	path := filepath.Join(home, ".local", "share", "amp", "secrets.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0600))
	return path
}

func TestAmpPaths_DefaultLocations(t *testing.T) {
	home := isolateAmpHome(t)

	settingsPath, err := AmpSettingsPath()
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(home, ".config", "amp", "settings.json"), settingsPath)

	secretsPath, err := AmpSecretsPath()
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(home, ".local", "share", "amp", "secrets.json"), secretsPath)
}

func TestReadAmpApiKey(t *testing.T) {
	home := isolateAmpHome(t)

	key, err := ReadAmpApiKey()
	require.NoError(t, err)
	assert.Empty(t, key, "no secrets file means Amp is not logged in")

	seedAmpSecrets(t, home, `{"apiKey@https://ampcode.com/":"sgamp_canonical","apiKey@https://other/":"other"}`)
	key, err = ReadAmpApiKey()
	require.NoError(t, err)
	assert.Equal(t, "sgamp_canonical", key)

	// Entries under other URLs are not login state (they can be the gateway
	// copy Apply wrote), so they are not used as the key source.
	seedAmpSecrets(t, home, `{"apiKey@https://other/":"sgamp_other","apiKey@http://127.0.0.1:12580":"sgamp_gateway"}`)
	key, err = ReadAmpApiKey()
	require.NoError(t, err)
	assert.Empty(t, key)
}

func TestApplyAmpSettingsAndSecrets_CopiesAmpKey(t *testing.T) {
	home := isolateAmpHome(t)
	const url = "http://127.0.0.1:12580"
	secretsPath := seedAmpSecrets(t, home, `{"apiKey@https://ampcode.com/":"sgamp_canonical"}`)

	settings, err := ApplyAmpSettings(url)
	require.NoError(t, err)
	require.True(t, settings.Success, settings.Message)

	secrets, err := ApplyAmpSecrets(url, "sgamp_canonical")
	require.NoError(t, err)
	require.True(t, secrets.Success, secrets.Message)

	doc := readJSONFile(t, filepath.Join(home, ".config", "amp", "settings.json"))
	assert.Equal(t, url, doc["amp.url"])

	secretDoc := readJSONFile(t, secretsPath)
	assert.Equal(t, "sgamp_canonical", secretDoc[ampSecretsKey(url)])
	assert.Equal(t, "sgamp_canonical", secretDoc["apiKey@https://ampcode.com/"])

	info, err := os.Stat(secretsPath)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0600), info.Mode().Perm())
}

func TestApplyAmpSecrets_RefusesEmptyKey(t *testing.T) {
	isolateAmpHome(t)
	result, err := ApplyAmpSecrets("http://127.0.0.1:12580", "")
	require.NoError(t, err)
	assert.False(t, result.Success)
	assert.Contains(t, result.Message, "amp login")
}

func TestApplyAmpSettings_PreservesUnrelatedSettingsAndIsIdempotent(t *testing.T) {
	home := isolateAmpHome(t)
	dir := filepath.Join(home, ".config", "amp")
	require.NoError(t, os.MkdirAll(dir, 0755))
	path := filepath.Join(dir, "settings.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"$schema":"https://ampcode.com/cli-settings.schema.json","amp.showCosts":false}`), 0644))

	first, err := ApplyAmpSettings("http://127.0.0.1:12580")
	require.NoError(t, err)
	require.True(t, first.Success, first.Message)
	assert.True(t, first.Updated)
	assert.NotEmpty(t, first.BackupPath)

	doc := readJSONFile(t, path)
	assert.Equal(t, "http://127.0.0.1:12580", doc["amp.url"])
	assert.Equal(t, false, doc["amp.showCosts"])

	before, err := os.ReadFile(path)
	require.NoError(t, err)
	second, err := ApplyAmpSettings("http://127.0.0.1:12580")
	require.NoError(t, err)
	require.True(t, second.Success, second.Message)
	assert.Empty(t, second.BackupPath, "unchanged file must not be rewritten")
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, before, after)
}

func TestApplyAmpSettings_RefusesJSONC(t *testing.T) {
	home := isolateAmpHome(t)
	dir := filepath.Join(home, ".config", "amp")
	require.NoError(t, os.MkdirAll(dir, 0755))
	jsonc := []byte("{\n  // keep me\n  \"amp.showCosts\": true\n}\n")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "settings.jsonc"), jsonc, 0644))

	result, err := ApplyAmpSettings("http://127.0.0.1:12580")
	require.NoError(t, err)
	assert.False(t, result.Success)
	assert.Contains(t, result.Message, "settings.jsonc")
	assert.NoFileExists(t, filepath.Join(dir, "settings.json"))
}

func TestCompareAmpConfig(t *testing.T) {
	const url = "http://127.0.0.1:12580"
	const key = "sgamp_canonical_key"

	tests := []struct {
		name    string
		applied AmpAppliedState
		want    string
		diffs   int
	}{
		{name: "no settings", applied: AmpAppliedState{}, want: ClientConfigNotApplied},
		{name: "other backend", applied: AmpAppliedState{Configured: true, URL: "https://ampcode.com", HasKey: true, Key: key}, want: ClientConfigNotApplied},
		{name: "missing key", applied: AmpAppliedState{Configured: true, URL: url}, want: ClientConfigOutdated, diffs: 1},
		{name: "stale key", applied: AmpAppliedState{Configured: true, URL: url, HasKey: true, Key: "sgamp_old_value_123"}, want: ClientConfigOutdated, diffs: 1},
		{name: "applied", applied: AmpAppliedState{Configured: true, URL: url, HasKey: true, Key: key}, want: ClientConfigApplied},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state, diffs := CompareAmpConfig(tt.applied, url, key)
			assert.Equal(t, tt.want, state)
			assert.Len(t, diffs, tt.diffs)
			for _, d := range diffs {
				assert.NotContains(t, d.Applied, key)
				assert.NotContains(t, d.Expected, key)
			}
		})
	}
}
