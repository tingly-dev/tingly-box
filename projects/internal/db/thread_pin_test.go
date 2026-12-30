package db

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A pin is the thread's, stored on the backend: SetThreadPinned writes the
// read-only PinnedAt column, leaving UpdatedAt alone (a pin is a metadata
// edit), and a later SaveThread holding an older copy cannot undo it.
func TestThreadPinIsStoredWithoutTouchingUpdatedAt(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "threads.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })

	p := &Project{Name: "Demo", Type: ProjectFolder, Path: t.TempDir()}
	require.NoError(t, store.CreateProject(p))
	th := &Thread{ProjectID: p.ID, Title: "Worker", Status: ThreadIdle}
	require.NoError(t, store.CreateThread(th))

	updatedAt := time.Unix(100, 0)
	require.NoError(t, store.db.Model(&Thread{}).Where("id = ?", th.ID).UpdateColumn("updated_at", updatedAt).Error)

	pinnedAt := time.Now()
	require.NoError(t, store.SetThreadPinned(th.ID, &pinnedAt))
	got, err := store.GetThread(th.ID)
	require.NoError(t, err)
	require.NotNil(t, got.PinnedAt, "the pin is stored")
	assert.WithinDuration(t, pinnedAt, *got.PinnedAt, time.Second)
	assert.Equal(t, updatedAt.Unix(), got.UpdatedAt.Unix(), "a pin does not bump updated_at")

	// A save from a copy read before the pin (a status write, say) keeps it.
	stale := *got
	stale.PinnedAt = nil
	stale.Title = "Renamed"
	require.NoError(t, store.SaveThread(&stale))
	got, err = store.GetThread(th.ID)
	require.NoError(t, err)
	assert.NotNil(t, got.PinnedAt, "SaveThread leaves the read-only pin alone")
	assert.Equal(t, "Renamed", got.Title, "the rest of the save still lands")

	require.NoError(t, store.SetThreadPinned(th.ID, nil))
	got, err = store.GetThread(th.ID)
	require.NoError(t, err)
	assert.Nil(t, got.PinnedAt, "unpinning is stored too")
	assert.ErrorIs(t, store.SetThreadPinned("missing", &pinnedAt), ErrNotFound)
}
