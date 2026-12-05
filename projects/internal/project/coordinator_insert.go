package project

import (
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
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
// message sent now would join its turn, and which inputs are still waiting
// behind that turn (so each can be forced in without a reload).
func (c *Coordinator) publishState(projectID string) {
	queued, err := c.store.PendingWorkerInputEventIDs(c.main(projectID))
	if err != nil || queued == nil {
		queued = []string{}
	}
	c.hub.Publish(Event{Type: EventCoordinator, ProjectID: projectID, Data: map[string]any{"busy": c.Busy(projectID), "insertable": c.Insertable(projectID), "queued": queued}})
}

// insertLock serialises a forced insert with the queue's claim of the next
// input, per project.
func (c *Coordinator) insertLock(projectID string) *sync.Mutex {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.insertLocks == nil {
		c.insertLocks = map[string]*sync.Mutex{}
	}
	l := c.insertLocks[projectID]
	if l == nil {
		l = &sync.Mutex{}
		c.insertLocks[projectID] = l
	}
	return l
}

// queuedPersonMessage is the project and the waiting message an action
// targets; the caller holds the project's insert lock. ErrNotQueued when the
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
	lock := c.insertLock(projectID)
	lock.Lock()
	defer lock.Unlock()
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
		ev.Payload = jsonString(queuedPayload{State: "removed", Attachments: ParseAttachments(ev.Payload)})
		if err := c.store.UpdateThreadEvent(ev); err == nil {
			c.publishEvent(projectID, ev)
		}
		if strings.TrimSpace(ev.Content) != "" {
			texts = append(texts, ev.Content)
		}
	}
	c.publishState(projectID)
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
	lock := c.insertLock(projectID)
	lock.Lock()
	defer lock.Unlock()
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
		// The message stays queued. If no worker is left to run it (the turn
		// just ended), wake one.
		if !c.Busy(projectID) {
			c.wake(projectID)
		}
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
	c.publishState(projectID)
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
	lock := c.insertLock(projectID)
	lock.Lock()
	defer lock.Unlock()
	_, _, person, err := c.queuedPersonMessage(projectID, eventID)
	if err != nil {
		return err
	}
	// Only a person's message is interrupted for: a thread report or a
	// settings notice has no one waiting on it.
	if !person {
		return ErrNotQueued
	}
	// The user's own stop: the turn keeps its partial reply and finished tool
	// results, and the queue carries on with what is behind it.
	if c.Busy(projectID) {
		if err := c.StopTurn(projectID); err != nil {
			return err
		}
	}
	// The message the user interrupted for goes next, ahead of messages sent
	// before it, so "interrupt and answer this" is what actually happens.
	promoted, err := c.store.PromoteWorkerInput(c.main(projectID), eventID)
	if err != nil {
		return err
	}
	if !promoted {
		return ErrNotQueued
	}
	c.wake(projectID)
	c.publishState(projectID)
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
	run := s.runs[sid]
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
	s.mu.Lock()
	run := s.runs[main.SessionID]
	s.mu.Unlock()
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
	s.answerOutsideRun[main.SessionID] = true
	s.mu.Unlock()
	if err := s.engine.Inject(main.SessionID, msgs[0].Content); err != nil {
		s.mu.Lock()
		delete(s.answerOutsideRun, main.SessionID)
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
