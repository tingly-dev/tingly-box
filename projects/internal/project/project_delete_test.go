package project

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/claude/session"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// diskSnapshot is every entry under the roots: path, mode, size, content
// hash or link target. Two equal snapshots mean nothing was added, removed or
// changed.
func diskSnapshot(t *testing.T, roots ...string) []string {
	t.Helper()
	var out []string
	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			require.NoError(t, err)
			info, err := d.Info()
			require.NoError(t, err)
			line := p + " " + info.Mode().String()
			switch {
			case d.Type()&fs.ModeSymlink != 0:
				target, _ := os.Readlink(p)
				line += " -> " + target
			case d.Type().IsRegular():
				b, err := os.ReadFile(p)
				require.NoError(t, err)
				sum := sha256.Sum256(b)
				line += " " + hex.EncodeToString(sum[:])
			}
			out = append(out, line)
			return nil
		})
		require.NoError(t, err)
	}
	sort.Strings(out)
	return out
}

// deletionFixture is a project with a repository thread whose worktree has a
// commit nobody pushed and an uncommitted change, a transcript of its
// session under an isolated Claude config dir, a library file, a chat bound
// to it and a schedule.
type deletionFixture struct {
	*testFixture
	svc    *Service
	sink   *fakeSink
	thread *db.Thread
	config string
}

