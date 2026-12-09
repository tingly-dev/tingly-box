package project

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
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
	d.GitHubAuto = []string{GitHubPublish}
	require.NoError(t, svc.SaveDefaults(d))

	got, err := svc.Defaults()
	require.NoError(t, err)
	want := BuiltinDefaults()
	want.ThreadModel = "claude-sonnet-4-5"
	want.MaxRunningThreads = 6
	want.SkillsHomeOff = true
	want.AutoStartRequests = true
	want.GitHubAuto = []string{GitHubPublish}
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
