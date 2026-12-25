package project

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/claude/session"
	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// The conversation shows as a thread run here would show it; a compaction is
// its card. (Reading Claude Code's file is agentboot claude/session's, tested
// there.)
func TestImportedEvents(t *testing.T) {
	compact, _ := json.Marshal(agentboot.CompactEvent{Phase: agentboot.CompactDone, Result: agentboot.CompactResult{
		Trigger: agentboot.CompactAuto, TokensBefore: 9000, TokensAfter: 1200, Summary: "the bug", Reported: agentboot.CompactReported{Tokens: true, Summary: true}}})
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	events := importedEvents([]engine.Entry{
		{Role: "user", Content: "fix it", Timestamp: at},
		{Role: "assistant", Content: "looking"},
		{Kind: engine.KindToolUse, Content: "Bash", Payload: json.RawMessage(`{"command":"false"}`), RequestID: "c1"},
		{Kind: engine.KindToolResult, Content: "exit 1", Payload: json.RawMessage(`{"is_error":true}`), RequestID: "c1"},
		{Kind: engine.KindSystem, Content: "Interrupted by the user"},
		{Kind: engine.KindCompact, Payload: compact},
	}, nil)
	require.Equal(t, []string{db.EvUser, db.EvAssistant, db.EvToolUse, db.EvToolResult, db.EvSystem, db.EvCommand}, kinds(events))
	require.Equal(t, at, events[0].CreatedAt)
	require.Equal(t, "c1", events[3].RequestID)
	var card commandPayload
	require.NoError(t, json.Unmarshal([]byte(events[5].Payload), &card))
	require.Equal(t, commandPayload{Name: "compact", State: "ok", Trigger: "auto", TokensBefore: 9000, TokensAfter: 1200, TokensReported: true, Summary: "the bug"}, card)
}

const localID = "7a0f2838-e090-4ef1-a358-ddbdaef7042b"

// writeLocalSession writes a terminal session of dir in the isolated HOME the
// way Claude Code keeps it, last written an hour ago (not live).
func writeLocalSession(t *testing.T, home, dir, id string) string {
	t.Helper()
	historyDir := filepath.Join(home, ".claude", "projects", session.ProjectDirName(dir))
	require.NoError(t, os.MkdirAll(historyDir, 0o755))
	path := filepath.Join(historyDir, id+".jsonl")
	require.NoError(t, os.WriteFile(path, []byte(`{"type":"user","uuid":"m1","sessionId":"`+id+`","cwd":"`+dir+`","timestamp":"2026-01-01T00:00:00Z","message":{"content":"hello"}}
{"type":"assistant","uuid":"m2","parentUuid":"m1","sessionId":"`+id+`","message":{"content":[{"type":"text","text":"answer"}]}}
`), 0o644))
	old := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(path, old, old))
	return path
}

// isolatedHome points HOME (and so ~/.claude) at a temporary directory.
func isolatedHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	return home
}

