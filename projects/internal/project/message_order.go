package project

import (
	"strings"
	"sync"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// Where a message sent to a running turn is shown (.design/message-order.md).
//
// A message inserted into a running turn is written to the agent at once and
// recorded where it was sent, marked as not yet read. The agent reads it at
// the turn's next step, or, when the turn ends first (the user stopped it, or
// it was giving its final answer), in a turn it starts by itself right after.
// Either way the agent echoes the message as it takes it up
// (engine.KindInputRead), and the message moves there: the conversation shows
// it where it was answered, not where it was typed.
//
// A message whose turn starts while an inserted one is still unread may find
// Claude answering that one first, between our begin and its send: it is
// remembered the same way, so its own echo puts it after that answer.

// maxUnread bounds the inserted messages remembered per session; an echo that
// never comes (the process died) must not keep them forever.
const maxUnread = 16

// unreadInsert is a message written into a running turn and not yet read.
type unreadInsert struct {
	eventID string
	// prompt is what was written to the agent, which its echo repeats.
	prompt string
}

// unreadInserts holds the inserted messages of each session (by session id)
// the agent has not echoed yet, oldest first.
type unreadInserts struct {
	mu  sync.Mutex
	set map[string][]unreadInsert
}

// add remembers an inserted message before it is written: its echo can come
// before the write returns.
func (u *unreadInserts) add(sid, eventID, prompt string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.set == nil {
		u.set = map[string][]unreadInsert{}
	}
	list := u.set[sid][:0:0]
	for _, m := range u.set[sid] {
		if m.eventID != eventID {
			list = append(list, m)
		}
	}
	list = append(list, unreadInsert{eventID: eventID, prompt: strings.TrimSpace(prompt)})
	if len(list) > maxUnread {
		list = list[len(list)-maxUnread:]
	}
	u.set[sid] = list
}

// forget drops an inserted message that was not written after all.
func (u *unreadInserts) forget(sid, eventID string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	list := u.set[sid]
	for i, m := range list {
		if m.eventID == eventID {
			u.set[sid] = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	if len(u.set[sid]) == 0 {
		delete(u.set, sid)
	}
}

// pending reports whether session sid has inserted messages not yet read.
func (u *unreadInserts) pending(sid string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.set[sid]) > 0
}

// insertedFollowUpNote replaces the engine's "a background task finished"
// note on a turn Claude starts by itself while a message inserted into the
// last turn is still unread: that turn answers the message.
const insertedFollowUpNote = "Claude is answering the message sent during the last turn"

// read takes the inserted message the agent just echoed (prompt) and returns
// its event id; false when the echo is of no inserted message (a turn's own
// message).
func (u *unreadInserts) read(sid, prompt string) (string, bool) {
	prompt = strings.TrimSpace(prompt)
	u.mu.Lock()
	defer u.mu.Unlock()
	list := u.set[sid]
	for i, m := range list {
		if m.prompt == prompt {
			u.set[sid] = append(list[:i:i], list[i+1:]...)
			if len(u.set[sid]) == 0 {
				delete(u.set, sid)
			}
			return m.eventID, true
		}
	}
	return "", false
}

// moveToNow moves event id to the end of the transcript and returns it as
// stored, to publish; nil when it could not be moved.
func moveToNow(store *db.Store, id string) *db.ThreadEvent {
	ev, err := store.MoveThreadEventToNow(id)
	if err != nil {
		return nil
	}
	return ev
}
