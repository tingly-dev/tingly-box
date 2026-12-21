package project

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// A thread that has shown no activity for a while is still working while its
// process runs background tasks. Releasing the held report after HoldMax
// tells the coordinator, but must not make the card read as done.
func TestBackgroundThreadStaysWorkingAfterItsReportIsReleased(t *testing.T) {
	f, tasks := backgroundFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("Dev server is up.", 1, 1)
		return nil
	})
	f.threads.HoldMax = 100 * time.Millisecond
	tasks.Store(1)
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "serve"})
	require.NoError(t, err)
	f.report(t)

	time.Sleep(150 * time.Millisecond)
	got, err := f.store.GetThread(th.ID)
	require.NoError(t, err)
	assert.Equal(t, db.ThreadWorking, got.Status, "tasks still run: the thread is working")

	tasks.Store(0)
	threadStore{f.threads}.Append(f.threads.sessionOf(th.ID), tasksChanged())
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
}

// Output from the process (a background task reporting in) keeps the held
// report waiting: HoldMax is silence, not a wall-clock cap.
func TestHeldReportWaitsWhileTheProcessShowsLife(t *testing.T) {
	f, tasks := backgroundFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("Tests are running.", 1, 1)
		return nil
	})
	f.threads.HoldMax = 300 * time.Millisecond
	tasks.Store(1)
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "test"})
	require.NoError(t, err)
	waitFirstTurn(t, f, th.ID)

	sid := f.threads.sessionOf(th.ID)
	var released atomic.Bool
	go func() {
		<-time.After(1500 * time.Millisecond)
		released.Store(true)
	}()
	for !released.Load() {
		f.threads.engine.Touch(sid)
		select {
		case r := <-f.reports:
			t.Fatalf("report %q released while the process was active", r.Kind)
		case <-time.After(50 * time.Millisecond):
		}
	}
	rep := f.report(t) // silent now: released after HoldMax
	assert.Equal(t, "Tests are running.", rep.Text)
}

// A thread with only background tasks left holds its concurrency slot: it is
// running work like any other turn.
func TestBackgroundTasksHoldTheProjectsSlot(t *testing.T) {
	f, _ := backgroundFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("started", 1, 1)
		return nil
	})
	var aTasks atomic.Int64
	var aID atomic.Value
	f.threads.backgroundList = func(id string) []engine.TaskBrief {
		if v := aID.Load(); v != nil && v.(string) == id {
			return make([]engine.TaskBrief, aTasks.Load())
		}
		return nil
	}
	p := *f.project
	p.MaxRunningThreads = 1
	f.threads.ApplyLimit(&p)

	aTasks.Store(1)
	a, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "a"})
	require.NoError(t, err)
	aID.Store(a.ID)
	waitFirstTurn(t, f, a.ID)

	b, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "b"})
	require.NoError(t, err)
	time.Sleep(300 * time.Millisecond)
	got, _ := f.store.GetThread(b.ID)
	assert.Equal(t, 0, got.Turns, "b waits: a's background tasks use the only slot")
	assert.True(t, got.Queued)

	aTasks.Store(0)
	threadStore{f.threads}.Append(f.threads.sessionOf(a.ID), tasksChanged())
	waitFirstTurn(t, f, b.ID)
}

// A new message to a thread whose tasks hold its slot runs under that slot
// instead of waiting behind itself.
func TestMessageToBackgroundThreadReusesItsSlot(t *testing.T) {
	f, tasks := backgroundFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("ok", 1, 1)
		return nil
	})
	p := *f.project
	p.MaxRunningThreads = 1
	f.threads.ApplyLimit(&p)
	tasks.Store(1)
	a, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "a"})
	require.NoError(t, err)
	waitFirstTurn(t, f, a.ID)

	_, err = f.threads.Send(context.Background(), a.ID, "more", Source{}, nil)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		got, _ := f.store.GetThread(a.ID)
		return got.Turns == 2
	}, 3*time.Second, 10*time.Millisecond)
}

// A thread with only background tasks is still checked for silence, on the
// same activity clock as a running turn.
func TestStalledAlsoCoversBackgroundOnlyThreads(t *testing.T) {
	f, tasks := backgroundFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("started", 1, 1)
		return nil
	})
	f.threads.StallAfter = time.Minute
	tasks.Store(1)
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "a"})
	require.NoError(t, err)
	waitFirstTurn(t, f, th.ID)

	f.threads.CheckStalled(time.Now().Add(30 * time.Second))
	f.noReport(t, 100*time.Millisecond)
	f.threads.CheckStalled(time.Now().Add(2 * time.Minute))
	rep := f.report(t)
	assert.Equal(t, ReportStalled, rep.Kind)
	assert.Contains(t, rep.Text, "background")
}

// Process output refreshes the stall clock even when the thread's own
// events are old.
func TestStalledUsesTheProcessActivityClock(t *testing.T) {
	f, tasks := backgroundFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("started", 1, 1)
		return nil
	})
	f.threads.StallAfter = time.Minute
	tasks.Store(1)
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "a"})
	require.NoError(t, err)
	waitFirstTurn(t, f, th.ID)

	later := time.Now().Add(2 * time.Minute)
	f.threads.engine.TouchAt(f.threads.sessionOf(th.ID), later.Add(-10*time.Second))
	f.threads.CheckStalled(later)
	f.noReport(t, 100*time.Millisecond)
}