func TestLoadLocalSessionResumesAndReusesThread(t *testing.T) {
	home := isolatedHome(t)
	folder := realTempDir(t)
	writeLocalSession(t, home, folder, localID)
	f := newFixture(t, func(turn *enginetest.Turn) error { turn.Say("continued", 1, 1); return nil })
	p, err := f.store.OpenFolder(folder, "")
	require.NoError(t, err)
	dir, sessions, err := f.threads.LocalSessions(context.Background(), p.ID, "")
	require.NoError(t, err)
	require.Equal(t, folder, dir)
	require.Len(t, sessions, 1)
	require.Equal(t, "hello", sessions[0].Title)
	require.False(t, sessions[0].Live)
	require.Empty(t, sessions[0].ThreadID)
	original := filepath.Join(home, ".claude", "projects", session.ProjectDirName(folder), localID+".jsonl")
	before, err := os.ReadFile(original)
	require.NoError(t, err)
	thread, err := f.threads.LoadLocalSession(context.Background(), p.ID, LocalImport{SessionID: localID})
	require.NoError(t, err)
	require.NotEqual(t, localID, thread.SessionID, "the thread goes on with a fork, under an id of its own")
	require.Equal(t, localID, thread.ImportedFrom)
	require.Equal(t, localID, thread.ForkFrom)
	require.Equal(t, "m2", thread.ForkAt, "cut at the message shown last")
	require.Zero(t, thread.Turns)
	after, err := os.ReadFile(original)
	require.NoError(t, err)
	require.Equal(t, before, after, "the terminal's session is left as it was")
	files, err := os.ReadDir(filepath.Dir(original))
	require.NoError(t, err)
	require.Len(t, files, 1, "nothing is written next to it: the first launch makes the fork")
	events, err := f.store.ListThreadEvents(thread.ID)
	require.NoError(t, err)
	require.Equal(t, []string{db.EvUser, db.EvAssistant, db.EvSystem}, kinds(events))
	again, err := f.threads.LoadLocalSession(context.Background(), p.ID, LocalImport{SessionID: localID})
	require.NoError(t, err)
	require.Equal(t, thread.ID, again.ID, "importing it again here opens the copy already made")
	_, sessions, err = f.threads.LocalSessions(context.Background(), p.ID, "")
	require.NoError(t, err)
	require.Len(t, sessions, 1, "the copy is a thread, not a terminal session to import")
	require.Equal(t, localID, sessions[0].SessionID)
	require.Equal(t, thread.ID, sessions[0].ThreadID, "the list says which thread a session was imported as")
	_, err = f.threads.Send(context.Background(), thread.ID, "continue", Source{}, nil)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(f.agent.Launches()) > 0 }, 5*time.Second, 10*time.Millisecond)
	launch := f.agent.Launches()[0]
	require.Equal(t, thread.SessionID, launch.SessionID)
	require.Equal(t, localID, launch.ForkFrom, "the first launch forks the terminal's session")
	require.Equal(t, "m2", launch.ForkAt)
	after2 := waitStatus(t, f.store, thread.ID, db.ThreadIdle)
	require.Empty(t, after2.ForkFrom, "the fork is made: from now on the thread resumes its own session")
	require.Equal(t, 1, after2.Turns)
}

// sharedProject gives the fixture's project a second, shared directory and
// saves it.
func sharedProject(t *testing.T, f *testFixture) string {
	t.Helper()
	dir := realTempDir(t)
	repos, err := ResolveDirectories(context.Background(), []DirectorySpec{
		{Path: f.repo, WorkspaceMode: db.WorkspaceWorktree},
		{Path: dir, WorkspaceMode: db.WorkspaceShared},
	}, nil, false)
	require.NoError(t, err)
	require.NoError(t, SetProjectDirectories(f.project, repos, dir))
	require.NoError(t, f.store.SaveProject(f.project))
	return dir
}

func TestImportLocalSessionIntoASharedProjectDirectory(t *testing.T) {
	home := isolatedHome(t)
	launched := make(chan string, 1)
	f := newFixture(t, func(turn *enginetest.Turn) error {
		launched <- turn.Opts.SessionID
		turn.Say("continued", 1, 1)
		return nil
	})
	dir := sharedProject(t, f)
	writeLocalSession(t, home, dir, localID)

	got, sessions, err := f.threads.LocalSessions(context.Background(), f.project.ID, dir)
	require.NoError(t, err)
	require.Equal(t, dir, got)
	require.Len(t, sessions, 1)

	th, err := f.threads.LoadLocalSession(context.Background(), f.project.ID, LocalImport{SessionID: localID, Dir: dir})
	require.NoError(t, err)
	require.Equal(t, f.project.ID, th.ProjectID)
	require.Equal(t, f.project.MainThreadID, th.ParentID)
	require.Equal(t, dir, th.Cwd, "the fork goes on in the session's own directory")
	require.Equal(t, dir, th.RepoPath)
	require.Empty(t, th.Branch)
	require.NotEqual(t, localID, th.SessionID)
	require.Equal(t, localID, th.ImportedFrom)
	require.Equal(t, localID, th.ForkFrom)
	require.Equal(t, db.ThreadIdle, th.Status)
	require.Equal(t, permissionMode(f.project), th.PermissionMode, "thread defaults are pinned like a new thread's")
	require.FileExists(t, f.threads.layout.SettingsFile(f.project.ID, th.ID))
	events, err := f.store.ListThreadEvents(th.ID)
	require.NoError(t, err)
	require.Len(t, events, 3)

	_, err = f.threads.Send(context.Background(), th.ID, "continue", Source{}, nil)
	require.NoError(t, err)
	select {
	case sid := <-launched:
		require.Equal(t, th.SessionID, sid, "the thread's own session, a fork, never the terminal's")
	case <-time.After(5 * time.Second):
		t.Fatal("no launch")
	}
	require.Equal(t, localID, f.agent.Launches()[0].ForkFrom)
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
}

