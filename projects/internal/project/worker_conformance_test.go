package project

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/coordtest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// Worker conformance (.design/worker-loop.md, P1).
//
// A project thread, a folder session and a project's coordinator are the
// same kind of Worker; only their role differs. Each case below drives one
// worker of every role through the same steps and checks what the user would
// see: which messages get answered, whether the worker reads as busy, which
// session a turn resumes. Where the roles still behave differently, the case
// says so with differs, naming the decision in worker-loop.md §7 that unifies
// it; the PR that lands that decision turns the case into one expectation.

const (
	roleThread      = "thread"      // a project thread
	roleSession     = "session"     // a folder session (the workspace's Session and its IM chat)
	roleCoordinator = "coordinator" // a project's main thread
)

var workerRoles = []string{roleThread, roleSession, roleCoordinator}

// director plays the model for every turn of a fixture, coordinator and
// thread alike. A message names what its turn does by its last marker:
// "say:x" answers "ack:x", "block:x" waits until released (or stopped) and
// then answers, "fail:x" ends the turn with an error, "tool:x" calls a tool
// named x and gets its result before answering.
type director struct {
	mu      sync.Mutex
	started map[string]chan struct{}
	release map[string]chan struct{}
}

var markerRe = regexp.MustCompile(`\b(say|block|fail|tool):([a-z0-9-]+)`)

func newDirector() *director {
	return &director{started: map[string]chan struct{}{}, release: map[string]chan struct{}{}}
}

func (d *director) gate(name string) (started, release chan struct{}) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.started[name] == nil {
		d.started[name], d.release[name] = make(chan struct{}), make(chan struct{})
	}
	return d.started[name], d.release[name]
}

// play runs one turn for prompt on turn; say is how the turn answers.
func (d *director) play(turn *enginetest.Turn, say func(string)) error {
	ctx, prompt := turn.Ctx, turn.Prompt
	all := markerRe.FindAllStringSubmatch(prompt, -1)
	if len(all) == 0 {
		say("ack")
		return nil
	}
	verb, name := all[len(all)-1][1], all[len(all)-1][2]
	switch verb {
	case "fail":
		return errors.New("scripted failure " + name)
	case "tool":
		turn.Use("call-"+name, name, map[string]any{"q": name})
		turn.Result("call-"+name, "result of "+name, false)
	case "block":
		started, release := d.gate(name)
		d.mu.Lock()
		select {
		case <-started:
		default:
			close(started)
		}
		d.mu.Unlock()
		select {
		case <-release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	say("ack:" + name)
	return nil
}

func (d *director) waitStarted(t *testing.T, name string) {
	t.Helper()
	started, _ := d.gate(name)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatalf("turn %q never started", name)
	}
}

func (d *director) releaseTurn(name string) {
	_, release := d.gate(name)
	d.mu.Lock()
	defer d.mu.Unlock()
	select {
	case <-release:
	default:
		close(release)
	}
}

// worker is one Worker of a role, reached through the calls its role offers
// today. The adapter is where the roles' APIs still differ; the cases are
// written once.
type worker struct {
	role string
	f    *testFixture
	svc  *Service
	dir  *director
	id   string // the worker's thread id
	pid  string // its project
}

func newWorker(t *testing.T, role string) *worker {
	t.Helper()
	dir := newDirector()
	thread := func(turn *enginetest.Turn) error {
		turn.Init("m")
		return dir.play(turn, func(s string) { turn.Say(s, 1, 1) })
	}
	coord := func(c *coordtest.Turn) error {
		if c.CheckIn() {
			c.Reply(noUpdate)
			return nil
		}
		return dir.play(c.Turn, c.Reply)
	}
	f, svc := newServiceFixture(t, testHost{}, thread, coord)
	w := &worker{role: role, f: f, svc: svc, dir: dir}
	switch role {
	case roleThread:
		th, err := f.threads.Start(context.Background(), f.project, StartSpec{Title: "Worker", Task: "say:first", Repo: "none", Origin: "coordinator"})
		require.NoError(t, err)
		w.id, w.pid = th.ID, f.project.ID
	case roleSession:
		th, err := f.startFolder(realTempDir(t), FolderThreadSpec{Task: "say:first"})
		require.NoError(t, err)
		w.id, w.pid = th.ID, th.ProjectID
	case roleCoordinator:
		w.id, w.pid = f.project.MainThreadID, f.project.ID
		w.send(t, "say:first")
	}
	w.waitAnswered(t, "first")
	w.settle(t)
	return w
}

func (w *worker) send(t *testing.T, text string) {
	t.Helper()
	_, err := w.svc.SendWith(context.Background(), w.id, text, nil, Source{}, SendInsert)
	require.NoError(t, err)
}

func (w *worker) busy() bool {
	if w.role == roleCoordinator {
		return w.svc.Coordinator.Busy(w.pid)
	}
	return w.svc.Threads.Running(w.id)
}

func (w *worker) stop(t *testing.T) {
	t.Helper()
	if w.role == roleCoordinator {
		require.NoError(t, w.svc.Coordinator.StopTurn(w.pid))
		return
	}
	w.svc.Threads.Stop(w.id, Source{})
}

func (w *worker) restart(t *testing.T) {
	t.Helper()
	if w.role == roleCoordinator {
		require.NoError(t, w.svc.Coordinator.Restart(w.pid))
		return
	}
	_, err := w.svc.Threads.Restart(w.id)
	require.NoError(t, err)
}

func (w *worker) interruptFor(t *testing.T, text string) {
	t.Helper()
	ev := w.queuedEvent(t, text)
	if w.role == roleCoordinator {
		require.NoError(t, w.svc.Coordinator.InterruptQueued(w.pid, ev))
		return
	}
	_, err := w.svc.Threads.InterruptQueued(w.id, ev, Source{})
	require.NoError(t, err)
}

// queuedEvent is the event a message waiting for its turn shows as: a held
// chip for a thread, the user's message for the coordinator.
func (w *worker) queuedEvent(t *testing.T, text string) string {
	t.Helper()
	events := w.events(t)
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if (e.Kind == db.EvQueued || e.Kind == db.EvUser) && strings.Contains(e.Content, text) {
			return e.ID
		}
	}
	t.Fatalf("no queued event for %q", text)
	return ""
}

