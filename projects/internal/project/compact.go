package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// /compact for a thread (projects/.design/session-commands.md): the user's line is a
// message like any other, then a compaction runs as the thread's turn and
// leaves one card in the transcript.

// commandPayload is the payload of an EvCommand event.
type commandPayload struct {
	Name string `json:"name"`
	// State is running, ok, failed, or stopped: the turn (or the app) ended
	// before the agent said how the compaction went.
	State        string `json:"state"`
	Trigger      string `json:"trigger,omitempty"`
	TokensBefore int64  `json:"tokens_before,omitempty"`
	TokensAfter  int64  `json:"tokens_after,omitempty"`
	// TokensReported says the two figures above are the agent's; when false
	// they are unknown, not zero.
	TokensReported bool   `json:"tokens_reported,omitempty"`
	DurationMS     int64  `json:"duration_ms,omitempty"`
	Summary        string `json:"summary,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

// Compact asks the thread's agent to compact its conversation. Like any
// message it runs after the turn in flight; the user's /compact line is in
// the transcript at once (or when its turn comes, if it had to wait).
func (m *Threads) Compact(ctx context.Context, threadID, instructions string, src Source) (*db.Thread, error) {
	lock := m.lifecycleLock(threadID)
	lock.Lock()
	defer lock.Unlock()
	t, err := m.sendable(threadID)
	if err != nil {
		return nil, err
	}
	// Before its first turn has ended a thread has no conversation to compact,
	// unless that turn is still running: the request then waits behind it.
	if t.Turns == 0 && !m.Running(threadID) {
		return nil, ErrNothingToCompact
	}
	m.enqueue(threadID, queued{text: compactText(instructions), src: src, held: true, compact: &compactRequest{instructions: instructions}})
	return m.store.GetThread(threadID)
}

// compactReturned finishes the begin of a compaction turn. When the turn ran,
// turnEnded has already settled the thread (and, for a turn the agent
// started first, re-queued the request); the context figures are refreshed
// here. When Engine.Compact never started a turn, the request is put back or
// dropped.
func (m *Threads) compactReturned(t *db.Thread, a *activeThread, slot *limiter, res agentboot.CompactResult, err error) {
	switch {
	case errors.Is(err, engine.ErrBusy):
		// A turn of the agent's own holds the session: this waits for it.
		m.mu.Lock()
		delete(m.turns, t.ID)
		if !a.cancelCurrent {
			a.queue = append([]queued{*a.current}, a.queue...)
		}
		a.current, a.slot = nil, nil
		m.mu.Unlock()
		slot.release()
		m.saveQueue(t.ID)
		m.next(t.ID)
	case errors.Is(err, agentboot.ErrCompactUnsupported):
		m.addEvent(t, &db.ThreadEvent{Kind: db.EvSystem, Content: "This agent cannot compact its conversation."})
		m.mu.Lock()
		delete(m.turns, t.ID)
		a.slot = nil
		m.mu.Unlock()
		slot.release()
		m.giveUp(t.ID, a)
	case err == nil:
		m.refreshContext(t.ID, res)
	}
}

// refreshContext sets the thread's context figures after a compaction: a
// compaction turn makes no model call, so no usage entry would update them.
// The live process knows exactly; failing that, the compaction's own figure.
func (m *Threads) refreshContext(threadID string, res agentboot.CompactResult) {
	used, window, ok := contextAfterCompact(m.engine, m.sessionOf(threadID), res)
	if !ok {
		return
	}
	_, _ = m.update(threadID, func(t *db.Thread) {
		t.ContextTokens = used
		if window > 0 {
			t.ContextWindow = int(window)
		}
	})
}

// contextAfterCompact is how full a session's context is once a compaction
// ended: what the live process says, else the compaction's own figure. ok is
// false when neither is known; window is 0 when only the figure is.
func contextAfterCompact(e *engine.Engine, sessionID string, res agentboot.CompactResult) (used, window int64, ok bool) {
	if u, err := e.ContextUsage(context.Background(), sessionID); err == nil {
		return u.Used, u.Max, true
	}
	if res.Reported.Tokens {
		return res.TokensAfter, 0, true
	}
	return 0, 0, false
}

// openingPayload is the card of a compaction that has just started.
func openingPayload(manual bool) commandPayload {
	trigger := string(agentboot.CompactAuto)
	if manual {
		trigger = string(agentboot.CompactManual)
	}
	return commandPayload{Name: "compact", State: "running", Trigger: trigger}
}

// settled is the card after the agent reported how the compaction ended.
func (pl commandPayload) settled(ce agentboot.CompactEvent) commandPayload {
	switch ce.Phase {
	case agentboot.CompactDone:
		r := ce.Result
		pl.State, pl.DurationMS, pl.Summary = "ok", r.DurationMS, r.Summary
		if r.Trigger != "" {
			pl.Trigger = string(r.Trigger)
		}
		if r.Reported.Tokens {
			pl.TokensBefore, pl.TokensAfter, pl.TokensReported = r.TokensBefore, r.TokensAfter, true
		}
	case agentboot.CompactFailed:
		pl.State, pl.Reason = "failed", ce.Reason
	}
	return pl
}

// stepCard applies a compaction event to the compaction card: the compaction
// starting (or an event with no card open, as for an automatic compaction)
// opens a card through add, and its end settles it through update. A start
// while a card is open is the same compaction saying so again: it keeps that
// card. open is the card still open afterwards, and settled the final payload
// when ce ended it.
func stepCard(card *db.ThreadEvent, ce agentboot.CompactEvent, manual bool, add, update func(*db.ThreadEvent)) (open *db.ThreadEvent, settled *commandPayload) {
	if ce.Phase == agentboot.CompactStarted && card != nil {
		return card, nil
	}
	if ce.Phase == agentboot.CompactStarted || card == nil {
		card = &db.ThreadEvent{Kind: db.EvCommand, Content: "compact", Payload: utils.JSONString(openingPayload(manual))}
		add(card)
		if ce.Phase == agentboot.CompactStarted {
			return card, nil
		}
	}
	var pl commandPayload
	_ = json.Unmarshal([]byte(card.Payload), &pl)
	pl = pl.settled(ce)
	card.Payload = utils.JSONString(pl)
	update(card)
	return nil, &pl
}

// stopCard settles an open (running) compaction card the turn ended under:
// nothing will report its outcome any more, so it must not stay running.
func stopCard(card *db.ThreadEvent) {
	var pl commandPayload
	_ = json.Unmarshal([]byte(card.Payload), &pl)
	pl.State = "stopped"
	card.Payload = utils.JSONString(pl)
}

// closeCard settles the thread's compaction card still open when its turn
// ends (see stopCard).
func (m *Threads) closeCard(threadID string) {
	m.mu.Lock()
	card := m.cards[threadID]
	delete(m.cards, threadID)
	m.mu.Unlock()
	if card == nil {
		return
	}
	stopCard(card)
	_ = m.store.UpdateThreadEvent(card)
	m.hub.Publish(Event{Type: EventThreadEvent, ProjectID: m.kindOf(threadID).projectID, Data: card})
}

// noteCompact keeps the thread's compaction card: one event, created when the
// compaction starts and updated in place when it ends. A compaction nobody
// asked for (the agent's own) gets a card the same way. A requested one also
// becomes the turn's text, which the chats bound to the thread hear.
func (m *Threads) noteCompact(t *db.Thread, e engine.Entry) {
	var ce agentboot.CompactEvent
	if json.Unmarshal(e.Payload, &ce) != nil {
		return
	}
	m.mu.Lock()
	card, tally := m.cards[t.ID], m.turns[t.ID]
	m.mu.Unlock()
	manual := tally != nil && tally.compact

	open, settled := stepCard(card, ce, manual,
		func(c *db.ThreadEvent) { m.addEvent(t, c) },
		func(c *db.ThreadEvent) {
			_ = m.store.UpdateThreadEvent(c)
			m.hub.Publish(Event{Type: EventThreadEvent, ProjectID: t.ProjectID, Data: c})
		})
	m.mu.Lock()
	defer m.mu.Unlock()
	if open != nil {
		m.cards[t.ID] = open
		return
	}
	delete(m.cards, t.ID)
	if settled != nil && manual {
		tally.text = compactLine(*settled)
	}
}

// compactLine is the one-line outcome a chat hears.
func compactLine(pl commandPayload) string {
	if pl.State == "failed" {
		if pl.Reason == "" {
			return "Could not compact the conversation."
		}
		return "Could not compact: " + strings.TrimRight(pl.Reason, ".") + "."
	}
	if pl.TokensReported {
		return fmt.Sprintf("Compacted: %s → %s tokens.", tokenCount(pl.TokensBefore), tokenCount(pl.TokensAfter))
	}
	return "Compacted the conversation."
}

func tokenCount(n int64) string {
	if n >= 1000 {
		return fmt.Sprintf("%.0fk", float64(n)/1000)
	}
	return fmt.Sprint(n)
}