func TestImportLocalSessionRefusesAWorktreeDirectory(t *testing.T) {
	home := isolatedHome(t)
	f := newFixture(t, func(*enginetest.Turn) error { return nil })
	sharedProject(t, f)
	writeLocalSession(t, home, f.repo, localID)

	_, _, err := f.threads.LocalSessions(context.Background(), f.project.ID, f.repo)
	require.ErrorIs(t, err, ErrWorktreeDirectory)
	_, err = f.threads.LoadLocalSession(context.Background(), f.project.ID, LocalImport{SessionID: localID, Dir: f.repo})
	require.ErrorIs(t, err, ErrWorktreeDirectory)
	require.Contains(t, err.Error(), "shared")
	require.Contains(t, err.Error(), "working folder")
	threads, err := f.store.ListThreads(f.project.ID)
	require.NoError(t, err)
	require.Empty(t, threads)
}

func TestImportLocalSessionOnlyFromTheProjectsDirectories(t *testing.T) {
	home := isolatedHome(t)
	f := newFixture(t, func(*enginetest.Turn) error { return nil })
	sharedProject(t, f)
	other := realTempDir(t)
	writeLocalSession(t, home, other, localID)
	_, _, err := f.threads.LocalSessions(context.Background(), f.project.ID, other)
	require.Error(t, err)
	_, err = f.threads.LoadLocalSession(context.Background(), f.project.ID, LocalImport{SessionID: localID, Dir: other})
	require.Error(t, err)

	folder := realTempDir(t)
	p, err := f.store.OpenFolder(folder, "")
	require.NoError(t, err)
	_, err = f.threads.LoadLocalSession(context.Background(), p.ID, LocalImport{SessionID: localID, Dir: other})
	require.Error(t, err, "a folder imports only its own sessions")
}

func TestImportLocalSessionOncePerProject(t *testing.T) {
	home := isolatedHome(t)
	f := newFixture(t, func(*enginetest.Turn) error { return nil })
	dir := sharedProject(t, f)
	writeLocalSession(t, home, dir, localID)
	th, err := f.threads.LoadLocalSession(context.Background(), f.project.ID, LocalImport{SessionID: localID, Dir: dir})
	require.NoError(t, err)

	// The same directory opened as a working folder too: the list says where
	// the session was imported, and importing it there makes a copy of its own.
	p, err := f.store.OpenFolder(dir, "")
	require.NoError(t, err)
	_, sessions, err := f.threads.LocalSessions(context.Background(), p.ID, "")
	require.NoError(t, err)
	require.Len(t, sessions, 1)
	require.Equal(t, th.ID, sessions[0].ThreadID)
	require.Equal(t, f.project.ID, sessions[0].ThreadProjectID)
	other, err := f.threads.LoadLocalSession(context.Background(), p.ID, LocalImport{SessionID: localID})
	require.NoError(t, err)
	require.NotEqual(t, th.ID, other.ID)
	require.NotEqual(t, th.SessionID, other.SessionID)
	require.Equal(t, localID, other.ImportedFrom)
	_, sessions, err = f.threads.LocalSessions(context.Background(), p.ID, "")
	require.NoError(t, err)
	require.Len(t, sessions, 1)
	require.Equal(t, other.ID, sessions[0].ThreadID, "the folder's own copy first")
}

