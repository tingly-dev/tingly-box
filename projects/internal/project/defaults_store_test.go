package project

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/links"
)

func defaultsService(t *testing.T) (*Service, *db.Store) {
	t.Helper()
	store, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	svc := NewService(store, Layout{Root: t.TempDir()}, Agents{}, testHost{})
	return svc, store
}

// With nothing saved the defaults are the built-in values a new project has
// always had.
func TestDefaultsStartAsBuiltin(t *testing.T) {
	svc, _ := defaultsService(t)
	d, err := svc.Defaults()
	require.NoError(t, err)
	require.Equal(t, BuiltinDefaults(), d)
	require.Equal(t, DefaultPermissionMode, d.ThreadPermissionMode)
	require.Equal(t, db.DefaultMaxRunningThreads, d.MaxRunningThreads)
}

// Saved defaults read back, settings and grants alike; anything else on the
// project handed in (its name, its directories) is not kept.
func TestSaveDefaultsKeepsSettingsAndGrantsOnly(t *testing.T) {
	svc, _ := defaultsService(t)
	d := BuiltinDefaults()
	d.Name, d.Goal, d.Instructions = "not kept", "not kept", "not kept"
	d.Repos = []db.Repo{{Path: "/somewhere"}}
	d.ThreadModel = "claude-sonnet-4-5"
	d.MaxRunningThreads = 6
	d.SkillsHomeOff = true
	d.AutoStartRequests = true
	d.GitHubAuto = []string{links.GitHubPublish}
	require.NoError(t, svc.SaveDefaults(d))

	got, err := svc.Defaults()
	require.NoError(t, err)
	want := BuiltinDefaults()
	want.ThreadModel = "claude-sonnet-4-5"
	want.MaxRunningThreads = 6
	want.SkillsHomeOff = true
	want.AutoStartRequests = true
	want.GitHubAuto = []string{links.GitHubPublish}
	require.Equal(t, want, got)
}

// Only what differs from the built-in values is stored, so a built-in value
// the user never changed keeps following the built-in one.
func TestSaveDefaultsStoresOnlyWhatDiffers(t *testing.T) {
	svc, store := defaultsService(t)
	d := BuiltinDefaults()
	d.ThreadModel = "m"
	require.NoError(t, svc.SaveDefaults(d))
	var raw storedDefaults
	ok, err := store.GetSetting(defaultsKey, &raw)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, 1, raw.V)
	require.Len(t, raw.Values, 1)
	require.Contains(t, raw.Values, "thread_model")
}

// A key the running version does not know (written by a newer one) is kept
// on save, and a value that no longer decodes is skipped, not fatal.
func TestDefaultsKeepUnknownKeysAndSkipBadValues(t *testing.T) {
	svc, store := defaultsService(t)
	require.NoError(t, store.PutSetting(defaultsKey, map[string]any{
		"v":      1,
		"values": map[string]any{"from_the_future": "x", "max_running_threads": "six", "thread_model": "m"},
	}))
	d, err := svc.Defaults()
	require.NoError(t, err)
	require.Equal(t, "m", d.ThreadModel)
	require.Equal(t, db.DefaultMaxRunningThreads, d.MaxRunningThreads)

	d.ThreadEffort = "high"
	require.NoError(t, svc.SaveDefaults(d))
	var raw storedDefaults
	_, err = store.GetSetting(defaultsKey, &raw)
	require.NoError(t, err)
	require.Contains(t, raw.Values, "from_the_future")
	require.Contains(t, raw.Values, "thread_effort")
}

// Reset goes back to the built-in values.
func TestResetDefaults(t *testing.T) {
	svc, _ := defaultsService(t)
	d := BuiltinDefaults()
	d.ThreadModel = "m"
	require.NoError(t, svc.SaveDefaults(d))
	require.NoError(t, svc.ResetDefaults())
	got, err := svc.Defaults()
	require.NoError(t, err)
	require.Equal(t, BuiltinDefaults(), got)
}

