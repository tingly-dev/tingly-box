package engine

import (
	"time"

	"github.com/tingly-dev/tingly-box/agentboot"
)

// State is what a session is doing now: the State primitive
// (.design/agentboot-primitives.md). Every field is also one of the
// single-field readers below (Busy, CanRetry, AwaitingInput, Injectable,
// LastActivity, BackgroundTasks), which are views of it for a caller that
// needs one; read State when several go together.
type State struct {
	// Busy: a turn is in flight (or the session is restarting).
	Busy bool
	// CanRetry: the last turn failed and nothing is in flight, so Retry
	// would accept the session.
	CanRetry bool
	// AwaitingInput: the live turn is blocked on an approval or a question
	// the user has not answered.
	AwaitingInput bool
	// Injectable: a message sent now would join the turn in flight.
	Injectable bool
	// LastActivity: when the session last showed a sign of life; zero if
	// never.
	LastActivity time.Time
	// Tasks: the background tasks of the session's live process, a copy.
	Tasks []TaskBrief
	// Process is the session's agent process: none, starting, idle,
	// running or closing. Waiting on an answer is AwaitingInput.
	Process ProcessState
	// Mode and Model are what the live process runs with: what it was
	// started with, then what live changes set. Empty without a process,
	// and for a launch default nobody named.
	Mode, Model string
	// OneShot: the turn in flight runs on a process of its own, not the
	// session's held one (no pool, the pool was full, or the launch
	// failed): it cannot take a message mid-turn, and its background
	// tasks end with it.
	OneShot bool
	// Settling: a turn has ended and the host's turn-end callback is still
	// running. The session is not quiet yet: Release refuses it, and a
	// configuration change that needs a restart is left for the next turn.
	Settling bool
}

// ProcessState is where a session's agent process is in its life.
type ProcessState string

const (
	// ProcessNone: no process is held for the session. The next message
	// (or Open) starts one, resuming the conversation.
	ProcessNone ProcessState = "none"
	// ProcessStarting: a process is being launched.
	ProcessStarting ProcessState = "starting"
	// ProcessIdle: the held process is up, with no turn in flight.
	ProcessIdle ProcessState = "idle"
	// ProcessRunning: the held process has a turn in flight.
	ProcessRunning ProcessState = "running"
	// ProcessClosing: the held process is being closed.
	ProcessClosing ProcessState = "closing"
)

// State returns what session id is doing now. The fields are read together
// under the engine's lock where they share it, the rest right after, so they
// are as consistent as the single-field readers called one after another.
//
// It takes the session's ask book lock (AwaitingInput), which the engine
// holds while it calls AskHost.AskOpened: an AskOpened that reads State for
// the same session would deadlock. The other AskHost callbacks run without it.
func (e *Engine) State(id string) State {
	var s State
	e.mu.Lock()
	r, running := e.runs[id]
	restarting := e.restarting[id]
	s.Busy = running || restarting
	if lt, ok := e.lastTurn[id]; ok && lt.failed && !s.Busy {
		s.CanRetry = true
	}
	s.Tasks = append([]TaskBrief(nil), e.live[id]...)
	res, resident := e.residents[id]
	starting := e.starting[id] > 0
	if resident {
		s.Mode, s.Model = res.launch.mode, res.launch.model
	}
	s.OneShot = running && r != nil && r.oneShot.Load()
	s.Settling = e.settling[id] > 0
	e.mu.Unlock()

	s.Process = ProcessNone
	switch {
	case resident:
		switch st := res.c.Session().Status(); {
		case st == agentboot.SessionStateClosing || st == agentboot.SessionStateTerminated:
			s.Process = ProcessClosing
		case res.c.InTurn() || st == agentboot.SessionStateRunning:
			s.Process = ProcessRunning
		default:
			s.Process = ProcessIdle
		}
	case starting:
		s.Process = ProcessStarting
	}

	s.AwaitingInput = running && r != nil && e.awaitingEngineAsk(id)
	s.Injectable = running && !restarting && resident && res.c.CanInject()
	s.LastActivity = e.LastActivity(id)
	return s
}

// Busy reports whether id has a turn in flight.
//
// It is [State].Busy, alone.
func (e *Engine) Busy(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ok := e.runs[id]
	return ok || e.restarting[id]
}

// CanRetry reports whether Retry would accept id now: a failed turn is
// remembered and nothing is in flight. A host uses it to tell a user whether
// Retry still works (after a host restart the engine remembers nothing).
//
// It is [State].CanRetry, alone.
func (e *Engine) CanRetry(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, busy := e.runs[id]; busy || e.restarting[id] {
		return false
	}
	lt, ok := e.lastTurn[id]
	return ok && lt.failed
}

// AwaitingInput reports whether id's live turn is blocked on the user: an
// approval or a question nobody has answered yet.
//
// It is [State].AwaitingInput, alone.
func (e *Engine) AwaitingInput(id string) bool {
	e.mu.Lock()
	r, ok := e.runs[id]
	e.mu.Unlock()
	return ok && r != nil && e.awaitingEngineAsk(id)
}

// Injectable reports whether a message sent to id now would join the turn in
// flight: a turn is running on a live process whose agent reads input
// mid-turn. False means Inject would refuse it with ErrNotInjectable, and the
// message waits for the next turn.
//
// It is [State].Injectable, alone.
func (e *Engine) Injectable(id string) bool {
	e.mu.Lock()
	_, running := e.runs[id]
	restarting := e.restarting[id]
	e.mu.Unlock()
	res, ok := e.residentFor(id)
	return running && !restarting && ok && res.c.CanInject()
}

// LastActivity is when session id last showed a sign of life: output from its
// process, a message sent to it, or an answered approval. Zero if never.
//
// It is [State].LastActivity, alone.
func (e *Engine) LastActivity(id string) time.Time {
	e.actMu.Lock()
	defer e.actMu.Unlock()
	return e.activity[id]
}

// TaskBrief is one background task Claude Code reports as running: a
// backgrounded shell command (local_bash) or subagent (local_agent).
type TaskBrief struct {
	TaskID      string
	TaskType    string
	Description string
}

// BackgroundTasks returns the background tasks of id's live process, as
// Claude Code last reported them (background_tasks_changed). Empty when the
// session has no live process: its tasks ended with it.
//
// It is [State].Tasks, alone.
func (e *Engine) BackgroundTasks(id string) []TaskBrief {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]TaskBrief(nil), e.live[id]...)
}
