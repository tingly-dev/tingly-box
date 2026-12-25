package project

import (
	"errors"
	"strings"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// PostWith is Post for a person's message with a mode (SendWith's modes).
// While a coordinator turn runs, an insert goes straight into that turn: the
// model reads it at its next step, instead of the message waiting in the
// queue for a turn of its own. Anything that cannot join (no turn running,
// one that has not reached the model yet, a compaction, a slash command, an
// agent that reads nothing mid-turn) is queued exactly as Post does.
func (c *Coordinator) PostWith(projectID, text string, atts []Attachment, src Source, mode SendMode) (*db.ThreadEvent, error) {
	if mode != SendNextTurn && c.live() {
		p, err := c.store.GetProject(projectID)
		if err != nil {
			return nil, err
		}
		if p.ArchivedAt == nil && !p.Paused {
			c.skipInterrupted(p, src)
			if ev := c.sessions.insert(p, text, atts, src); ev != nil {
				_ = c.store.TouchProject(projectID)
				return ev, nil
			}
		}
	}
	return c.Post(projectID, text, atts, src)
}

// Insertable reports whether a message to the project's coordinator now
// would join the turn it is running.
func (c *Coordinator) Insertable(projectID string) bool {
	if !c.live() {
		return false
	}
	p, err := c.store.GetProject(projectID)
	if err != nil {
		return false
	}
	main, err := c.store.GetThread(p.MainThreadID)
	if err != nil {
		return false
	}
	return c.insertableMain(main)
}

// insertableMain is Insertable for the project's main thread.
func (c *Coordinator) insertableMain(main *db.Thread) bool {
	return c.live() && c.sessions.joinable(main.SessionID) && c.sessions.engine.Injectable(main.SessionID)
}

// publishState tells open pages whether the coordinator works, whether a
// message sent now would join its turn, which inputs are still waiting
// behind that turn (so each can be forced in without a reload), and which
// interrupted input waits for the user's retry or skip ("" when none): all
// the page reads of the coordinator, so a turn ending needs no reload.
//
// It is also where the main thread's Status is written, as a thread's is
// (worker-loop.md Q5): every change of the coordinator's state ends here.
func (c *Coordinator) publishState(projectID string) {
	queued, err := c.store.PendingWorkerInputEventIDs(c.main(projectID))
	if err != nil || queued == nil {
		queued = []string{}
	}
	recovery, err := c.store.UncertainWorkerInput(c.main(projectID))
	if err != nil {
		recovery = ""
	}
	busy := c.Busy(projectID)
	c.writeStatus(projectID)
	c.hub.Publish(Event{Type: EventCoordinator, ProjectID: projectID, Data: map[string]any{"busy": busy, "insertable": c.Insertable(projectID), "queued": queued, "recovery": recovery}})
}

// coordinatorInterruptedReason is the coordinator's wait reason while an interrupted
// input waits for the user.
const coordinatorInterruptedReason = "An interrupted message needs your decision: retry it, skip it, or send a new message to go on."

// writeStatus saves the coordinator's status on its main thread by the
// thread lifecycle (.design/thread-lifecycle.md): waiting while an
// interrupted input needs a decision (it outranks a running turn, as a
// thread's pending approval does), working while a turn runs or waits to,
// idle otherwise. A coordinator has no failed state: a failed turn leaves its
// input interrupted (Q4). Writes are serialised and read the state afresh,
// so the last one stands for the latest change.
func (c *Coordinator) writeStatus(projectID string) {
	main := c.main(projectID)
	if main == "" || !c.live() {
		return
	}
	c.statusMu.Lock()
	defer c.statusMu.Unlock()
	id, err := c.store.UncertainWorkerInput(main)
	if err != nil {
		return
	}
	status, reason := db.ThreadIdle, ""
	switch {
	case id != "":
		status, reason = db.ThreadWaiting, coordinatorInterruptedReason
	case c.Busy(projectID):
		status = db.ThreadWorking
	}
	t, err := c.store.GetThread(main)
	if err != nil || (t.Status == status && t.WaitReason == reason) {
		return
	}
	if err := c.store.SetThreadStatus(main, status, reason); err != nil {
		return
	}
	t.Status, t.WaitReason = status, reason
	c.threads.publish(t)
}

// queuedPersonMessage is the project and the waiting message an action
// targets; the caller holds the loop's claim lock (Threads.claimMu), so the
// loop cannot take it up meanwhile. ErrNotQueued when the
// event is no longer a pending input. person is false for a thread report or a
// settings notice, which has no one waiting on it.
func (c *Coordinator) queuedPersonMessage(projectID, eventID string) (p *db.Project, ev *db.ThreadEvent, person bool, err error) {
	p, err = c.store.GetProject(projectID)
	if err != nil {
		return nil, nil, false, err
	}
	if p.ArchivedAt != nil {
		return nil, nil, false, ErrArchived
	}
	if p.Paused {
		return nil, nil, false, ErrPaused
	}
	if _, err := c.store.PendingWorkerInputByEvent(p.MainThreadID, eventID); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, nil, false, ErrNotQueued
		}
		return nil, nil, false, err
	}
	ev, err = c.store.GetThreadEvent(eventID)
	if err != nil {
		return nil, nil, false, err
	}
	person = ev.ThreadID == p.MainThreadID && ev.Kind == db.EvUser && !isSettingsNotice(ev)
	return p, ev, person, nil
}

