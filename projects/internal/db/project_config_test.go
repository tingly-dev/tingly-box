package db

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/sqlite"
	"gorm.io/gorm"
)

// A project that never set a config is told everything, on both channels: the
// behaviour every project had before the setting.
func TestAParseEmptyConfigTellsEverything(t *testing.T) {
	for _, raw := range []string{"", "  ", "null", "not json", `{"v":1}`, `{"notifications":null}`} {
		cfg := ParseProjectConfig(raw)
		for _, kind := range NotificationKinds {
			for _, channel := range NotificationChannels {
				assert.True(t, cfg.Notifications.Enabled(kind, channel), "raw %q: %s on %s", raw, kind, channel)
			}
		}
	}
}

// A stored value overrides only its own cell; the rest stay on, including a
// kind this version does not know (it is simply not readable).
func TestParseConfigMergesDefaults(t *testing.T) {
	cfg := ParseProjectConfig(`{"notifications":{"failures":{"browser":false},"future_kind":{"browser":false}}}`)
	assert.False(t, cfg.Notifications.Enabled(NotifyFailures, ChannelBrowser))
	assert.True(t, cfg.Notifications.Enabled(NotifyFailures, ChannelIM), "the other channel of the same kind is untouched")
	assert.True(t, cfg.Notifications.Enabled(NotifyCoordinator, ChannelBrowser))
	assert.False(t, cfg.Notifications.Enabled(NotificationKind("future_kind"), ChannelBrowser), "an unknown kind is never sent")
}

