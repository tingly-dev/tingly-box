package agentboot

import (
	"time"

	"github.com/sirupsen/logrus"
)

// idleWatch measures where the session's turn end (the turn's result) and the
// agent's own idle report part ways. Observed only, like the state comparison
// in agent_state.go: nothing the session does depends on it.
//
// The session ends a turn at its result. Claude Code reports idle only once it
// has nothing left to do, so a background agent still running after the
// result keeps it "running" until that agent ends and its follow-up turn is
// over; a message that arrived after the final reply runs as a further turn
// before the idle (CLI 2.1.337, agentboot/claude/ref/live-control.md). A span
// starts at a result the agent has not yet followed with idle, and ends at the
// idle:
//   - prompt: the idle came before anything else; lag is result to idle.
//   - held: something came first. "background" if the session emitted
//     messages while it read as idle (a background task's progress), "queued" if the
//     only thing between was a further turn starting. gap is result to idle,
//     turns the results the span covered.
//
// Spans are counted only once the agent has reported a state, so an agent
// that never reports (an older CLI) counts nothing. Guarded by the session's mu.
type idleWatch struct {
	reporting bool // the agent has reported a state at least once

	since    time.Time // the result that opened the span; zero when none
	results  int       // results in the span
	activity bool      // events while the session read as idle
	turned   bool      // a further turn started in the span

	prompt, heldBackground, heldQueued, noIdleAtExit int
	lagMax, heldMax, heldTotal                       time.Duration
}

// result notes a turn's result.
func (w *idleWatch) result(now time.Time) {
	if !w.reporting {
		return
	}
	if w.since.IsZero() {
		w.since = now
	}
	w.results++
}

// event notes an event of the agent's, other than a state report: turnStart
// is whether it opened a turn while the session read as idle.
func (w *idleWatch) event(turnStart bool) {
	if turnStart && !w.since.IsZero() {
		w.turned = true
	}
}

// output notes a message the session emitted while it read as idle (a
// background task's progress). Events it emits nothing for do not count.
func (w *idleWatch) output() {
	if !w.since.IsZero() {
		w.activity = true
	}
}

// turnStart notes a turn the host started (Send).
func (w *idleWatch) turnStart() {
	if !w.since.IsZero() {
		w.turned = true
	}
}

// heldSpan is a span the agent stayed running through, for its log line.
type heldSpan struct {
	gap        time.Duration
	turns      int
	background bool
}

// idle closes the open span at the agent's idle report. It returns the span
// when the agent stayed running past a result.
func (w *idleWatch) idle(now time.Time) (heldSpan, bool) {
	if w.since.IsZero() {
		return heldSpan{}, false
	}
	gap := now.Sub(w.since)
	span := heldSpan{gap: gap, turns: w.results, background: w.activity}
	held := w.activity || w.turned
	switch {
	case !held:
		w.prompt++
		w.lagMax = max(w.lagMax, gap)
	case w.activity:
		w.heldBackground++
	default:
		w.heldQueued++
	}
	if held {
		w.heldMax = max(w.heldMax, gap)
		w.heldTotal += gap
	}
	w.since, w.results, w.activity, w.turned = time.Time{}, 0, false, false
	return span, held
}

// exit closes the watch when the process ends: an open span never saw idle.
func (w *idleWatch) exit() {
	if !w.since.IsZero() {
		w.noIdleAtExit++
	}
	w.since = time.Time{}
}

func (w *idleWatch) fields() logrus.Fields {
	return logrus.Fields{
		"idle_after_result": w.prompt,
		"held_background":   w.heldBackground,
		"held_queued":       w.heldQueued,
		"held_max_ms":       w.heldMax.Milliseconds(),
		"held_total_ms":     w.heldTotal.Milliseconds(),
		"idle_lag_max_ms":   w.lagMax.Milliseconds(),
		"no_idle_at_exit":   w.noIdleAtExit,
	}
}

func logHeldSpan(sessionID string, span heldSpan) {
	reason := "queued"
	if span.background {
		reason = "background"
	}
	logrus.WithFields(logrus.Fields{
		"session": sessionID,
		"gap_ms":  span.gap.Milliseconds(),
		"turns":   span.turns,
		"reason":  reason,
	}).Info("agentboot: agent stayed running past the turn's result")
}
