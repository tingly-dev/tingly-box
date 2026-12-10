package engine

import "time"

// Busy reports whether id has a turn in flight.
func (e *Engine) Busy(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ok := e.runs[id]
	return ok || e.restarting[id]
}

// CanRetry reports whether Retry would accept id now: a failed turn is
// remembered and nothing is in flight. A host uses it to tell a user whether
// Retry still works (after a host restart the engine remembers nothing).
func (e *Engine) CanRetry(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, busy := e.runs[id]; busy || e.restarting[id] {
		return false
	}
	lt, ok := e.lastTurn[id]
	return ok && lt.failed
}

// AwaitingInput reports whether id's live turn is blocked on the user: an
// approval or a question nobody has answered yet.
func (e *Engine) AwaitingInput(id string) bool {
	e.mu.Lock()
	r, ok := e.runs[id]
	e.mu.Unlock()
	return ok && r != nil && e.awaitingEngineAsk(id)
}

// Injectable reports whether a message sent to id now would join the turn in
// flight: a turn is running on a live process whose agent reads input
// mid-turn. False means Inject would refuse it with ErrNotInjectable, and the
// message waits for the next turn.
func (e *Engine) Injectable(id string) bool {
	e.mu.Lock()
	_, running := e.runs[id]
	restarting := e.restarting[id]
	e.mu.Unlock()
	res, ok := e.residentFor(id)
	return running && !restarting && ok && res.c.CanInject()
}

// LastActivity is when session id last showed a sign of life: output from its
// process, a message sent to it, or an answered approval. Zero if never.
func (e *Engine) LastActivity(id string) time.Time {
	e.actMu.Lock()
	defer e.actMu.Unlock()
	return e.activity[id]
}

// TaskBrief is one background task Claude Code reports as running: a
// backgrounded shell command (local_bash) or subagent (local_agent).
type TaskBrief struct {
	TaskID      string
	TaskType    string
	Description string
}

// BackgroundTasks returns the background tasks of id's live process, as
// Claude Code last reported them (background_tasks_changed). Empty when the
// session has no live process: its tasks ended with it.
func (e *Engine) BackgroundTasks(id string) []TaskBrief {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]TaskBrief(nil), e.live[id]...)
}
