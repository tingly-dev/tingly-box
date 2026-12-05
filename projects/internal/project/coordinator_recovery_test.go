package project

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/coordtest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// occupySession runs a turn on the coordinator's Claude session that the
// coordinator did not start, as Claude Code does for a background task's
// result. It holds the session until release is closed.
func occupySession(t *testing.T, f *testFixture, svc *Service) {
	t.Helper()
	main, err := f.store.GetThread(f.project.MainThreadID)
	require.NoError(t, err)
	main.SessionID = uuid.NewString()
	require.NoError(t, f.store.SaveThread(main))
	ok := svc.Coordinator.sessions.engine.Start(main.SessionID, t.TempDir(), "background", false, func(context.Context) agentboot.ExecutionOptions { return agentboot.ExecutionOptions{} })
	require.True(t, ok)
}

// A message that finds the session busy was never sent: it waits for the
// session instead of becoming an interrupted input nobody can recover.
func TestCoordinatorWaitsForABusySession(t *testing.T) {
	release := make(chan struct{})
	f, svc := newServiceFixture(t, testHost{}, func(turn *enginetest.Turn) error {
		turn.Init("m")
		<-release
		return nil
	}, func(c *coordtest.Turn) error { c.Reply("answered"); return nil })
	occupySession(t, f, svc)
	_, err := svc.Coordinator.Post(f.project.ID, "hello", nil, Source{})
	require.NoError(t, err)
	time.Sleep(300 * time.Millisecond)
	id, err := f.store.UncertainCoordinatorInput(f.project.ID)
	require.NoError(t, err)
	require.Empty(t, id, "a message that was never sent is not an uncertain input")
	close(release)
	waitMessages(t, f.store, f.project.ID, func(m []db.ThreadEvent) bool { return countKind(m, db.EvAssistant) == 1 })
	require.Zero(t, countKind(waitMessages(t, f.store, f.project.ID, func([]db.ThreadEvent) bool { return true }), db.EvError))
}

// While Claude's own turn holds the session the coordinator reads as busy, as
// a thread does, and the stop button stops that turn so the message runs.
func TestCoordinatorStopEndsClaudesOwnTurnForAWaitingMessage(t *testing.T) {
	f, svc := newServiceFixture(t, testHost{}, func(turn *enginetest.Turn) error {
		turn.Init("m")
		<-turn.Ctx.Done()
		return turn.Ctx.Err()
	}, func(c *coordtest.Turn) error { c.Reply("answered"); return nil })
	occupySession(t, f, svc)
	_, err := svc.Coordinator.Post(f.project.ID, "hello", nil, Source{})
	require.NoError(t, err)
	time.Sleep(200 * time.Millisecond)
	require.True(t, svc.Coordinator.Busy(f.project.ID), "the page shows the coordinator working")
	n, err := f.store.PendingCoordinatorInputs(f.project.ID)
	require.NoError(t, err)
	require.Equal(t, 1, n, "the message waits in line")
	require.NoError(t, svc.Coordinator.StopTurn(f.project.ID))
	waitMessages(t, f.store, f.project.ID, func(m []db.ThreadEvent) bool { return countKind(m, db.EvAssistant) == 1 })
}

// Recovery is a decision about stored state: it never fails because a turn
// or the queue looks busy.
func TestCoordinatorRecoverIgnoresBusyState(t *testing.T) {
	f, svc := newServiceFixture(t, testHost{}, nil, func(c *coordtest.Turn) error { c.Reply("answered"); return nil })
	ev := &db.ThreadEvent{ThreadID: f.project.MainThreadID, Kind: db.EvUser, Content: "interrupted"}
	require.NoError(t, f.store.AddCoordinatorInput(f.project.ID, ev))
	in, err := f.store.ClaimCoordinatorInput(f.project.ID)
	require.NoError(t, err)
	require.NoError(t, f.store.FinishCoordinatorInput(in.ID, false))
	svc.Coordinator.mu.Lock()
	svc.Coordinator.queues[f.project.ID] = &queue{running: true}
	svc.Coordinator.mu.Unlock()
	require.NoError(t, svc.Coordinator.RecoverInput(f.project.ID, in.ID, true))
	svc.Coordinator.mu.Lock()
	svc.Coordinator.queues[f.project.ID].running = false
	svc.Coordinator.mu.Unlock()
	svc.Coordinator.wake(f.project.ID)
	waitMessages(t, f.store, f.project.ID, func(m []db.ThreadEvent) bool { return countKind(m, db.EvAssistant) == 1 })
}