// A new project starts from the saved defaults, settings and grants alike;
// what the create request names (name, goal) is its own.
func TestCreateStartsFromTheDefaults(t *testing.T) {
	svc, _ := defaultsService(t)
	d := BuiltinDefaults()
	d.ThreadPermissionMode = "acceptEdits"
	d.ThreadModel = "m"
	d.MaxRunningThreads = 6
	d.SkillsHomeOff = true
	d.AutoStartRequests = true
	d.GitHubAuto = []string{links.GitHubPublish}
	d.CoordinatorAutoAnswer = "delay"
	require.NoError(t, svc.SaveDefaults(d))

	before := time.Now()
	p, err := svc.Create(context.Background(), NewProjectSpec{Name: "P", Goal: "G"})
	require.NoError(t, err)
	require.Equal(t, "P", p.Name)
	require.Equal(t, "G", p.Goal)
	require.Equal(t, "acceptEdits", p.ThreadPermissionMode)
	require.Equal(t, "m", p.ThreadModel)
	require.Equal(t, 6, p.MaxRunningThreads)
	require.True(t, p.SkillsHomeOff)
	require.True(t, p.AutoStartRequests)
	require.Equal(t, []string{links.GitHubPublish}, p.GitHubAuto)
	require.Equal(t, "delay", p.CoordinatorAutoAnswer)
	require.NotNil(t, p.CoordinatorAutoAnswerSince, "auto-answer counts from the project's creation")
	require.False(t, p.CoordinatorAutoAnswerSince.Before(before))

	stored, err := svc.Store.GetProject(p.ID)
	require.NoError(t, err)
	require.Equal(t, "acceptEdits", stored.ThreadPermissionMode)
	require.True(t, stored.AutoStartRequests)
}

// Changing the defaults never changes a project that already exists.
func TestDefaultsDoNotReachExistingProjects(t *testing.T) {
	svc, _ := defaultsService(t)
	p, err := svc.Create(context.Background(), NewProjectSpec{Name: "Before"})
	require.NoError(t, err)
	d := BuiltinDefaults()
	d.MaxRunningThreads = 9
	d.ThreadPermissionMode = "bypassPermissions"
	require.NoError(t, svc.SaveDefaults(d))
	got, err := svc.Store.GetProject(p.ID)
	require.NoError(t, err)
	require.Equal(t, db.DefaultMaxRunningThreads, got.MaxRunningThreads)
	require.Equal(t, DefaultPermissionMode, got.ThreadPermissionMode)
}

// A default that no longer works here (a profile that was removed, a
// sandbox this build does not know) falls back to the built-in value rather
// than making the new project fail on its first turn.
func TestCreateDropsDefaultsThatNoLongerWork(t *testing.T) {
	svc, _ := defaultsService(t)
	d := BuiltinDefaults()
	d.ThreadProfile = "gone"
	d.CoordinatorProfile = "gone"
	d.ThreadSandbox = "no-such-runtime"
	d.ThreadModel = "kept"
	require.NoError(t, svc.SaveDefaults(d))
	p, err := svc.Create(context.Background(), NewProjectSpec{Name: "P"})
	require.NoError(t, err)
	require.Empty(t, p.ThreadProfile)
	require.Empty(t, p.CoordinatorProfile)
	require.Empty(t, p.ThreadSandbox)
	require.Equal(t, "kept", p.ThreadModel)
}

// A working folder is not a project: the defaults do not apply to it.
func TestDefaultsSkipFolders(t *testing.T) {
	svc, _ := defaultsService(t)
	d := BuiltinDefaults()
	d.AutoStartRequests = true
	require.NoError(t, svc.SaveDefaults(d))
	f, err := svc.Create(context.Background(), NewProjectSpec{Type: db.ProjectFolder, Path: realTempDir(t)})
	require.NoError(t, err)
	require.False(t, f.AutoStartRequests)
}

// The defaults carry the notification switches but never the one grant in the
// config: a new project reads its directories from the web only if asked to.
func TestCreateFromDefaultsDropsTheProjectFilesGrant(t *testing.T) {
	svc, _ := defaultsService(t)
	d := BuiltinDefaults()
	d.ConfigJSON = `{"v":1,"notifications":{"coordinator":{"browser":false}},"project_files":true}`
	require.NoError(t, svc.SaveDefaults(d))
	p, err := svc.Create(context.Background(), NewProjectSpec{Name: "P"})
	require.NoError(t, err)
	cfg := db.ParseProjectConfig(p.ConfigJSON)
	require.False(t, cfg.ProjectFiles)
	require.False(t, cfg.Notifications.Enabled(db.NotifyCoordinator, db.ChannelBrowser), "the notification switch came along")
}
