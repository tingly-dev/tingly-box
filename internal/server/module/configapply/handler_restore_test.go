package configapply

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/server/module"
	"github.com/tingly-dev/tingly-box/swagger"
)

// backupTestEnv points HOME at a temp dir and returns the real path of
// ~/.claude/settings.json.
func backupTestEnv(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return filepath.Join(home, ".claude", "settings.json")
}

// writeTestBackup writes a backup file for originalPath into its backup
// directory with the given timestamp and content.
func writeTestBackup(t *testing.T, originalPath string, ts time.Time, content string) string {
	t.Helper()
	backupDir := filepath.Join(filepath.Dir(originalPath), "backup")
	require.NoError(t, os.MkdirAll(backupDir, 0o755))
	ext := filepath.Ext(originalPath)
	name := filepath.Base(originalPath) + ".bak-" + ts.Format("20060102-150405") + ext
	path := filepath.Join(backupDir, name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

func writeTestConfig(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func backupTestRouter(h *Handler) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/config/backups/:configType", h.ListConfigBackups)
	router.DELETE("/config/backups/:configType", h.DeleteConfigBackup)
	router.POST("/config/restore/opencode", h.RestoreOpenCodeConfig)
	router.POST("/config/restore/:configType", h.RestoreConfigBackup)
	return router
}

func TestListConfigBackups_ListsBackupsNewestFirst(t *testing.T) {
	settings := backupTestEnv(t)
	tsOld := time.Date(2026, 1, 1, 10, 0, 0, 0, time.Local)
	tsNew := time.Date(2026, 1, 2, 10, 0, 0, 0, time.Local)
	older := writeTestBackup(t, settings, tsOld, `not json`)
	newer := writeTestBackup(t, settings, tsNew, `{"env":{"A":"1"}}`)

	router := backupTestRouter(NewHandler(nil))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/config/backups/claude_settings", nil))

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp ConfigBackupsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.True(t, resp.Success)
	assert.Equal(t, "claude_settings", resp.ConfigType)
	assert.Equal(t, "~/.claude/settings.json", resp.TargetPath)
	require.Len(t, resp.Backups, 2)
	assert.Equal(t, newer, resp.Backups[0].Path)
	assert.True(t, resp.Backups[0].Timestamp.Equal(tsNew))
	assert.Equal(t, int64(len(`{"env":{"A":"1"}}`)), resp.Backups[0].Size)
	assert.True(t, resp.Backups[0].IsRestorable)
	assert.Equal(t, older, resp.Backups[1].Path)
	assert.False(t, resp.Backups[1].IsRestorable, "a backup that is not valid JSON is listed but not restorable")
}

func TestListConfigBackups_EmptyListIsJSONArray(t *testing.T) {
	backupTestEnv(t)
	router := backupTestRouter(NewHandler(nil))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/config/backups/claude_onboarding", nil))

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"backups":[]`)
	var resp ConfigBackupsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.True(t, resp.Success)
	assert.Equal(t, "~/.claude.json", resp.TargetPath)
	assert.Empty(t, resp.Backups)
}

func TestListConfigBackups_UnknownTypeIs400(t *testing.T) {
	backupTestEnv(t)
	router := backupTestRouter(NewHandler(nil))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/config/backups/nope", nil))

	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "unknown config type")
}

func TestRestoreConfigBackup_RestoresChosenBackup(t *testing.T) {
	settings := backupTestEnv(t)
	writeTestConfig(t, settings, `{"env":{"A":"current"}}`)
	ts := time.Date(2026, 1, 1, 10, 0, 0, 0, time.Local)
	backup := writeTestBackup(t, settings, ts, `{"env":{"A":"old"}}`)

	h := NewHandler(nil)
	changed := 0
	h.OnAgentConfigChanged(func() { changed++ })
	router := backupTestRouter(h)

	body, _ := json.Marshal(RestoreBackupRequest{BackupPath: backup})
	req := httptest.NewRequest(http.MethodPost, "/config/restore/claude_settings", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp RestoreBackupResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.True(t, resp.Success)
	assert.Equal(t, "~/.claude/settings.json", resp.RestoredPath)
	assert.Equal(t, backup, resp.RestoredFrom)
	require.NotEmpty(t, resp.BackupPath, "the live config is backed up before restoring")
	assert.Equal(t, 1, changed, "restoring the main settings tells the host")

	data, err := os.ReadFile(settings)
	require.NoError(t, err)
	assert.Equal(t, `{"env":{"A":"old"}}`, string(data))

	pre, err := os.ReadFile(resp.BackupPath)
	require.NoError(t, err)
	assert.Equal(t, `{"env":{"A":"current"}}`, string(pre))
}

func TestRestoreConfigBackup_BadRequests(t *testing.T) {
	settings := backupTestEnv(t)
	writeTestConfig(t, settings, `{"env":{"A":"current"}}`)
	notBackup := filepath.Join(filepath.Dir(settings), "settings.json")
	router := backupTestRouter(NewHandler(nil))

	cases := []struct {
		name string
		path string
		body string
	}{
		{"missing body", "/config/restore/claude_settings", ``},
		{"malformed body", "/config/restore/claude_settings", `not-json`},
		{"empty backupPath", "/config/restore/claude_settings", `{}`},
		{"path is not a backup", "/config/restore/claude_settings", mustJSON(t, RestoreBackupRequest{BackupPath: notBackup})},
		{"unknown config type", "/config/restore/nope", mustJSON(t, RestoreBackupRequest{BackupPath: notBackup})},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			assert.Contains(t, w.Body.String(), `"success":false`)
			data, err := os.ReadFile(settings)
			require.NoError(t, err)
			assert.Equal(t, `{"env":{"A":"current"}}`, string(data), "failed restore must not touch the live config")
		})
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return string(b)
}

// A backup of another Claude file must not be restorable through the settings
// endpoint even though the request body carries a valid backup path.
func TestRestoreConfigBackup_RejectsBackupOfAnotherConfig(t *testing.T) {
	settings := backupTestEnv(t)
	writeTestConfig(t, settings, `{"env":{"A":"current"}}`)
	onboarding := filepath.Join(filepath.Dir(filepath.Dir(settings)), ".claude.json")
	foreign := writeTestBackup(t, onboarding, time.Date(2026, 1, 1, 10, 0, 0, 0, time.Local), `{}`)

	router := backupTestRouter(NewHandler(nil))
	req := httptest.NewRequest(http.MethodPost, "/config/restore/claude_settings",
		bytes.NewBufferString(mustJSON(t, RestoreBackupRequest{BackupPath: foreign})))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"success":false`)
}

// POST /config/restore/opencode is both the legacy "restore the most recent
// backup" endpoint and the config-type restore endpoint: a body with
// backupPath picks that backup; an empty body keeps the legacy flow.
func TestRestoreOpenCodeConfig_WithBackupPathRestoresChosenBackup(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	opencode := filepath.Join(home, ".config", "opencode", "opencode.json")
	writeTestConfig(t, opencode, `{"provider":{"current":{}}}`)
	ts := time.Date(2026, 1, 1, 10, 0, 0, 0, time.Local)
	backup := writeTestBackup(t, opencode, ts, `{"provider":{"old":{}}}`)
	writeTestBackup(t, opencode, ts.Add(time.Hour), `{"provider":{"newer":{}}}`)

	router := backupTestRouter(NewHandler(nil))
	req := httptest.NewRequest(http.MethodPost, "/config/restore/opencode",
		bytes.NewBufferString(mustJSON(t, RestoreBackupRequest{BackupPath: backup})))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp RestoreBackupResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.True(t, resp.Success)
	assert.Equal(t, "~/.config/opencode/opencode.json", resp.RestoredPath)
	assert.Equal(t, backup, resp.RestoredFrom)

	data, err := os.ReadFile(opencode)
	require.NoError(t, err)
	assert.Equal(t, `{"provider":{"old":{}}}`, string(data))
}

func TestDeleteConfigBackup_DeletesChosenBackup(t *testing.T) {
	settings := backupTestEnv(t)
	ts := time.Date(2026, 1, 1, 10, 0, 0, 0, time.Local)
	backup := writeTestBackup(t, settings, ts, `{"env":{}}`)
	keep := writeTestBackup(t, settings, ts.Add(time.Hour), `{"env":{}}`)

	router := backupTestRouter(NewHandler(nil))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodDelete,
		"/config/backups/claude_settings?backupPath="+url.QueryEscape(backup), nil))

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp DeleteConfigBackupResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.True(t, resp.Success)
	_, err := os.Stat(backup)
	assert.True(t, os.IsNotExist(err), "deleted backup should be gone")
	_, err = os.Stat(keep)
	assert.NoError(t, err, "other backups stay")
}

