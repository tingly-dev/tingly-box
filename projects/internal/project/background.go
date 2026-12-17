package project

import (
	"fmt"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// A worker whose turn ends while its process still runs background tasks (a
// reviewer subagent, a test run) has not finished: Claude starts another turn
// when they end, and that turn's text is the result. Its report waits for
// that turn; the thread card shows it as working in between.

// Defaults for Threads.HoldGrace and Threads.HoldMax.
const (
	DefaultHoldGrace = 15 * time.Second
	DefaultHoldMax   = 10 * time.Minute
)

// RunningTasks is how many background tasks the thread's process runs now.
func (m *Threads) RunningTasks(threadID string) int {
	if m.backgroundCount != nil {
		return m.backgroundCount(threadID)
	}
	return len(m.engine.BackgroundTasks(m.sessionOf(threadID)))
}

func (m *Threads) hasBackground(threadID string) bool { return m.RunningTasks(threadID) > 0 }

// republish tells open pages about a thread whose stored row did not change
// (its running-task count is read live), without touching updated_at.
func (m *Threads) republish(threadID string) {
	l := m.rowLock(threadID)
	l.Lock()
	defer l.Unlock()
	if t, err := m.store.GetThread(threadID); err == nil {
		m.publish(t)
	}
}

// AnnotateOne is Annotate for a single thread.
func (m *Threads) AnnotateOne(t *db.Thread) {
	t.Insertable, t.RunningTasks, t.BackgroundTasks = m.live(t)
	t.Queue = m.queueOf(t)
	t.WaitKind = m.waitKind(t)
}

// live reads t's live facts, whether a message sent now would join its
// running turn and which background tasks its process runs (and how many),
// from one read of its session's state. It reads the live session only: no
// store lookup.
func (m *Threads) live(t *db.Thread) (insertable bool, count int, tasks []db.LiveTask) {
	if t.Agent == db.AgentLLM {
		insertable = m.coordinatorInsertable != nil && m.coordinatorInsertable(t)
		var live []engine.TaskBrief
		if m.engine != nil {
			live = m.engine.BackgroundTasks(t.SessionID)
		}
		if m.backgroundList != nil {
			live = m.backgroundList(t.ID)
		}
		count = len(live)
		if m.backgroundCount != nil {
			count = m.backgroundCount(t.ID)
		}
		return insertable, count, liveTasks(live)
	}
	m.mu.Lock()
	sid, ok := m.sessionOfThread[t.ID]
	m.mu.Unlock()
	if !ok {
		sid = t.SessionID
	}
	var st engine.State
	if m.engine != nil && sid != "" {
		st = m.engine.State(sid)
	}
	list := st.Tasks
	if m.backgroundList != nil {
		list = m.backgroundList(t.ID)
	}
	count = len(list)
	if m.backgroundCount != nil {
		count = m.backgroundCount(t.ID)
	}
	return st.Injectable, count, liveTasks(list)
}

// liveTasks is the engine's task list as a thread carries it; nil when empty.
func liveTasks(in []engine.TaskBrief) []db.LiveTask {
	if len(in) == 0 {
		return nil
	}
	out := make([]db.LiveTask, len(in))
	for i, t := range in {
		out[i] = db.LiveTask{TaskID: t.TaskID, TaskType: t.TaskType, Description: t.Description}
	}
	return out
}

// queueOf is where t's turn waits for a slot, or nil. A folder thread waits in
// the shared folder limiter (key "").
func (m *Threads) queueOf(t *db.Thread) *db.ThreadQueue {
	if !t.Queued {
		return nil
	}
	m.mu.Lock()
	l := m.slots[t.ProjectID]
	if l == nil {
		l = m.slots[""]
	}
	m.mu.Unlock()
	if l == nil {
		return nil
	}
	if at, ok := l.place(t.ID); ok {
		return &at
	}
	return nil
}

// Annotate fills in each thread's RunningTasks and Insertable from the live
// processes.
// Everything that sends threads out (the API, events, the coordinator's
// view) goes through it, so a count means the same everywhere.
func (m *Threads) Annotate(ts []db.Thread) {
	for i := range ts {
		ts[i].Insertable, ts[i].RunningTasks, ts[i].BackgroundTasks = m.live(&ts[i])
		ts[i].Queue = m.queueOf(&ts[i])
		ts[i].WaitKind = m.waitKind(&ts[i])
	}
}

// waitKind is what a waiting thread waits for, from its pending requests: an
// approval (permissions) or a question. Empty when it is not waiting, waits
// for something else (a failed start, say), or its asks are not in hand yet —
// a reader then treats it as a question, the quieter of the two. With several
// requests pending, the oldest decides, as it is the one that stopped the
// thread first.
func (m *Threads) waitKind(t *db.Thread) string {
	if t.Status != db.ThreadWaiting || m.engine == nil {
		return ""
	}
	p := m.prompter(t.ID)
	p.mu.Lock()
	defer p.mu.Unlock()
	var oldest *askState
	for _, st := range p.asks {
		if st == nil || st.event == nil {
			continue
		}
		if oldest == nil || st.opened.CreatedAt.Before(oldest.opened.CreatedAt) {
			oldest = st
		}
	}
	if oldest == nil {
		return ""
	}
	switch oldest.kind {
	case db.EvApproval:
		return db.WaitApproval
	case db.EvAsk:
		return db.WaitAsk
	}
	return ""
}

func (m *Threads) holdGrace() time.Duration {
	if m.HoldGrace > 0 {
		return m.HoldGrace
	}
	return DefaultHoldGrace
}

func (m *Threads) holdMax() time.Duration {
	if m.HoldMax > 0 {
		return m.HoldMax
	}
	return DefaultHoldMax
}

// heldReport is a worker's finished report waiting for its background tasks,
// with the timer that releases it.
type heldReport struct {
	report Report
	timer  *time.Timer
}

// hold keeps a worker's finished report until its background tasks end. The
// follow-up turn replaces it (settle drops it); otherwise it is released a
// moment after the last task ends, or after HoldMax if they never do.
func (m *Threads) hold(r Report) {
	m.mu.Lock()
	m.held[r.Thread.ID] = &heldReport{report: r}
	m.mu.Unlock()
	if !m.hasBackground(r.Thread.ID) {
		// The tasks ended after settle looked and before the report was held;
		// their end event found nothing to release.
		m.releaseSoon(r.Thread.ID, m.holdGrace())
		return
	}
	m.releaseWhenQuiet(r.Thread.ID)
}

// quietFor is how long the thread's process has shown no sign of life.
func (m *Threads) quietFor(threadID string, now time.Time) time.Duration {
	// No recorded activity (the engine restarted) is no sign of life.
	return now.Sub(m.stateOf(threadID).LastActivity)
}

// releaseWhenQuiet releases a held report once its process has been silent for
// HoldMax. HoldMax measures silence, not the time since the turn ended: while
// the tasks keep producing output or notifications the report keeps waiting.
func (m *Threads) releaseWhenQuiet(threadID string) {
	max := m.holdMax()
	m.mu.Lock()
	h := m.held[threadID]
	if h == nil {
		m.mu.Unlock()
		return
	}
	if h.timer != nil {
		h.timer.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(max, func() {
		if q := m.quietFor(threadID, time.Now()); q < max && m.hasBackground(threadID) {
			m.mu.Lock()
			if cur := m.held[threadID]; cur != nil && cur.timer == timer {
				cur.timer = time.AfterFunc(max-q, func() { m.releaseWhenQuiet(threadID) })
			}
			m.mu.Unlock()
			return
		}
		m.release(threadID)
	})
	h.timer = timer
	m.mu.Unlock()
}

// dropHeldReport forgets a thread's held report and its release timer, and
// returns the report it held (nil: none).
func (m *Threads) dropHeldReport(threadID string) *Report {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.held[threadID]
	if h == nil {
		return nil
	}
	if h.timer != nil {
		h.timer.Stop()
	}
	delete(m.held, threadID)
	return &h.report
}

// releaseSoon releases a held report after d, if nothing replaced it by then.
// A held report has one timer: a later call replaces the earlier one, and a
// timer of an older report is stopped with it, so it never releases a newer one.
func (m *Threads) releaseSoon(threadID string, d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.held[threadID]
	if h == nil {
		return
	}
	if h.timer != nil {
		h.timer.Stop()
	}
	h.timer = time.AfterFunc(d, func() { m.release(threadID) })
}

// release sends a held report as the turn's report, unless a turn is running
// (its end settles the thread and drops the held one) or it is already gone.
func (m *Threads) release(threadID string) {
	lock := m.lifecycleLock(threadID)
	lock.Lock()
	defer lock.Unlock()
	m.mu.Lock()
	h := m.held[threadID]
	_, running := m.turns[threadID]
	if h == nil || running {
		m.mu.Unlock()
		return
	}
	delete(m.held, threadID)
	m.mu.Unlock()
	t, err := m.update(threadID, func(t *db.Thread) {
		// Released into silence is not finished: while tasks still run the
		// thread stays working and settles when they end (syncBackground).
		if t.Status == db.ThreadWorking && !m.hasBackground(threadID) {
			t.Status = db.RestingStatus(t)
		}
	})
	if err != nil || t == nil || t.Status == db.ThreadResolved || t.ArchivedAt != nil {
		return
	}
	r := h.report
	r.Thread = *t
	if m.OnReply != nil {
		m.OnReply(r)
	}
	_ = m.store.TouchProject(t.ProjectID)
	if m.OnReport != nil {
		m.OnReport(r)
	}
}

// tasksNote is the coordinator's marker for a thread that runs background tasks.
func tasksNote(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(" background_tasks=%d", n)
}

// A thread whose turn ended with background tasks still running keeps the
// turn's concurrency slot until they end: it is running work, and counting it
// keeps a project's running limit honest. A message to it runs under that slot
// (takeBackgroundSlot) instead of waiting for a second one. A slot held by
// tasks that stay silent for DefaultBackgroundSlotIdle is given back, though the
// thread still reads as working and its process is left alone: a dev server
// started in the background must not block the project forever.

// DefaultBackgroundSlotIdle is how long silent background tasks keep a slot.
const DefaultBackgroundSlotIdle = time.Hour

// keepOrReleaseSlot is what a turn's end does with its slot.
func (m *Threads) keepOrReleaseSlot(threadID string, slot *limiter) {
	if slot == nil {
		return
	}
	if !m.hasBackground(threadID) {
		slot.release()
		return
	}
	m.mu.Lock()
	if m.bgSlots == nil {
		m.bgSlots = map[string]*limiter{}
	}
	if old := m.bgSlots[threadID]; old != nil {
		defer old.release()
	}
	m.bgSlots[threadID] = slot
	m.mu.Unlock()
	// The tasks may have ended after the check above and before the slot was
	// parked, with their end event finding nothing to free.
	if !m.hasBackground(threadID) {
		m.freeBackgroundSlot(threadID)
	}
}

// takeBackgroundSlot hands a thread's background slot to a turn about to
// start, if it has one.
func (m *Threads) takeBackgroundSlot(threadID string, want *limiter) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.bgSlots[threadID]
	if l == nil {
		return false
	}
	delete(m.bgSlots, threadID)
	if l != want {
		defer l.release() // the project changed: take a slot in the new one
		return false
	}
	return true
}

// freeBackgroundSlot gives back a thread's background slot, unless a turn of
// its process is in flight (that turn's end decides again).
func (m *Threads) freeBackgroundSlot(threadID string) {
	if m.stateOf(threadID).Busy {
		return
	}
	m.mu.Lock()
	l := m.bgSlots[threadID]
	delete(m.bgSlots, threadID)
	m.mu.Unlock()
	if l != nil {
		l.release()
	}
}

// freeSilentBackgroundSlots gives back the slots of threads whose tasks have
// shown no activity for DefaultBackgroundSlotIdle.
func (m *Threads) freeSilentBackgroundSlots(now time.Time) {
	m.mu.Lock()
	ids := make([]string, 0, len(m.bgSlots))
	for id := range m.bgSlots {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		// Tasks gone without an end event reaching us (the thread was deleted,
		// its process died) also give the slot back.
		if !m.hasBackground(id) || m.quietFor(id, now) >= m.backgroundSlotIdle() {
			m.freeBackgroundSlot(id)
		}
	}
}

func (m *Threads) backgroundSlotIdle() time.Duration {
	if m.BackgroundSlotIdle > 0 {
		return m.BackgroundSlotIdle
	}
	return DefaultBackgroundSlotIdle
}

func (m *Threads) freeBackgroundSlotIfIdle(threadID string) {
	if !m.hasBackground(threadID) {
		m.freeBackgroundSlot(threadID)
	}
}
