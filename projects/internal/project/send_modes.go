package project

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// SendMode is how a user's message meets a turn that is already running
// (.design/agentboot-runtime.md §2). With no turn running every mode is
// a plain send. Interrupting a turn is not a way of sending: it is Stop.
type SendMode string

const (
	// SendInsert is the default: the message joins the running turn and the
	// model reads it at its next step (the next model request, after the
	// running tool call returns), or it runs as the next turn if the turn
	// ends first. If the turn cannot take it (the agent reads no input
	// mid-turn, or the turn is still waiting for a project slot), it is held
	// like SendNextTurn.
	SendInsert SendMode = "insert"
	// SendNextTurn holds the message until the turn ends; until then it is a
	// chip the user can take back.
	SendNextTurn SendMode = "next_turn"
)

// legacyModes are the names the API used before insert / next_turn; a page
// loaded before the rename still sends them. stop_and_send has no
// counterpart (stopping is its own call) and stays refused.
var legacyModes = map[SendMode]SendMode{"send": SendInsert, "queue": SendNextTurn}

// Canonical is m with a legacy name replaced by the mode it now has.
func (m SendMode) Canonical() SendMode {
	if c, ok := legacyModes[m]; ok {
		return c
	}
	return m
}

// Valid reports whether m is a known mode; the empty mode means SendInsert.
func (m SendMode) Valid() bool {
	switch m.Canonical() {
	case "", SendInsert, SendNextTurn:
		return true
	}
	return false
}

// SendWith sends a message the way mode says.
func (m *Threads) SendWith(ctx context.Context, threadID, text string, atts []Attachment, src Source, mode SendMode) (*db.Thread, error) {
	t, _, err := m.sendWith(ctx, threadID, text, atts, src, mode)
	return t, err
}

// sendWith is SendWith that also says whether the message joined a running
// turn (so a caller can tell its own user how it was delivered).
func (m *Threads) sendWith(_ context.Context, threadID, text string, atts []Attachment, src Source, mode SendMode) (*db.Thread, bool, error) {
	lock := m.lifecycleLock(threadID)
	lock.Lock()
	defer lock.Unlock()
	if _, err := m.sendable(threadID); err != nil {
		return nil, false, err
	}
	q := queued{text: text, src: src, atts: atts, relayed: src.Kind == db.SourceThread}
	joined := false
	if mode == SendNextTurn || !m.inject(threadID, q) {
		q.held = true
	} else {
		joined = true
	}
	if !joined {
		if err := m.enqueue(threadID, q); err != nil {
			return nil, false, err
		}
	}
	t, err := m.store.GetThread(threadID)
	return t, joined, err
}

// Errors for InsertQueued.
var (
	// ErrNotQueued is a held message that is no longer waiting: it was sent or
	// taken back. A repeated forced insert finds nothing to do.
	ErrNotQueued = errors.New("the message is no longer waiting to be sent")
	// ErrNotInsertable is a held message that cannot join the running turn now:
	// the agent reads input only between turns, the turn has not reached the
	// model yet, no turn is running, or it is a /compact, which runs only as a
	// turn of its own. The message stays held for the next turn.
	ErrNotInsertable = errors.New("the running turn cannot take a message now; it will be sent after this turn")
)