// Two imports of one session at once (a double click, two tabs) make one
// thread: both get it.
func TestImportLocalSessionTwiceAtOnceMakesOneThread(t *testing.T) {
	home := isolatedHome(t)
	f := newFixture(t, func(*enginetest.Turn) error { return nil })
	dir := sharedProject(t, f)
	writeLocalSession(t, home, dir, localID)
	const n = 8
	ids := make([]string, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			th, err := f.threads.LoadLocalSession(context.Background(), f.project.ID, LocalImport{SessionID: localID, Dir: dir})
			if assert.NoError(t, err) {
				ids[i] = th.ID
			}
		}()
	}
	wg.Wait()
	for _, id := range ids {
		require.Equal(t, ids[0], id)
	}
	threads, err := f.store.ThreadsOfSession(localID)
	require.NoError(t, err)
	require.Len(t, threads, 1)
}

// A thread imported in place before imports were forks has the terminal's
// session id: it counts as the import, and it is not offered again.
func TestImportLocalSessionFindsAThreadImportedInPlace(t *testing.T) {
	home := isolatedHome(t)
	folder := realTempDir(t)
	writeLocalSession(t, home, folder, localID)
	f := newFixture(t, func(*enginetest.Turn) error { return nil })
	p, err := f.store.OpenFolder(folder, "")
	require.NoError(t, err)
	old := &db.Thread{ProjectID: p.ID, Agent: db.AgentClaudeCode, Status: db.ThreadIdle, Cwd: folder, SessionID: localID, Turns: 1}
	require.NoError(t, f.store.CreateThread(old))
	_, sessions, err := f.threads.LocalSessions(context.Background(), p.ID, "")
	require.NoError(t, err)
	require.Len(t, sessions, 1)
	require.Equal(t, old.ID, sessions[0].ThreadID)
	got, err := f.threads.LoadLocalSession(context.Background(), p.ID, LocalImport{SessionID: localID})
	require.NoError(t, err)
	require.Equal(t, old.ID, got.ID)
}

// registerRunning records this test process as the Claude Code process that
// has id open, the way Claude Code 2.1 does in <config>/sessions.
func registerRunning(t *testing.T, home, id string) {
	t.Helper()
	dir := filepath.Join(home, ".claude", "sessions")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	b, err := json.Marshal(map[string]any{"pid": os.Getpid(), "sessionId": id, "cwd": "/somewhere", "kind": "interactive"})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, strconv.Itoa(os.Getpid())+".json"), b, 0o600))
}

func TestImportLocalSessionRefusesASessionOpenInATerminal(t *testing.T) {
	home := isolatedHome(t)
	folder := realTempDir(t)
	writeLocalSession(t, home, folder, localID)
	registerRunning(t, home, localID)
	f := newFixture(t, func(*enginetest.Turn) error { return nil })
	p, err := f.store.OpenFolder(folder, "")
	require.NoError(t, err)

	_, sessions, err := f.threads.LocalSessions(context.Background(), p.ID, "")
	require.NoError(t, err)
	require.True(t, sessions[0].Live)
	require.Equal(t, os.Getpid(), sessions[0].Pid)

	_, err = f.threads.LoadLocalSession(context.Background(), p.ID, LocalImport{SessionID: localID})
	require.ErrorIs(t, err, ErrSessionLive)
	require.Contains(t, err.Error(), strconv.Itoa(os.Getpid()))
	th, err := f.threads.LoadLocalSession(context.Background(), p.ID, LocalImport{SessionID: localID, Force: true})
	require.NoError(t, err)
	require.Equal(t, localID, th.ImportedFrom)
}