// Restart stops a running turn, closes the process and the next message
// resumes the same session in a new one.
func TestCoordinatorRestartStopsTurnAndResumes(t *testing.T) {
	started := make(chan struct{}, 1)
	first := true
	var seen prompts
	f, svc := newServiceFixture(t, testHost{}, nil, func(c *coordtest.Turn) error {
		seen.add(c)
		if first {
			first = false
			started <- struct{}{}
			<-c.Ctx.Done()
			return c.Ctx.Err()
		}
		c.Reply("back")
		return nil
	})
	_, err := svc.Coordinator.Post(f.project.ID, "first", nil, Source{})
	require.NoError(t, err)
	<-started
	require.NoError(t, svc.Coordinator.Restart(f.project.ID))
	require.Eventually(t, func() bool { return !svc.Coordinator.Busy(f.project.ID) }, 5*time.Second, 10*time.Millisecond)
	id, err := f.store.UncertainCoordinatorInput(f.project.ID)
	require.NoError(t, err)
	require.Empty(t, id, "a restart the user asked for leaves nothing to recover")
	_, err = svc.Coordinator.Post(f.project.ID, "second", nil, Source{})
	require.NoError(t, err)
	waitMessages(t, f.store, f.project.ID, func(m []db.ThreadEvent) bool { return countKind(m, db.EvAssistant) == 1 })
	l := f.agent.Launches()
	require.Len(t, l, 2)
	require.Equal(t, l[0].SessionID, l[1].SessionID)
	require.True(t, l[1].Resume)
}

// Restart does not decide an interrupted input for the user.
func TestCoordinatorRestartKeepsAnInterruptedInput(t *testing.T) {
	f, svc := newServiceFixture(t, testHost{}, nil, func(c *coordtest.Turn) error { c.Reply("x"); return nil })
	ev := &db.ThreadEvent{ThreadID: f.project.MainThreadID, Kind: db.EvUser, Content: "interrupted"}
	require.NoError(t, f.store.AddCoordinatorInput(f.project.ID, ev))
	in, err := f.store.ClaimCoordinatorInput(f.project.ID)
	require.NoError(t, err)
	require.NoError(t, f.store.FinishCoordinatorInput(in.ID, false))
	require.NoError(t, svc.Coordinator.Restart(f.project.ID))
	got, err := f.store.UncertainCoordinatorInput(f.project.ID)
	require.NoError(t, err)
	require.Equal(t, in.ID, got)
}

// Claude Code can start its own turn just as the message is sent: the engine
// reports NotSent. Nothing reached the model, so the message waits, as a
// thread's does, instead of becoming an input that needs recovery.
func TestCoordinatorRequeuesAMessageClaudeDidNotReceive(t *testing.T) {
	release, started := make(chan struct{}), make(chan struct{}, 1)
	first := true
	f, svc := newServiceFixture(t, testHost{}, nil, func(c *coordtest.Turn) error {
		if first {
			first = false
			started <- struct{}{}
			<-release
		}
		c.Reply("answered")
		return nil
	})
	_, err := svc.Coordinator.Post(f.project.ID, "hello", nil, Source{})
	require.NoError(t, err)
	<-started
	main, err := f.store.GetThread(f.project.MainThreadID)
	require.NoError(t, err)
	svc.Coordinator.sessions.turnEnded(main.SessionID, engine.TurnEnd{NotSent: true})
	time.Sleep(200 * time.Millisecond)
	id, err := f.store.UncertainCoordinatorInput(f.project.ID)
	require.NoError(t, err)
	require.Empty(t, id, "a message Claude never received needs no recovery")
	close(release)
	waitMessages(t, f.store, f.project.ID, func(m []db.ThreadEvent) bool { return countKind(m, db.EvAssistant) >= 1 })
	require.Eventually(t, func() bool { return !svc.Coordinator.Busy(f.project.ID) }, 5*time.Second, 10*time.Millisecond)
	id, err = f.store.UncertainCoordinatorInput(f.project.ID)
	require.NoError(t, err)
	require.Empty(t, id)
}
