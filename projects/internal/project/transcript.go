package project

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// threadStore is the session engine's view of the threads: it turns
// transcript entries into thread events and status changes into the
// thread's state. Turn outcomes are settled in Threads.turnEnded, which
// has the whole turn in hand.
type threadStore struct{ m *Threads }

// SetRunning marks the thread working: a turn started, either one the
// thread was sent or one Claude started by itself to follow up on a
// background task.
func (s threadStore) SetRunning(sid string) bool {
	id := s.m.threadOf(sid)
	s.m.mu.Lock()
	if _, ok := s.m.turns[id]; !ok {
		s.m.turns[id] = &turnTally{}
	}
	s.m.mu.Unlock()
	t, err := s.m.update(id, func(t *db.Thread) { t.Status, t.WaitReason = db.ThreadWorking, "" })
	if err == nil {
		// A new turn answers the last one: its suggestion no longer applies.
		s.m.nextPrompt.clear(t)
	}
	return err == nil
}

func (threadStore) SetCompleted(string, string) bool { return true }
func (threadStore) SetFailed(string, string) bool    { return true }
func (threadStore) SetInterrupted(string)            {}

// Engine notes the thread view says its own way ("Stopped.") or not at all.
var quietNotes = []string{"claude code session ", "interrupted; send a message to resume"}

// entryEvent is the event a transcript entry becomes on any Worker, thread or
// coordinator alike: a tool call or its result, a task event, an engine error
// or a lifecycle note, tagged with the subagent call it belongs to. It is nil
// for what each role records its own way (the user's message, assistant
// text, usage, compaction) and for the engine notes no transcript shows.
// images stores a tool result's images (nil leaves them out); the event
// names them in its payload.
func entryEvent(e engine.Entry, images imageSaver) *db.ThreadEvent {
	var ev *db.ThreadEvent
	switch e.Kind {
	case engine.KindToolUse:
		ev = &db.ThreadEvent{Kind: db.EvToolUse, Content: e.Content, Payload: string(e.Payload), RequestID: e.RequestID}
	case engine.KindToolResult:
		ev = &db.ThreadEvent{Kind: db.EvToolResult, Content: e.Content, Payload: string(e.Payload), RequestID: e.RequestID}
		if images != nil && len(e.Images) > 0 {
			ev.Payload = withToolImages(ev.Payload, images(e.Images))
		}
	case engine.KindTask:
		ev = &db.ThreadEvent{Kind: db.EvTask, Payload: string(e.Payload), RequestID: e.RequestID}
	case engine.KindError:
		ev = &db.ThreadEvent{Kind: db.EvError, Content: e.Content}
	case engine.KindSystem:
		for _, q := range quietNotes {
			if strings.HasPrefix(e.Content, q) {
				return nil
			}
		}
		ev = &db.ThreadEvent{Kind: db.EvSystem, Content: e.Content}
	default:
		return nil
	}
	ev.Parent = e.Parent
	return ev
}

// usageOf reads a usage entry; ok is false for any other entry. main says
// whether it is the conversation's own usage rather than a subagent's.
func usageOf(e engine.Entry) (u engine.TurnUsage, main, ok bool) {
	if e.Kind != engine.KindUsage || json.Unmarshal(e.Payload, &u) != nil {
		return engine.TurnUsage{}, false, false
	}
	return u, e.Parent == "", true
}

// Append records an entry as a thread event. A subagent's own steps are kept
// on every thread, tagged with their parent call: the page reads them apart
// from the conversation, when the subagent is opened. So are task events,
// which say how a subagent stands. A folder session also keeps usage events,
// because its page draws them.
func (s threadStore) Append(sid string, e engine.Entry) {
	id := s.m.threadOf(sid)
	t, err := s.m.store.GetThread(id)
	if err != nil {
		return
	}
	session := s.m.isFolder(t.ProjectID)
	var ev *db.ThreadEvent
	switch {
	case e.Role == "user":
		// The thread recorded it, with who sent it, when it was queued.
	case e.Role == "assistant":
		if e.Parent == "" {
			// A subagent's text is not the thread's reply.
			s.tally(id, func(t *turnTally) { t.text = e.Content })
		}
		ev = &db.ThreadEvent{Kind: db.EvAssistant, Content: e.Content}
	case e.Kind == engine.KindToolUse:
		ev = entryEvent(e, nil)
		s.watchGrantedRun(t, e)
		s.watchGhCreate(t, e)
	case e.Kind == engine.KindToolResult:
		ev = entryEvent(e, s.m.layout.imagesOf(t.ProjectID))
		// After the result, so the note reads under it.
		defer s.noteGrantedRun(t, e)
		defer s.recordGhCreate(t, e)
	case e.Kind == engine.KindUsage:
		if u, main, ok := usageOf(e); ok {
			s.tally(id, func(t *turnTally) { t.addUsage(u, main) })
		}
		if session {
			ev = &db.ThreadEvent{Kind: db.EvUsage, Payload: string(e.Payload)}
		}
	case e.Kind == engine.KindTask:
		// Every thread keeps task events: a subagent's card reads its state
		// from them. A project thread also gets a line when one ends.
		s.m.addEvent(t, entryEvent(e, nil))
		s.m.syncBackground(t, e)
		if note := taskNote(e); note != "" && !session {
			ev = &db.ThreadEvent{Kind: db.EvSystem, Content: note}
		}
	case e.Kind == engine.KindCompact:
		s.m.noteCompact(t, e)
	case e.Kind == engine.KindInputRead:
		// Claude took up a message inserted into a running turn: it moves
		// to here, where it was read (message_order.go).
		if eventID, ok := s.m.unread.read(sid, e.Content); ok {
			s.m.moveEvent(t, eventID)
		}
	case e.Kind == engine.KindSystem && e.Content == engine.NotSentNote:
		// Claude took the session first; the message waits in the queue and
		// runs after that turn by itself, so there is nothing to send again.
	case e.Kind == engine.KindSystem && e.Content == engine.UnsolicitedTurnNote && s.m.unread.pending(sid):
		ev = &db.ThreadEvent{Kind: db.EvSystem, Content: insertedFollowUpNote}
	case e.Kind == engine.KindPromptSuggestion:
		// Shown in the composer, never kept in the transcript.
		if s.m.suggestionsOn(t) {
			s.m.nextPrompt.set(t, e.Content)
		}
	default:
		ev = entryEvent(e, nil)
	}
	if ev == nil {
		return
	}
	ev.Parent = e.Parent
	s.m.addEvent(t, ev)
	if ev.Kind == db.EvAssistant && ev.Parent == "" && ev.ID != "" {
		s.tally(id, func(t *turnTally) { t.reply = ev })
	}
	if ev.Parent == "" && (ev.Kind == db.EvAssistant || ev.Kind == db.EvToolUse) && s.m.OnStep != nil {
		s.m.OnStep(*t, *ev)
	}
}