// InsertQueued moves a message held for after the running turn into that turn
// now, like an insert sent mid-turn: it is written to the agent without
// ending the turn, and the model reads it at its next step. inserted is false
// only when the turn ended between that check and the write, in which case the
// message is held again and starts the next turn, so nothing is lost.
//
// ErrNotQueued means the message was already sent or taken back (so a repeated
// click does nothing). ErrNotInsertable means the turn cannot take it now; the
// message stays held and the page can say why and let the user retry.
func (m *Threads) InsertQueued(threadID, eventID string) (*db.Thread, bool, error) {
	lock := m.lifecycleLock(threadID)
	lock.Lock()
	defer lock.Unlock()
	t, err := m.sendable(threadID)
	if err != nil {
		return nil, false, err
	}
	// The message is only forceable while it is still held: a second click, or
	// one after it was sent or taken back, finds nothing and does nothing.
	m.mu.Lock()
	at, q := m.heldAt(threadID, eventID)
	m.mu.Unlock()
	if at < 0 {
		return nil, false, ErrNotQueued
	}
	// A /compact is not a message: it asks the agent to compact as a turn of
	// its own, so writing its line into this turn would run nothing.
	if q.compact != nil {
		return nil, false, ErrNotInsertable
	}
	sid := m.sessionOf(threadID)
	if !m.engine.Injectable(sid) {
		return nil, false, ErrNotInsertable
	}
	p, err := m.store.GetProject(t.ProjectID)
	if err != nil {
		return nil, false, err
	}
	// Take it out of the queue under the same lock next() takes, so it cannot
	// start it as the next turn while we write it into this one.
	m.mu.Lock()
	q, taken := m.takeHeld(threadID, eventID)
	m.mu.Unlock()
	if !taken {
		return nil, false, ErrNotQueued
	}
	m.saveQueue(threadID)
	prompt := m.threadPrompt(q, p, t)
	ev := &db.ThreadEvent{Kind: db.EvUser, Content: q.text, Payload: messagePayload(q.atts, true)}
	ev.ID = m.store.NewEventID()
	m.unread.add(sid, ev.ID, prompt)
	if err := m.engine.Inject(sid, prompt); err != nil {
		m.unread.forget(sid, ev.ID)
		// Nothing was read: hold it again so it is not lost, and let next()
		// send it now if the turn ended under us.
		m.requeueHeld(threadID, q)
		if errors.Is(err, engine.ErrAgentReadsBetweenTurns) {
			return nil, false, ErrNotInsertable
		}
		if errors.Is(err, engine.ErrNotInjectable) {
			// The turn ended between the check and the write; it now starts
			// the next turn.
			t2, gerr := m.store.GetThread(threadID)
			return t2, false, gerr
		}
		return nil, false, err
	}
	// Delivered. The chip goes, and the transcript records the message as one
	// that joined the running turn (the "read at its next step" mark), as a
	// normal insert does.
	m.setChip(t, eventID, "sent")
	m.noteQuotes(threadID, q)
	q.src.stamp(ev)
	m.addEventAs(t, ev)
	return t, true, nil
}

// InterruptQueued stops the running turn and starts the next one with a held
// message, so the model takes that message up now instead of after the turn.
// This is the deliberate, interrupting action: everything the stopped turn
// already produced (its partial reply, the tool results it completed, the
// files it wrote) stays in the conversation, and nothing else is re-run. The
// message is the user's, not a recovery: the turn that follows is an ordinary
// new turn.
//
// It is idempotent through the chip: a held message can be taken once, so a
// second click (or one after it was sent or taken back) finds nothing and
// answers ErrNotQueued. If the turn ends on its own first, the message still
// starts a turn right away, and if it could not be queued it is held again, so
// it is never lost.
func (m *Threads) InterruptQueued(threadID, eventID string, by Source) (*db.Thread, error) {
	lock := m.lifecycleLock(threadID)
	lock.Lock()
	defer lock.Unlock()
	if _, err := m.sendable(threadID); err != nil {
		return nil, err
	}
	// Take it out of the queue first, so it is not one of the messages the
	// stopped turn leaves waiting.
	m.mu.Lock()
	q, taken := m.takeHeld(threadID, eventID)
	m.mu.Unlock()
	if !taken {
		return nil, ErrNotQueued
	}
	// The same stop the button means: the turn ends with its output and
	// completed tool results kept, and what waits behind it stays queued.
	if m.Running(threadID) {
		m.stopTurn(threadID, by)
	}
	q.held = false
	if err := m.enqueue(threadID, q); err != nil {
		// Nothing was sent: hold it again, it is still the compatible chip.
		q.held = true
		m.requeueHeld(threadID, q)
		return nil, err
	}
	// It goes ahead of the messages sent before it: the user asked for this
	// one to be answered now (the coordinator promotes its input the same way).
	m.mu.Lock()
	if a := m.active[threadID]; a != nil && len(a.queue) > 1 {
		last := len(a.queue) - 1
		a.queue = append([]queued{a.queue[last]}, a.queue[:last]...)
	}
	m.mu.Unlock()
	m.saveQueue(threadID)
	// If the turn ended between the check above and the enqueue, nothing is
	// left to pick the message up; next is a no-op while a turn still runs.
	m.next(threadID)
	t, err := m.store.GetThread(threadID)
	if err != nil {
		return nil, err
	}
	m.setChip(t, eventID, "sent")
	return t, nil
}

