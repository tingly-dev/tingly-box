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
// that output unread and misattributed to the next message (.design/desk.md
// §3.7).
type resident struct {
	c      *agentboot.Conductor
	cancel context.CancelFunc
}

// newResident starts conducting a freshly opened process. Call it right
// after Open, before the first turn's events pile up.
func (e *Engine) newResident(sessionID string, ps agentboot.PersistentSession) *resident {
	ctx, cancel := context.WithCancel(context.Background())
	r := &resident{cancel: cancel}
	// One converter for the process's life: its dedupe state spans turns
	// and it resets its usage tally at each turn's result.
	conv := newConverter()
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
		OnTerminated: func(string) {
			cancel()
			e.mu.Lock()
			gone := e.residents[sessionID] == r
			if gone {
				delete(e.residents, sessionID)
			}
			e.mu.Unlock()
			if gone {
				// Its background tasks ended with it.
				e.clearTasks(sessionID)
			}
		},
	})
	e.residents[sessionID] = r
	e.mu.Unlock()
	return r
}

// record turns one agent message into transcript entries.
func (e *Engine) record(sessionID string, conv *converter, raw any) {
	e.checkInitMode(sessionID, raw)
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
	conv.localText = capture != nil
	for _, m := range conv.messages(raw) {
		e.trackTasks(sessionID, m)
		e.store.Append(sessionID, m)
		e.noteTask(sessionID, m)
	}
}

// beginUnsolicitedTurn registers the turn Claude Code started by itself as
// the session's run, so the page shows it working and its approvals, Stop
// and the "busy" check all behave as for any turn.
func (e *Engine) beginUnsolicitedTurn(residentCtx context.Context, sessionID string) (context.Context, agentboot.Prompter) {
	// The host hears of it before the turn claims the session, so a turn
	// of its own that then finds the session busy can tell why.
	if e.onUnsolicited != nil {
		e.onUnsolicited(sessionID)
	}
	ctx, cancel := context.WithTimeout(residentCtx, turnTimeout)
	wp := newWebPrompter(sessionID, e.store)

	e.mu.Lock()
	if e.restarting[sessionID] {
		e.mu.Unlock()
		cancel()
		return ctx, nil
	}
	if existing, ok := e.runs[sessionID]; ok {
		// A message from the host claimed the session in the same instant;
		// its Send will be refused (the agent's turn came first), so this
		// turn answers approvals through that run's prompter.
		e.mu.Unlock()
		cancel()
		return residentCtx, e.prompterFor(sessionID, existing.prompter, e.currentMode(sessionID))
	}
	e.runs[sessionID] = &run{cancel: cancel, prompter: wp, done: make(chan struct{}), unsolicited: true}
	e.mu.Unlock()

	e.appendSystem(sessionID, "a background task finished; Claude is following up")
	e.store.SetRunning(sessionID)

	return ctx, e.prompterFor(sessionID, wp, e.currentMode(sessionID))
}

func (e *Engine) currentMode(id string) string {
	if e.permissionMode == nil {
		return ""
	}
	return e.permissionMode(id)
}

func (e *Engine) endUnsolicitedTurn(sessionID string, res *agentboot.Result, err error) {
	e.mu.Lock()
	r, ok := e.runs[sessionID]
	if e.restarting[sessionID] && (!ok || !r.unsolicited) {
		e.mu.Unlock()
		return
	}
	if ok && r.unsolicited {
		delete(e.runs, sessionID)
	} else {
		// Adopted by a message's run in the same instant (see
		// beginUnsolicitedTurn): that run cleans itself up, but the status
		// is still this turn's to settle.
		r = nil
	}
	e.startSettling(sessionID)
	e.mu.Unlock()
	defer e.finishSettling(sessionID)
	interrupted := false
	if r != nil {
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

// residentFor returns the Conductor of id's pooled process, if it has one.
func (e *Engine) residentFor(id string) (*resident, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r, ok := e.residents[id]
	return r, ok
}
