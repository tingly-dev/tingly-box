package agentboot

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stateMidTurnTransport reports its state and takes messages mid-turn, as
// Claude Code does.
type stateMidTurnTransport struct{ stateTransport }

func (stateMidTurnTransport) EncodeMidTurnMessage(prompt string) any { return prompt }

// conducted is a pumped session over stateMidTurnTransport with a Conductor
// reading it, its first turn (Open's) in flight.
func conducted(t *testing.T) (*pumped, *Conductor, <-chan error) {
	t.Helper()
	p := newPumpedOver(t, SessionStateRunning, stateMidTurnTransport{})
	c := NewConductor(p.s, ConductorHooks{})
	first := make(chan error, 1)
	go func() {
		_, err := c.Await(context.Background(), nil)
		first <- err
	}()
	require.Eventually(t, c.InTurn, time.Second, time.Millisecond)
	return p, c, first
}

func runTurnAsync(c *Conductor) <-chan error {
	done := make(chan error, 1)
	go func() {
		_, err := c.RunTurn(context.Background(), "after stop", nil)
		done <- err
	}()
	return done
}

// A message inserted into a turn that ended before reading it (the user
// stopped it) is taken up by Claude Code in a turn of its own, right after the
// result and with no idle report between. The host's next message must not
// be sent into that gap, or the reply to the inserted message is taken for
// its reply and its own reply is lost as a turn nobody asked for: it is
// refused as not sent, and goes after the agent's turn.
func TestRunTurnAfterAnInsertedTurnWaitsForTheAgentsOwnTurn(t *testing.T) {
	p, c, first := conducted(t)
	p.feed(ev("state", "running"), ev("init"))
	require.NoError(t, p.s.Inject(context.Background(), "queued msg"))
	p.feed(ev("result"))
	require.NoError(t, <-first)

	next := runTurnAsync(c)
	select {
	case err := <-next:
		t.Fatalf("the next turn went ahead before the agent said what follows the result: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	// The agent opens its own turn for the inserted message.
	p.feed(ev("init"))
	select {
	case err := <-next:
		assert.ErrorIs(t, err, ErrTurnInFlight)
	case <-time.After(time.Second):
		p.feed(ev("result"))
		t.Fatalf("the next turn was sent into the agent's own turn: %v", <-next)
	}
}

// The usual case: the agent goes idle right after the result, and the next
// turn is sent then.
func TestRunTurnAfterAnInsertedTurnGoesOnceTheAgentIsIdle(t *testing.T) {
	p, c, first := conducted(t)
	p.feed(ev("state", "running"), ev("init"))
	require.NoError(t, p.s.Inject(context.Background(), "read in the turn"))
	p.feed(ev("result"))
	require.NoError(t, <-first)

	next := runTurnAsync(c)
	p.feed(ev("state", "idle"))
	require.Eventually(t, func() bool { return p.s.Status() == SessionStateRunning }, time.Second, time.Millisecond, "the next turn was not sent once the agent was idle")
	p.feed(ev("state", "running"), ev("init"), ev("result"))
	assert.NoError(t, <-next)
}

// A turn nothing was inserted into does not wait at all, and an agent that
// never reports idle is waited for only up to settleTimeout.
func TestRunTurnWaitsOnlyAfterInsertsAndOnlySoLong(t *testing.T) {
	p, c, first := conducted(t)
	p.feed(ev("state", "running"), ev("init"), ev("result"))
	require.NoError(t, <-first)
	next := runTurnAsync(c)
	require.Eventually(t, func() bool { return p.s.Status() == SessionStateRunning }, time.Second, time.Millisecond)
	p.feed(ev("init"))
	require.NoError(t, p.s.Inject(context.Background(), "late"))
	p.feed(ev("result"))
	require.NoError(t, <-next)

	old := settleTimeout
	settleTimeout = 30 * time.Millisecond
	t.Cleanup(func() { settleTimeout = old })
	next = runTurnAsync(c)
	require.Eventually(t, func() bool { return p.s.Status() == SessionStateRunning }, time.Second, time.Millisecond, "the wait did not end at its bound")
	p.feed(ev("init"), ev("result"))
	assert.NoError(t, <-next)
}

// The session reads ahead of its Conductor: a turn the agent opened (and maybe
// already finished) whose start the Conductor has not handled yet would
// replace a turn sent now, which would then wait forever. It is refused as
// not sent instead.
func TestRunTurnIsRefusedWhileTheConductorLagsBehindAnAgentTurn(t *testing.T) {
	p := newPumpedOver(t, SessionStateRunning, stateMidTurnTransport{})
	release := make(chan struct{})
	c := NewConductor(p.s, ConductorHooks{OnUnsolicitedTurn: func() (context.Context, Prompter) {
		<-release
		return context.Background(), nil
	}})
	first := make(chan error, 1)
	go func() {
		_, err := c.Await(context.Background(), nil)
		first <- err
	}()
	require.Eventually(t, c.InTurn, time.Second, time.Millisecond)
	p.feed(ev("state", "running"), ev("init"), ev("result"), ev("state", "idle"))
	require.NoError(t, <-first)

	// The agent's own turn, read by the session; the Conductor is held in
	// its start.
	p.feed(ev("init"), ev("result"))
	_, err := c.RunTurn(context.Background(), "next", nil)
	assert.ErrorIs(t, err, ErrTurnInFlight)
	close(release)
}

// Open's first turn can end before Await claims it (the user stopped it at
// once, or the process died at start): Await still gets its outcome instead
// of waiting forever.
func TestAwaitGetsAFirstTurnThatEndedBeforeIt(t *testing.T) {
	p := newPumpedOver(t, SessionStateRunning, stateMidTurnTransport{})
	// A message after the result tells when the Conductor has handled it.
	after := make(chan struct{}, 1)
	c := NewConductor(p.s, ConductorHooks{Sink: func(raw any) {
		if raw == "after" {
			after <- struct{}{}
		}
	}})
	p.feed(ev("init"), ev("result"), ev("after"))
	<-after
	done := make(chan error, 1)
	go func() {
		_, err := c.Await(context.Background(), nil)
		done <- err
	}()
	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("Await waited for a turn that had already ended")
	}
}