// watchGrantedRun remembers a Bash call that runs a command the user granted
// the thread, so its result is noted with the grant (noteGrantedRun).
func (s threadStore) watchGrantedRun(t *db.Thread, e engine.Entry) {
	if e.Content != "Bash" || len(t.Grants) == 0 || e.RequestID == "" {
		return
	}
	var input map[string]any
	if json.Unmarshal(e.Payload, &input) != nil {
		return
	}
	if g, ok := grantedCommand(t, input, time.Now()); ok {
		s.tally(t.ID, func(tt *turnTally) {
			if tt.granted == nil {
				tt.granted, tt.calledGrants = map[string]db.ThreadGrant{}, map[string]bool{}
			}
			tt.granted[e.RequestID] = g
			tt.calledGrants[g.ID] = true
		})
	}
}

// noteGrantedRun notes, after its result, a Bash call that ran a granted
// command.
func (s threadStore) noteGrantedRun(t *db.Thread, e engine.Entry) {
	var g db.ThreadGrant
	ok := false
	s.tally(t.ID, func(tt *turnTally) {
		if g, ok = tt.granted[e.RequestID]; ok {
			delete(tt.granted, e.RequestID)
		}
	})
	if !ok {
		return
	}
	var res struct {
		IsError bool `json:"is_error"`
	}
	_ = json.Unmarshal(e.Payload, &res)
	s.m.noteGrantedRun(t, g, e.RequestID, e.Content, res.IsError)
}

func (s threadStore) tally(id string, fn func(*turnTally)) {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	if t, ok := s.m.turns[id]; ok {
		fn(t)
	}
}

// taskNote is the line a finished background task leaves in the thread.
// Its progress stays out: a thread is read for what it did.
func taskNote(e engine.Entry) string {
	var ev engine.TaskEvent
	if json.Unmarshal(e.Payload, &ev) != nil || ev.Event != "task_notification" || ev.Status == "" {
		return ""
	}
	what := ev.Description
	if what == "" {
		what = "Background task"
	}
	note := fmt.Sprintf("%s: %s", what, ev.Status)
	if ev.Summary != "" && ev.Summary != ev.Description {
		note += " · " + utils.FirstLine(ev.Summary, 160)
	}
	return note
}

// syncBackground keeps a session from reading as done while its process still
// runs background tasks: a task event that leaves some running turns an idle
// session back to working, and the one that clears them settles it again.
// A turn in flight decides its own end (settle), and a session waiting on the
// user, failed or archived keeps that status.
func (m *Threads) syncBackground(t *db.Thread, e engine.Entry) {
	var ev engine.TaskEvent
	if json.Unmarshal(e.Payload, &ev) != nil || ev.Event != "background_tasks_changed" {
		return
	}
	// The engine's set, not this event's: a late event cannot undo a newer one.
	running := m.RunningTasks(t.ID)
	if running == 0 {
		// The slot the tasks held goes back; a turn in flight gives it back
		// itself when it ends.
		m.freeBackgroundSlot(t.ID)
	}
	if !m.isFolder(t.ProjectID) {
		if running == 0 {
			m.mu.Lock()
			held := m.held[t.ID] != nil
			_, turn := m.active[t.ID]
			m.mu.Unlock()
			if held {
				m.releaseSoon(t.ID, m.holdGrace())
			} else if !turn {
				// The report went out while the tasks still ran (silence):
				// the thread reads as working until they end, then settles.
				_, _ = m.update(t.ID, func(t *db.Thread) {
					// A turn admitted since the check above is not over.
					if t.Status == db.ThreadWorking && t.WaitReason == "" && !m.stateOf(t.ID).Busy {
						t.Status = db.RestingStatus(t)
					}
				})
			}
		}
		// The set changed: the thread's card and rail show how many run.
		m.republish(t.ID)
		return
	}
	m.mu.Lock()
	_, turn := m.active[t.ID]
	m.mu.Unlock()
	if turn {
		m.republish(t.ID)
		return
	}
	_, _ = m.update(t.ID, func(t *db.Thread) {
		switch {
		case running > 0 && (t.Status == db.ThreadIdle || t.Status == db.ThreadReady):
			t.Status = db.ThreadWorking
		case running == 0 && t.Status == db.ThreadWorking:
			t.Status = db.RestingStatus(t)
		}
	})
}
