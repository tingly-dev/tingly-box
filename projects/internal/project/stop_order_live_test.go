package project

import (
	"context"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// What real Claude Code (2.1.337) does when a turn with a message inserted
// into it is stopped before reading it: the interrupt ends the turn with an
// error result and no idle report, and the process goes straight on with the
// inserted message as a turn of its own (system/init), echoing it as it takes
// it up (--replay-user-messages). Only after that turn's result does it report
// idle. These helpers write that stream.

func (f *fakeClaude) state(t *testing.T, s string) {
	t.Helper()
	f.write(t, map[string]any{"type": "system", "subtype": "session_state_changed", "state": s})
}

func (f *fakeClaude) init(t *testing.T) {
	t.Helper()
	f.write(t, map[string]any{"type": "system", "subtype": "init", "session_id": "s1", "model": "m"})
}

func (f *fakeClaude) replay(t *testing.T, text string) {
	t.Helper()
	f.write(t, map[string]any{"type": "user", "isReplay": true, "parent_tool_use_id": nil, "session_id": "s1", "message": map[string]any{"role": "user", "content": text}})
}

func (f *fakeClaude) answer(t *testing.T, id, text string) {
	t.Helper()
	f.write(t, map[string]any{"type": "assistant", "message": map[string]any{"id": id, "role": "assistant", "model": "m", "content": []any{map[string]any{"type": "text", "text": text}}}})
	f.write(t, map[string]any{"type": "result", "subtype": "success", "is_error": false, "result": text, "session_id": "s1"})
}

func (f *fakeClaude) interrupted(t *testing.T) {
	t.Helper()
	f.write(t, map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "session_id": "s1"})
}

// quiet asserts the process is sent nothing for a while.
func (f *fakeClaude) quiet(t *testing.T, why string) {
	t.Helper()
	select {
	case s := <-f.got:
		t.Fatalf("%s: the process was sent %q", why, s)
	case <-time.After(300 * time.Millisecond):
	}
}

// conversation is a transcript's main messages, user and assistant, in order,
// with the system and error lines between them.
func conversation(t *testing.T, store *db.Store, id string) []string {
	t.Helper()
	events, err := store.ListThreadEvents(id)
	require.NoError(t, err)
	var out []string
	for _, e := range events {
		if e.Parent != "" {
			continue
		}
		switch e.Kind {
		case db.EvUser, db.EvAssistant:
			out = append(out, string(e.Kind)+": "+lastLine(e.Content))
		case db.EvError:
			out = append(out, "error")
		}
	}
	return out
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, "\n"); i >= 0 {
		return s[i+1:]
	}
	return s
}

func indexOf(list []string, s string) int {
	for i, x := range list {
		if x == s {
			return i
		}
	}
	return -1
}

