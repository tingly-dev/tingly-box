package project

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
// t's session, and returns its path.
func writeSession(t *testing.T, config string, th *db.Thread) string {
	t.Helper()
	path := filepath.Join(config, "projects", session.ProjectDirName(th.Cwd), th.SessionID+".jsonl")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	body := `{"type":"user","sessionId":"` + th.SessionID + `","cwd":"` + th.Cwd + `","message":{"role":"user","content":"remember the word kiwi"}}` + "\n" +
		`{"type":"assistant","sessionId":"` + th.SessionID + `","message":{"role":"assistant","content":[{"type":"text","text":"kiwi noted"}]}}` + "\n"
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	return path
}

func TestForkWorktreeThreadCopiesTheSessionOntoANewBranch(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("Done.", 5, 2)
		return nil
	})
	config := realTempDir(t)
	f.threads.env = configEnv{dir: config}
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

	fork, err := f.threads.ForkThread(ctx, src.ID)
	require.NoError(t, err)

	assert.NotEqual(t, src.ID, fork.ID)
	assert.Equal(t, "Draft (fork)", fork.Title)
	assert.Equal(t, src.ParentID, fork.ParentID)
	assert.Equal(t, src.Seq+1, fork.Seq)
	assert.Equal(t, db.ThreadReady, fork.Status, "the source's commit is on the fork's branch")
	assert.Equal(t, src.Turns, fork.Turns, "the next message resumes the copy")
	assert.NotEqual(t, src.SessionID, fork.SessionID)
	assert.NotEqual(t, src.Branch, fork.Branch)
	assert.NotEqual(t, src.Cwd, fork.Cwd)
	assert.Equal(t, src.BaseBranch, fork.BaseBranch)
	assert.Equal(t, 1, fork.CommitsAhead)
	assert.FileExists(t, filepath.Join(fork.Cwd, "draft.md"))
	assert.NoFileExists(t, filepath.Join(fork.Cwd, "wip.md"), "uncommitted changes stay with the source")

	after, err := os.ReadFile(srcFile)
	require.NoError(t, err)
	assert.Equal(t, before, after, "the source session is untouched")
	copied, err := os.ReadFile(filepath.Join(config, "projects", session.ProjectDirName(fork.Cwd), fork.SessionID+".jsonl"))
	require.NoError(t, err)
	assert.Equal(t, 2, strings.Count(string(copied), `"sessionId":"`+fork.SessionID+`"`))
	assert.NotContains(t, string(copied), src.SessionID)

	events, err := f.store.ListThreadEvents(fork.ID)
	require.NoError(t, err)
	var kinds []string
	var notes []string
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

	// The fork's first message resumes the copied session in its worktree.
	n := len(f.agent.Launches())
	_, err = f.threads.Send(ctx, fork.ID, "what was the word?", Source{}, nil)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(f.agent.Launches()) > n }, 5*time.Second, 10*time.Millisecond)
	spec := f.agent.Launches()[n]
	assert.Equal(t, fork.SessionID, spec.SessionID)
	assert.True(t, spec.Resume)
	assert.Equal(t, fork.Cwd, spec.ProjectPath)
	settledAt(t, f, fork, db.ThreadReady)

	// A fork of the fork keeps one suffix.
	writeSession(t, config, fork)
	again, err := f.threads.ForkThread(ctx, fork.ID)
	require.NoError(t, err)
	assert.Equal(t, "Draft (fork)", again.Title)
}

func TestForkFolderThreadStaysInTheFolder(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error { return nil })
	config := realTempDir(t)
	f.threads.env = configEnv{dir: config}
	folder := realTempDir(t)
	s, err := f.startFolder(folder, FolderThreadSpec{Task: "look around", Effort: "high"})
	require.NoError(t, err)
	s = settledAt(t, f, s, db.ThreadIdle)
	srcFile := writeSession(t, config, s)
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
	assert.FileExists(t, filepath.Join(filepath.Dir(srcFile), fork.SessionID+".jsonl"))
	again, err := f.store.GetThread(s.ID)
	require.NoError(t, err)
	assert.Equal(t, db.ThreadResolved, again.Status)
}

func TestForkRefusesWhatCannotBeForked(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error { return nil })
	config := realTempDir(t)
	f.threads.env = configEnv{dir: config}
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