func TestDeleteConfigBackup_BadRequests(t *testing.T) {
	settings := backupTestEnv(t)
	ts := time.Date(2026, 1, 1, 10, 0, 0, 0, time.Local)
	backup := writeTestBackup(t, settings, ts, `{"env":{}}`)
	router := backupTestRouter(NewHandler(nil))

	for _, tc := range []struct{ name, target string }{
		{"missing backupPath", "/config/backups/claude_settings"},
		{"path is not a backup", "/config/backups/claude_settings?backupPath=" + url.QueryEscape(settings)},
		{"unknown config type", "/config/backups/nope?backupPath=" + url.QueryEscape(backup)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, tc.target, nil))
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			assert.Contains(t, w.Body.String(), `"success":false`)
		})
	}
	_, err := os.Stat(backup)
	assert.NoError(t, err, "rejected deletes must not remove backups")
}

// The backup routes are mounted alongside the existing static restore routes
// through RegisterRoutes; this also guards the gin static-vs-param coexistence.
func TestRegisterRoutes_ConfigBackupEndpointsAreMounted(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
	require.NoError(t, err)

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	manager := swagger.NewRouteManager(engine)
	NewHandler(cfg).RegisterRoutes(&module.Routes{V1: manager.NewGroup("api", "v1", "")})

	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, "/api/v1/config/backups/claude_settings", http.StatusOK},
		{http.MethodGet, "/api/v1/config/backups/opencode", http.StatusOK},
		{http.MethodGet, "/api/v1/config/backups/nope", http.StatusBadRequest},
		{http.MethodDelete, "/api/v1/config/backups/claude_settings", http.StatusBadRequest},
		{http.MethodPost, "/api/v1/config/restore/claude_settings", http.StatusBadRequest},
		{http.MethodPost, "/api/v1/config/restore/claude_onboarding", http.StatusBadRequest},
	} {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		assert.Equal(t, tc.status, w.Code, "%s %s: %s", tc.method, tc.path, w.Body.String())
	}
}