// Stop a thread's turn that has a message inserted into it, then send
// another: the new message must neither hang nor be sent into the turn
// Claude starts for the inserted one. It runs once that turn is over, and the
// conversation shows each message where it was answered.
func TestThreadMessageAfterStoppingATurnWithAnInsertRunsNext(t *testing.T) {
	fc := newFakeClaude(t)
	f := liveThreads(t, fc)
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "first"})
	require.NoError(t, err)
	assert.Contains(t, fc.next(t), "first")
	waitStatus(t, f.store, th.ID, db.ThreadWorking)
	fc.state(t, "running")
	fc.init(t)
	require.Eventually(t, func() bool { return threadInsertable(f, th.ID) }, 5*time.Second, 10*time.Millisecond)

	_, err = f.threads.SendWith(context.Background(), th.ID, "queued msg", nil, Source{}, SendInsert)
	require.NoError(t, err)
	assert.Equal(t, "queued msg", fc.next(t))

	f.threads.Stop(th.ID, Source{})
	fc.nextControl(t, "interrupt")
	fc.interrupted(t)
	// The Stop button returns once the turn has ended (StopAndWait); the
	// user sends again right away, while Claude takes up the inserted
	// message by itself.
	require.Eventually(t, func() bool { return !f.threads.stateOf(th.ID).Busy }, 5*time.Second, time.Millisecond)
	_, err = f.threads.SendWith(context.Background(), th.ID, "after stop", nil, Source{}, SendInsert)
	require.NoError(t, err)
	fc.quiet(t, "the new message went into the gap after the stopped turn")

	fc.init(t)
	fc.replay(t, "queued msg")
	fc.answer(t, "m2", "answer to queued")
	fc.state(t, "idle")
	assert.Contains(t, fc.next(t), "after stop", "the new message runs once Claude's own turn is over")
	fc.state(t, "running")
	fc.init(t)
	fc.replay(t, "after stop")
	fc.answer(t, "m3", "AFTER-OK")
	fc.state(t, "idle")

	if !assert.Eventually(t, func() bool {
		return indexOf(conversation(t, f.store, th.ID), "assistant: AFTER-OK") >= 0 && !f.threads.Running(th.ID)
	}, 5*time.Second, 10*time.Millisecond, "the new message is answered") {
		f.threads.mu.Lock()
		a := f.threads.active[th.ID]
		f.threads.mu.Unlock()
		t.Fatalf("conversation %q, active %+v, state %+v", conversation(t, f.store, th.ID), a, f.threads.stateOf(th.ID))
	}
	got := conversation(t, f.store, th.ID)
	queued, stopped, answered := indexOf(got, "user: queued msg"), indexOf(got, "error"), indexOf(got, "assistant: answer to queued")
	after, afterOK := indexOf(got, "user: after stop"), indexOf(got, "assistant: AFTER-OK")
	assert.True(t, stopped < queued && queued < answered && answered < after && after < afterOK,
		"each message shows where it was answered: %q", got)
	events, err := f.store.ListThreadEvents(th.ID)
	require.NoError(t, err)
	var notes []string
	for _, e := range events {
		if e.Kind == db.EvSystem {
			notes = append(notes, e.Content)
		}
	}
	assert.Contains(t, notes, insertedFollowUpNote, "Claude's own turn is named for what it answers")
	assert.NotContains(t, notes, engine.NotSentNote, "the new message runs by itself; nothing asks to send it again")
}

// The same on the project's coordinator, whose replies are recorded only for
// turns it knows: the reply to the new message used to be dropped, which
// looked like the conversation hanging.
func TestCoordinatorMessageAfterStoppingATurnWithAnInsertIsAnswered(t *testing.T) {
	fc := newFakeClaude(t)
	svc, store := liveService(t, fc)
	p, err := svc.Create(context.Background(), NewProjectSpec{Name: "Project"})
	require.NoError(t, err)
	_, err = svc.Coordinator.Post(p.ID, "first", nil, Source{})
	require.NoError(t, err)
	assert.Contains(t, fc.next(t), "first")
	fc.state(t, "running")
	fc.init(t)
	require.Eventually(t, func() bool { return svc.Coordinator.Insertable(p.ID) }, 5*time.Second, 10*time.Millisecond)

	_, err = svc.SendWith(context.Background(), p.MainThreadID, "queued msg", nil, Source{}, SendInsert)
	require.NoError(t, err)
	inserted := fc.next(t)
	assert.Contains(t, inserted, "queued msg")

	require.NoError(t, svc.Coordinator.StopTurn(p.ID))
	fc.nextControl(t, "interrupt")
	fc.interrupted(t)
	sid := svc.Threads.sessionOf(p.MainThreadID)
	if !assert.Eventually(t, func() bool { return !svc.Coordinator.sessions.engine.State(sid).Busy }, 5*time.Second, time.Millisecond) {
		buf := make([]byte, 1<<22)
		n := runtime.Stack(buf, true)
		_ = os.WriteFile(os.Getenv("STACKDUMP"), buf[:n], 0o644)
		t.FailNow()
	}
	_, err = svc.SendWith(context.Background(), p.MainThreadID, "after stop", nil, Source{}, SendInsert)
	require.NoError(t, err)
	fc.quiet(t, "the new message went into the gap after the stopped turn")

	fc.init(t)
	fc.replay(t, inserted)
	fc.answer(t, "m2", "answer to queued")
	fc.state(t, "idle")
	next := fc.next(t)
	assert.Contains(t, next, "after stop", "the new message runs once Claude's own turn is over")
	fc.state(t, "running")
	fc.init(t)
	fc.replay(t, next)
	fc.answer(t, "m3", "AFTER-OK")
	fc.state(t, "idle")

	require.Eventually(t, func() bool {
		return indexOf(conversation(t, store, p.MainThreadID), "assistant: AFTER-OK") >= 0 && !svc.Coordinator.Busy(p.ID)
	}, 5*time.Second, 10*time.Millisecond, "the coordinator's reply to the new message is kept: %q", conversation(t, store, p.MainThreadID))
	got := conversation(t, store, p.MainThreadID)
	queued, answered := indexOf(got, "user: queued msg"), indexOf(got, "assistant: answer to queued")
	after, afterOK := indexOf(got, "user: after stop"), indexOf(got, "assistant: AFTER-OK")
	assert.True(t, queued >= 0 && queued < answered && answered < after && after < afterOK,
		"each message shows where it was answered: %q", got)
}

