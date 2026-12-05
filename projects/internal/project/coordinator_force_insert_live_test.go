package project

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// A message queued behind the coordinator's running turn can be forced into
// that turn: it reaches the process at once, leaves the queue, is recorded as
// injected, and does not start a turn of its own afterwards.
func TestCoordinatorForcedInsertMovesAQueuedMessageIntoTheRunningTurn(t *testing.T) {
	fc := newFakeClaude(t)
	svc, store := liveService(t, fc)
	p, err := svc.Create(context.Background(), NewProjectSpec{Name: "Project"})
	require.NoError(t, err)

	_, err = svc.Coordinator.Post(p.ID, "start the work", nil, Source{})
	require.NoError(t, err)
	assert.Contains(t, fc.next(t), "start the work")
	fc.write(t, map[string]any{"type": "system", "subtype": "init", "session_id": "s1", "model": "m"})
	require.Eventually(t, func() bool { return svc.Coordinator.Insertable(p.ID) }, 5*time.Second, 10*time.Millisecond)

	queued, err := svc.Coordinator.Post(p.ID, "also check staging", nil, Source{})
	require.NoError(t, err)
	ids, err := store.PendingCoordinatorInputEventIDs(p.ID)
	require.NoError(t, err)
	require.Equal(t, []string{queued.ID}, ids)

	inserted, err := svc.Coordinator.InsertQueued(p.ID, queued.ID)
	require.NoError(t, err)
	assert.True(t, inserted)
	assert.Contains(t, fc.next(t), "also check staging", "the process was written the queued message mid-turn")
	ids, err = store.PendingCoordinatorInputEventIDs(p.ID)
	require.NoError(t, err)
	assert.Empty(t, ids, "the input is handled, so the queue does not run it again")
	assert.True(t, svc.Coordinator.Busy(p.ID), "the turn keeps running")

	// A second click finds nothing to do.
	_, err = svc.Coordinator.InsertQueued(p.ID, queued.ID)
	require.ErrorIs(t, err, ErrNotQueued)

	fc.endTurn(t, "On it.")
	select {
	case s := <-fc.got:
		t.Fatalf("the forced message started a turn of its own: %q", s)
	case <-time.After(200 * time.Millisecond):
	}
}

// With no turn running there is nothing to join: the forced insert says so and
// leaves the message queued, and it then runs as its own turn.
func TestCoordinatorForcedInsertWithoutARunningTurnStaysQueued(t *testing.T) {
	fc := newFakeClaude(t)
	svc, store := liveService(t, fc)
	p, err := svc.Create(context.Background(), NewProjectSpec{Name: "Project"})
	require.NoError(t, err)

	// A pending input with no turn behind it (the queue was not woken).
	main, err := store.GetThread(p.MainThreadID)
	require.NoError(t, err)
	queued := &db.ThreadEvent{Kind: db.EvUser, Content: "no turn yet", ThreadID: main.ID}
	require.NoError(t, store.AddCoordinatorInput(p.ID, queued))

	inserted, err := svc.Coordinator.InsertQueued(p.ID, queued.ID)
	require.ErrorIs(t, err, ErrNotInsertable)
	assert.False(t, inserted)

	// It stays queued; InsertQueued wakes a worker, which runs it as its turn.
	assert.Contains(t, fc.next(t), "no turn yet")
	fc.endTurn(t, "Done.")
}

// Forcing an input that is not waiting is a no-op, whatever its id.
func TestCoordinatorForcedInsertOfAnUnknownInputDoesNothing(t *testing.T) {
	fc := newFakeClaude(t)
	svc, _ := liveService(t, fc)
	p, err := svc.Create(context.Background(), NewProjectSpec{Name: "Project"})
	require.NoError(t, err)
	_, err = svc.Coordinator.Post(p.ID, "start", nil, Source{})
	require.NoError(t, err)
	fc.next(t)
	fc.write(t, map[string]any{"type": "system", "subtype": "init", "session_id": "s1", "model": "m"})
	require.Eventually(t, func() bool { return svc.Coordinator.Insertable(p.ID) }, 5*time.Second, 10*time.Millisecond)

	_, err = svc.Coordinator.InsertQueued(p.ID, "no-such-event")
	require.ErrorIs(t, err, ErrNotQueued)
	fc.endTurn(t, "Done.")
}
