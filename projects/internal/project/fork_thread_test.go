package project

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/claude/session"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// configEnv runs threads with their Claude Code config directory at dir.
type configEnv struct{ dir string }

func (e configEnv) ThreadEnv(context.Context) ([]string, string) {
	return []string{"ANTHROPIC_BASE_URL=http://gw", "CLAUDE_CONFIG_DIR=" + e.dir}, "default-model"
}

// settledAt waits until th's turn is over: its status is written before the
// turn lets go of the thread, and a fork is refused until then.
func settledAt(t *testing.T, f *testFixture, th *db.Thread, status string) *db.Thread {
	t.Helper()
	got := waitStatus(t, f.store, th.ID, status)
	require.Eventually(t, func() bool { return !f.threads.Running(th.ID) && !f.threads.hasBackground(th.ID) }, 5*time.Second, 5*time.Millisecond)
	return got
}

// writeSession lays down the transcript Claude Code would have written for
// t's session, and returns its path. Its last message is "a-<session id>".
func writeSession(t *testing.T, config string, th *db.Thread) string {
	t.Helper()
	path := filepath.Join(config, "projects", session.ProjectDirName(th.Cwd), th.SessionID+".jsonl")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	body := `{"type":"user","uuid":"u-` + th.SessionID + `","sessionId":"` + th.SessionID + `","message":{"role":"user","content":"remember the word kiwi"}}` + "\n" +
		`{"type":"assistant","uuid":"a-` + th.SessionID + `","sessionId":"` + th.SessionID + `","message":{"role":"assistant","content":[{"type":"text","text":"kiwi noted"}]}}` + "\n"
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	return path
}

// forkFixture is a fixture whose threads keep their Claude Code config in a
// directory of the test's.
func forkThreadFixture(t *testing.T) (*testFixture, string) {
	f := newFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("Done.", 5, 2)
		return nil
	})
	config := realTempDir(t)
	f.threads.env = configEnv{dir: config}
	return f, config
}

// sendAndLaunch sends th a message and returns the launch its turn ran with.
func sendAndLaunch(t *testing.T, f *testFixture, th *db.Thread, text string) agentboot.ExecutionOptions {
	t.Helper()
	n := len(f.agent.Launches())
	_, err := f.threads.Send(context.Background(), th.ID, text, Source{}, nil)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(f.agent.Launches()) > n }, 5*time.Second, 10*time.Millisecond)
	return f.agent.Launches()[n]
}