// A message inserted while a tool runs is read at the turn's next step: it
// moves from where it was sent to there, after the tool's result.
func TestInsertedMessageMovesToWhereClaudeReadIt(t *testing.T) {
	fc := newFakeClaude(t)
	f := liveThreads(t, fc)
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "first"})
	require.NoError(t, err)
	fc.next(t)
	waitStatus(t, f.store, th.ID, db.ThreadWorking)
	fc.state(t, "running")
	fc.init(t)
	fc.write(t, map[string]any{"type": "assistant", "message": map[string]any{"id": "m1", "role": "assistant", "model": "m", "content": []any{map[string]any{"type": "tool_use", "id": "tu1", "name": "Bash", "input": map[string]any{"command": "sleep 5"}}}}})
	require.Eventually(t, func() bool { return threadInsertable(f, th.ID) }, 5*time.Second, 10*time.Millisecond)

	_, err = f.threads.SendWith(context.Background(), th.ID, "also this", nil, Source{}, SendInsert)
	require.NoError(t, err)
	fc.next(t)
	fc.write(t, map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "tu1", "content": "slept"}}}})
	fc.replay(t, "also this")
	fc.answer(t, "m2", "done, and also this")
	fc.state(t, "idle")

	require.Eventually(t, func() bool { return !f.threads.Running(th.ID) }, 5*time.Second, 10*time.Millisecond)
	events, err := f.store.ListThreadEvents(th.ID)
	require.NoError(t, err)
	var kinds []string
	for _, e := range events {
		if e.Kind == db.EvUser || e.Kind == db.EvToolUse || e.Kind == db.EvToolResult || e.Kind == db.EvAssistant {
			kinds = append(kinds, string(e.Kind)+": "+lastLine(e.Content))
		}
	}
	assert.Equal(t, []string{"user: first", "tool_use: Bash", "tool_result: slept", "user: also this", "assistant: done, and also this"}, kinds)
}

// A message to the coordinator that waits behind its running turn shows
// where its own turn starts, after the reply of the turn it waited for.
func TestCoordinatorQueuedMessageShowsWhereItsTurnStarts(t *testing.T) {
	fc := newFakeClaude(t)
	svc, store := liveService(t, fc)
	p, err := svc.Create(context.Background(), NewProjectSpec{Name: "Project"})
	require.NoError(t, err)
	_, err = svc.Coordinator.Post(p.ID, "first", nil, Source{})
	require.NoError(t, err)
	fc.next(t)
	fc.init(t)
	_, err = svc.SendWith(context.Background(), p.MainThreadID, "then this", nil, Source{}, SendNextTurn)
	require.NoError(t, err)
	fc.answer(t, "m1", "first answer")
	assert.Contains(t, fc.next(t), "then this")
	fc.endTurn(t, "second answer")
	require.Eventually(t, func() bool {
		return indexOf(conversation(t, store, p.MainThreadID), "assistant: second answer") >= 0 && !svc.Coordinator.Busy(p.ID)
	}, 5*time.Second, 10*time.Millisecond)
	assert.Equal(t, []string{"user: first", "assistant: first answer", "user: then this", "assistant: second answer"}, conversation(t, store, p.MainThreadID))
}