// Claude Code before the session registry, or one run with -p, leaves no
// record: a session written to a moment ago counts as open too.
func TestImportLocalSessionRefusesASessionJustWritten(t *testing.T) {
	home := isolatedHome(t)
	folder := realTempDir(t)
	path := writeLocalSession(t, home, folder, localID)
	now := time.Now()
	require.NoError(t, os.Chtimes(path, now, now))
	f := newFixture(t, func(*enginetest.Turn) error { return nil })
	p, err := f.store.OpenFolder(folder, "")
	require.NoError(t, err)

	_, sessions, err := f.threads.LocalSessions(context.Background(), p.ID, "")
	require.NoError(t, err)
	require.True(t, sessions[0].Live)
	require.Zero(t, sessions[0].Pid)
	_, err = f.threads.LoadLocalSession(context.Background(), p.ID, LocalImport{SessionID: localID})
	require.True(t, errors.Is(err, ErrSessionLive))
	_, err = f.threads.LoadLocalSession(context.Background(), p.ID, LocalImport{SessionID: localID, Force: true})
	require.NoError(t, err)
}

// A session an older Claude Code kept under another directory name (only the
// separators replaced) is listed and imported too; its copy goes where today's
// Claude Code looks.
func TestImportLocalSessionOfAnOlderClaudeCode(t *testing.T) {
	home := isolatedHome(t)
	folder := filepath.Join(realTempDir(t), "my.app")
	require.NoError(t, os.Mkdir(folder, 0o755))
	legacy := filepath.Join(home, ".claude", "projects", strings.ReplaceAll(folder, "/", "-"))
	require.NotEqual(t, session.ProjectDirName(folder), filepath.Base(legacy))
	require.NoError(t, os.MkdirAll(legacy, 0o755))
	path := filepath.Join(legacy, localID+".jsonl")
	require.NoError(t, os.WriteFile(path, []byte(`{"type":"user","sessionId":"`+localID+`","message":{"content":"from long ago"}}`+"\n"), 0o644))
	old := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(path, old, old))
	f := newFixture(t, func(*enginetest.Turn) error { return nil })
	p, err := f.store.OpenFolder(folder, "")
	require.NoError(t, err)
	_, sessions, err := f.threads.LocalSessions(context.Background(), p.ID, "")
	require.NoError(t, err)
	require.Len(t, sessions, 1)
	require.Equal(t, "from long ago", sessions[0].Title)
	th, err := f.threads.LoadLocalSession(context.Background(), p.ID, LocalImport{SessionID: localID})
	require.NoError(t, err)
	require.Equal(t, localID, th.ForkFrom)
	// Once its first message ran, Claude Code wrote the fork's session in
	// today's directory: it is the thread, not another session to import.
	today := filepath.Join(home, ".claude", "projects", session.ProjectDirName(folder))
	require.NoError(t, os.MkdirAll(today, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(today, th.SessionID+".jsonl"), []byte(`{"type":"user","message":{"content":"from long ago"}}`+"\n"), 0o644))
	_, sessions, err = f.threads.LocalSessions(context.Background(), p.ID, "")
	require.NoError(t, err)
	require.Len(t, sessions, 1)
	require.Equal(t, localID, sessions[0].SessionID)
	require.Equal(t, th.ID, sessions[0].ThreadID)
}

func TestLocalSessionsSkipsEmptyAndForeignFiles(t *testing.T) {
	home := isolatedHome(t)
	folder := realTempDir(t)
	writeLocalSession(t, home, folder, localID)
	historyDir := filepath.Join(home, ".claude", "projects", session.ProjectDirName(folder))
	// A session started and left before the first message, and a file that is
	// not a session.
	require.NoError(t, os.WriteFile(filepath.Join(historyDir, "11111111-2222-4333-8444-555555555555.jsonl"), []byte(`{"type":"summary","summary":"x"}`+"\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(historyDir, "notes.jsonl"), []byte(`{"type":"user","message":{"content":"x"}}`+"\n"), 0o644))
	f := newFixture(t, func(*enginetest.Turn) error { return nil })
	p, err := f.store.OpenFolder(folder, "")
	require.NoError(t, err)
	_, sessions, err := f.threads.LocalSessions(context.Background(), p.ID, "")
	require.NoError(t, err)
	require.Len(t, sessions, 1)
	require.Equal(t, localID, sessions[0].SessionID)
}