func TestForkWorktreeThreadForksTheSessionOntoANewBranch(t *testing.T) {
	f, config := forkThreadFixture(t)
	ctx := context.Background()
	src, err := f.threads.Start(ctx, f.project, StartSpec{Title: "Draft", Task: "write a draft", Origin: "user"})
	require.NoError(t, err)
	src = settledAt(t, f, src, db.ThreadIdle)
	// The source commits on its branch, and leaves a change uncommitted.
	require.NoError(t, os.WriteFile(filepath.Join(src.Cwd, "draft.md"), []byte("draft\n"), 0o644))
	run(t, src.Cwd, "git", "add", ".")
	run(t, src.Cwd, "git", "commit", "-qm", "draft")
	require.NoError(t, os.WriteFile(filepath.Join(src.Cwd, "wip.md"), []byte("wip\n"), 0o644))
	src, err = f.store.GetThread(src.ID)
	require.NoError(t, err)
	src.Uncommitted = true
	require.NoError(t, f.store.SaveThread(src))
	srcFile := writeSession(t, config, src)
	before, err := os.ReadFile(srcFile)
	require.NoError(t, err)

	sourceEvents, err := f.store.ListThreadEvents(src.ID)
	require.NoError(t, err)
	require.NotEmpty(t, sourceEvents)
	require.NoError(t, f.store.SetMessageBookmark(src.ProjectID, src.ID, sourceEvents[0].ID, true))
	fork, err := f.threads.ForkThread(ctx, src.ID)
	require.NoError(t, err)

	forkStars, err := f.store.ListMessageBookmarks(src.ProjectID, fork.ID)
	require.NoError(t, err)
	require.Empty(t, forkStars)
	assert.NotEqual(t, src.ID, fork.ID)
	assert.Equal(t, "Draft (fork)", fork.Title)
	assert.Equal(t, src.ParentID, fork.ParentID)
	assert.Equal(t, src.Seq+1, fork.Seq)
	assert.Equal(t, db.ThreadReady, fork.Status, "the source's commit is on the fork's branch")
	assert.NotEqual(t, src.SessionID, fork.SessionID)
	assert.Equal(t, src.SessionID, fork.ForkFrom)
	assert.Equal(t, "a-"+src.SessionID, fork.ForkAt, "cut at the source's last message")
	assert.Zero(t, fork.Turns, "the fork's session is made by its first launch")
	assert.NotEqual(t, src.Branch, fork.Branch)
	assert.NotEqual(t, src.Cwd, fork.Cwd)
	assert.Equal(t, src.BaseBranch, fork.BaseBranch)
	assert.Equal(t, 1, fork.CommitsAhead)
	assert.FileExists(t, filepath.Join(fork.Cwd, "draft.md"))
	assert.NoFileExists(t, filepath.Join(fork.Cwd, "wip.md"), "uncommitted changes stay with the source")
	assert.NoFileExists(t, filepath.Join(config, "projects", session.ProjectDirName(fork.Cwd), fork.SessionID+".jsonl"), "nothing is copied by hand")
	after, err := os.ReadFile(srcFile)
	require.NoError(t, err)
	assert.Equal(t, before, after, "the source session is untouched")

	events, err := f.store.ListThreadEvents(fork.ID)
	require.NoError(t, err)
	var kinds, notes []string
	for _, e := range events {
		kinds = append(kinds, e.Kind)
		if e.Kind == db.EvSystem {
			notes = append(notes, e.Content)
		}
	}
	assert.Contains(t, kinds, db.EvUser)
	assert.Contains(t, kinds, db.EvAssistant)
	require.Len(t, notes, 2)
	assert.Contains(t, notes[0], "Forked from #1 Draft")
	assert.Contains(t, notes[1], "uncommitted changes")

	// Before its first message the fork has no session to ask beside.
	_, err = f.threads.SideQuestion(ctx, fork.ID, "what was the word?")
	assert.ErrorIs(t, err, ErrBtwNoSession)

	// The first message forks the source's session into the fork's worktree.
	spec := sendAndLaunch(t, f, fork, "what was the word?")
	assert.Equal(t, fork.SessionID, spec.SessionID)
	assert.Equal(t, src.SessionID, spec.ForkFrom)
	assert.Equal(t, "a-"+src.SessionID, spec.ForkAt)
	assert.False(t, spec.Resume)
	assert.Equal(t, fork.Cwd, spec.ProjectPath)
	fork = settledAt(t, f, fork, db.ThreadReady)
	assert.Empty(t, fork.ForkFrom, "the fork's session exists now")
	assert.Empty(t, fork.ForkAt)
	assert.Equal(t, 1, fork.Turns)

	// Later messages resume the fork's own session.
	spec = sendAndLaunch(t, f, fork, "and now?")
	assert.Empty(t, spec.ForkFrom)
	assert.True(t, spec.Resume)
	assert.Equal(t, fork.SessionID, spec.SessionID)
	settledAt(t, f, fork, db.ThreadReady)

	// A fork of the fork keeps one suffix.
	writeSession(t, config, fork)
	again, err := f.threads.ForkThread(ctx, fork.ID)
	require.NoError(t, err)
	assert.Equal(t, "Draft (fork)", again.Title)
}

// TestForkFollowsTheDirectorysConfiguredMode: a directory set to shared
// gives the fork the same directory, even when the source got a worktree
// before the setting changed; set back to worktree, the next fork gets one.
func TestForkFollowsTheDirectorysConfiguredMode(t *testing.T) {
	f, config := forkThreadFixture(t)
	ctx := context.Background()
	src, err := f.threads.Start(ctx, f.project, StartSpec{Title: "Draft", Task: "write a draft", Origin: "user"})
	require.NoError(t, err)
	src = settledAt(t, f, src, db.ThreadIdle)
	require.NotEmpty(t, src.Branch, "started under worktree mode")
	writeSession(t, config, src)

	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	p.Repos[0].WorkspaceMode = db.WorkspaceShared
	require.NoError(t, f.store.SaveProject(p))
	shared, err := f.threads.ForkThread(ctx, src.ID)
	require.NoError(t, err)
	assert.Equal(t, db.CanonicalPath(f.repo), shared.Cwd, "the configured shared directory, not the source's worktree")
	assert.Empty(t, shared.Branch)
	assert.Equal(t, src.SessionID, shared.ForkFrom)

	p.Repos[0].WorkspaceMode = db.WorkspaceWorktree
	require.NoError(t, f.store.SaveProject(p))
	own, err := f.threads.ForkThread(ctx, src.ID)
	require.NoError(t, err)
	assert.NotEmpty(t, own.Branch)
	assert.NotEqual(t, src.Cwd, own.Cwd)
	assert.NotEqual(t, f.repo, own.Cwd)
}

