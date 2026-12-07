package project

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"os/exec"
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
	_, err = svc.CleanupPlan(t.Context(), folder.ID)
	assert.ErrorIs(t, err, ErrDeleteFolder)
}

func itemsOf(r *ProjectCleanup, kind string) []ProjectCleanupItem {
	var out []ProjectCleanupItem
	for _, it := range r.Items {
		if it.Kind == kind {
			out = append(out, it)
		}
	}
	return out
}

func codes(notes []ProjectCleanupNote) []string {
	out := []string{}
	for _, n := range notes {
		out = append(out, n.Code)
	}
	return out
}

func TestCleanupPlanListsWhatIsLeftAndOnlyReads(t *testing.T) {
	f := newDeletionFixture(t)
	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	require.NoError(t, f.svc.DeleteProject(p, "Demo"))
	before := diskSnapshot(t, f.roots()...)
	r, err := f.svc.CleanupPlan(t.Context(), f.project.ID)
	require.NoError(t, err)
	assert.Equal(t, before, diskSnapshot(t, f.roots()...), "the report only reads")
	assert.True(t, r.Deleted)

	wt := itemsOf(r, CleanupWorktree)
	require.Len(t, wt, 1)
	assert.Equal(t, f.thread.Cwd, wt[0].Path)
	assert.True(t, wt[0].Risky)
	assert.Contains(t, codes(wt[0].Warnings), NoteUncommitted)
	assert.Equal(t, "git -C "+shellQuote(f.repo)+" worktree remove --force "+shellQuote(f.thread.Cwd), wt[0].Command)
	assert.Positive(t, wt[0].Bytes)

	br := itemsOf(r, CleanupBranch)
	require.Len(t, br, 1)
	assert.Equal(t, f.thread.Branch, br[0].Branch)
	assert.True(t, br[0].Risky)
	assert.Subset(t, codes(br[0].Warnings), []string{NoteUnmerged, NoteUnpushed})
	assert.Contains(t, br[0].Command, "update-ref refs/tingly/trash/"+f.thread.Branch, "an unmerged branch keeps its commits reachable")

	tr := itemsOf(r, CleanupTranscript)
	var paths []string
	for _, it := range tr {
		paths = append(paths, it.Path)
	}
	dir := filepath.Join(f.config, "projects", session.ProjectDirName(f.thread.Cwd))
	assert.Contains(t, paths, filepath.Join(dir, f.thread.SessionID+".jsonl"))
	assert.Contains(t, paths, filepath.Join(dir, f.thread.SessionID))
	for _, pth := range paths {
		assert.NotContains(t, pth, "someone-else", "a session Projects does not know is never listed")
		assert.NotEqual(t, dir+string(filepath.Separator), pth, "a folder holding another session is not removed")
	}

	pd := itemsOf(r, CleanupProjectDir)
	require.Len(t, pd, 1)
	assert.Equal(t, f.svc.Layout.Dir(f.project.ID), pd[0].Path)
	assert.True(t, pd[0].Exists)
	assert.Equal(t, "chmod -R u+w "+shellQuote(pd[0].Path)+" && rm -rf "+shellQuote(pd[0].Path), pd[0].Command)

	// Risky lines are in the script, commented out.
	assert.Contains(t, r.Script, "\n# "+wt[0].Command+"\n")
	assert.Contains(t, r.Script, "\n# "+br[0].Command+"\n")
	assert.Positive(t, r.Remaining)
	assert.Positive(t, r.BytesTotal)
}