func (w *worker) thread(t *testing.T) *db.Thread {
	t.Helper()
	th, err := w.f.store.GetThread(w.id)
	require.NoError(t, err)
	return th
}

// occupy starts a turn on the worker's session that no message of the
// worker's own asked for, as Claude Code does when a background task
// finishes. It holds the session until the director releases name.
func (w *worker) occupy(t *testing.T, name string) {
	t.Helper()
	th := w.thread(t)
	require.NotEmpty(t, th.SessionID)
	cwd := th.Cwd
	if cwd == "" {
		cwd = realTempDir(t)
	}
	eng := w.svc.Threads.engine
	if w.role == roleCoordinator {
		eng = w.svc.Coordinator.sessions.engine
	}
	ok := eng.Start(th.SessionID, cwd, "block:"+name, true, func(context.Context) agentboot.ExecutionOptions { return agentboot.ExecutionOptions{} })
	require.True(t, ok)
	w.dir.waitStarted(t, name)
}

// crashMidTurn leaves the store as a process killed during a turn would.
func (w *worker) crashMidTurn(t *testing.T, text string) {
	t.Helper()
	if w.role == roleCoordinator {
		require.NoError(t, w.f.store.AddWorkerInput(&db.ThreadEvent{ThreadID: w.id, Kind: db.EvUser, Content: text}))
		_, err := w.f.store.ClaimWorkerInput(w.id)
		require.NoError(t, err)
		return
	}
	require.NoError(t, w.f.store.AddThreadEvent(&db.ThreadEvent{ThreadID: w.id, Kind: db.EvUser, Content: text}))
	th := w.thread(t)
	th.Status = db.ThreadWorking
	require.NoError(t, w.f.store.SaveThread(th))
}

func (w *worker) events(t *testing.T) []db.ThreadEvent {
	t.Helper()
	events, err := w.f.store.ListThreadEvents(w.id)
	require.NoError(t, err)
	return events
}

func (w *worker) answers(t *testing.T, name string) int {
	t.Helper()
	n := 0
	for _, e := range w.events(t) {
		if e.Kind == db.EvAssistant && strings.Contains(e.Content, "ack:"+name) {
			n++
		}
	}
	return n
}

func (w *worker) waitAnswered(t *testing.T, name string) {
	t.Helper()
	require.Eventuallyf(t, func() bool { return w.answers(t, name) > 0 }, 5*time.Second, 10*time.Millisecond, "%s: %q was never answered", w.role, name)
}