// ClearQueued takes back every message of the user's still waiting for the
// coordinator (worker-loop.md Q3: Stop keeps them, this drops them) and returns
// their text, oldest first, for the page to put back in the box. Each becomes
// a removed chip, as a thread's held message does, so no transcript or later
// session reads it as sent. Thread reports and notices waiting with them still
// run: they are not the user's to take back.
func (c *Coordinator) ClearQueued(projectID string) ([]string, error) {
	if !c.live() {
		return nil, errNoSessions
	}
	// Whatever was taken back leaves the loop's queue too.
	defer c.wake(projectID)
	c.threads.claimMu.Lock()
	defer c.threads.claimMu.Unlock()
	ids, err := c.store.PendingWorkerInputEventIDs(c.main(projectID))
	if err != nil {
		return nil, err
	}
	texts := []string{}
	for _, id := range ids {
		p, ev, person, err := c.queuedPersonMessage(projectID, id)
		if err != nil || !person || !byPerson(Source{Kind: ev.Source}) {
			continue
		}
		done, err := c.store.CompletePendingWorkerInput(p.MainThreadID, id)
		if err != nil {
			return texts, err
		}
		if !done {
			continue
		}
		ev.Kind = db.EvQueued
		ev.Payload = utils.JSONString(queuedPayload{State: "removed", Attachments: ParseAttachments(ev.Payload)})
		if err := c.store.UpdateThreadEvent(ev); err == nil {
			c.publishEvent(projectID, ev)
		}
		if strings.TrimSpace(ev.Content) != "" {
			texts = append(texts, ev.Content)
		}
	}
	return texts, nil
}

// InsertQueued forces a queued coordinator input (a message waiting behind the
// running turn) into that turn now, like a message sent mid-turn: the model
// reads it at its next step, and the input counts as handled so the queue does
// not run it again. inserted is false only when the turn could not take it; the
// message stays queued and runs as its turn when the current one ends.
//
// ErrNotQueued means it is no longer waiting (already claimed or handled), so a
// repeated click does nothing. ErrNotInsertable means the turn cannot take it
// now (no running turn, a quiet or compacting one, an agent that reads only
// between turns): the message stays queued.
func (c *Coordinator) InsertQueued(projectID, eventID string) (bool, error) {
	if !c.live() {
		return false, errNoSessions
	}
	// The message leaves the loop's queue once handled; if it could not join
	// and no turn is left to run it (the turn just ended), it starts one.
	defer c.wake(projectID)
	c.threads.claimMu.Lock()
	defer c.threads.claimMu.Unlock()
	p, ev, person, err := c.queuedPersonMessage(projectID, eventID)
	if err != nil {
		return false, err
	}
	// Only a person's message is forced: a thread report or a settings notice
	// has no one to ask and is left to the queue.
	if !person {
		return false, ErrNotInsertable
	}
	if !c.sessions.insertEvent(p, ev) {
		return false, ErrNotInsertable
	}
	done, err := c.store.CompletePendingWorkerInput(p.MainThreadID, eventID)
	if err != nil {
		return false, err
	}
	if !done {
		return false, ErrNotQueued
	}
	// The transcript now shows it as a message that joined the turn.
	ev.Payload = messagePayload(ParseAttachments(ev.Payload), true)
	if err := c.store.UpdateThreadEvent(ev); err == nil {
		c.publishEvent(projectID, ev)
	}
	return true, nil
}

// InterruptQueued stops the coordinator's running turn and makes a queued
// message the next one the queue runs, so the model answers it in a fresh turn
// right away instead of waiting. This is the deliberate, interrupting action:
// the stopped turn keeps what it already produced (its partial reply and the
// tool results it completed), and the run moves on to the message.
//
// ErrNotQueued means the message is no longer waiting (already claimed or
// handled), so a repeated click does nothing. The input stays in the queue if
// it cannot be stopped for, so nothing is lost.
func (c *Coordinator) InterruptQueued(projectID, eventID string) error {
	if !c.live() {
		return errNoSessions
	}
	main := c.main(projectID)
	c.threads.claimMu.Lock()
	_, _, person, err := c.queuedPersonMessage(projectID, eventID)
	if err == nil && !person {
		// Only a person's message is interrupted for: a thread report or a
		// settings notice has no one waiting on it.
		err = ErrNotQueued
	}
	if err == nil {
		// The user's own stop: the turn keeps its partial reply and finished
		// tool results. Its end looks for the next input only once the claim
		// lock is free, by when the message the user interrupted for goes
		// first, ahead of messages sent before it.
		if c.threads.Running(main) {
			c.threads.Stop(main, Source{})
		}
		var promoted bool
		promoted, err = c.store.PromoteWorkerInput(main, eventID)
		if err == nil && !promoted {
			err = ErrNotQueued
		}
		c.threads.alignInputs(main)
	}
	c.threads.claimMu.Unlock()
	if err != nil {
		return err
	}
	c.threads.changed(main)
	c.threads.next(main)
	return nil
}