// heldAt is the held message eventID in the thread's queue, if it is still
// there. The caller holds m.mu.
func (m *Threads) heldAt(threadID, eventID string) (int, queued) {
	a := m.active[threadID]
	if a == nil {
		return -1, queued{}
	}
	for i := range a.queue {
		if a.queue[i].held && a.queue[i].eventID == eventID {
			return i, a.queue[i]
		}
	}
	return -1, queued{}
}

// takeHeld removes and returns the held message eventID, if it is still there.
// The caller holds m.mu.
func (m *Threads) takeHeld(threadID, eventID string) (queued, bool) {
	a := m.active[threadID]
	if a == nil {
		return queued{}, false
	}
	at, q := m.heldAt(threadID, eventID)
	if at < 0 {
		return queued{}, false
	}
	a.queue = append(a.queue[:at:at], a.queue[at+1:]...)
	return q, true
}

// requeueHeld puts a held message back at the head of the queue and lets
// next() take it up, so a failed forced insert loses nothing: the chip stays
// held while a turn runs, and the message starts the next turn if the turn
// already ended.
func (m *Threads) requeueHeld(threadID string, q queued) {
	m.mu.Lock()
	a := m.active[threadID]
	if a == nil {
		a = &activeThread{}
		m.active[threadID] = a
	}
	// Like a message sent after the work was cleared (enqueue), it is new
	// work: the stopped turn's end must run it, not drop it.
	a.cleared = false
	a.queue = append([]queued{q}, a.queue...)
	m.mu.Unlock()
	m.saveQueue(threadID)
	m.next(threadID)
}

// inject adds q to the turn in flight. False means it could not join (no
// turn running, or the agent cannot take it) and the caller holds it.
func (m *Threads) inject(threadID string, q queued) bool {
	t, err := m.store.GetThread(threadID)
	if err != nil {
		return false
	}
	p, err := m.store.GetProject(t.ProjectID)
	if err != nil {
		return false
	}
	prompt := m.threadPrompt(q, p, t)
	sid := m.sessionOf(threadID)
	// Remembered before the write: Claude may take it up at once.
	ev := &db.ThreadEvent{Kind: db.EvUser, Content: q.text, Payload: messagePayload(q.atts, true)}
	ev.ID = m.store.NewEventID()
	m.unread.add(sid, ev.ID, prompt)
	if err := m.engine.Inject(sid, prompt); err != nil {
		m.unread.forget(sid, ev.ID)
		switch {
		case !errors.Is(err, engine.ErrNotInjectable):
			m.addEvent(t, &db.ThreadEvent{Kind: db.EvSystem, Content: "could not add the message to the running turn: " + err.Error()})
		case errors.Is(err, engine.ErrAgentReadsBetweenTurns):
			// A turn runs but its agent reads nothing while it works: say so,
			// instead of leaving the user to wonder why it was not read yet.
			m.addEvent(t, &db.ThreadEvent{Kind: db.EvSystem, Content: "this agent cannot take a message while it works; it will read yours after the current turn"})
		}
		return false
	}
	m.noteQuotes(threadID, q)
	q.src.stamp(ev)
	m.addEventAs(t, ev)
	return true
}

// queuedPayload is a chip event's payload.
type queuedPayload struct {
	State       string       `json:"state"`
	Attachments []Attachment `json:"attachments,omitempty"`
	// Compact marks a held /compact: it runs as its own turn, so it cannot be
	// written into a running one.
	Compact bool `json:"compact,omitempty"`
}

