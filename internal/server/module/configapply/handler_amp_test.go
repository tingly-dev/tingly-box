package configapply

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/config"
)

func ampTestConfig() *config.Config {
	cfg := &config.Config{}
	cfg.ServerListenHost = "127.0.0.1"
	cfg.ServerPort = 12580
	return cfg
}

func isolateAmpHandlerHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return home
}

func seedAmpCanonicalKey(t *testing.T, home, key string) {
	t.Helper()
	path := filepath.Join(home, ".local", "share", "amp", "secrets.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, []byte(`{"apiKey@https://ampcode.com/":"`+key+`"}`), 0600))
}

func TestApplyAmpConfigFromState_CopiesAmpKey(t *testing.T) {
	home := isolateAmpHandlerHome(t)
	seedAmpCanonicalKey(t, home, "sgamp_canonical")
	cfg := ampTestConfig()
	router := gin.New()
	router.POST("/config/apply/amp", NewHandler(cfg).ApplyAmpConfigFromState)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/config/apply/amp", nil))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var response ApplyAmpConfigResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	require.True(t, response.Success, response.Message)
	assert.Equal(t, "http://127.0.0.1:12580", response.URL)

	settingsData, err := os.ReadFile(filepath.Join(home, ".config", "amp", "settings.json"))
	require.NoError(t, err)
	var settings map[string]interface{}
	require.NoError(t, json.Unmarshal(settingsData, &settings))
	assert.Equal(t, "http://127.0.0.1:12580", settings["amp.url"])

	secretsData, err := os.ReadFile(filepath.Join(home, ".local", "share", "amp", "secrets.json"))
	require.NoError(t, err)
	var secrets map[string]interface{}
	require.NoError(t, json.Unmarshal(secretsData, &secrets))
	assert.Equal(t, "sgamp_canonical", secrets["apiKey@http://127.0.0.1:12580"])
}

func TestApplyAmpConfigFromState_NoAmpKeyFails(t *testing.T) {
	home := isolateAmpHandlerHome(t)
	cfg := ampTestConfig()
	router := gin.New()
	router.POST("/config/apply/amp", NewHandler(cfg).ApplyAmpConfigFromState)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/config/apply/amp", nil))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var response ApplyAmpConfigResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	assert.False(t, response.Success)
	assert.Contains(t, response.Message, "amp login")
	assert.NoFileExists(t, filepath.Join(home, ".config", "amp", "settings.json"), "a failed apply must not write amp.url")
}

func TestGetAmpConfigStatus_States(t *testing.T) {
	home := isolateAmpHandlerHome(t)
	seedAmpCanonicalKey(t, home, "sgamp_canonical")
	cfg := ampTestConfig()
	handler := NewHandler(cfg)
	router := gin.New()
	router.GET("/config/amp/status", handler.GetAmpConfigStatus)

	read := func() ClientConfigStatusResponse {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/config/amp/status", nil))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var response ClientConfigStatusResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
		return response
	}

	assert.Equal(t, ClientConfigNotApplied, read().State)

	applyRouter := gin.New()
	applyRouter.POST("/config/apply/amp", handler.ApplyAmpConfigFromState)
	applyRouter.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/config/apply/amp", nil))
	assert.Equal(t, ClientConfigApplied, read().State)

	// The local credential no longer matches the machine's Amp key.
	secretsPath := filepath.Join(home, ".local", "share", "amp", "secrets.json")
	require.NoError(t, os.WriteFile(secretsPath, []byte(`{"apiKey@https://ampcode.com/":"sgamp_canonical","apiKey@http://127.0.0.1:12580":"sgamp_stale"}`), 0600))
	outdated := read()
	assert.Equal(t, ClientConfigOutdated, outdated.State)
	require.Len(t, outdated.Differences, 1)
	assert.NotContains(t, outdated.Differences[0].Applied, "sgamp_stale")

	// amp.url pointing somewhere else means this gateway is not applied.
	settingsPath := filepath.Join(home, ".config", "amp", "settings.json")
	require.NoError(t, os.WriteFile(settingsPath, []byte(`{"amp.url":"https://ampcode.com"}`), 0644))
	assert.Equal(t, ClientConfigNotApplied, read().State)
}

func TestGetAmpConfigPreview_UsesBrowserAddressAndHidesKey(t *testing.T) {
	home := isolateAmpHandlerHome(t)
	seedAmpCanonicalKey(t, home, "sgamp_secret_value")
	cfg := ampTestConfig()
	router := gin.New()
	router.POST("/config/preview/amp", NewHandler(cfg).GetAmpConfigPreview)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/config/preview/amp",
		strings.NewReader(`{"baseUrl":"https://tb.example.com:8443"}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var response AmpConfigPreviewResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	require.True(t, response.Success, response.Message)
	assert.Equal(t, "https://tb.example.com:8443", response.URL)
	assert.True(t, response.HasKey)
	assert.Contains(t, response.SettingsJSON, "https://tb.example.com:8443")
	assert.Contains(t, response.SecretsJSON, "apiKey@https://tb.example.com:8443")
	assert.NotContains(t, response.SecretsJSON, "sgamp_secret_value", "the Amp API key must not be echoed")
}
