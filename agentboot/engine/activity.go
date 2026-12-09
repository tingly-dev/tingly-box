package engine

import (
	"context"
	"errors"
	"time"
)

// Liveness: a turn is bounded by silence, not by wall clock. Anything the
// session's process emits (stream output, tool calls and results, background
// task output and notifications), a message sent to it, and an answered
// approval each refresh the session's activity clock; only a turn that has
// shown no sign of life for a whole idle window is cancelled. A turn blocked
// on the user (approval, question) is waiting, not silent, and is not
// cancelled by this clock; the approval's own timeout covers that.

// DefaultTurnIdleTimeout is how long a turn may show no activity before the
// engine gives up on it. It replaces the old fixed two-hour wall-clock cap,
// which killed turns that were still working.
const DefaultTurnIdleTimeout = 2 * time.Hour

// errTurnIdle is why a silent turn was cancelled.
var errTurnIdle = errors.New("turn cancelled: no activity from the agent for too long")

// Touch records a sign of life from session id.
func (e *Engine) Touch(id string) { e.TouchAt(id, time.Now()) }

// TouchAt is Touch for a sign of life at a given time (tests).
func (e *Engine) TouchAt(id string, at time.Time) {
	e.actMu.Lock()
	if e.activity == nil {
		e.activity = map[string]time.Time{}
	}
	e.activity[id] = at
	e.actMu.Unlock()
}

// LastActivity is when session id last showed a sign of life: output from its
// process, a message sent to it, or an answered approval. Zero if never.
func (e *Engine) LastActivity(id string) time.Time {
	e.actMu.Lock()
	defer e.actMu.Unlock()
	return e.activity[id]
}

func (e *Engine) turnIdleLimit() time.Duration {
	if e.turnIdle == 0 {
		return DefaultTurnIdleTimeout
	}
	return e.turnIdle
}

// turnContext is the context of one turn of session id, derived from parent.
// It is cancelled by Stop (plain cancel) or, if the idle limit is enabled,
// when the session shows no activity for that long (cause errTurnIdle).
func (e *Engine) turnContext(parent context.Context, id string) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	e.Touch(id)
	limit := e.turnIdleLimit()
	if limit > 0 {
		go e.watchIdle(ctx, cancel, id, limit)
	}
	return ctx, func() { cancel(context.Canceled) }
}

func (e *Engine) watchIdle(ctx context.Context, cancel context.CancelCauseFunc, id string, limit time.Duration) {
	every := min(max(limit/8, time.Millisecond), time.Minute)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if e.AwaitingInput(id) {
				continue
			}
			if time.Since(e.LastActivity(id)) >= limit {
				cancel(errTurnIdle)
				return
			}
		}
	}
}
