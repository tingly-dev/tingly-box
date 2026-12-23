package project

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// noConversation is what Claude Code says when --resume names a session it
// cannot find (never written, deleted, or from another machine).
func noConversation(turn *enginetest.Turn) error {
	return errors.New("No conversation found with session ID " + turn.Opts.SessionID)
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// A thread whose first turn failed before the CLI wrote a session must recover
// when a message is sent: the resumed turn reports the session is gone and the
// engine starts a fresh one instead of failing again.
func TestFailedThreadRecoversWhenMessageResumesAMissingSession(t *testing.T) {
	var resumes []bool
	f := newFixture(t, func(turn *enginetest.Turn) error {
		resumes = append(resumes, turn.Opts.Resume)
		if turn.Opts.Resume {
			return noConversation(turn)
		}
		if len(resumes) == 1 {
			// The first launch crashes before a session is written.
			return errors.New("process exited: exit status 1")
		}
		turn.Say("recovered", 1, 1)
		return nil
	})
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "break"})
	require.NoError(t, err)
	waitStatus(t, f.store, th.ID, db.ThreadFailed)

	_, err = f.threads.Send(context.Background(), th.ID, "continue", Source{}, nil)
	require.NoError(t, err)
	got := waitStatus(t, f.store, th.ID, db.ThreadIdle)
	assert.Empty(t, got.WaitReason)
	assert.Equal(t, []bool{false, true, false}, resumes, "the missing session falls back to a fresh launch")
}

// Retry re-runs the failed turn in place while the engine remembers it.
func TestFailedThreadRetriesInPlace(t *testing.T) {
	n := 0
	f := newFixture(t, func(turn *enginetest.Turn) error {
		n++
		if n == 1 {
			return errors.New("boom")
		}
		turn.Say("ok", 1, 1)
		return nil
	})
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "break"})
	require.NoError(t, err)
	waitStatus(t, f.store, th.ID, db.ThreadFailed)

	_, err = f.threads.Retry(context.Background(), th.ID)
	require.NoError(t, err)
	got := waitStatus(t, f.store, th.ID, db.ThreadIdle)
	assert.Equal(t, 2, got.Turns)
}

// When the engine no longer remembers the failure (an application restart),
// Retry re-sends the thread's last ask as a new turn rather than refusing.
func TestFailedThreadRetriesWhenTheEngineForgot(t *testing.T) {
	launches := 0
	f := newFixture(t, func(turn *enginetest.Turn) error {
		launches++
		turn.Say("ok", 1, 1)
		return nil
	})
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "do the thing"})
	require.NoError(t, err)
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	// The engine cleared its record of the successful turn; mark the thread
	// failed as a stale, out-of-process failure would look.
	_, err = f.threads.update(th.ID, func(t *db.Thread) {
		t.Status, t.WaitReason = db.ThreadFailed, "Failed: process exited: exit status 1"
	})
	require.NoError(t, err)
	before, _ := f.store.ListThreadEvents(th.ID)

	_, err = f.threads.Retry(context.Background(), th.ID)
	require.NoError(t, err)
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	waitFor(t, "the retry turn to run", func() bool { return launches == 2 })

	after, _ := f.store.ListThreadEvents(th.ID)
	var beforeUser, afterUser int
	for _, e := range before {
		if e.Kind == db.EvUser {
			beforeUser++
		}
	}
	for _, e := range after {
		if e.Kind == db.EvUser {
			afterUser++
		}
	}
	assert.Equal(t, beforeUser, afterUser, "a retry re-runs in place: no new user event")
}

// Restart is allowed on a failed thread and leaves it ready for the next
// message; that message then recovers the thread.
func TestFailedThreadRestartsAndThenRecovers(t *testing.T) {
	n := 0
	f := newFixture(t, func(turn *enginetest.Turn) error {
		n++
		if n == 1 {
			return errors.New("boom")
		}
		turn.Say("ok", 1, 1)
		return nil
	})
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "break"})
	require.NoError(t, err)
	waitStatus(t, f.store, th.ID, db.ThreadFailed)

	got, err := f.threads.Restart(th.ID)
	require.NoError(t, err)
	assert.NotEqual(t, db.ThreadFailed, got.Status, "restart clears the failed turn")

	_, err = f.threads.Send(context.Background(), th.ID, "continue", Source{}, nil)
	require.NoError(t, err)
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
}