// joinable is whether the session's run is one a message may be added to: a
// turn on a user's input or a thread's report, not a compaction (its prompt
// is the summary request and nothing else) and not one that already ended
// itself with no_update.
func (s *coordinatorSessions) joinable(sid string) bool {
	if sid == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	run := s.runOfLocked(sid)
	return run != nil && !run.compact && (run.tools == nil || !run.tools.quiet.Load())
}

// insertEvent joins ev's message to the coordinator turn in flight. False when
// it cannot (no joinable turn, a command, nothing renderable, an agent that
// reads only between turns, or a failed write). Nothing is recorded here; the
// caller owns ev.
func (s *coordinatorSessions) insertEvent(p *db.Project, ev *db.ThreadEvent) bool {
	main, err := s.c.store.GetThread(p.MainThreadID)
	if err != nil || !s.joinable(main.SessionID) {
		return false
	}
	if _, isCommand := coordinatorCommand(ev); isCommand {
		return false
	}
	src := Source{Kind: ev.Source, Ref: ev.SourceRef, Platform: ev.SourcePlatform, ChatID: ev.SourceChatID}
	if cmd, ok := personCommand(ev.Content, src, len(ParseAttachments(ev.Payload))); ok && cmd.kind != notCommand {
		return false
	}
	msgs := renderHistory([]db.ThreadEvent{*ev}, s.c.layout.LibraryDir(p.ID))
	if len(msgs) == 0 {
		return false
	}
	// The turn now has a user message to answer: no_update is refused and its
	// reply streams, as for a turn the user started.
	run := s.runOf(main.SessionID)
	if run == nil || run.tools == nil || !run.tools.adoptUser() {
		return false
	}
	// A less privileged group sender joining the turn tightens its origin for
	// later writes such as schedule_create.
	run.tools.noteSource(ev)
	// The message is on its way as soon as Inject writes it, so the turn may
	// answer it before this returns: say so first.
	s.mu.Lock()
	run.userTriggered = true
	s.lateSeq++
	// A message inserted earlier may still be unread (its turn was stopped):
	// a failed write must leave its mark, or the turn Claude starts for it is
	// not adopted and its reply is lost.
	prev, hadPrev := s.answerOutsideRun[main.SessionID]
	s.answerOutsideRun[main.SessionID] = s.lateSeq
	s.mu.Unlock()
	// It moves to where Claude takes it up (message_order.go).
	s.unread.add(main.SessionID, ev.ID, msgs[0].Content)
	if err := s.engine.Inject(main.SessionID, msgs[0].Content); err != nil {
		s.unread.forget(main.SessionID, ev.ID)
		s.mu.Lock()
		if hadPrev {
			s.answerOutsideRun[main.SessionID] = prev
		} else {
			delete(s.answerOutsideRun, main.SessionID)
		}
		s.mu.Unlock()
		if !isNotInjectable(err) {
			logrus.WithError(err).Warn("insert into the coordinator's turn")
		}
		return false
	}
	return true
}

// insert adds a person's message to the coordinator turn in flight and
// records it in the conversation as one that joined a running turn. It
// returns nil when the message could not join; nothing is recorded then.
func (s *coordinatorSessions) insert(p *db.Project, text string, atts []Attachment, src Source) *db.ThreadEvent {
	ev := &db.ThreadEvent{Kind: db.EvUser, Content: text, Payload: messagePayload(atts, true)}
	src.stamp(ev)
	ev.ID, ev.CreatedAt = s.c.store.NewEventID(), time.Now()
	ev.ThreadID = p.MainThreadID
	if !s.insertEvent(p, ev) {
		return nil
	}
	if err := s.c.store.AddThreadEventAs(ev); err != nil {
		logrus.WithError(err).Warn("save conversation event")
	}
	s.c.publishEvent(p.ID, ev)
	// The inserted instruction makes an older plan stale, as a queued one does.
	s.c.SupersedeSuggestions(p.MainThreadID, "", src)
	return ev
}

func isNotInjectable(err error) bool { return errors.Is(err, engine.ErrNotInjectable) }
