package project

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/projects/internal/coordtest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// Interrupting for a queued coordinator message stops the running turn, keeps
// what it already produced, and has the queue answer that message first.
func TestCoordinatorInterruptQueuedStopsAndAnswersTheMessageFirst(t *testing.T) {
	var turns atomic.Int32
	var seen prompts
	f, svc := newServiceFixture(t, testHost{}, nil, func(c *coordtest.Turn) error {
		seen.add(c)
		if turns.Add(1) == 1 {
			c.Say("Working on it…", 1, 1)
			<-c.Ctx.Done()
			return c.Ctx.Err()
		}
		c.Say("Answered.", 1, 1)
		return nil
	})
	p := f.project
	_, err := svc.Coordinator.Post(p.ID, "Do the thing.", nil, Source{})
	require.NoError(t, err)
	waitMessages(t, f.store, p.ID, func(msgs []db.ThreadEvent) bool {
		return countKind(msgs, db.EvAssistant) == 1
	})

	// The older message was sent first; the urgent one was clicked.
	_, err = svc.Coordinator.Post(p.ID, "An older question.", nil, Source{})
	require.NoError(t, err)
	urgent, err := svc.Coordinator.Post(p.ID, "The urgent question.", nil, Source{})
	require.NoError(t, err)

	require.NoError(t, svc.Coordinator.InterruptQueued(p.ID, urgent.ID))
	require.Eventually(t, func() bool { return !svc.Coordinator.Busy(p.ID) }, 5*time.Second, 10*time.Millisecond)

	// The stopped turn's partial reply stays in the conversation.
	msgs, err := f.store.ListThreadEvents(p.MainThreadID)
	require.NoError(t, err)
	var partial bool
	for _, m := range msgs {
		if m.Kind == db.EvAssistant && m.Content == "Working on it…" {
			partial = true
		}
	}
	assert.True(t, partial, "what the turn said before the stop is kept")

	// The message the user interrupted for is answered before the older one.
	all := seen.all()
	require.Len(t, all, 3)
	assert.Contains(t, all[1], "The urgent question.")
	assert.Contains(t, all[2], "An older question.")
	assert.Equal(t, 0, countKind(msgs, db.EvError), "nothing needs recovery")

	// A second click finds it no longer waiting.
	require.ErrorIs(t, svc.Coordinator.InterruptQueued(p.ID, urgent.ID), ErrNotQueued)
}

// With no turn running there is nothing to stop: the message is woken and
// answered in a turn of its own.
func TestCoordinatorInterruptQueuedWithoutATurnWakesTheQueue(t *testing.T) {
	var seen prompts
	f, svc := newServiceFixture(t, testHost{}, nil, func(c *coordtest.Turn) error {
		seen.add(c)
		c.Say("Answered.", 1, 1)
		return nil
	})
	main, err := f.store.GetThread(f.project.MainThreadID)
	require.NoError(t, err)
	queued := &db.ThreadEvent{Kind: db.EvUser, Content: "no turn yet", ThreadID: main.ID}
	require.NoError(t, f.store.AddCoordinatorInput(f.project.ID, queued))

	require.NoError(t, svc.Coordinator.InterruptQueued(f.project.ID, queued.ID))
	require.Eventually(t, func() bool {
		return len(seen.all()) == 1 && !svc.Coordinator.Busy(f.project.ID)
	}, 5*time.Second, 10*time.Millisecond)
	assert.Contains(t, seen.all()[0], "no turn yet")
}

// Interrupting for an input that is not waiting is a no-op.
func TestCoordinatorInterruptQueuedOfAnUnknownInputDoesNothing(t *testing.T) {
	f, svc := newServiceFixture(t, testHost{}, nil, func(c *coordtest.Turn) error {
		c.Say("Answered.", 1, 1)
		return nil
	})
	err := svc.Coordinator.InterruptQueued(f.project.ID, "no-such-event")
	require.ErrorIs(t, err, ErrNotQueued)
}
