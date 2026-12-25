package agentboot

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/agentboot/process"
	"github.com/tingly-dev/tingly-box/agentboot/protocol"
)

// stateTransport is an agent that reports its state: "state" events carry
// it, "init" opens a turn, "ask" is an approval request, "result" ends a turn.
type stateTransport struct{ plainTransport }

func (stateTransport) Classify(ev protocol.Event) (EventKind, StreamEvent) {
	switch ev.Type {
	case "result":
		return EventKindTerminalSuccess, nil
	case "ask":
		return EventKindControl, ApprovalRequestEvent{ID: "req-1", ToolName: "Bash"}
	}
	return EventKindMessage, nil
}

// AccumulateMessage emits one message per event, except "lifecycle": agent
// bookkeeping the session emits nothing for.
func (stateTransport) AccumulateMessage(ev protocol.Event) []any {
	if ev.Type == "lifecycle" {
		return nil
	}
	return []any{ev.Type}
}
func (stateTransport) EncodeUserMessage(p string) any { return p }

// IsControlProgress makes "sync" an event the pump passes over untouched,
// which feed uses to know the events before it were handled.
func (stateTransport) IsControlProgress(ev protocol.Event) bool { return ev.Type == "sync" }
func (stateTransport) IsTurnStart(ev protocol.Event) bool       { return ev.Type == "init" }
func (stateTransport) AgentState(ev protocol.Event) (SessionState, bool, bool) {
	if ev.Type != "state" {
		return "", false, false
	}
	switch ev.Data["state"] {
	case "idle":
		return SessionStateIdle, false, true
	case "requires_action":
		return SessionStateRunning, true, true
	}
	return SessionStateRunning, false, true
}

// pumped runs a session over stateTransport from state, feeding it events.
type pumped struct {
	s  *persistentSession
	in chan protocol.Event
	h  *process.FakeHandle
}

func newPumped(t *testing.T, state SessionState) *pumped {
	t.Helper()
	return newPumpedOver(t, state, stateTransport{})
}

// newPumpedOver is newPumped over transport tr.
func newPumpedOver(t *testing.T, state SessionState, tr AgentTransport) *pumped {
	t.Helper()
	h, err := process.NewFakeFactory().Start(context.Background(), process.LaunchSpec{Command: []string{"agent"}})
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	p := &pumped{in: make(chan protocol.Event), h: h.(*process.FakeHandle)}
	p.s = &persistentSession{
		runCtx: ctx, cancel: cancel, events: make(chan StreamEvent, 64), state: state,
		pendingInput: map[string]map[string]any{}, transport: tr,
		encoder: protocol.NewEncoder(io.Discard), proc: h, shutdownGracePeriod: time.Second,
		done: make(chan struct{}),
	}
	go p.s.pump(p.in, func() error { return nil })
	t.Cleanup(p.close)
	return p
}

// feed hands the pump events one at a time: each is handled before the next.
func (p *pumped) feed(evs ...protocol.Event) {
	for _, ev := range evs {
		p.in <- ev
	}
	// An unbuffered send returns once the pump took the event; the pump
	// takes the sync event only once it has handled the one before.
	p.in <- protocol.Event{Type: "sync"}
}

func (p *pumped) close() {
	select {
	case <-p.s.done:
		return
	default:
	}
	p.h.SignalExit(nil)
	close(p.in)
	<-p.s.done
}

func ev(typ string, state ...string) protocol.Event {
	e := protocol.Event{Type: typ, Data: map[string]any{}}
	if len(state) > 0 {
		e.Data["state"] = state[0]
	}
	return e
}

func (p *pumped) tally(t *testing.T, agree, disagree int) {
	t.Helper()
	a, d := p.s.agentStateTally()
	assert.Equal(t, agree, a, "agreements")
	assert.Equal(t, disagree, d, "disagreements")
}

// The CLI's order: running before the turn's init, idle after its result.
func TestAgentState_TurnTheHostStartedAgrees(t *testing.T) {
	p := newPumped(t, SessionStateRunning) // Open's first turn
	p.feed(ev("state", "running"), ev("init"), ev("result"), ev("state", "idle"))
	p.tally(t, 2, 0)
}

func TestAgentState_TurnTheAgentStartedAgrees(t *testing.T) {
	p := newPumped(t, SessionStateIdle)
	p.feed(ev("state", "running"), ev("init"), ev("text"), ev("result"), ev("state", "idle"))
	p.tally(t, 2, 0)
}

// requires_action comes just before the approval request it is about.
func TestAgentState_AwaitingAnAnswerAgrees(t *testing.T) {
	p := newPumped(t, SessionStateRunning)
	p.feed(ev("state", "running"), ev("init"), ev("state", "requires_action"), ev("ask"))
	p.tally(t, 2, 0)
}

// The previous turn's idle can arrive after the host sent the next message:
// the agent has not read it yet, so the two still agree.
func TestAgentState_IdleBeforeTheNextMessageIsReadAgrees(t *testing.T) {
	p := newPumped(t, SessionStateRunning)
	p.feed(ev("state", "running"), ev("init"), ev("result"))
	require.NoError(t, p.s.Send(context.Background(), "next"))
	p.feed(ev("state", "idle"))
	p.tally(t, 2, 0)
}

func TestAgentState_DisagreementIsCounted(t *testing.T) {
	p := newPumped(t, SessionStateRunning)
	// Idle mid-turn, after the agent said it read the message.
	p.feed(ev("state", "running"), ev("init"), ev("state", "idle"))
	p.tally(t, 1, 1)
	// Running, and no turn opens after it.
	p.feed(ev("result"), ev("state", "running"), ev("text"))
	p.tally(t, 1, 2)
}

