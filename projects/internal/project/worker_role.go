package project

import (
	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// One loop, two roles (.design/worker-loop.md §4, P7). Threads runs every
// Worker's turns: queue, claim, start, Claude's own turns, stop, outcome. A
// project thread and a folder session play the thread role; a project's main
// thread plays the coordinator's, whose turns run in the coordinator's own
// sessions (coordinatorSessions: its engine and process pool, its prompt,
// tools and settling). The loop asks the role only how to run a claimed
// message (begin) and what a finished turn means (settle / ended).

// workerKind is a thread's role, cached: it never changes.
type workerKind struct {
	coordinator bool
	projectID   string
}

func (m *Threads) kindOf(threadID string) workerKind {
	if k, ok := m.workers.Load(threadID); ok {
		return k.(workerKind)
	}
	t, err := m.store.GetThread(threadID)
	if err != nil {
		return workerKind{}
	}
	k := workerKind{coordinator: t.Agent == db.AgentLLM, projectID: t.ProjectID}
	m.workers.Store(threadID, k)
	return k
}

// isCoordinator reports whether threadID is a project's main thread run by
// this loop's coordinator role.
func (m *Threads) isCoordinator(threadID string) bool {
	return m.coord != nil && m.kindOf(threadID).coordinator
}

// engineOf is the engine that runs threadID's turns.
func (m *Threads) engineOf(threadID string) *engine.Engine {
	if m.isCoordinator(threadID) {
		return m.coord.engine
	}
	return m.engine
}

// changed tells the role that the worker's turn or queue changed: the
// coordinator's page state is published, a thread's status already is.
func (m *Threads) changed(threadID string) {
	if m.isCoordinator(threadID) {
		m.coord.c.publishState(m.kindOf(threadID).projectID)
	}
}

// coordinatorsIdle reports whether no coordinator has a turn in flight or
// queued.
func (m *Threads) coordinatorsIdle() bool {
	m.mu.Lock()
	ids := make([]string, 0, len(m.active))
	for id := range m.active {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		if m.isCoordinator(id) {
			return false
		}
	}
	return true
}

// syncInputs brings a coordinator's queue in line with its ledger, which
// the coordinator's producers (a person's message, a thread's report, a
// settings notice, a retry) write first: the pending inputs, in the ledger's
// order, are what waits; anything else has been handled and is dropped. Then
// the next one starts if nothing runs.
func (m *Threads) syncInputs(threadID string) {
	m.claimMu.Lock()
	m.alignInputs(threadID)
	m.claimMu.Unlock()
	m.changed(threadID)
	m.next(threadID)
}

// alignInputs is syncInputs without starting anything; the caller holds
// claimMu.
func (m *Threads) alignInputs(threadID string) {
	ids, err := m.store.PendingWorkerInputEventIDs(threadID)
	if err != nil {
		return
	}
	fresh := make(map[string]queued, len(ids))
	for _, id := range ids {
		if e, err := m.store.GetThreadEvent(id); err == nil {
			fresh[id] = inputFrom(e)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.active[threadID]
	if a == nil {
		if len(ids) == 0 {
			return
		}
		a = &activeThread{}
		m.active[threadID] = a
	}
	waiting := make(map[string]queued, len(a.queue))
	for _, q := range a.queue {
		waiting[q.eventID] = q
	}
	queue := make([]queued, 0, len(ids))
	for _, id := range ids {
		if a.current != nil && a.current.eventID == id {
			continue
		}
		if q, ok := waiting[id]; ok {
			queue = append(queue, q)
		} else if q, ok := fresh[id]; ok {
			queue = append(queue, q)
		}
	}
	a.queue = queue
}

// inputFrom is a coordinator's queued input: its event says what it is (a
// message, a report, a notice, a /compact), read again when its turn comes.
func inputFrom(e *db.ThreadEvent) queued {
	src := Source{Kind: e.Source, Ref: e.SourceRef, Platform: e.SourcePlatform, ChatID: e.SourceChatID, Role: e.SourceRole, Group: e.SourceGroup, Actor: e.SourceActor}
	return queued{text: e.Content, src: src, eventID: e.ID}
}
