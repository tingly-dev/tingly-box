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

func assistantTexts(t *testing.T, f *testFixture, id string) []string {
	t.Helper()
	events, err := f.store.ListThreadEvents(id)
	require.NoError(t, err)
	var out []string
	for _, e := range events {
		if e.Kind == db.EvAssistant {
			out = append(out, e.Content)
		}
	}
	return out
}

func hasText(texts []string, want string) bool {
	for _, s := range texts {
		if s == want {
			return true
		}
	}
	return false
}

// Interrupting for a held message stops the running turn, keeps what that turn
// already produced, and starts a new turn with the message at once.
func TestInterruptQueuedStopsTheTurnAndSendsTheMessageNow(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error {
		if turn.Prompt == "long" {
			turn.Say("halfway there", 1, 1)
			<-turn.Ctx.Done()
			return turn.Ctx.Err()
		}
		turn.Say("did "+turn.Prompt, 1, 1)
		return nil
	})
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "long"})
	require.NoError(t, err)
	waitStatus(t, f.store, th.ID, db.ThreadWorking)
	require.Eventually(t, func() bool { return hasText(assistantTexts(t, f, th.ID), "halfway there") }, 5*time.Second, 10*time.Millisecond)

	_, err = f.threads.SendWith(context.Background(), th.ID, "urgent", nil, Source{}, SendNextTurn)
	require.NoError(t, err)
	held := chips(t, f, th.ID, "held")
	require.Len(t, held, 1)

	_, err = f.threads.InterruptQueued(th.ID, held[0].ID, Source{})
	require.NoError(t, err)

	// The stopped turn's partial reply stays, the chip becomes sent, and the
	// message is the new turn's: the model works on it now.
	assert.Equal(t, "did urgent", f.report(t).Text)
	assert.Contains(t, assistantTexts(t, f, th.ID), "halfway there")
	assert.Contains(t, userTexts(t, f, th.ID), "urgent")
	assert.Empty(t, chips(t, f, th.ID, "held"))
	assert.Len(t, chips(t, f, th.ID, "sent"), 1)

	// A second click finds nothing to interrupt for.
	_, err = f.threads.InterruptQueued(th.ID, held[0].ID, Source{})
	require.ErrorIs(t, err, ErrNotQueued)
}

// A message whose turn ended just before the click still goes, in a turn of its
// own: there is nothing to stop, but nothing is lost either.
func TestInterruptQueuedWithoutARunningTurnSendsTheMessage(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("did "+turn.Prompt, 1, 1)
		return nil
	})
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "first"})
	require.NoError(t, err)
	assert.Equal(t, "did first", f.report(t).Text)
	require.Eventually(t, func() bool { return !f.threads.Running(th.ID) }, 5*time.Second, 10*time.Millisecond)

	// A chip held for a turn that is already over.
	tf, err := f.store.GetThread(th.ID)
	require.NoError(t, err)
	chipID := f.threads.holdMessage(tf, queued{text: "now", held: true})
	f.threads.mu.Lock()
	f.threads.active[th.ID] = &activeThread{queue: []queued{{text: "now", held: true, eventID: chipID}}}
	f.threads.mu.Unlock()

	_, err = f.threads.InterruptQueued(th.ID, chipID, Source{})
	require.NoError(t, err)
	assert.Equal(t, "did now", f.report(t).Text)
}

// Stopping a turn for a message already written into it (the "stop and send"
// offered while it still looks unread) keeps the message: Claude Code ends the
// turn and starts a new one with it. The host records that new turn and does
// not write the message again.
func TestStopAfterAnInsertLetsTheMessageBeReadInTheNewTurn(t *testing.T) {
	fc := newFakeClaude(t)
	f := liveThreads(t, fc)
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "first"})
	require.NoError(t, err)
	assert.Contains(t, fc.next(t), "first")
	fc.write(t, map[string]any{"type": "system", "subtype": "init", "session_id": "s1", "model": "m"})
	require.Eventually(t, func() bool { return threadInsertable(f, th.ID) }, 5*time.Second, 10*time.Millisecond)

	_, err = f.threads.SendWith(context.Background(), th.ID, "urgent", nil, Source{}, SendInsert)
	require.NoError(t, err)
	assert.Contains(t, fc.next(t), "urgent")
	require.Len(t, injectedUserEvents(t, f, th.ID), 1)

	// The conversion action is Stop; the CLI then ends the turn and starts a
	// new one that reads the queued message.
	f.threads.Stop(th.ID, Source{})
	fc.endTurn(t, "interrupted")
	fc.endTurn(t, "after stop")
	require.Eventually(t, func() bool { return !f.threads.Running(th.ID) }, 5*time.Second, 10*time.Millisecond)

	// The message was read once, not resent, and the new turn's answer is in
	// the conversation.
	assert.Len(t, injectedUserEvents(t, f, th.ID), 1)
	assert.Contains(t, assistantTexts(t, f, th.ID), "after stop")
}

// A message already taken back (or otherwise no longer Waiting) cannot be
// stopped for: the interrupt finds nothing and the turn keeps running.
func TestInterruptQueuedAfterTheMessageWasTakenBackDoesNothing(t *testing.T) {
	release := make(chan struct{})
	f := newFixture(t, func(turn *enginetest.Turn) error {
		if turn.Prompt == "long" {
			<-release
			<-turn.Ctx.Done()
			return turn.Ctx.Err()
		}
		turn.Say("did "+turn.Prompt, 1, 1)
		return nil
	})
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "long"})
	require.NoError(t, err)
	waitStatus(t, f.store, th.ID, db.ThreadWorking)
	_, err = f.threads.SendWith(context.Background(), th.ID, "later", nil, Source{}, SendNextTurn)
	require.NoError(t, err)
	held := chips(t, f, th.ID, "held")
	require.Len(t, held, 1)
	require.True(t, f.threads.RemoveQueued(th.ID, held[0].ID))

	_, err = f.threads.InterruptQueued(th.ID, held[0].ID, Source{})
	require.ErrorIs(t, err, ErrNotQueued)
	close(release)
}

