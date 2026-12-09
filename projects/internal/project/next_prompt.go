package project

import (
	"sync"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// NextPrompt is the prompt Claude Code predicts the user will type next in a
// thread (the project conversation is its main thread's): the composer offers
// it while the box is empty. An empty Text takes the suggestion back.
type NextPrompt struct {
	ThreadID string `json:"thread_id"`
	Text     string `json:"text"`
}

// nextPrompts holds each thread's suggested next prompt. It lives only in
// memory and only between turns: it is published when Claude Code writes it,
// after a turn the user can answer, and taken back when the thread's next
// turn starts. Nothing about it is saved; after a restart there is none until
// the next turn ends. See .design/next-prompt-suggestions.md.
type nextPrompts struct {
	hub *Hub
	mu  sync.Mutex
	m   map[string]string // thread id -> suggestion
}

func newNextPrompts(hub *Hub) *nextPrompts {
	return &nextPrompts{hub: hub, m: map[string]string{}}
}

// set offers text as t's next prompt.
func (n *nextPrompts) set(t *db.Thread, text string) {
	if text == "" {
		n.clear(t)
		return
	}
	n.mu.Lock()
	same := n.m[t.ID] == text
	n.m[t.ID] = text
	n.mu.Unlock()
	if !same {
		n.publish(t.ProjectID, NextPrompt{ThreadID: t.ID, Text: text})
	}
}

// clear takes t's suggestion back, if it has one.
func (n *nextPrompts) clear(t *db.Thread) {
	n.mu.Lock()
	_, had := n.m[t.ID]
	delete(n.m, t.ID)
	n.mu.Unlock()
	if had {
		n.publish(t.ProjectID, NextPrompt{ThreadID: t.ID})
	}
}

func (n *nextPrompts) get(threadID string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.m[threadID]
}

func (n *nextPrompts) publish(projectID string, np NextPrompt) {
	if n.hub != nil {
		n.hub.Publish(Event{Type: EventNextPrompt, ProjectID: projectID, Data: np})
	}
}

// NextPrompt is the thread's suggested next prompt, "" when it has none.
func (m *Threads) NextPrompt(threadID string) string { return m.nextPrompt.get(threadID) }

// suggestionsOn reports whether t's project still has suggestions on: a
// process started before the switch went off may still write one.
func (m *Threads) suggestionsOn(t *db.Thread) bool {
	p, err := m.store.GetProject(t.ProjectID)
	return err == nil && p.PromptSuggestions
}
