package agentboot

import (
	"context"
	"fmt"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/agentboot/protocol"
)

// The agent's own account of its state, observed beside the session's.
//
// A persistent session infers its state from the agent's output: a turn starts
// when it sends a message or the agent opens one (TurnStartDetector), and ends
// with the turn's result. An agent that reports its state itself (Claude Code
// does, as system/session_state_changed, and in its answer to initialize) can
// later be the authority for it. Until the two are known to agree, the session
// only compares them and logs where they differ; nothing it does or emits
// depends on the agent's report (.design/agentboot-primitives.md §9, R4).
//
// The interfaces are unexported on purpose: they are not yet part of the
// adapter contract.

// agentStateReader is implemented by transports whose agent reports its
// state as events. An event it recognizes belongs to no turn: the session
// neither counts it as turn output nor emits it.
type agentStateReader interface {
	// AgentState reports whether ev is the agent reporting its state and,
	// if so, the state: Idle or Running, with awaiting set while the agent
	// waits for an answer to an approval or a question.
	AgentState(ev protocol.Event) (state SessionState, awaiting bool, ok bool)
}

// agentHandshaker is implemented by transports whose agent answers a
// handshake request at any time, the first turn included.
type agentHandshaker interface {
	// EncodeHandshake returns the wire value of the handshake request.
	EncodeHandshake(reqID string) any
	// HandshakeState reads the agent's state from the body of its answer,
	// with what else is worth logging about the process (pid, version).
	HandshakeState(body map[string]any) (state SessionState, info map[string]any, ok bool)
}

// agentStateCheck is a reported state waiting for the event that brings the
// session's own state to it. Claude Code reports a turn as running just
// before the event that opens it, and as awaiting an answer just before the
// approval request, so those are compared one event later.
type agentStateCheck struct {
	state    SessionState
	awaiting bool
}

// noteAgentState takes one state report from the agent. Called from the pump
// only.
func (s *persistentSession) noteAgentState(state SessionState, awaiting bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.idle.reporting = true
	// A report still waiting for its event is compared now: nothing came
	// between it and this one.
	s.resolveAgentStateLocked()
	if state == SessionStateRunning {
		s.agentSawTurn = true
		s.agentCheck = &agentStateCheck{state: state, awaiting: awaiting}
		return
	}
	// The agent is idle once the turn's result is out, which the session has
	// already read. A message sent since that the agent has not read yet (it
	// has not reported running for it) is no disagreement.
	agree := s.state == state || (s.state == SessionStateRunning && !s.agentSawTurn)
	s.tallyAgentStateLocked(agree, state, awaiting)
	if state == SessionStateIdle {
		s.settleLocked()
		if span, held := s.idle.idle(time.Now()); held {
			logHeldSpan(s.sessionID, span)
		}
	}
}

// resolveAgentState compares a pending report once the event after it has
// been handled. Called from the pump only.
func (s *persistentSession) resolveAgentState() {
	s.mu.Lock()
	s.resolveAgentStateLocked()
	s.mu.Unlock()
}

func (s *persistentSession) resolveAgentStateLocked() {
	c := s.agentCheck
	if c == nil {
		return
	}
	s.agentCheck = nil
	agree := s.state == c.state
	if c.awaiting {
		agree = agree && len(s.pendingInput) > 0
	}
	s.tallyAgentStateLocked(agree, c.state, c.awaiting)
}

func (s *persistentSession) tallyAgentStateLocked(agree bool, state SessionState, awaiting bool) {
	fields := logrus.Fields{
		"session":     s.sessionID,
		"agent_state": agentStateName(state, awaiting),
		"own_state":   agentStateName(s.state, len(s.pendingInput) > 0),
	}
	if agree {
		s.agentAgree++
		logrus.WithFields(fields).Debug("agentboot: agent state agrees with the session's")
		return
	}
	s.agentDisagree++
	logrus.WithFields(fields).Info("agentboot: agent state differs from the session's own (observed only)")
}

// agentStateTally reports how many of the agent's state reports agreed with
// the session's own state and how many did not.
func (s *persistentSession) agentStateTally() (agree, disagree int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.agentAgree, s.agentDisagree
}

// logAgentStateTally sums up the comparison when the process ends, so a log
// read shows whether the agent's reports and the session's state agreed
// without debug logging.
func (s *persistentSession) logAgentStateTally() {
	s.mu.Lock()
	agree, disagree := s.agentAgree, s.agentDisagree
	idle := s.idle.fields()
	s.mu.Unlock()
	if agree+disagree == 0 {
		return
	}
	logrus.WithFields(idle).WithFields(logrus.Fields{"session": s.sessionID, "agree": agree, "differ": disagree}).
		Info("agentboot: agent state reports compared with the session's")
}

func agentStateName(state SessionState, awaiting bool) string {
	if state == SessionStateRunning && awaiting {
		return "awaiting"
	}
	return fmt.Sprint(state)
}

// handshake prepares the agent's handshake request, when it has one: the
// returned func writes it and logs the answer in the background (nil when
// there is none). Open runs it on the goroutine that writes the first turn's
// message, before that message: the agent reads its input in order, so it
// answers before that turn starts.
func (s *persistentSession) handshake() func() {
	hs, ok := s.transport.(agentHandshaker)
	if !ok {
		return nil
	}
	if _, ok := s.transport.(ControlResponseDecoder); !ok {
		return nil
	}
	return func() {
		log := logrus.WithField("session", s.sessionID)
		reqID := fmt.Sprintf("agentboot_ctl_%d", s.controlSeq.Add(1))
		answer, err := s.startControl(reqID, hs.EncodeHandshake(reqID))
		if err != nil {
			log.WithError(err).Debug("agentboot: handshake not sent")
			return
		}
		go func() {
			body, err := s.awaitControl(context.Background(), reqID, answer, ControlTimeout)
			if err != nil {
				log.WithError(err).Debug("agentboot: no handshake answer")
				return
			}
			state, info, ok := hs.HandshakeState(body)
			if !ok {
				log.Debug("agentboot: handshake answer without a state")
				return
			}
			log.WithFields(logrus.Fields(info)).WithField("agent_state", agentStateName(state, false)).Debug("agentboot: agent handshake")
		}()
	}
}