// When the turn is stopped for a held message but the new turn cannot start
// (the thread starts restarting in between), the message is held again and
// the other held messages stay queued (Stop drops nothing, worker-loop.md Q3):
// all of them are answered once the stopped turn is over.
func TestInterruptQueuedKeepsEveryMessageWhenTheNewTurnCannotStart(t *testing.T) {
	release := make(chan struct{})
	f := newFixture(t, func(turn *enginetest.Turn) error {
		if turn.Prompt == "long" {
			// The script ignores the stop, but the engine settles a cancelled
			// turn without waiting for it: the turn may still be in flight
			// when the enqueue is refused, or already over.
			<-release
			return nil
		}
		turn.Say("did "+turn.Prompt, 1, 1)
		return nil
	})
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "long"})
	require.NoError(t, err)
	waitStatus(t, f.store, th.ID, db.ThreadWorking)
	_, err = f.threads.SendWith(context.Background(), th.ID, "first held", nil, Source{}, SendNextTurn)
	require.NoError(t, err)
	_, err = f.threads.SendWith(context.Background(), th.ID, "second held", nil, Source{}, SendNextTurn)
	require.NoError(t, err)
	held := chips(t, f, th.ID, "held")
	require.Len(t, held, 2)

	// Let the interrupt take the chip and stop the turn, then begin a restart
	// before it can enqueue the message: the enqueue is refused.
	f.threads.startMu.Lock()
	result := make(chan error, 1)
	go func() {
		_, err := f.threads.InterruptQueued(th.ID, held[0].ID, Source{})
		result <- err
	}()
	require.Eventually(t, func() bool {
		f.threads.mu.Lock()
		defer f.threads.mu.Unlock()
		at, _ := f.threads.heldAt(th.ID, held[0].ID)
		return at < 0
	}, 5*time.Second, 10*time.Millisecond)
	f.threads.mu.Lock()
	f.threads.restarting[th.ID] = true
	f.threads.mu.Unlock()
	f.threads.startMu.Unlock()
	err = <-result
	// The restart ends as Restart does: the queue it held runs.
	f.threads.mu.Lock()
	delete(f.threads.restarting, th.ID)
	f.threads.mu.Unlock()
	f.threads.next(th.ID)

	require.ErrorIs(t, err, ErrRestarting)
	assert.Empty(t, chips(t, f, th.ID, "removed"), "nothing was dropped")

	// Nothing is lost: the clicked message is held again (or started at once
	// if the stopped turn is already over), the other one still waits, and
	// both are answered.
	close(release)
	require.Eventually(t, func() bool {
		events, _ := f.store.ListThreadEvents(th.ID)
		answered := 0
		for _, e := range events {
			if e.Kind == db.EvAssistant && (e.Content == "did first held" || e.Content == "did second held") {
				answered++
			}
		}
		return answered == 2
	}, 5*time.Second, 10*time.Millisecond, "a held message was never answered")
}

// Interrupting for a message that is not waiting is a no-op, whatever its id.
func TestInterruptQueuedOfAnUnknownMessageDoesNothing(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("done", 1, 1)
		return nil
	})
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "quick"})
	require.NoError(t, err)
	f.report(t)
	_, err = f.threads.InterruptQueued(th.ID, "no-such-event", Source{})
	require.ErrorIs(t, err, ErrNotQueued)
}

// A held message put back after a stop (an interrupt whose new turn could not
// start) is new work, as a message sent after Stop is: when the stopped turn
// ends, it runs instead of being dropped with the queue the stop cleared.
func TestHeldMessagePutBackAfterAStopRunsWhenTheStoppedTurnEnds(t *testing.T) {
	release := make(chan struct{})
	f := newFixture(t, func(turn *enginetest.Turn) error {
		if turn.Prompt == "long" {
			<-release
			return nil
		}
		turn.Say("did "+turn.Prompt, 1, 1)
		return nil
	})
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "long"})
	require.NoError(t, err)
	waitStatus(t, f.store, th.ID, db.ThreadWorking)
	_, err = f.threads.SendWith(context.Background(), th.ID, "later", nil, Source{}, SendNextTurn)
	require.NoError(t, err)
	held := chips(t, f, th.ID, "held")
	require.Len(t, held, 1)

	// What InterruptQueued does when its enqueue is refused, with the stopped
	// turn still in flight: take the message, stop, hold it again.
	f.threads.mu.Lock()
	q, ok := f.threads.takeHeld(th.ID, held[0].ID)
	f.threads.mu.Unlock()
	require.True(t, ok)
	f.threads.stopQueued(th.ID, Source{})
	f.threads.requeueHeld(th.ID, q)

	close(release)
	require.Eventually(t, func() bool {
		events, _ := f.store.ListThreadEvents(th.ID)
		for _, e := range events {
			if e.Kind == db.EvAssistant && e.Content == "did later" {
				return true
			}
		}
		return false
	}, 5*time.Second, 10*time.Millisecond, "the message held again was dropped when the stopped turn ended")
}
