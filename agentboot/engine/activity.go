package engine

import (
	"context"
	"errors"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot"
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
			if e.idle(id, limit) {
				cancel(errTurnIdle)
				return
			}
		}
	}
}

// idle reports whether session id's turn counts as silent for limit: nobody
// is being asked anything and nothing happened for that long.
func (e *Engine) idle(id string, limit time.Duration) bool {
	if e.AwaitingInput(id) || e.promptWaiting(id) {
		return false
	}
	return time.Since(e.LastActivity(id)) >= limit
}

// promptWaiting reports whether a host prompter of session id is holding an
// approval or question for the user.
func (e *Engine) promptWaiting(id string) bool {
	e.actMu.Lock()
	defer e.actMu.Unlock()
	return e.prompting[id] > 0
}

// countingPrompter tracks the approvals and questions its inner prompter is
// still waiting on, so a turn waiting on the user (for as long as the host
// lets it) is not taken for a silent one. Answering counts as activity.
type countingPrompter struct {
	e     *Engine
	id    string
	inner agentboot.Prompter
}

func (p countingPrompter) wait(f func()) {
	p.e.actMu.Lock()
	if p.e.prompting == nil {
		p.e.prompting = map[string]int{}
	}
	p.e.prompting[p.id]++
	p.e.actMu.Unlock()
	defer func() {
		// The answer is activity, recorded in the same step that stops
		// counting the wait: the idle watchdog must never see a moment with
		// neither, or it cancels the turn the user has just answered.
		p.e.actMu.Lock()
		if p.e.activity == nil {
			p.e.activity = map[string]time.Time{}
		}
		p.e.activity[p.id] = time.Now()
		if p.e.prompting[p.id]--; p.e.prompting[p.id] <= 0 {
			delete(p.e.prompting, p.id)
		}
		p.e.actMu.Unlock()
		if p.e.promptReleased != nil {
			p.e.promptReleased(p.id)
		}
	}()
	f()
}

func (p countingPrompter) OnApproval(ctx context.Context, req agentboot.ApprovalRequestEvent) (resp agentboot.ApprovalResponse, err error) {
	p.wait(func() { resp, err = p.inner.OnApproval(ctx, req) })
	return
}

func (p countingPrompter) OnAsk(ctx context.Context, req agentboot.AskRequestEvent) (resp agentboot.AskResponse, err error) {
	p.wait(func() { resp, err = p.inner.OnAsk(ctx, req) })
	return
}