// The agent's state reports are observed only: they are not turn output,
// not emitted, and do not change the session's state.
func TestAgentState_ReportsAreNotTurnOutput(t *testing.T) {
	p := newPumped(t, SessionStateIdle)
	p.feed(ev("state", "running"))
	assert.False(t, p.s.TurnOutputSeen())
	assert.Equal(t, SessionStateIdle, p.s.Status())
	assert.Empty(t, p.s.events, "a state report must not be emitted")
}

func terminalEvent(t *testing.T, s *persistentSession) SessionStateEvent {
	t.Helper()
	for ev := range s.events {
		if e, ok := ev.(SessionStateEvent); ok {
			return e
		}
	}
	t.Fatal("no terminal event")
	return SessionStateEvent{}
}

// The terminal event says whether the host closed the process and whether
// a turn was in flight, so a host can tell a crash between turns apart.
func TestSessionStateEvent_ClosedAndDuringTurn(t *testing.T) {
	t.Run("exit by itself while idle", func(t *testing.T) {
		p := newPumped(t, SessionStateIdle)
		p.close()
		e := terminalEvent(t, p.s)
		assert.False(t, e.Closed)
		assert.False(t, e.DuringTurn)
	})
	t.Run("crash during a turn", func(t *testing.T) {
		p := newPumped(t, SessionStateRunning)
		p.close()
		e := terminalEvent(t, p.s)
		assert.False(t, e.Closed)
		assert.True(t, e.DuringTurn)
	})
	t.Run("closed during a turn", func(t *testing.T) {
		p := newPumped(t, SessionStateRunning)
		done := make(chan struct{})
		go func() { _ = p.s.Close(context.Background()); close(done) }()
		require.Eventually(t, func() bool { return p.s.Status() == SessionStateClosing }, time.Second, time.Millisecond)
		p.close()
		<-done
		e := terminalEvent(t, p.s)
		assert.True(t, e.Closed)
		assert.True(t, e.DuringTurn)
	})
	t.Run("closed while idle", func(t *testing.T) {
		p := newPumped(t, SessionStateIdle)
		done := make(chan struct{})
		go func() { _ = p.s.Close(context.Background()); close(done) }()
		require.Eventually(t, func() bool { return p.s.Status() == SessionStateClosing }, time.Second, time.Millisecond)
		p.close()
		<-done
		e := terminalEvent(t, p.s)
		assert.True(t, e.Closed)
		assert.False(t, e.DuringTurn)
	})
}

func (p *pumped) idle(t *testing.T) idleWatch {
	t.Helper()
	p.s.mu.Lock()
	defer p.s.mu.Unlock()
	return p.s.idle
}

// The agent's idle right after the result: the two agree on the turn end.
func TestIdleWatch_IdleRightAfterTheResult(t *testing.T) {
	p := newPumped(t, SessionStateRunning)
	p.feed(ev("state", "running"), ev("init"), ev("result"), ev("state", "idle"))
	w := p.idle(t)
	assert.Equal(t, 1, w.prompt)
	assert.Zero(t, w.heldBackground+w.heldQueued)
}

// A background agent: its progress arrives after the result, then its
// follow-up turn, and only then the agent's idle.
func TestIdleWatch_BackgroundWorkHoldsTheAgentRunning(t *testing.T) {
	p := newPumped(t, SessionStateRunning)
	p.feed(ev("state", "running"), ev("init"), ev("result"))
	time.Sleep(5 * time.Millisecond)
	p.feed(ev("task"), ev("init"), ev("result"), ev("state", "idle"))
	w := p.idle(t)
	assert.Equal(t, 1, w.heldBackground)
	assert.Zero(t, w.prompt+w.heldQueued)
	assert.GreaterOrEqual(t, w.heldMax, 5*time.Millisecond)
	assert.Equal(t, w.heldMax, w.heldTotal)
}

// A message read after the final reply: a further turn, no idle between.
func TestIdleWatch_QueuedTurnHoldsTheAgentRunning(t *testing.T) {
	p := newPumped(t, SessionStateRunning)
	p.feed(ev("state", "running"), ev("init"), ev("result"), ev("init"), ev("result"), ev("state", "idle"))
	w := p.idle(t)
	assert.Equal(t, 1, w.heldQueued)
	assert.Zero(t, w.prompt+w.heldBackground)
}

// A turn's result with no idle before the process ends; and an agent that
// never reports its state counts nothing.
func TestIdleWatch_NoIdleAtExitAndSilentAgents(t *testing.T) {
	p := newPumped(t, SessionStateRunning)
	p.feed(ev("state", "running"), ev("init"), ev("result"))
	p.close()
	assert.Equal(t, 1, p.idle(t).noIdleAtExit)

	q := newPumped(t, SessionStateRunning)
	q.feed(ev("init"), ev("result"), ev("init"), ev("result"))
	q.close()
	assert.Equal(t, idleWatch{}, q.idle(t))
}

// An event the session emits nothing for (Claude Code's command_lifecycle
// after a resumed turn's result) is not background work.
func TestIdleWatch_BookkeepingAfterTheResultIsNotBackgroundWork(t *testing.T) {
	p := newPumped(t, SessionStateRunning)
	p.feed(ev("state", "running"), ev("init"), ev("result"), ev("lifecycle"), ev("state", "idle"))
	w := p.idle(t)
	assert.Equal(t, 1, w.prompt)
	assert.Zero(t, w.heldBackground+w.heldQueued)
}
