package project

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

func cleanupSession(t *testing.T, f *testFixture, folder string) *db.Thread {
	t.Helper()
	p, err := f.store.OpenFolder(folder, "")
	require.NoError(t, err)
	th := &db.Thread{ProjectID: p.ID, Agent: db.AgentClaudeCode, Cwd: folder, Title: "session", Status: db.ThreadIdle}
	require.NoError(t, f.store.CreateThread(th))
	return th
}

func cleanupFile(t *testing.T, path string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte("keep or remove me"), 0o600))
}

func TestSessionPinAndDeletePreserveOriginalAndSharedFiles(t *testing.T) {
	f := newFixture(t, func(*enginetest.Turn) error { return nil })
	th := cleanupSession(t, f, realTempDir(t))
	other := cleanupSession(t, f, th.Cwd)
	layout := f.threads.layout
	original := filepath.Join(th.Cwd, "source.go")
	scratch := filepath.Join(layout.TmpDir(th.ProjectID, th.ID), "large.tmp")
	settings := layout.SessionSettingsFile(th.ID)
	shared := filepath.Join(layout.LibraryDir(th.ProjectID), "shared.txt")
	otherScratch := filepath.Join(layout.TmpDir(other.ProjectID, other.ID), "keep.tmp")
	for _, path := range []string{original, scratch, settings, shared, otherScratch} {
		cleanupFile(t, path)
	}
	require.NoError(t, f.store.AddThreadEvent(&db.ThreadEvent{ThreadID: th.ID, Kind: db.EvUser, Content: "history"}))
	pinned, err := f.threads.SetSessionPinned(th.ID, true)
	require.NoError(t, err)
	assert.True(t, pinned.Pinned)
	assert.WithinDuration(t, th.UpdatedAt, pinned.UpdatedAt, 0)
	require.ErrorContains(t, f.threads.Delete(th.ID, DeleteSpec{}), "unpin")
	require.FileExists(t, scratch)
	_, err = f.threads.SetSessionPinned(th.ID, false)
	require.NoError(t, err)
	require.NoError(t, f.threads.Delete(th.ID, DeleteSpec{}), "no archive is needed for a folder session")
	_, err = f.store.GetThread(th.ID)
	require.ErrorIs(t, err, db.ErrNotFound)
	events, err := f.store.ListThreadEvents(th.ID)
	require.NoError(t, err)
	assert.Empty(t, events)
	assert.NoFileExists(t, scratch)
	assert.NoFileExists(t, settings)
	for _, path := range []string{original, shared, otherScratch} {
		assert.FileExists(t, path)
	}
	_, err = f.store.GetThread(other.ID)
	require.NoError(t, err)
}

func TestSessionDeleteRefusesActiveQueuedAndBackgroundWork(t *testing.T) {
	for _, status := range []string{db.ThreadWorking, db.ThreadWaiting, "queued", "background", "pending"} {
		t.Run(status, func(t *testing.T) {
			f := newFixture(t, func(*enginetest.Turn) error { return nil })
			th := cleanupSession(t, f, realTempDir(t))
			switch status {
			case "queued":
				th.Queued = true
			case "background":
				f.threads.backgroundCount = func(string) int { return 1 }
			case "pending":
				require.NoError(t, f.store.AddWorkerInput(&db.ThreadEvent{ThreadID: th.ID, Kind: db.EvQueued, Content: "later"}))
			default:
				th.Status = status
			}
			require.NoError(t, f.store.SaveThread(th))
			var blocked *BlockedArchive
			require.ErrorAs(t, f.threads.DeleteSession(th.ID), &blocked)
			_, err := f.store.GetThread(th.ID)
			require.NoError(t, err)
		})
	}
}

