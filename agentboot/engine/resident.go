package engine

import (
	"context"

	"github.com/tingly-dev/tingly-box/agentboot"
)

// resident is the engine's handle on one pooled Claude Code process. Its Conductor
// reads everything the process emits for as long as it lives: the turns the host
// starts, and what happens between them — background task progress, and the
// turn Claude Code starts on its own when a background task finishes after
// the turn that launched it. Reading only during the host's turns would leave
// that output unread and misattributed to the next message (.design/agentboot-runtime.md
// §1).
//
// It is the one record of a held process: its reader, and what it was
// started with and has since been told (launch). Both live and go with the
// process, so nothing about a process outlives it or is kept apart from it.
type resident struct {
	c      *agentboot.Conductor
	cancel context.CancelFunc
	// launch is what the process runs with: what it was started with, then
	// what live control requests changed (turn.go). Guarded by e.mu.
	launch launchState
	// closedByEngine: the engine closed it (Evict, Release, Restart,
	// Shutdown), so its end needs no note. Guarded by e.mu.
	closedByEngine bool
	// conversation: the process continues a conversation (opened with
	// resume) or has run a turn. A warmed process (Open) for a session that
	// has never run has none, so its end has nothing to resume and gets no
	// note. Guarded by e.mu.
	conversation bool
}

// startResident launches session id's process and makes it the session's
// resident. The caller has reserved the pool's room for id (pool.Reserve);
// a failure gives it back. prompt is the first turn, submitted at launch
// (empty with opts.NoInitialTurn). On an error no process is left running
// and nothing is registered; a pool.Open error is returned as it came.
func (e *Engine) startResident(ctx context.Context, id, dir, prompt string, opts agentboot.ExecutionOptions, want launchState) (*resident, error) {
	opened, err := e.agent.Open(ctx, "", dir, prompt, opts)
	if err != nil {
		e.pool.Unreserve(id)
		return nil, err
	}
	if err := e.pool.Open(ctx, id, opened); err != nil {
		closeCtx, cancel := context.WithTimeout(context.Background(), agentboot.SessionCloseTimeout)
		_ = opened.Close(closeCtx)
		cancel()
		return nil, err
	}
	r := e.newResident(id, opened, want)
	if opts.Resume || prompt != "" {
		e.mu.Lock()
		r.conversation = true
		e.mu.Unlock()
	}
	return r, nil
}

// beginStarting marks a process launch for id under way, from the pool's
// room being claimed to the process being registered (State's
// ProcessStarting); the returned func ends it.
func (e *Engine) beginStarting(id string) func() {
	e.mu.Lock()
	e.starting[id]++
	e.mu.Unlock()
	return func() {
		e.mu.Lock()
		if e.starting[id]--; e.starting[id] <= 0 {
			delete(e.starting, id)
		}
		e.mu.Unlock()
	}
}

// newResident starts conducting a freshly opened process, started with
// want. Call it right after Open, before the first turn's events pile up.
func (e *Engine) newResident(sessionID string, ps agentboot.PersistentSession, want launchState) *resident {
	ctx, cancel := context.WithCancel(context.Background())
	r := &resident{cancel: cancel, launch: want}
	// One transcript for the process's life: its dedupe state spans turns
	// and it resets its usage tally at each turn's result.
	conv := e.newTranscript()
	e.mu.Lock()
	r.c = agentboot.NewConductor(ps, agentboot.ConductorHooks{
		Sink: func(raw any) {
			e.record(sessionID, conv, raw)
			// Activity between turns (a background task reporting in)
			// counts as use: the pool must not evict a process that is
			// still working.
			e.pool.Touch(sessionID)
		},
		OnUnsolicitedTurn: func() (context.Context, agentboot.Prompter) {
			return e.beginUnsolicitedTurn(ctx, sessionID)
		},
		OnUnsolicitedTurnComplete: func(res *agentboot.Result, err error) {
			e.endUnsolicitedTurn(sessionID, res, err)
		},
		OnExit: func(exit agentboot.SessionStateEvent) {
			cancel()
			e.mu.Lock()
			gone := e.residents[sessionID] == r
			if gone {
				delete(e.residents, sessionID)
			}
			quiet := r.closedByEngine || e.shuttingDown || !r.conversation
			e.mu.Unlock()
			if !gone {
				return
			}
			// Its background tasks ended with it.
			e.clearTasks(sessionID)
			e.actMu.Lock()
			delete(e.activity, sessionID)
			e.actMu.Unlock()
			// A turn in flight reports its own end, and the engine's own
			// closes are the host's doing. What is left ended between
			// turns with nobody asking: say so, or the next message's
			// slower start is a mystery.
			if quiet || exit.DuringTurn {
				return
			}
			if exit.Closed {
				e.appendSystem(sessionID, ProcessClosedIdleNote)
			} else {
				e.appendSystem(sessionID, processExitedNote(exit.Reason))
			}
		},
	})
	e.residents[sessionID] = r
	e.mu.Unlock()
	// The session can take a mid-turn message from now on: tell the host, so
	// pages don't keep a stale "cannot insert" until the turn ends.
	if e.onLive != nil {
		e.onLive(sessionID)
	}
	return r
}