// messagePayload records a user message's attachments, and that it joined a
// running turn rather than starting one (the page marks it until Claude has
// read it).
func messagePayload(atts []Attachment, injected bool) string {
	if !injected {
		return AttachmentsPayload(atts)
	}
	return utils.JSONString(map[string]any{"injected": true, "attachments": atts})
}

// holdMessage records q as a chip above the composer and returns its id.
func (m *Threads) holdMessage(t *db.Thread, q queued) string {
	ev := &db.ThreadEvent{Kind: db.EvQueued, Content: q.text, Payload: utils.JSONString(queuedPayload{State: "held", Attachments: q.atts, Compact: q.compact != nil})}
	q.src.stamp(ev)
	m.addEvent(t, ev)
	return ev.ID
}

// setChip moves a chip to state, publishing the change.
func (m *Threads) setChip(t *db.Thread, eventID, state string) (*db.ThreadEvent, bool) {
	events, err := m.store.ListThreadEvents(t.ID)
	if err != nil {
		return nil, false
	}
	for i := range events {
		e := &events[i]
		if e.ID != eventID || e.Kind != db.EvQueued {
			continue
		}
		var pl queuedPayload
		_ = json.Unmarshal([]byte(e.Payload), &pl)
		if pl.State != "held" {
			return e, false
		}
		pl.State = state
		e.Payload = utils.JSONString(pl)
		_ = m.store.UpdateThreadEvent(e)
		m.hub.Publish(Event{Type: EventThreadEvent, ProjectID: t.ProjectID, Data: e})
		return e, true
	}
	return nil, false
}

// releaseHeld is called when q's turn comes: a held message becomes the
// user's message in the transcript and its chip goes away.
func (m *Threads) releaseHeld(t *db.Thread, q *queued) {
	if !q.held {
		return
	}
	q.held = false
	m.setChip(t, q.eventID, "sent")
	ev := &db.ThreadEvent{Kind: db.EvUser, Content: q.text, Payload: AttachmentsPayload(q.atts)}
	q.src.stamp(ev)
	m.addEvent(t, ev)
	// From here the message is that user event (a turn Claude started first
	// puts it back in the queue as it is now).
	q.eventID = ev.ID
}

// dropHeld removes the chips of messages that will not be sent (Stop).
func (m *Threads) dropHeld(threadID string, qs []queued) {
	t, err := m.store.GetThread(threadID)
	if err != nil {
		return
	}
	for _, q := range qs {
		if q.held {
			m.setChip(t, q.eventID, "removed")
		}
	}
}

// ClearQueued takes back every message held for after the running turn
// (worker-loop.md Q3: Stop keeps them, this drops them) and returns their
// text, oldest first, for the page to put back in the box. Messages the
// coordinator relayed and a held /compact's chip are the user's too and go
// the same way; what is not held (a turn already starting) is left alone.
func (m *Threads) ClearQueued(threadID string) []string {
	m.mu.Lock()
	var taken []queued
	if a := m.active[threadID]; a != nil {
		kept := a.queue[:0:0]
		for _, q := range a.queue {
			if q.held {
				taken = append(taken, q)
			} else {
				kept = append(kept, q)
			}
		}
		a.queue = kept
	}
	m.mu.Unlock()
	m.saveQueue(threadID)
	m.dropHeld(threadID, taken)
	texts := []string{}
	for _, q := range taken {
		if strings.TrimSpace(q.text) != "" {
			texts = append(texts, q.text)
		}
	}
	return texts
}

// RemoveQueued takes a held message back before it is sent. False means it
// was already sent or removed.
func (m *Threads) RemoveQueued(threadID, eventID string) bool {
	m.mu.Lock()
	removed := false
	if a := m.active[threadID]; a != nil {
		for i, q := range a.queue {
			if q.held && q.eventID == eventID {
				a.queue = append(a.queue[:i:i], a.queue[i+1:]...)
				removed = true
				break
			}
		}
	}
	m.mu.Unlock()
	if !removed {
		return false
	}
	m.saveQueue(threadID)
	t, err := m.store.GetThread(threadID)
	if err != nil {
		return true
	}
	m.setChip(t, eventID, "removed")
	return true
}