// The writer stores only what differs from the default, and keeps every key
// this version does not know — a newer version's setting survives a save.
func TestApplyConfigWritesSparselyAndKeepsUnknownKeys(t *testing.T) {
	stored := `{"v":1,"notifications":{"threads":{"im":false},"future_kind":{"browser":false}},"future_setting":{"x":1}}`
	patch := ConfigPatch{Notifications: &NotificationPatch{Failures: &ChannelPatch{IM: boolPtr(false)}}}
	out, err := ApplyConfig(stored, patch)
	require.NoError(t, err)

	var got struct {
		Notifications map[string]map[string]bool `json:"notifications"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	assert.False(t, got.Notifications["failures"]["im"])
	assert.NotContains(t, got.Notifications["failures"], "browser", "a default value is not written")
	assert.NotContains(t, got.Notifications["coordinator"], "browser")
	var top map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(out), &top))
	assert.JSONEq(t, `{"x":1}`, string(top["future_setting"]), "an unknown top-level setting is kept")
	assert.Contains(t, string(top["notifications"]), "future_kind", "an unknown kind is kept")
	assert.Contains(t, string(top["v"]), "1")

	// Turning it back on leaves nothing for that kind, and the keys this
	// version does not know are still there.
	back, err := ApplyConfig(out, ConfigPatch{Notifications: &NotificationPatch{Failures: &ChannelPatch{IM: boolPtr(true)}}})
	require.NoError(t, err)
	var again struct {
		Notifications map[string]map[string]bool `json:"notifications"`
	}
	require.NoError(t, json.Unmarshal([]byte(back), &again))
	assert.NotContains(t, again.Notifications, "failures")
	assert.Contains(t, again.Notifications, "future_kind")
	assert.False(t, again.Notifications["threads"]["im"], "another save keeps a value it did not name")

	// With every known value at its default and no unknown key left, the
	// section itself goes.
	bare, err := ApplyConfig(`{"v":1,"notifications":{"threads":{"im":false}}}`, ConfigPatch{Notifications: &NotificationPatch{Threads: &ChannelPatch{IM: boolPtr(true)}}})
	require.NoError(t, err)
	assert.NotContains(t, bare, "notifications")
}

// A patch names only settings this version knows; anything else is an error
// rather than a silent no-op.
func TestConfigPatchRefusesUnknownKeys(t *testing.T) {
	for _, body := range []string{
		`{"notifcations":{}}`,
		`{"notifications":{"coordinatorr":{"browser":false}}}`,
		`{"notifications":{"coordinator":{"telegram":false}}}`,
		`{"notifications":{"coordinator":{"browser":"no"}}}`,
		`{"notifications":[]}`,
	} {
		var p ConfigPatch
		err := json.Unmarshal([]byte(body), &p)
		assert.Error(t, err, body)
	}

	var p ConfigPatch
	require.NoError(t, json.Unmarshal([]byte(`{"notifications":{"coordinator":{"browser":false,"im":true}}}`), &p))
	require.NotNil(t, p.Notifications)
	require.NotNil(t, p.Notifications.Coordinator)
	assert.False(t, *p.Notifications.Coordinator.Browser)
	assert.True(t, *p.Notifications.Coordinator.IM)
}

// A Project with no config says yes; the method is what the IM relay asks.
func TestProjectNotifyDefaultsOn(t *testing.T) {
	p := &Project{}
	assert.True(t, p.Notify(NotifyPermissions, ChannelIM))
	p.ConfigJSON = `{"notifications":{"permissions":{"im":false}}}`
	assert.False(t, p.Notify(NotifyPermissions, ChannelIM))
	assert.True(t, p.Notify(NotifyPermissions, ChannelBrowser))
}

func TestUnreadableStoredConfigReadsAsDefaultsAndIsReplacedOnSave(t *testing.T) {
	out, err := ApplyConfig("}{", ConfigPatch{Notifications: &NotificationPatch{Threads: &ChannelPatch{IM: boolPtr(false)}}})
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(out, `{"notifications"`), out)
	assert.False(t, ParseProjectConfig(out).Notifications.Enabled(NotifyThreads, ChannelIM))
}

func boolPtr(b bool) *bool { return &b }

// A database from before the config column gets it as empty text: every per
// project config setting reads its default, notifications all on as before.
func TestProjectsFromBeforeTheConfigColumnReadDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.db")
	store, err := Open(path)
	require.NoError(t, err)
	p := &Project{Name: "Old", ConfigJSON: `{"v":1,"notifications":{"failures":{"browser":false}}}`}
	require.NoError(t, store.CreateProjectWithMain(p, &Thread{Origin: "user"}, ""))
	require.NoError(t, store.Close())

	g, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, g.Exec("ALTER TABLE projects DROP COLUMN config_json").Error)
	sqlDB, err := g.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())

	store, err = Open(path)
	require.NoError(t, err)
	defer store.Close()
	got, err := store.GetProject(p.ID)
	require.NoError(t, err)
	assert.Empty(t, got.ConfigJSON)
	assert.True(t, got.Notify(NotifyFailures, ChannelBrowser))
	var nulls int64
	require.NoError(t, store.db.Raw("SELECT COUNT(*) FROM projects WHERE config_json IS NULL").Scan(&nulls).Error)
	assert.Zero(t, nulls)
}

// Project files are off until a project turns them on; turning them off again
// leaves nothing stored, and the switch keeps the other settings.
func TestProjectFilesAreOffByDefault(t *testing.T) {
	assert.False(t, ParseProjectConfig("").ProjectFiles)
	assert.False(t, (&Project{}).ProjectFilesOn())

	var patch ConfigPatch
	require.NoError(t, json.Unmarshal([]byte(`{"project_files":true}`), &patch))
	raw, err := ApplyConfig(`{"v":1,"notifications":{"failures":{"im":false}},"later":1}`, patch)
	require.NoError(t, err)
	got := ParseProjectConfig(raw)
	assert.True(t, got.ProjectFiles)
	assert.False(t, got.Notifications.Enabled(NotifyFailures, ChannelIM))
	assert.True(t, (&Project{ConfigJSON: raw}).ProjectFilesOn())

	require.NoError(t, json.Unmarshal([]byte(`{"project_files":false}`), &patch))
	raw, err = ApplyConfig(raw, patch)
	require.NoError(t, err)
	assert.NotContains(t, raw, "project_files")
	assert.Contains(t, raw, `"later":1`)
	assert.Error(t, json.Unmarshal([]byte(`{"project_files":"yes"}`), &patch))
}