func TestFolderDeleteChecksEverySessionAndConfirmedScope(t *testing.T) {
	f := newFixture(t, func(*enginetest.Turn) error { return nil })
	th := cleanupSession(t, f, realTempDir(t))
	other := cleanupSession(t, f, th.Cwd)
	ids := []string{th.ID, other.ID}
	p, err := f.store.GetProject(th.ProjectID)
	require.NoError(t, err)
	p.Starred = true
	require.NoError(t, f.store.SaveProject(p))
	require.ErrorContains(t, f.threads.DeleteFolder(p.ID, ids), "unpin the workdir")
	p.Starred = false
	require.NoError(t, f.store.SaveProject(p))
	require.ErrorContains(t, f.threads.DeleteFolder(p.ID, []string{th.ID}), "sessions changed")
	_, err = f.threads.SetSessionPinned(other.ID, true)
	require.NoError(t, err)
	require.ErrorContains(t, f.threads.DeleteFolder(p.ID, ids), "unpin the session")
	_, err = f.store.GetThread(th.ID)
	require.NoError(t, err, "all blockers are checked before any deletion")
	_, err = f.threads.SetSessionPinned(other.ID, false)
	require.NoError(t, err)
	original := filepath.Join(p.Path, "keep.txt")
	owned := filepath.Join(f.threads.layout.LibraryDir(p.ID), "upload.txt")
	cleanupFile(t, original)
	cleanupFile(t, owned)
	require.NoError(t, f.threads.DeleteFolder(p.ID, ids))
	assert.NoDirExists(t, f.threads.layout.Dir(p.ID))
	assert.FileExists(t, original)
	_, err = f.store.GetProject(p.ID)
	require.ErrorIs(t, err, db.ErrNotFound)
	_, err = f.store.GetThread(other.ID)
	require.ErrorIs(t, err, db.ErrNotFound)
	_, err = f.threads.StartFolderThread(FolderThreadSpec{ProjectID: p.ID, Task: "late start"})
	require.ErrorIs(t, err, db.ErrNotFound)
}

func TestSessionCleanupFailureKeepsRowAndDoesNotFollowSymlinks(t *testing.T) {
	f := newFixture(t, func(*enginetest.Turn) error { return nil })
	th := cleanupSession(t, f, realTempDir(t))
	outside := realTempDir(t)
	keep := filepath.Join(outside, th.ID, "keep")
	cleanupFile(t, keep)
	lib := f.threads.layout.LibraryDir(th.ProjectID)
	require.NoError(t, os.MkdirAll(lib, 0o755))
	require.NoError(t, os.Symlink(outside, filepath.Join(lib, ".tmp")))
	require.ErrorContains(t, f.threads.DeleteSession(th.ID), "symlink")
	assert.FileExists(t, keep)
	_, err := f.store.GetThread(th.ID)
	require.NoError(t, err, "failed cleanup must be retryable")
	require.NoError(t, os.Remove(filepath.Join(lib, ".tmp")))
	require.NoError(t, f.threads.DeleteSession(th.ID))
}

func TestFolderCleanupNeverRemovesUserDirectoryInsideDataRoot(t *testing.T) {
	f := newFixture(t, func(*enginetest.Turn) error { return nil })
	th := cleanupSession(t, f, realTempDir(t))
	p, err := f.store.GetProject(th.ProjectID)
	require.NoError(t, err)
	p.Path = filepath.Join(f.threads.layout.Dir(p.ID), "user-source")
	original := filepath.Join(p.Path, "keep.go")
	cleanupFile(t, original)
	p.Path, err = filepath.EvalSymlinks(p.Path)
	require.NoError(t, err)
	require.NoError(t, f.store.SaveProject(p))
	require.ErrorContains(t, f.threads.DeleteFolder(p.ID, []string{th.ID}), "user directory")
	assert.FileExists(t, original)
	_, err = f.store.GetThread(th.ID)
	require.NoError(t, err)
	require.ErrorIs(t, f.threads.DeleteFolder(f.project.ID, nil), ErrNotFolderProject)
}

func TestSessionCleanupProtectsAnotherSavedWorkingFolder(t *testing.T) {
	f := newFixture(t, func(*enginetest.Turn) error { return nil })
	th := cleanupSession(t, f, realTempDir(t))
	path := filepath.Join(f.threads.layout.TmpDir(th.ProjectID, th.ID), "other-folder")
	original := filepath.Join(path, "source.go")
	cleanupFile(t, original)
	other := cleanupSession(t, f, path)
	require.ErrorContains(t, f.threads.DeleteSession(th.ID), "user directory")
	assert.FileExists(t, original)
	_, err := f.store.GetThread(other.ID)
	require.NoError(t, err)
}
