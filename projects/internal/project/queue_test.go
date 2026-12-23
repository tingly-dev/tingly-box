package project

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// chipState is the state of the chip holding text, or "" when there is none.
func chipState(t *testing.T, w *worker, text string) string {
	t.Helper()
	state := ""
	for _, e := range w.events(t) {
		if e.Kind == db.EvQueued && e.Content == text {
			for _, s := range []string{"held", "sent", "removed"} {
				if strings.Contains(e.Payload, `"state":"`+s+`"`) {
					state = s
				}
			}
		}
	}
	return state
}

// After a restart the saved messages go one at a time: the one behind the
// first stays a held chip, which the user can still take back, until its turn.
func TestRestoredQueueKeepsItsChipsHeld(t *testing.T) {
	w := newWorker(t, roleThread)
	w.send(t, "block:a")
	w.dir.waitStarted(t, "a")
	for _, text := range []string{"block:b", "say:c"} {
		_, err := w.svc.SendWith(context.Background(), w.id, text, nil, Source{}, SendNextTurn)
		require.NoError(t, err)
	}
	w.restartApp(t)
	w.dir.waitStarted(t, "b")
	require.Equal(t, "sent", chipState(t, w, "block:b"))
	require.Equal(t, "held", chipState(t, w, "say:c"))
	ids, err := w.f.store.PendingWorkerInputEventIDs(w.id)
	require.NoError(t, err)
	require.Len(t, ids, 1, "only c still waits")
	w.dir.releaseTurn("b")
	w.waitAnswered(t, "c")
	w.settle(t)
	ids, err = w.f.store.PendingWorkerInputEventIDs(w.id)
	require.NoError(t, err)
	require.Empty(t, ids)
}

// A thread that cannot take messages any more when the app starts again (its
// project was paused meanwhile) drops what was saved, as a pause would have.
func TestRestoredQueueOfAPausedProjectIsDropped(t *testing.T) {
	w := newWorker(t, roleThread)
	w.send(t, "block:a")
	w.dir.waitStarted(t, "a")
	_, err := w.svc.SendWith(context.Background(), w.id, "say:b", nil, Source{}, SendNextTurn)
	require.NoError(t, err)
	w.quitApp()
	p, err := w.f.store.GetProject(w.pid)
	require.NoError(t, err)
	p.Paused = true
	require.NoError(t, w.f.store.SaveProject(p))
	w.startApp(t)
	require.False(t, w.answeredSoon(t, "b"))
	require.Equal(t, "removed", chipState(t, w, "say:b"))
	ids, err := w.f.store.PendingWorkerInputEventIDs(w.id)
	require.NoError(t, err)
	require.Empty(t, ids)
}

// A message that waits as itself (already in the transcript, with no chip:
// how an IM chat or the coordinator's message_thread reaches a busy thread)
// is saved too, and is not written to the transcript a second time.
func TestRestoredQueueKeepsMessagesWithoutAChip(t *testing.T) {
	w := newWorker(t, roleThread)
	w.send(t, "block:a")
	w.dir.waitStarted(t, "a")
	_, err := w.svc.Threads.Send(context.Background(), w.id, "say:b", Source{Kind: db.SourceIM}, nil)
	require.NoError(t, err)
	w.restartApp(t)
	w.waitAnswered(t, "b")
	w.settle(t)
	n := 0
	for _, e := range w.events(t) {
		if e.Kind == db.EvUser && e.Content == "say:b" {
			n++
			require.Equal(t, db.SourceIM, e.Source)
		}
	}
	require.Equal(t, 1, n)
}
