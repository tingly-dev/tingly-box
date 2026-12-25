package agentboot

import (
	"context"
	"time"

	"github.com/sirupsen/logrus"
)

// A turn's result is not always the agent's last word. A message written into
// a turn (Inject) that the turn did not read before it ended — most often a
// turn the user stopped — is taken up by Claude Code right after that turn's
// result, in a turn it starts by itself, without reporting idle in between
// (probed on Claude Code 2.1.337: result, then the next system/init). A
// message the host sends in that gap would land on that turn: the reply to
// the inserted message would be taken for its reply, and its own reply would
// arrive later as a turn nobody asked for.
//
// So after a turn that had messages written into it, the session is unsettled
// until the agent says what it does next: it reports idle, or it opens a turn
// of its own. A host's next turn waits for that (bounded by settleTimeout)
// and is refused with ErrTurnInFlight when the agent's turn came first. Only
// an agent that reports its state is waited for: without reports nothing
// would end the wait but the timeout.

// settleTimeout bounds how long a host's turn waits for an unsettled session.
// The agent's report follows its result within milliseconds; the bound only
// matters for an agent that stays running past its result for other reasons
// (a background task), when the turn goes ahead as it always has.
var settleTimeout = 3 * time.Second

// noteInjected records a message written into the turn in flight. The caller
// holds s.mu.
func (s *persistentSession) noteInjectedLocked() { s.injectedInTurn = true }

// unsettleLocked starts waiting for the agent's next move after a turn's
// result, when the turn had messages written into it. The caller holds s.mu.
func (s *persistentSession) unsettleLocked() {
	injected := s.injectedInTurn
	s.injectedInTurn = false
	if !injected || !s.idle.reporting || s.unsettled != nil {
		return
	}
	s.unsettled = make(chan struct{})
}

// settleLocked ends the wait: the agent reported idle, opened a turn, or the
// process ended. The caller holds s.mu.
func (s *persistentSession) settleLocked() {
	if s.unsettled != nil {
		close(s.unsettled)
		s.unsettled = nil
	}
}

// awaitSettled waits until the agent has said what follows the last turn's
// result (see above), up to settleTimeout or ctx. It returns at once when the
// session is settled.
func (s *persistentSession) awaitSettled(ctx context.Context) {
	s.mu.Lock()
	ch := s.unsettled
	s.mu.Unlock()
	if ch == nil {
		return
	}
	timer := time.NewTimer(settleTimeout)
	defer timer.Stop()
	select {
	case <-ch:
	case <-ctx.Done():
	case <-timer.C:
		logrus.WithField("session", s.sessionID).Info("agentboot: agent neither went idle nor started a turn after a turn with inserted messages; sending anyway")
	}
}

// agentTurnsStarted is how many turns the agent has opened by itself, counted
// when the pump reads them. A Conductor compares it with the TurnStartEvents
// it has handled: while it lags, a turn of the agent's may be under way or
// just over without the Conductor knowing, and a host turn sent now would be
// lost under it.
func (s *persistentSession) agentTurnsStarted() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.agentTurns
}

// settler is implemented by sessions that can be unsettled after a result.
type settler interface {
	awaitSettled(ctx context.Context)
}

// agentTurnCounter is implemented by sessions that count the turns their
// agent opens by itself.
type agentTurnCounter interface {
	agentTurnsStarted() uint64
}
