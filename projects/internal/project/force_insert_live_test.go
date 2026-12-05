package project

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// A held ("send after this turn") message can be forced into the running turn:
// it is written to the process at once, leaves the chip, and is recorded as an
// injected user message; the turn goes on and no second turn is started for it.
func TestForcedInsertMovesAHeldMessageIntoTheRunningTurn(t *testing.T) {
	fc := newFakeClaude(t)
	f := liveThreads(t, fc)
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "first"})
	require.NoError(t, err)
	assert.Contains(t, fc.next(t), "first")
	waitStatus(t, f.store, th.ID, db.ThreadWorking)
	fc.write(t, map[string]any{"type": "system", "subtype": "init", "session_id": "s1", "model": "m"})
	require.Eventually(t, func() bool { return threadInsertable(f, th.ID) }, 5*time.Second, 10*time.Millisecond)

	_, err = f.threads.SendWith(context.Background(), th.ID, "send later", nil, Source{}, SendNextTurn)
	require.NoError(t, err)
	held := chips(t, f, th.ID, "held")
	require.Len(t, held, 1)
	select {
	case s := <-fc.got:
		t.Fatalf("a held message reached the process before it was forced: %q", s)
	case <-time.After(100 * time.Millisecond):
	}

	_, inserted, err := f.threads.InsertQueued(th.ID, held[0].ID)
	require.NoError(t, err)
	assert.True(t, inserted)
	assert.Contains(t, fc.next(t), "send later", "the process was written the held message mid-turn")
	assert.Empty(t, chips(t, f, th.ID, "held"), "the chip is gone")
	assert.Len(t, chips(t, f, th.ID, "sent"), 1)
	injected := injectedUserEvents(t, f, th.ID)
	require.Len(t, injected, 1, "the transcript records it as joined to the turn")
	assert.Equal(t, "send later", injected[0].Content)
	assert.True(t, f.threads.Running(th.ID), "the turn keeps running")

	// A second click finds nothing to do: the message is no longer held.
	_, inserted, err = f.threads.InsertQueued(th.ID, held[0].ID)
	require.ErrorIs(t, err, ErrNotQueued)
	assert.False(t, inserted)

	fc.endTurn(t, "done")
	assert.Equal(t, "done", f.report(t).Text)
	select {
	case s := <-fc.got:
		t.Fatalf("the forced message started a second turn: %q", s)
	case <-time.After(200 * time.Millisecond):
	}
}

// Forcing the later of two held messages leaves the other one held, and it
// still runs as the next turn: nothing is lost and the order is kept.
func TestForcedInsertLeavesTheOtherHeldMessagesHeld(t *testing.T) {
	fc := newFakeClaude(t)
	f := liveThreads(t, fc)
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "first"})
	require.NoError(t, err)
	fc.next(t)
	waitStatus(t, f.store, th.ID, db.ThreadWorking)
	fc.write(t, map[string]any{"type": "system", "subtype": "init", "session_id": "s1", "model": "m"})
	require.Eventually(t, func() bool { return threadInsertable(f, th.ID) }, 5*time.Second, 10*time.Millisecond)

	for _, msg := range []string{"one", "two"} {
		_, err = f.threads.SendWith(context.Background(), th.ID, msg, nil, Source{}, SendNextTurn)
		require.NoError(t, err)
	}
	held := chips(t, f, th.ID, "held")
	require.Len(t, held, 2)

	_, inserted, err := f.threads.InsertQueued(th.ID, held[1].ID)
	require.NoError(t, err)
	assert.True(t, inserted)
	assert.Contains(t, fc.next(t), "two")
	assert.Len(t, chips(t, f, th.ID, "held"), 1, "the other held message stays held")
	assert.Equal(t, "one", chips(t, f, th.ID, "held")[0].Content)

	fc.endTurn(t, "first done")
	assert.Contains(t, fc.next(t), "one", "the remaining held message runs as the next turn")
	fc.endTurn(t, "second done")
}

// For an agent that reads input only between turns, forcing a held message
// cannot join: the call says so and the message stays held, then runs as the
// next turn after the current one, so nothing is dropped.
func TestForcedInsertCannotJoinAnAgentThatReadsBetweenTurns(t *testing.T) {
	release := make(chan struct{})
	f := newFixture(t, func(turn *enginetest.Turn) error {
		if !turn.Opts.Resume {
			<-release
		}
		turn.Say("did "+turn.Prompt, 1, 1)
		return nil
	})
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "first"})
	require.NoError(t, err)
	waitStatus(t, f.store, th.ID, db.ThreadWorking)

	_, err = f.threads.SendWith(context.Background(), th.ID, "later", nil, Source{}, SendNextTurn)
	require.NoError(t, err)
	held := chips(t, f, th.ID, "held")
	require.Len(t, held, 1)

	_, inserted, err := f.threads.InsertQueued(th.ID, held[0].ID)
	require.ErrorIs(t, err, ErrNotInsertable)
	assert.False(t, inserted)
	assert.Len(t, chips(t, f, th.ID, "held"), 1, "the message stays held for the next turn")

	close(release)
	assert.Equal(t, "did first", f.report(t).Text)
	assert.Equal(t, "did later", f.report(t).Text)
	assert.Empty(t, chips(t, f, th.ID, "held"))
	assert.Len(t, chips(t, f, th.ID, "sent"), 1)
}