// runScript runs a cleanup script as the user would paste it.
func runScript(t *testing.T, script string) {
	t.Helper()
	cmd := exec.Command("sh", "-c", script)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

func TestTheCleanupScriptAsPastedKeepsUnpushedWork(t *testing.T) {
	f := newDeletionFixture(t)
	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	require.NoError(t, f.svc.DeleteProject(p, "Demo"))
	r, err := f.svc.CleanupPlan(t.Context(), f.project.ID)
	require.NoError(t, err)
	readme := diskSnapshot(t, filepath.Join(f.repo, "README.md"))

	runScript(t, r.Script)

	// Removed: the project directory and the known transcripts.
	assert.NoDirExists(t, f.svc.Layout.Dir(f.project.ID))
	dir := filepath.Join(f.config, "projects", session.ProjectDirName(f.thread.Cwd))
	assert.NoFileExists(t, filepath.Join(dir, f.thread.SessionID+".jsonl"))
	assert.FileExists(t, filepath.Join(dir, "someone-else.jsonl"))
	// Kept: the dirty worktree, the unpushed branch, the repository.
	assert.FileExists(t, filepath.Join(f.thread.Cwd, "draft.txt"))
	assert.True(t, BranchExists(t.Context(), f.repo, f.thread.Branch))
	assert.Equal(t, readme, diskSnapshot(t, filepath.Join(f.repo, "README.md")))
	assert.Equal(t, "main", run(t, f.repo, "git", "branch", "--show-current"))

	// The report now says what is left: only the risky two.
	r, err = f.svc.CleanupPlan(t.Context(), f.project.ID)
	require.NoError(t, err)
	assert.False(t, itemsOf(r, CleanupProjectDir)[0].Exists)
	assert.Empty(t, itemsOf(r, CleanupTranscript))
	assert.Len(t, itemsOf(r, CleanupWorktree), 1)
	assert.Len(t, itemsOf(r, CleanupBranch), 1)
}

func TestTheCleanupScriptRemovesAMergedThreadCompletely(t *testing.T) {
	f := newDeletionFixture(t)
	// Clean the worktree, push the branch and record the PR as merged.
	require.NoError(t, os.Remove(filepath.Join(f.thread.Cwd, "draft.txt")))
	remote := t.TempDir()
	run(t, remote, "git", "init", "-q", "--bare")
	run(t, f.repo, "git", "remote", "add", "origin", remote)
	run(t, f.repo, "git", "push", "-q", "origin", f.thread.Branch)
	require.NoError(t, f.store.UpdateThreadLinks(f.thread.ID, func(links []db.ThreadLink) []db.ThreadLink {
		return append(links, db.ThreadLink{Kind: db.LinkPR, Repo: "o/r", Number: 7, State: db.LinkStateMerged, Head: f.thread.Branch})
	}))
	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	require.NoError(t, f.svc.DeleteProject(p, "Demo"))
	r, err := f.svc.CleanupPlan(t.Context(), f.project.ID)
	require.NoError(t, err)
	br := itemsOf(r, CleanupBranch)
	require.Len(t, br, 1)
	assert.Empty(t, br[0].Warnings)
	assert.False(t, br[0].Risky)
	assert.Equal(t, "git -C "+shellQuote(f.repo)+" branch -D "+shellQuote(f.thread.Branch), br[0].Command)
	wt := itemsOf(r, CleanupWorktree)
	require.Len(t, wt, 1)
	assert.False(t, wt[0].Risky)
	assert.NotContains(t, wt[0].Command, "--force")

	runScript(t, r.Script)

	assert.NoDirExists(t, f.thread.Cwd)
	assert.Equal(t, f.repo, strings.TrimPrefix(strings.Split(run(t, f.repo, "git", "worktree", "list", "--porcelain"), "\n")[0], "worktree "))
	assert.NotContains(t, run(t, f.repo, "git", "worktree", "list", "--porcelain"), f.thread.Cwd)
	assert.False(t, BranchExists(t.Context(), f.repo, f.thread.Branch))
	// GitHub's side (here a bare remote) is never touched.
	assert.NotEmpty(t, run(t, remote, "git", "rev-parse", "--verify", "refs/heads/"+f.thread.Branch))
	assert.FileExists(t, filepath.Join(f.repo, "README.md"))
}

func TestCleanupPlanOffersNoCommandOutsideWhatProjectsCreated(t *testing.T) {
	f := newDeletionFixture(t)
	// A thread whose directory is the repository itself (a shared checkout)
	// and one whose directory git registers outside the worktree folders.
	outside := filepath.Join(t.TempDir(), "elsewhere")
	run(t, f.repo, "git", "worktree", "add", "-q", "-b", "tp/outside", outside)
	shared := &db.Thread{ProjectID: f.project.ID, ParentID: f.project.MainThreadID, Agent: db.AgentClaudeCode, Title: "Shared", Status: db.ThreadIdle, RepoPath: f.repo, Cwd: f.repo}
	require.NoError(t, f.store.CreateThread(shared))
	require.NoError(t, f.store.SaveThread(shared))
	odd := &db.Thread{ProjectID: f.project.ID, ParentID: f.project.MainThreadID, Agent: db.AgentClaudeCode, Title: "Odd", Status: db.ThreadIdle, RepoPath: f.repo, Cwd: outside, Branch: "tp/outside"}
	require.NoError(t, f.store.CreateThread(odd))
	require.NoError(t, f.store.SaveThread(odd))

	r, err := f.svc.CleanupPlan(t.Context(), f.project.ID)
	require.NoError(t, err)
	for _, it := range r.Items {
		assert.NotEqual(t, f.repo, it.Path, "the repository itself is never an item")
		if it.Path == outside {
			assert.Empty(t, it.Command)
			require.NotNil(t, it.Note)
			assert.Equal(t, NoteOutside, it.Note.Code)
		}
		if it.Kind == CleanupBranch && it.Branch == "tp/outside" {
			assert.Empty(t, it.Command, "a branch checked out where Projects offers no removal has no command")
			require.NotNil(t, it.Note)
			assert.Equal(t, NoteCheckedOut, it.Note.Code)
		}
		assert.NotContains(t, it.Command, "push")
	}
	assert.NotContains(t, r.Script, outside)
}

func TestShellQuoteSurvivesTheShell(t *testing.T) {
	for _, s := range []string{"plain/path", "with space", "it's", `a"b`, "$HOME", "`x`", "-dash", "", "tp/a-b_c.d"} {
		out, err := exec.Command("sh", "-c", "printf %s "+shellQuote(s)).Output()
		require.NoError(t, err, s)
		assert.Equal(t, s, string(out), s)
	}
	assert.False(t, quotable("a\nb"))
	assert.True(t, quotable("a b"))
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
