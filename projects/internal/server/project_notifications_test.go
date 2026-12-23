package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// The notification switches live in the project's one config field and are set
// through the project PATCH: a new project answers every kind on both
// channels, a save changes only what it names, and a key this version does not
// know is a 400 rather than a silent no-op.
func TestNotificationSettingsOverTheAPI(t *testing.T) {
	store, c := newServer(t, nil)

	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Quiet"}, &p))
	require.NotNil(t, p.Config, "a project answers its effective config")
	assert.True(t, p.Config.Notifications.Enabled(db.NotifyFailures, db.ChannelBrowser))

	var saved db.Project
	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"config": map[string]any{
		"notifications": map[string]any{"failures": map[string]any{"browser": false}, "permissions": map[string]any{"im": false}},
	}}, &saved))
	assert.False(t, saved.Config.Notifications.Enabled(db.NotifyFailures, db.ChannelBrowser))
	assert.True(t, saved.Config.Notifications.Enabled(db.NotifyFailures, db.ChannelIM))
	assert.False(t, saved.Config.Notifications.Enabled(db.NotifyPermissions, db.ChannelIM))
	assert.True(t, saved.Config.Notifications.Enabled(db.NotifyPermissions, db.ChannelBrowser))
	assert.True(t, saved.Config.Notifications.Enabled(db.NotifyCoordinator, db.ChannelBrowser), "an unnamed kind keeps its value")

	// Stored sparse: only the two switched-off cells are written.
	stored, err := store.GetProject(p.ID)
	require.NoError(t, err)
	assert.JSONEq(t, `{"v":1,"notifications":{"failures":{"browser":false},"permissions":{"im":false}}}`, stored.ConfigJSON)

	// The detail and the list carry the same effective config.
	var detail struct {
		Project db.Project `json:"project"`
	}
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID, nil, &detail))
	assert.False(t, detail.Project.Config.Notifications.Enabled(db.NotifyFailures, db.ChannelBrowser))

	var list struct {
		Projects []db.Project `json:"projects"`
	}
	require.Equal(t, 200, c.do("GET", "/projects", nil, &list))
	require.Len(t, list.Projects, 1)
	assert.False(t, list.Projects[0].Config.Notifications.Enabled(db.NotifyFailures, db.ChannelBrowser))

	// A save that names one cell leaves the other one alone.
	var again db.Project
	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"config": map[string]any{
		"notifications": map[string]any{"failures": map[string]any{"browser": true}},
	}}, &again))
	assert.True(t, again.Config.Notifications.Enabled(db.NotifyFailures, db.ChannelBrowser))
	assert.False(t, again.Config.Notifications.Enabled(db.NotifyPermissions, db.ChannelIM))

	for _, body := range []map[string]any{
		{"config": map[string]any{"notifcations": map[string]any{}}},
		{"config": map[string]any{"notifications": map[string]any{"alerts": map[string]any{"browser": false}}}},
		{"config": map[string]any{"notifications": map[string]any{"failures": map[string]any{"telegram": false}}}},
		{"config": map[string]any{"notifications": map[string]any{"failures": map[string]any{"browser": "no"}}}},
	} {
		assert.Equal(t, 400, c.do("PATCH", "/projects/"+p.ID, body, nil), "%v", body)
	}
}

// The notification switches are project defaults too: they are set through
// PATCH /projects/defaults, a project made afterwards starts from them, and the
// built-in answer (everything on) is untouched.
func TestNotificationSettingsAreProjectDefaults(t *testing.T) {
	_, c, _ := newServerWithService(t, nil)

	var got defaultsBody
	require.Equal(t, 200, c.do("PATCH", "/projects/defaults", map[string]any{"config": map[string]any{
		"notifications": map[string]any{"coordinator": map[string]any{"browser": false}},
	}}, &got))
	require.NotNil(t, got.Defaults.Config)
	assert.False(t, got.Defaults.Config.Notifications.Enabled(db.NotifyCoordinator, db.ChannelBrowser))
	assert.True(t, got.Defaults.Config.Notifications.Enabled(db.NotifyCoordinator, db.ChannelIM))
	assert.True(t, got.Builtin.Config.Notifications.Enabled(db.NotifyCoordinator, db.ChannelBrowser), "the built-in values do not move")

	// project_files reads one project's directories: it is granted per project, never a default.
	assert.Equal(t, 400, c.do("PATCH", "/projects/defaults", map[string]any{"config": map[string]any{"project_files": true}}, nil))

	// A key this version does not know is still a 400.
	assert.Equal(t, 400, c.do("PATCH", "/projects/defaults", map[string]any{"config": map[string]any{"notifcations": map[string]any{}}}, nil))

	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "From defaults"}, &p))
	require.NotNil(t, p.Config)
	assert.False(t, p.Config.Notifications.Enabled(db.NotifyCoordinator, db.ChannelBrowser), "a new project starts from the defaults")

	require.Equal(t, 200, c.do("DELETE", "/projects/defaults", nil, &got))
	assert.True(t, got.Defaults.Config.Notifications.Enabled(db.NotifyCoordinator, db.ChannelBrowser))
}