// answeredSoon reports whether name is answered within a short wait: long
// enough for a message that can run to run, short enough for one that waits.
func (w *worker) answeredSoon(t *testing.T, name string) bool {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if w.answers(t, name) > 0 {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func (w *worker) settle(t *testing.T) {
	t.Helper()
	require.Eventuallyf(t, func() bool { return !w.busy() }, 5*time.Second, 10*time.Millisecond, "%s never went idle", w.role)
}

// launches are the turns launched on the worker's session, in order.
func (w *worker) launches(t *testing.T) []agentboot.ExecutionOptions {
	t.Helper()
	sid := w.thread(t).SessionID
	var out []agentboot.ExecutionOptions
	for _, l := range w.f.agent.Launches() {
		if l.SessionID == sid {
			out = append(out, l)
		}
	}
	return out
}

// differs checks a behaviour the roles do not share yet. decision names the
// worker-loop.md §7 decision that unifies it; want gives each role's
// behaviour today.
func differs[T comparable](t *testing.T, w *worker, decision string, want map[string]T, got T) {
	t.Helper()
	exp, ok := want[w.role]
	require.Truef(t, ok, "differs(%s) names no expectation for role %s", decision, w.role)
	require.Equalf(t, exp, got, "%s (%s differs until %s)", w.role, decision, decision)
}

func forEachRole(t *testing.T, run func(t *testing.T, w *worker)) {
	for _, role := range workerRoles {
		t.Run(role, func(t *testing.T) { run(t, newWorker(t, role)) })
	}
}

// A message sent during a turn waits for it and then runs.
func TestConformanceQueuesBehindARunningTurn(t *testing.T) {
	forEachRole(t, func(t *testing.T, w *worker) {
		w.send(t, "block:a")
		w.dir.waitStarted(t, "a")
		w.send(t, "say:b")
		require.True(t, w.busy())
		require.Zero(t, w.answers(t, "b"), "b waits for a")
		w.dir.releaseTurn("a")
		w.waitAnswered(t, "a")
		w.waitAnswered(t, "b")
		w.settle(t)
	})
}

// While Claude Code runs a turn of its own, the worker reads as busy and a
// message waits for that turn, then runs; nothing needs the user.
func TestConformanceWaitsForClaudesOwnTurn(t *testing.T) {
	forEachRole(t, func(t *testing.T, w *worker) {
		w.occupy(t, "own")
		w.send(t, "say:b")
		require.True(t, w.busy())
		require.False(t, w.answeredSoon(t, "b"), "b waits while the session is held")
		w.dir.releaseTurn("own")
		w.waitAnswered(t, "b")
		w.settle(t)
	})
}

// Stop ends Claude's own turn too, and a waiting message then runs.
func TestConformanceStopEndsClaudesOwnTurn(t *testing.T) {
	forEachRole(t, func(t *testing.T, w *worker) {
		w.occupy(t, "own")
		w.send(t, "say:b")
		w.stop(t)
		// Stop stops the turn only (decision Q3): what waits behind it runs.
		require.True(t, w.answeredSoon(t, "b"))
		w.settle(t)
	})
}

// Stop during a turn with a message queued behind it.
func TestConformanceStopKeepsTheQueue(t *testing.T) {
	forEachRole(t, func(t *testing.T, w *worker) {
		w.send(t, "block:a")
		w.dir.waitStarted(t, "a")
		w.send(t, "say:b")
		w.stop(t)
		w.settle(t)
		require.Zero(t, w.answers(t, "a"), "the stopped turn did not finish")
		require.True(t, w.answeredSoon(t, "b"), "what waited behind the stopped turn runs (Q3)")
	})
}

// Interrupting for a queued message stops the turn and answers that message
// right away.
func TestConformanceInterruptsForAQueuedMessage(t *testing.T) {
	forEachRole(t, func(t *testing.T, w *worker) {
		w.send(t, "block:a")
		w.dir.waitStarted(t, "a")
		w.send(t, "say:b")
		w.interruptFor(t, "say:b")
		w.waitAnswered(t, "b")
		w.settle(t)
		require.Zero(t, w.answers(t, "a"))
	})
}

// Restart closes the process mid-turn; the next message resumes the same
// session in a new one.
func TestConformanceRestartResumesTheSession(t *testing.T) {
	forEachRole(t, func(t *testing.T, w *worker) {
		sid := w.thread(t).SessionID
		w.send(t, "block:a")
		w.dir.waitStarted(t, "a")
		w.restart(t)
		w.settle(t)
		w.send(t, "say:b")
		w.waitAnswered(t, "b")
		w.settle(t)
		require.Equal(t, sid, w.thread(t).SessionID)
		l := w.launches(t)
		require.True(t, l[len(l)-1].Resume, "the next turn resumes the session")
		require.Zero(t, w.answers(t, "a"))
	})
}

// A turn that fails is shown, never re-run on its own; what the next message
// does differs.
func TestConformanceAfterAFailedTurn(t *testing.T) {
	forEachRole(t, func(t *testing.T, w *worker) {
		w.send(t, "fail:a")
		w.settle(t)
		require.Positive(t, countKind(w.events(t), db.EvError), "the failure is visible")
		w.send(t, "say:b")
		// A failed thread takes the next message; the coordinator holds every
		// later message behind the failed input until the user retries or
		// skips it. Decision Q4: a new message continues.
		differs(t, w, "Q4", map[string]bool{roleThread: true, roleSession: true, roleCoordinator: false}, w.answeredSoon(t, "b"))
		require.Zero(t, w.answers(t, "a"), "the failed message is not replayed")
	})
}

// After the app restarts during a turn, the interrupted message is never
// replayed by itself; what the next message does differs.
func TestConformanceAfterTheAppRestartsMidTurn(t *testing.T) {
	forEachRole(t, func(t *testing.T, w *worker) {
		w.crashMidTurn(t, "say:lost")
		w.svc.recoverInterrupted()
		w.send(t, "say:b")
		// Q4 as above.
		differs(t, w, "Q4", map[string]bool{roleThread: true, roleSession: true, roleCoordinator: false}, w.answeredSoon(t, "b"))
		require.Zero(t, w.answers(t, "lost"), "the interrupted message is not replayed")
	})
}

// /clear is refused during a turn and starts a new session when idle.
func TestConformanceClearRotatesTheSession(t *testing.T) {
	forEachRole(t, func(t *testing.T, w *worker) {
		before := w.thread(t).SessionID
		w.send(t, "block:a")
		w.dir.waitStarted(t, "a")
		_, err := w.svc.SendWith(context.Background(), w.id, "/clear", nil, Source{}, SendInsert)
		require.ErrorIs(t, err, ErrBusy)
		w.dir.releaseTurn("a")
		w.waitAnswered(t, "a")
		w.settle(t)
		_, err = w.svc.SendWith(context.Background(), w.id, "/clear", nil, Source{}, SendInsert)
		require.NoError(t, err)
		require.NotEqual(t, before, w.thread(t).SessionID)
		w.send(t, "say:b")
		w.waitAnswered(t, "b")
		l := w.launches(t)
		require.False(t, l[len(l)-1].Resume, "the new session starts fresh")
	})
}

// A turn's tool call and its result are recorded on the worker's transcript
// the same way on every role.
func TestConformanceRecordsToolCallsAlike(t *testing.T) {
	forEachRole(t, func(t *testing.T, w *worker) {
		w.send(t, "tool:probe")
		w.waitAnswered(t, "probe")
		w.settle(t)
		var use, result *db.ThreadEvent
		for _, e := range w.events(t) {
			switch {
			case e.Kind == db.EvToolUse && e.RequestID == "call-probe":
				use = &e
			case e.Kind == db.EvToolResult && e.RequestID == "call-probe":
				result = &e
			}
		}
		require.NotNil(t, use, "the call is recorded")
		require.NotNil(t, result, "its result is recorded")
		require.Equal(t, "probe", use.Content)
		require.JSONEq(t, `{"q":"probe"}`, use.Payload)
		require.Equal(t, "result of probe", result.Content)
		require.Empty(t, use.Parent)
	})
}

// Clearing the queue takes back the user's waiting messages on every role:
// their text comes back, oldest first, and none of them runs.
func TestConformanceClearQueueTakesMessagesBack(t *testing.T) {
	forEachRole(t, func(t *testing.T, w *worker) {
		w.send(t, "block:a")
		w.dir.waitStarted(t, "a")
		w.send(t, "say:b")
		w.send(t, "say:c")
		got, err := w.svc.ClearQueued(w.id)
		require.NoError(t, err)
		require.Equal(t, []string{"say:b", "say:c"}, got)
		w.dir.releaseTurn("a")
		w.waitAnswered(t, "a")
		w.settle(t)
		require.False(t, w.answeredSoon(t, "b"))
		require.Zero(t, w.answers(t, "c"))
		for _, e := range w.events(t) {
			require.Falsef(t, e.Kind == db.EvUser && (e.Content == "say:b" || e.Content == "say:c"), "%s: a taken-back message still reads as sent", w.role)
		}
	})
}
