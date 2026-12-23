package project

import (
	"encoding/json"
	"strings"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// A thread's queue (the messages waiting behind its turn) lives in memory
// while the app runs, and is saved to the worker inputs ledger each time it
// changes, so the messages survive an app restart (worker-loop.md Q2) the way
// the coordinator's do. Each message is saved by its event: a held message by
// its chip, any other by the user event it already wrote. A Retry's silent
// re-send and a /compact that has left its chip have no event of their own to
// come back from, and are not saved.

// saveQueue writes threadID's queue as it is now. Call it after changing the
// queue, without m.mu held.
//
// A coordinator's ledger is written by its producers and by the loop's claim
// and settling (worker_role.go), not from its queue: there is nothing to save.
func (m *Threads) saveQueue(threadID string) {
	if m.isCoordinator(threadID) {
		return
	}
	m.queueMu.Lock()
	defer m.queueMu.Unlock()
	m.mu.Lock()
	ids := []string{}
	if a := m.active[threadID]; a != nil {
		for _, q := range a.queue {
			if q.eventID != "" && !q.silent && (q.held || q.compact == nil) {
				ids = append(ids, q.eventID)
			}
		}
	}
	// Most turns start with nothing behind them: no write for those.
	if len(ids) == 0 && !m.saved[threadID] {
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()
	if err := m.store.SaveWorkerQueue(threadID, ids); err != nil {
		logrus.WithError(err).WithField("thread_id", threadID).Warn("projects: cannot save the thread's queue")
		return
	}
	m.mu.Lock()
	if len(ids) > 0 {
		m.saved[threadID] = true
	} else {
		delete(m.saved, threadID)
	}
	m.mu.Unlock()
}

// restoreQueues puts back, at startup, what waited behind the threads' turns
// when the app stopped, and starts the first message of each. Held chips stay
// held until their turn; a thread that can no longer take messages (paused,
// archived or resolved since) drops them, as its Stop would have. A
// coordinator's inputs are read from its ledger (syncInputs); a paused
// project's wait there for it to resume.
func (m *Threads) restoreQueues() {
	ids, err := m.store.WorkersWithInputs()
	if err != nil {
		logrus.WithError(err).Error("projects: cannot list saved thread queues")
		return
	}
	for _, id := range ids {
		t, err := m.store.GetThread(id)
		if err != nil {
			_ = m.store.SaveWorkerQueue(id, nil)
			continue
		}
		if p, err := m.store.GetProject(t.ProjectID); err == nil && p.MainThreadID == t.ID {
			if m.isCoordinator(t.ID) {
				m.syncInputs(t.ID)
			}
			continue
		}
		m.restoreQueue(t)
	}
}

func (m *Threads) restoreQueue(t *db.Thread) {
	eventIDs, err := m.store.PendingWorkerInputEventIDs(t.ID)
	if err != nil || len(eventIDs) == 0 {
		return
	}
	var qs []queued
	for _, id := range eventIDs {
		e, err := m.store.GetThreadEvent(id)
		if err != nil {
			continue
		}
		if q, ok := queuedFrom(e); ok {
			qs = append(qs, q)
		}
	}
	if _, err := m.sendable(t.ID); err != nil || len(qs) == 0 {
		m.dropHeld(t.ID, qs)
		_ = m.store.SaveWorkerQueue(t.ID, nil)
		return
	}
	m.mu.Lock()
	m.active[t.ID] = &activeThread{queue: qs}
	m.saved[t.ID] = true
	m.mu.Unlock()
	m.saveQueue(t.ID)
	m.next(t.ID)
}

// queuedFrom is the queued message an event saved: a held chip, or a user
// message already in the transcript.
func queuedFrom(e *db.ThreadEvent) (queued, bool) {
	src := Source{Kind: e.Source, Ref: e.SourceRef, Platform: e.SourcePlatform, ChatID: e.SourceChatID, Role: e.SourceRole, Group: e.SourceGroup, Actor: e.SourceActor}
	q := queued{text: e.Content, src: src, eventID: e.ID, relayed: src.Kind == db.SourceThread}
	switch e.Kind {
	case db.EvQueued:
		var pl queuedPayload
		_ = json.Unmarshal([]byte(e.Payload), &pl)
		if pl.State != "held" {
			return queued{}, false
		}
		q.held, q.atts = true, pl.Attachments
		if pl.Compact {
			q.compact = &compactRequest{instructions: strings.TrimSpace(strings.TrimPrefix(e.Content, "/compact"))}
		}
	case db.EvUser:
		q.atts = ParseAttachments(e.Payload)
	default:
		return queued{}, false
	}
	return q, true
}