// A failed thread can still be resolved and archived (when its worktree is
// clean, as an archive requires).
func TestFailedThreadResolves(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error { return errors.New("boom") })
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "break"})
	require.NoError(t, err)
	waitStatus(t, f.store, th.ID, db.ThreadFailed)

	got, err := f.threads.Resolve(th.ID)
	require.NoError(t, err)
	assert.Equal(t, db.ThreadResolved, got.Status)
}

func TestFailedThreadArchives(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error { return errors.New("boom") })
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "break"})
	require.NoError(t, err)
	waitStatus(t, f.store, th.ID, db.ThreadFailed)

	got, err := f.threads.Archive(th.ID)
	require.NoError(t, err)
	assert.NotNil(t, got.ArchivedAt)
}

// A failed turn returns its concurrency slot, so a queued thread starts.
func TestFailedTurnReturnsItsSlot(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error { return nil })
	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	p.MaxRunningThreads = 1
	require.NoError(t, f.store.SaveProject(p))

	startedA := make(chan struct{})
	releaseA := make(chan struct{})
	ranB := make(chan struct{})
	f.agent.Script = func(turn *enginetest.Turn) error {
		if strings.Contains(turn.Prompt, "task A") {
			close(startedA)
			<-releaseA
			return errors.New("boom")
		}
		close(ranB)
		turn.Say("b", 1, 1)
		return nil
	}

	a, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "task A"})
	require.NoError(t, err)
	<-startedA
	b, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "task B"})
	require.NoError(t, err)

	// B waits behind A at the project's limit of one.
	time.Sleep(100 * time.Millisecond)
	select {
	case <-ranB:
		t.Fatal("B ran while A held the only slot")
	default:
	}

	close(releaseA)
	waitStatus(t, f.store, a.ID, db.ThreadFailed)
	select {
	case <-ranB:
	case <-time.After(5 * time.Second):
		t.Fatal("B never started after the failed turn returned its slot")
	}
	waitStatus(t, f.store, b.ID, db.ThreadIdle)
	running, waiting := f.threads.slot(p).counts()
	assert.Equal(t, 0, running)
	assert.Equal(t, 0, waiting)
}

// A retry re-sends the last ask as it was: attachments included, and a
// coordinator message stays marked as relayed so the agent cannot read it as
// the user's approval.
func TestLastAskedKeepsAttachmentsAndSource(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error { return nil })
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "the task"})
	require.NoError(t, err)
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	cur, err := f.store.GetThread(th.ID)
	require.NoError(t, err)
	f.threads.addEvent(cur, &db.ThreadEvent{
		Kind: db.EvUser, Content: "see the trace", Source: db.SourceThread, SourceRef: "other",
		Payload: AttachmentsPayload([]Attachment{{Name: "trace.txt", Path: "uploads/trace.txt", Type: "text/plain"}}),
	})

	q, ok := f.threads.lastAsked(cur)
	require.True(t, ok)
	assert.Equal(t, "see the trace", q.text)
	require.Len(t, q.atts, 1)
	assert.Equal(t, "trace.txt", q.atts[0].Name)
	assert.True(t, q.relayed, "a coordinator message stays relayed")
	assert.Equal(t, db.SourceThread, q.src.Kind)
}

// Retry obeys the same admission as a message: a paused or archived project
// refuses it instead of starting a turn behind the pause.
func TestFailedThreadRetryRefusedWhenPaused(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error { return errors.New("boom") })
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "break"})
	require.NoError(t, err)
	waitStatus(t, f.store, th.ID, db.ThreadFailed)

	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	p.Paused = true
	require.NoError(t, f.store.SaveProject(p))

	_, err = f.threads.Retry(context.Background(), th.ID)
	assert.ErrorIs(t, err, ErrPaused)
}

func TestRepeatedFailureDoesNotLoop(t *testing.T) {
	var launches atomic.Int32
	f := newFixture(t, func(turn *enginetest.Turn) error {
		launches.Add(1)
		if turn.Opts.Resume {
			return noConversation(turn)
		}
		return errors.New("process exited: exit status 1")
	})
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "break"})
	require.NoError(t, err)
	waitStatus(t, f.store, th.ID, db.ThreadFailed)
	assert.EqualValues(t, 1, launches.Load(), "the first launch is not retried (it was not a resume)")

	_, err = f.threads.Send(context.Background(), th.ID, "again", Source{}, nil)
	require.NoError(t, err)
	waitStatus(t, f.store, th.ID, db.ThreadFailed)
	waitFor(t, "two launches for the second turn", func() bool { return launches.Load() == 3 })
	time.Sleep(100 * time.Millisecond)
	assert.EqualValues(t, 3, launches.Load(), "one resume plus one fresh fallback, then stop")
}