func TestForkFolderThreadSharesTheFolder(t *testing.T) {
	f, config := forkThreadFixture(t)
	folder := realTempDir(t)
	s, err := f.startFolder(folder, FolderThreadSpec{Task: "look around", Effort: "high"})
	require.NoError(t, err)
	s = settledAt(t, f, s, db.ThreadIdle)
	writeSession(t, config, s)
	// A resolved thread forks too, and stays resolved.
	s.Status = db.ThreadResolved
	require.NoError(t, f.store.SaveThread(s))

	fork, err := f.threads.ForkThread(context.Background(), s.ID)
	require.NoError(t, err)
	assert.Equal(t, folder, fork.Cwd)
	assert.Equal(t, s.ProjectID, fork.ProjectID)
	assert.Empty(t, fork.Branch)
	assert.Equal(t, "high", fork.EffortOverride)
	assert.Equal(t, db.ThreadIdle, fork.Status)
	assert.Equal(t, s.SessionID, fork.ForkFrom)
	again, err := f.store.GetThread(s.ID)
	require.NoError(t, err)
	assert.Equal(t, db.ThreadResolved, again.Status)

	// A terminal can't take a fork whose session isn't made yet.
	_, err = f.threads.Handoff(fork.ID)
	assert.ErrorIs(t, err, ErrForkPending)
}

func TestForkRefusesWhatCannotBeForked(t *testing.T) {
	f, _ := forkThreadFixture(t)
	ctx := context.Background()

	// No turn yet: nothing to copy.
	fresh := &db.Thread{ProjectID: f.project.ID, ParentID: f.project.MainThreadID, Title: "new", Status: db.ThreadIdle, Cwd: realTempDir(t)}
	require.NoError(t, f.store.CreateThread(fresh))
	_, err := f.threads.ForkThread(ctx, fresh.ID)
	assert.ErrorIs(t, err, ErrNothingToFork)

	// The main thread is the project conversation.
	_, err = f.threads.ForkThread(ctx, f.project.MainThreadID)
	assert.ErrorIs(t, err, ErrMainThread)

	// A session file that is gone is said, and nothing is left behind.
	s, err := f.threads.Start(ctx, f.project, StartSpec{Title: "Lost", Task: "x", Origin: "user"})
	require.NoError(t, err)
	settledAt(t, f, s, db.ThreadIdle)
	before, _ := f.store.ListThreads(f.project.ID)
	_, err = f.threads.ForkThread(ctx, s.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "was not found")
	after, _ := f.store.ListThreads(f.project.ID)
	assert.Len(t, after, len(before))
}

// A fork that fails after its worktree was made takes the worktree and its
// new branch back with it, not only the thread.
func TestForkThatFailsLateLeavesNoWorktreeBehind(t *testing.T) {
	f, config := forkThreadFixture(t)
	ctx := context.Background()
	src, err := f.threads.Start(ctx, f.project, StartSpec{Title: "Draft", Task: "x", Origin: "user"})
	require.NoError(t, err)
	src = settledAt(t, f, src, db.ThreadIdle)
	writeSession(t, config, src)
	repo := f.project.Repos[0].Path
	branches := run(t, repo, "git", "branch", "--list")
	worktrees := run(t, repo, "git", "worktree", "list", "--porcelain")
	before, _ := f.store.ListThreads(f.project.ID)

	// The fork's settings cannot be written.
	settings := filepath.Dir(f.threads.layout.SettingsFile(f.project.ID, src.ID))
	require.NoError(t, os.Chmod(settings, 0o500))
	t.Cleanup(func() { _ = os.Chmod(settings, 0o755) })

	_, err = f.threads.ForkThread(ctx, src.ID)
	require.Error(t, err)
	after, _ := f.store.ListThreads(f.project.ID)
	assert.Len(t, after, len(before))
	assert.Equal(t, branches, run(t, repo, "git", "branch", "--list"))
	assert.Equal(t, worktrees, run(t, repo, "git", "worktree", "list", "--porcelain"))
}