func newDeletionFixture(t *testing.T) *deletionFixture {
	t.Helper()
	config := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	f, svc, sink := channelFixture(t)
	th, err := f.threads.Start(t.Context(), f.project, StartSpec{Title: "Add feature", Task: "x", Origin: "coordinator"})
	require.NoError(t, err)
	th = waitStatus(t, f.store, th.ID, db.ThreadIdle)
	waitQuiet(t, f, svc, th.ID)
	require.NotEmpty(t, th.Branch)
	require.NoError(t, os.WriteFile(filepath.Join(th.Cwd, "feature.txt"), []byte("work\n"), 0o644))
	run(t, th.Cwd, "git", "add", ".")
	run(t, th.Cwd, "git", "commit", "-qm", "feature")
	require.NoError(t, os.WriteFile(filepath.Join(th.Cwd, "draft.txt"), []byte("not committed\n"), 0o644))

	th, err = f.store.GetThread(th.ID)
	require.NoError(t, err)
	require.NotEmpty(t, th.SessionID)
	transcripts := filepath.Join(config, "projects", session.ProjectDirName(th.Cwd))
	require.NoError(t, os.MkdirAll(filepath.Join(transcripts, th.SessionID), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(transcripts, th.SessionID+".jsonl"), []byte("{}\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(transcripts, th.SessionID, "agent-1.jsonl"), []byte("{}\n"), 0o600))
	// Another session in the same folder that Projects does not know.
	require.NoError(t, os.WriteFile(filepath.Join(transcripts, "someone-else.jsonl"), []byte("{}\n"), 0o600))

	lib := svc.Layout.LibraryDir(f.project.ID)
	require.NoError(t, os.WriteFile(filepath.Join(lib, "notes.md"), []byte("library\n"), 0o644))
	_, err = svc.BindChannel("telegram", "42", "Me", "", f.project.ID)
	require.NoError(t, err)
	next := time.Now().Add(-time.Minute)
	require.NoError(t, f.store.CreateSchedule(&db.Schedule{ProjectID: f.project.ID, Prompt: "daily", Cron: "* * * * *", Timezone: "UTC", Enabled: true, NextRunAt: &next}, 10))
	return &deletionFixture{testFixture: f, svc: svc, sink: sink, thread: th, config: config}
}

func (f *deletionFixture) roots() []string {
	return []string{f.repo, f.svc.Layout.Root, f.config}
}

func TestDeleteProjectIsASoftDeleteThatTouchesNothingOnDisk(t *testing.T) {
	f := newDeletionFixture(t)
	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)

	assert.ErrorIs(t, f.svc.DeleteProject(p, ""), ErrConfirmName)
	assert.ErrorIs(t, f.svc.DeleteProject(p, "Dem"), ErrConfirmName)
	p, err = f.store.GetProject(f.project.ID)
	require.NoError(t, err, "a refused delete changes nothing")
	assert.Nil(t, p.ArchivedAt)

	before := diskSnapshot(t, f.roots()...)
	require.NoError(t, f.svc.DeleteProject(p, " Demo "))
	assert.Equal(t, before, diskSnapshot(t, f.roots()...), "deleting a project touches nothing on disk")

	// Hidden from everything the app serves.
	_, err = f.store.GetProject(f.project.ID)
	assert.ErrorIs(t, err, db.ErrNotFound)
	for _, archived := range []bool{false, true} {
		list, err := f.store.ListProjects("", archived)
		require.NoError(t, err)
		for _, q := range list {
			assert.NotEqual(t, f.project.ID, q.ID)
		}
	}
	deleted, err := f.store.ListDeletedProjects()
	require.NoError(t, err)
	require.Len(t, deleted, 1)
	assert.Equal(t, f.project.ID, deleted[0].ID)
	assert.NotNil(t, deleted[0].DeletedAt)
	assert.NotNil(t, deleted[0].ArchivedAt, "a deleted project is archived too, so a restore brings it back quiet")

	// Its chat is cut loose and told; its schedule no longer fires.
	assert.Equal(t, `"Demo" was deleted; this chat is no longer bound to it. Send /project to pick another.`, f.sink.next(t).text)
	_, err = f.store.GetChannelBinding("telegram", "42")
	assert.ErrorIs(t, err, db.ErrNotFound)
	due, err := f.store.DueSchedules(time.Now(), time.Minute, 0)
	require.NoError(t, err)
	assert.Empty(t, due)
	_, err = f.svc.BindChannel("telegram", "43", "", "", f.project.ID)
	assert.ErrorIs(t, err, db.ErrNotFound)
	_, err = f.svc.Send(t.Context(), f.project.MainThreadID, "hello", nil, Source{})
	assert.Error(t, err, "a deleted project takes no messages")

	// The rows stay.
	threads, err := f.store.ListThreads(f.project.ID)
	require.NoError(t, err)
	assert.Len(t, threads, 1)

	// A settings save holding the old copy cannot bring it back.
	stale := *p
	stale.DeletedAt = nil
	assert.ErrorIs(t, f.svc.SaveSettings(&stale), db.ErrNotFound)
	require.NoError(t, f.store.SaveProject(&stale))
	got, err := f.store.GetProjectAny(f.project.ID)
	require.NoError(t, err)
	assert.NotNil(t, got.DeletedAt, "deleted_at is read-only to Save")

	// Restore brings it back archived.
	restored, err := f.svc.RestoreProject(f.project.ID)
	require.NoError(t, err)
	assert.Nil(t, restored.DeletedAt)
	assert.NotNil(t, restored.ArchivedAt)
	_, err = f.store.GetProject(f.project.ID)
	assert.NoError(t, err)
	assert.Equal(t, before, diskSnapshot(t, f.roots()...))
}

func TestDeleteRefusesAFolder(t *testing.T) {
	f, svc, _ := channelFixture(t)
	folder, err := f.store.OpenFolder(t.TempDir(), "")
	require.NoError(t, err)
	assert.ErrorIs(t, svc.DeleteProject(folder, folder.Name), ErrDeleteFolder)
}

// Deleting, restoring and archiving a project are the user's alone: no tool
// of the coordinator, a worker or a folder session does any of them.
func TestNoToolDeletesRestoresOrArchivesAProject(t *testing.T) {
	f := newToolsFixture(t)
	for _, id := range []string{f.p.MainThreadID, f.worker.ID, f.folder.ID} {
		cs, _ := f.client(t, id)
		for _, tool := range listTools(t, cs) {
			name := strings.ToLower(tool.Name)
			for _, verb := range []string{"delete", "remove", "restore", "archive", "erase", "purge"} {
				assert.False(t, strings.Contains(name, verb) && strings.Contains(name, "project"), "tool %s", tool.Name)
			}
		}
	}
}