// record turns one agent message into transcript entries.
func (e *Engine) record(sessionID string, conv agentboot.Transcript, raw any) {
	e.Touch(sessionID)
	e.checkInitMode(sessionID, conv, raw)
	if ev, ok := raw.(agentboot.ErrorEvent); ok {
		if ev.Err != nil {
			e.appendError(sessionID, ev.Err.Error())
		}
		return
	}
	e.mu.Lock()
	r := e.runs[sessionID]
	e.mu.Unlock()
	var capture *compactCapture
	if r != nil {
		capture = r.compact
	}
	if ev, ok := raw.(agentboot.CompactEvent); ok && capture != nil {
		capture.add(ev)
	}
	for _, m := range conv.Entries(raw, capture != nil) {
		if m.Kind == KindPromptSuggestion && e.turnUnderWay(sessionID) {
			// Claude Code wrote it before reading the message that started
			// this turn: it predicts a reply to a turn that is over.
			continue
		}
		e.trackTasks(sessionID, m)
		e.store.Append(sessionID, m)
		e.noteTask(sessionID, m)
	}
}

// The transcript notes of a process that ended between turns without the
// engine closing it: the pool closed it after it sat idle (or to make room
// for another session), or it exited by itself.
// A host can recognize them by these texts (the exit note by its prefix).
const (
	ProcessClosedIdleNote = "Claude's process was closed while idle; the next message resumes the conversation"
	ProcessExitedNote     = "Claude's process exited between turns"
)

// processExitedNote is ProcessExitedNote with why: the process's own failure,
// or nothing for a clean exit (whose reason is the session's "closed").
func processExitedNote(reason string) string {
	note := ProcessExitedNote
	if reason != "" && reason != "closed" {
		note += " (" + reason + ")"
	}
	return note + "; the next message resumes the conversation"
}

// markClosedByEngine records that the engine itself is closing id's resident
// process, so its end adds no note. The caller holds e.mu.
func (e *Engine) markClosedByEngine(id string) {
	if r := e.residents[id]; r != nil {
		r.closedByEngine = true
	}
}

// The transcript notes of a turn Claude Code started by itself: the one that
// opens it, and the one for a message that turn kept from being sent.
const (
	UnsolicitedTurnNote = "a background task finished; Claude is following up"
	NotSentNote         = "not sent: Claude is following up on a finished background task; send it again when that's done"
)

// beginUnsolicitedTurn registers the turn Claude Code started by itself as
// the session's run, so the page shows it working and its approvals, Stop
// and the "busy" check all behave as for any turn.
func (e *Engine) beginUnsolicitedTurn(residentCtx context.Context, sessionID string) (context.Context, agentboot.Prompter) {
	ctx, cancel := e.turnContext(residentCtx, sessionID)

	e.mu.Lock()
	if e.restarting[sessionID] {
		e.mu.Unlock()
		cancel()
		return ctx, nil
	}
	r := &run{cancel: cancel, done: make(chan struct{}), unsolicited: true}
	_, held := e.runs[sessionID]
	if held {
		// The session's run is still held: the previous turn is settling
		// after its result, or a message from the host claimed the session
		// in the same instant (its Send will be refused, the agent's turn
		// came first). This turn takes the run over once it is released.
		e.waiting[sessionID] = r
	} else {
		e.runs[sessionID] = r
	}
	e.mu.Unlock()

	if e.onUnsolicited != nil {
		e.onUnsolicited(sessionID)
	}
	e.appendSystem(sessionID, UnsolicitedTurnNote)
	if !held {
		e.store.SetRunning(sessionID)
	}

	return ctx, e.prompterFor(sessionID, e.currentMode(sessionID))
}

func (e *Engine) currentMode(id string) string {
	if e.permissionMode == nil {
		return ""
	}
	return e.permissionMode(id)
}

func (e *Engine) endUnsolicitedTurn(sessionID string, res *agentboot.Result, err error) {
	e.mu.Lock()
	// r is the turn's run: still waiting (it ended before the run it waited
	// for was released) or the session's. Nil when it was not registered
	// (the session was restarting when it began), but the status is still
	// this turn's to settle.
	var r *run
	if w := e.waiting[sessionID]; w != nil {
		delete(e.waiting, sessionID)
		r = w
	} else if cur := e.runs[sessionID]; cur != nil && cur.unsolicited {
		delete(e.runs, sessionID)
		r = cur
	}
	if e.restarting[sessionID] && r == nil {
		e.mu.Unlock()
		return
	}
	e.startSettling(sessionID)
	e.mu.Unlock()
	defer e.finishSettling(sessionID)
	interrupted := false
	if r != nil {
		r.statusMu.Lock()
		r.ended = true
		r.statusMu.Unlock()
		interrupted = r.stopped.Load()
		r.cancel()
		close(r.done)
	}
	e.pool.Touch(sessionID)

	end := TurnEnd{Unsolicited: true}
	switch {
	case interrupted:
		e.store.SetInterrupted(sessionID)
		e.appendSystem(sessionID, "interrupted; send a message to resume")
		end.Stopped = true
	case err != nil:
		e.store.SetFailed(sessionID, err.Error())
		// A failed result line is already in the transcript: the converter
		// wrote it as an error entry. Only a turn that ended without one (the
		// process died) still needs its line here.
		if res == nil || res.Error == "" {
			e.appendError(sessionID, err.Error())
		}
		end.Err = err
	default:
		e.store.SetCompleted(sessionID, "")
	}
	e.turnEnded(sessionID, end)
}

// turnUnderWay reports whether id's resident process has a turn in flight.
// Its reader calls this in event order, so a line read after the next turn
// was sent sees that turn. A one-shot process has only its own turn: false.
func (e *Engine) turnUnderWay(id string) bool {
	res, ok := e.residentFor(id)
	return ok && res.c.InTurn()
}

// residentFor returns the Conductor of id's pooled process, if it has one.
func (e *Engine) residentFor(id string) (*resident, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r, ok := e.residents[id]
	return r, ok
}
