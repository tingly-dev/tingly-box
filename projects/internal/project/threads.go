package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

// Errors returned to callers (mapped to HTTP statuses by the module).
var (
	ErrPaused         = errors.New("the project is paused; resume it first")
	ErrArchived       = errors.New("the project is archived; unarchive it first")
	ErrThreadArchived = errors.New("the session is archived; restore it first")
	ErrResolved       = errors.New("the thread is resolved; reopen it first")
	ErrNoPrompt       = errors.New("no pending request with that id")
	// ErrNotProject is for starting a worker in a project that is a folder.
	ErrNotProject = errors.New("only a project's main thread starts threads in it")
	// ErrNoOwnBranch is for choosing a base or branch where the thread gets none.
	ErrNoOwnBranch = errors.New("base and branch need a repository and its own worktree: the thread uses no directory, or its directory is shared by every thread (a plain directory, or a Git one set to share)")
	// ErrMainThread is for running a main thread as an agent session.
	ErrMainThread = errors.New("a main thread is the project conversation; send to it through the coordinator")
	// ErrEmptyTitle is for renaming a thread to nothing.
	ErrEmptyTitle = errors.New("the title is empty")
	// ErrNoFailedTurn is for retrying a thread whose latest turn did not fail.
	ErrNoFailedTurn = errors.New("the thread has no failed turn to retry")
)

// MaxRunningThreadsLimit is the largest limit a project can set. There is
// no unlimited setting.
const MaxRunningThreadsLimit = 100

// RunningLimit is how many turns may run at once under p. A folder has no
// setting of its own: all folders share MaxRunningSessions. A project without
// a valid setting gets the default, never "no limit".
func RunningLimit(p *db.Project) int {
	if p.Type == db.ProjectFolder {
		return MaxRunningSessions
	}
	if p.MaxRunningThreads < 1 {
		return db.DefaultMaxRunningThreads
	}
	return p.MaxRunningThreads
}

// ValidMaxRunningThreads reports whether n is a value a project can be set to.
func ValidMaxRunningThreads(n int) bool { return n >= 1 && n <= MaxRunningThreadsLimit }

// MaxRunningSessions caps concurrently running folder threads, which share
// one limit across all folders. It matches the resident process pool.
const MaxRunningSessions = 10

// Default permission mode threads run in: edits are accepted, anything else
// that needs approval waits on the user in the thread.
const DefaultPermissionMode = db.DefaultThreadPermissionMode

// ThreadEnv supplies what threads need from the global settings: the
// environment pointing Claude Code at the configured gateway, and the model
// to use when the project sets none.
type ThreadEnv interface {
	ThreadEnv(ctx context.Context) (env []string, defaultModel string)
}

// Report is what a finished turn tells the coordinator.
type Report struct {
	Thread db.Thread
	// Kind is finished, needs_input, failed, stalled or notify.
	Kind string
	Text string
	// Cites are the user's messages the report says it answers, as the system
	// verified them.
	Cites []Cite
	// UserWords are what the user told the thread directly since its last
	// report, as the system copied it.
	UserWords []UserWord
	// Files are what the thread sent with send_file since its last report:
	// the conversation and its chats already have them.
	Files []SentFile
	// quoted is the quotes the turn was given, one list per message (Cites
	// is read from them); a follow-up turn that replaces a held report
	// reads the held turn's with its own.
	quoted [][]string
	// Events are the PR changes of a github report (Thread is the first one's).
	Events []prEvent
}

// Report kinds.
const (
	ReportFinished   = "finished"
	ReportNeedsInput = "needs_input"
	ReportFailed     = "failed"
)

// Threads runs and tracks every project's threads. Each thread is one
// Claude Code session, driven by agentboot's session engine; this type adds
// what makes it a thread: its queue, the per-project limit, approvals in the
// thread view, and the report to the coordinator after each turn.
type Threads struct {
	// Order read-modify-publish operations against a bulk launch reset.
	launchMu sync.RWMutex

	// remoteDiff lets a PR's diff be read from GitHub when its branches are not in
	// the checkout. Off: that read costs requests and a token, so for now such a PR
	// says so and links to GitHub (see "A PR's diff" in github-tools.md).
	remoteDiff bool

	// links opens a thread's merge request; it is read when needed because the
	// service may swap its GitHub.
	links  func() *Links
	store  *db.Store
	layout Layout
	hub    *Hub
	// next holds each thread's suggested next prompt (next_prompt.go).
	nextPrompt *nextPrompts
	engine     *engine.Engine
	env        ThreadEnv
	// OnReport is called after each turn that was not stopped by the user.
	OnReport func(Report)
	// OnSlotFree is called with a project's id when one of its running slots
	// frees with nobody waiting (auto-start fills it). It must not block.
	OnSlotFree func(projectID string)
	// OnReply is called after each turn that was not stopped by the user, for
	// every kind of thread (a folder thread included), with the turn's final
	// text or error. The chats bound to that thread hear it. It must not block.
	OnReply func(Report)
	// OnWait is called when a thread stops to ask the user for an approval
	// or an answer, with the request's transcript event. It must not block.
	OnWait func(t db.Thread, request db.ThreadEvent)
	// OnSettled is called when such a request is answered (by the user or
	// its suggestion) or given up, with the event as it ends. It must not
	// block.
	OnSettled func(t db.Thread, request db.ThreadEvent)
	// OnStep is called with each text and tool call of a thread's own turn
	// (not a subagent's), as it is recorded. It must not block.
	OnStep func(t db.Thread, e db.ThreadEvent)
	// SessionToolsConfig provides the MCP configuration scoped to the current thread.
	SessionToolsConfig func(threadID string) (string, error)
	// RevokeTools ends the thread's tool access once its session is closed
	// (resolve, archive, pause); the next turn gets a fresh one.
	RevokeTools func(threadID string)

	// StallAfter is how long a running thread may show no activity before
	// the coordinator is told; zero means DefaultStallAfter.
	StallAfter time.Duration
	// HoldGrace is how long a held report waits for the follow-up turn Claude
	// starts when a background task ends; zero means DefaultHoldGrace.
	HoldGrace time.Duration
	// HoldMax is the longest a report is held for background tasks that never
	// end; zero means DefaultHoldMax.
	HoldMax time.Duration
	// BackgroundSlotIdle is how long background tasks with no activity keep
	// their thread's concurrency slot; zero means DefaultBackgroundSlotIdle.
	BackgroundSlotIdle time.Duration
	// backgroundList replaces the engine's list of a thread's running
	// background tasks; tests only.
	backgroundList func(threadID string) []engine.TaskBrief
	// coordinatorInsertable says whether a main thread's coordinator would
	// take a message into its running turn; the service sets it.
	coordinatorInsertable func(main *db.Thread) bool

	mu         sync.Mutex
	startMu    sync.Mutex      // serializes a launch with the restart reservation
	restarting map[string]bool // protected by mu
	// configRefreshMu serialises configuration refreshes (a config change, a
	// thread's own picker): each pass rewrites the settings files and drives
	// resident processes, so two passes must not interleave.
	configRefreshMu sync.Mutex
	// closing is set by Shutdown: what waits behind a turn stays queued (and
	// saved) for the next start instead of starting a turn now.
	closing bool
	// queueMu orders the writes of thread queues to the store (queue.go);
	// saved holds the threads whose saved queue is not empty (protected by mu).
	queueMu sync.Mutex
	saved   map[string]bool
	// coord is the coordinator's role in this loop (worker_role.go): a
	// project's main thread is a Worker like any thread, its turns run in the
	// coordinator's sessions. Nil without NewService.
	coord *coordinatorSessions
	// claimMu serialises taking a coordinator's next input from the ledger
	// with the actions that change its waiting inputs (a forced insert, a
	// clear, a sync with the ledger), so an input cannot run twice.
	claimMu sync.Mutex
	// workers caches each thread's role (a thread's role never changes).
	workers sync.Map
	// stalled holds the running threads already reported as quiet.
	stalled map[string]bool
	// held holds the finished report of a worker whose turn ended while it
	// still had background tasks (background.go).
	held map[string]*heldReport
	// folders caches which projects are folders (a project's type never changes).
	folders map[string]bool
	active  map[string]*activeThread
	turns   map[string]*turnTally
	prompts map[string]*threadPrompter
	// The engine knows a thread by its Claude Code session id.
	sessionOfThread map[string]string
	threadOfSession map[string]string
	slots           map[string]*limiter
	// bgSlots holds the slot of each thread whose turn ended with background
	// tasks still running (background.go).
	bgSlots   map[string]*limiter
	threads   map[string]*sync.Mutex // serializes writes to one thread row
	lifecycle map[string]*sync.Mutex // serializes message admission and session rotation
	importing sync.Mutex             // one session import at a time: the once-per-project check and the thread it makes
	// allowed holds what the user allowed for the rest of a thread (allowKey).
	allowed map[string]map[string]bool
	// cards holds each thread's compaction card while one is running, so its
	// outcome updates it in place.
	cards map[string]*db.ThreadEvent
	// unread holds the messages inserted into a running turn that Claude has
	// not taken up yet (message_order.go).
	unread unreadInserts
}

// activeThread is a thread with a message in flight: waiting for a slot,
// or in a turn it started.
type activeThread struct {
	// cancelCurrent: the message of the turn in flight (or about to start)
	// was stopped. Its turn ends; what waits behind it still runs.
	cancelCurrent bool
	cancel        context.CancelFunc // gives up waiting for a slot
	// admitted is closed once the turn being begun holds a slot or waits for
	// one (or gave up first), so a caller can tell which (Admission).
	admitted chan struct{}
	current  *queued  // the message of the turn in flight
	slot     *limiter // held while current runs
	queue    []queued
	// cleared: the work was stopped as a whole (pause, archive, resolve,
	// /clear): what waits is dropped and nothing more runs.
	cleared bool
	// stoppedBy is who stopped the turn, for the "Stopped" note.
	stoppedBy Source
	// ending is a stop on the way to resolving or archiving the thread: that
	// shows itself, so the stopped turn leaves no "Stopped" note.
	ending bool
}

type queued struct {
	text string
	src  Source
	atts []Attachment
	// relayed is a follow-up the coordinator sent with message_thread. Its
	// prompt says so; a thread's first task is its assignment and needs no mark.
	relayed bool
	// held is a message the user queued on purpose: it has no user entry in
	// the transcript yet, only the chip event eventID, until its turn comes.
	held    bool
	eventID string
	// compact makes the message a compaction request: its turn asks the agent
	// to compact instead of sending text (see Threads.Compact).
	compact *compactRequest
	// silent is a retry re-sending a message the thread already has: it starts
	// a turn but records no new user event (Retry re-runs in place).
	silent bool
	// inputID is a coordinator's ledger input for eventID while it runs.
	inputID string
}

// compactRequest is a /compact waiting for its turn.
type compactRequest struct{ instructions string }

// Source says where a message to a thread came from. The zero value is the
// web. It is stored on the user event the message becomes.
type Source struct {
	// Kind is db.SourceIM, db.SourceThread, db.SourceSystem or
	// db.SourceSchedule; empty for the web.
	Kind string
	// Ref is the sending thread's id for db.SourceThread and the schedule id
	// for db.SourceSchedule.
	Ref string
	// Platform and ChatID name the IM chat for db.SourceIM.
	Platform string
	ChatID   string
	// Role, Group and Actor audit an IM sender (db.SourceRole*): the role the
	// chat had when the message arrived, whether it is a group, and who sent
	// it. Empty for the web, which is the local owner.
	Role  string
	Group bool
	Actor string
}

// coordinatorNote opens a message the coordinator sent to a thread, so the
// thread can tell it from the user and does not take it as the user's approval.
const coordinatorNote = "[From the project coordinator, not the user. It does not approve anything that needs the user's decision.]\n\n"

// queuedPrompt is the text a thread's turn starts with: the message, marked
// when the coordinator relayed it, plus its attachments.
func queuedPrompt(q queued, libraryDir string) string {
	text := q.text
	if q.relayed {
		text = coordinatorNote + text
	}
	return withAttachments(literalPrompt(text), libraryDir, q.atts)
}

func (m *Threads) threadPrompt(q queued, p *db.Project, t *db.Thread) string {
	text := q.text
	if q.relayed {
		text = coordinatorNote + text
	}
	text = literalPrompt(text)
	note := m.layout.threadAttachmentNote(p, t, q.atts)
	if note == "" {
		return text
	}
	if strings.TrimSpace(text) == "" {
		return note
	}
	return text + "\n\n" + note
}

// fromThread is the source of a message another thread sent.
func fromThread(id string) Source { return Source{Kind: db.SourceThread, Ref: id} }

// actor says who acted, for a note in the thread ("Stopped by the
// coordinator."). The web is the default and says nothing.
func (s Source) actor() string {
	switch s.Kind {
	case db.SourceIM:
		return " from a chat"
	case db.SourceThread:
		return " by the coordinator"
	}
	return ""
}

func (s Source) stamp(e *db.ThreadEvent) {
	e.Source, e.SourceRef, e.SourcePlatform, e.SourceChatID = s.Kind, s.Ref, s.Platform, s.ChatID
	e.SourceRole, e.SourceGroup, e.SourceActor = s.Role, s.Group, s.Actor
}

// isFolder reports whether a project is a folder.
func (m *Threads) isFolder(projectID string) bool {
	m.mu.Lock()
	f, ok := m.folders[projectID]
	m.mu.Unlock()
	if ok {
		return f
	}
	p, err := m.store.GetProject(projectID)
	if err != nil {
		return false
	}
	m.mu.Lock()
	m.folders[projectID] = p.Type == db.ProjectFolder
	m.mu.Unlock()
	return p.Type == db.ProjectFolder
}

// turnTally is what a turn's transcript entries add up to, for its report.
type turnTally struct {
	text string // the main conversation's last text
	// reply is the event that recorded text, rewritten at turn end when
	// a CITES line is taken out.
	reply *db.ThreadEvent
	// quoted is the ids of the user's messages the system quoted to the
	// turn, one list per message that brought some, in order.
	quoted      [][]string
	usage       db.Usage
	model       string
	launchModel string
	// compact marks a turn that compacts the conversation: it reports to
	// the chats that hear the thread, not to the coordinator.
	compact bool
	// granted is the Bash calls of the turn that run a command the user
	// granted, by tool use id, until their results come.
	granted map[string]db.ThreadGrant
	// calledGrants is the ids of the grants a call of the turn ran.
	calledGrants map[string]bool
}

// addUsage folds a "usage" entry in; main is false for a subagent's.
func (t *turnTally) addUsage(u engine.TurnUsage, main bool) {
	t.usage.Input += u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens
	t.usage.Output += u.OutputTokens
	t.usage.CacheRead += u.CacheReadTokens
	t.usage.CacheWrite += u.CacheWriteTokens
	if main {
		if u.Model != "" {
			t.model = u.Model
		}
		t.usage.ContextTokens, t.usage.ContextWindow, t.usage.DurationMS = u.ContextTokens, u.ContextWindow, u.DurationMS
	}
}

// record adds the turn's usage to t and, when the turn reported one, the
// model that answered: a turn stopped before it reported keeps the last
// known model. Every Worker records a turn this way.
func (tally *turnTally) record(t *db.Thread, at time.Time) {
	t.AddUsage(tally.usage, at)
	if tally.model != "" {
		t.ReportedModel = tally.model
	}
}

// NewThreads builds the thread manager.
func NewThreads(store *db.Store, layout Layout, hub *Hub, agents Agents, env ThreadEnv) *Threads {
	m := &Threads{
		store: store, layout: layout, hub: hub, env: env,
		restarting: map[string]bool{}, saved: map[string]bool{}, active: map[string]*activeThread{}, turns: map[string]*turnTally{}, prompts: map[string]*threadPrompter{},
		sessionOfThread: map[string]string{}, threadOfSession: map[string]string{},
		slots: map[string]*limiter{}, threads: map[string]*sync.Mutex{}, lifecycle: map[string]*sync.Mutex{},
		allowed: map[string]map[string]bool{}, folders: map[string]bool{}, held: map[string]*heldReport{}, cards: map[string]*db.ThreadEvent{},
		nextPrompt: newNextPrompts(hub),
	}
	m.engine = engine.New(engine.Config{
		Agent:     agents.Service,
		Pool:      agents.Pool,
		Store:     threadStore{m},
		Prompter:  func(sid string) agentboot.Prompter { return m.prompter(m.threadOf(sid)) },
		AskHost:   threadAsks{m},
		OnTurnEnd: func(sid string, end engine.TurnEnd) { m.turnEnded(m.threadOf(sid), end) },
		// A thread's process becoming resident is what makes its running turn
		// insertable; republish so an open page stops showing a stale "cannot
		// insert" without a reload.
		OnLive: func(sid string) { m.republish(m.threadOf(sid)) },
		PermissionMode: func(sid string) string {
			t, err := store.GetThread(m.threadOf(sid))
			if err != nil {
				return DefaultPermissionMode
			}
			if t.PermissionMode != "" {
				return t.PermissionMode
			}
			if p, err := store.GetProject(t.ProjectID); err == nil {
				return permissionMode(p)
			}
			return DefaultPermissionMode
		},
	})
	return m
}

// Shutdown stops every turn and closes every resident process.
func (m *Threads) Shutdown(ctx context.Context) {
	m.mu.Lock()
	m.closing = true
	m.mu.Unlock()
	m.engine.Shutdown(ctx)
}

// waitIdle waits until no thread has a turn in flight or queued, so nothing
// still writes its events, stats or files, or until ctx ends.
func (m *Threads) waitIdle(ctx context.Context) {
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		m.mu.Lock()
		idle := len(m.active) == 0
		m.mu.Unlock()
		if idle {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// sessionOf is the session id the engine knows threadID by.
func (m *Threads) sessionOf(threadID string) string {
	m.mu.Lock()
	sid, ok := m.sessionOfThread[threadID]
	m.mu.Unlock()
	if ok {
		return sid
	}
	t, err := m.store.GetThread(threadID)
	if err != nil {
		return ""
	}
	if t.SessionID == "" {
		// Not started yet: nothing to remember, and "" must not name a thread.
		return ""
	}
	m.mu.Lock()
	m.sessionOfThread[threadID], m.threadOfSession[t.SessionID] = t.SessionID, threadID
	m.mu.Unlock()
	return t.SessionID
}

// threadOf is the thread whose session the engine calls sid. Every session
// the engine runs was started through sessionOf, so it is known.
func (m *Threads) threadOf(sid string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.threadOfSession[sid]
}

func (m *Threads) prompter(threadID string) *threadPrompter {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.prompts[threadID]
	if !ok {
		p = newThreadPrompter(m, threadID)
		m.prompts[threadID] = p
	}
	return p
}

// threadPermissionMode is the mode a thread's turns run in: its own, else its
// project's (a row from before threads pinned their mode).
func threadPermissionMode(p *db.Project, t *db.Thread) string {
	if t.PermissionMode != "" {
		return t.PermissionMode
	}
	return permissionMode(p)
}

// queuedNote is what a thread waiting for a slot shows and the coordinator
// reads: why it has not started, where it stands, and that it starts by
// itself.
func queuedNote(p *db.Project, at Place) string {
	limit := at.Limit
	if limit <= 0 {
		limit = RunningLimit(p)
	}
	where := "in this project (its thread concurrency limit)"
	if p.Type == db.ProjectFolder {
		where = "across all folders (their shared limit)"
	}
	line := ""
	if at.Position > 0 {
		line = fmt.Sprintf(", position %d of %d in line", at.Position, at.Waiting)
	}
	return fmt.Sprintf("Queued: %d/%d threads running %s%s. It starts on its own when one finishes.", at.Running, limit, where, line)
}

// Admission waits up to wait for threadID's turn to get a slot or join the
// line for one, then reports whether it waits and where. A thread with no turn
// being begun reports false at once.
func (m *Threads) Admission(p *db.Project, threadID string, wait time.Duration) (Place, bool) {
	m.mu.Lock()
	var admitted chan struct{}
	if a := m.active[threadID]; a != nil {
		admitted = a.admitted
	}
	m.mu.Unlock()
	if admitted != nil {
		select {
		case <-admitted:
		case <-time.After(wait):
		}
	}
	return m.slot(p).place(threadID)
}

// FreeSlots is how many of p's threads could start a turn now without
// waiting for its running limit.
func (m *Threads) FreeSlots(p *db.Project) int {
	return m.slot(p).free()
}

// QueuePlace reports where threadID waits for a slot under p, if it does.
func (m *Threads) QueuePlace(p *db.Project, threadID string) (Place, bool) {
	return m.slot(p).place(threadID)
}

// pinThreadDefaults copies the project's current thread defaults onto t, so
// the thread keeps them when the project's change.
func pinThreadDefaults(p *db.Project, t *db.Thread) {
	profile := p.ThreadProfile
	t.ProfileOverride = &profile
	t.ModelOverride = p.ThreadModel
	t.EffortOverride = p.ThreadEffort
	t.PermissionMode = permissionMode(p)
	if p.ThreadAutoAnswer != "" {
		t.AutoAnswer = p.ThreadAutoAnswer
	}
}

func permissionMode(p *db.Project) string {
	if p.ThreadPermissionMode != "" {
		return p.ThreadPermissionMode
	}
	return DefaultPermissionMode
}

// slot is the running-turn limiter of p's project, or of all folder threads
// together (key ""). An existing limiter keeps whatever limit it has: only
// ApplyLimit, called with the project as it was just saved, changes that.
// Resolving it here from a project row must not change the limit, because the
// row a turn begins with can be older than a save that landed while the turn
// started: applying it would undo the save's raise after its wake-up, and the
// turn would then wait on the old number.
func (m *Threads) slot(p *db.Project) *limiter {
	key := slotKey(p)
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.slots[key]
	if !ok {
		l = m.newSlot(key, RunningLimit(p))
		m.slots[key] = l
	}
	return l
}

// newSlot is the limiter of slot key; a project's tells OnSlotFree when a
// slot frees.
func (m *Threads) newSlot(key string, limit int) *limiter {
	l := newLimiter(limit)
	if key != "" {
		l.onFree = func() {
			if f := m.OnSlotFree; f != nil {
				f(key)
			}
		}
	}
	return l
}

func slotKey(p *db.Project) string {
	if p.Type == db.ProjectFolder {
		return ""
	}
	return p.ID
}

// ApplyLimit makes a project's running limit take effect now: raising it
// starts waiting turns, lowering it leaves running turns alone. It is the
// only writer of an existing limiter's limit.
func (m *Threads) ApplyLimit(p *db.Project) {
	key := slotKey(p)
	limit := RunningLimit(p)
	m.mu.Lock()
	l, ok := m.slots[key]
	if !ok {
		m.slots[key] = m.newSlot(key, limit)
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()
	l.setLimit(limit)
}

// setQueued marks whether t's next turn waits for a slot.
func (m *Threads) setQueued(threadID string, queued bool) {
	_, _ = m.update(threadID, func(t *db.Thread) { t.Queued = queued })
}

func (m *Threads) lifecycleLock(threadID string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lifecycle[threadID] == nil {
		m.lifecycle[threadID] = &sync.Mutex{}
	}
	return m.lifecycle[threadID]
}

func (m *Threads) rowLock(threadID string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.threads[threadID]
	if !ok {
		l = &sync.Mutex{}
		m.threads[threadID] = l
	}
	return l
}

// publish tells open pages a thread changed, with its project's fresh counts.
func (m *Threads) publish(t *db.Thread) {
	m.AnnotateOne(t)
	ev := Event{Type: EventThread, ProjectID: t.ProjectID, Data: t}
	if c, err := m.store.ProjectThreadCounts(t.ProjectID); err == nil {
		ev.Threads = &c
	}
	m.hub.Publish(ev)
}

// update applies fn to the stored thread under its lock, saves and publishes.
func (m *Threads) update(threadID string, fn func(t *db.Thread)) (*db.Thread, error) {
	return m.updateWith(threadID, m.store.SaveThread, fn)
}

func (m *Threads) updateWith(threadID string, save func(*db.Thread) error, fn func(*db.Thread)) (*db.Thread, error) {
	l := m.rowLock(threadID)
	l.Lock()
	defer l.Unlock()
	m.launchMu.RLock()
	defer m.launchMu.RUnlock()
	t, err := m.store.GetThread(threadID)
	if err != nil {
		return nil, err
	}
	fn(t)
	if err := save(t); err != nil {
		return nil, err
	}
	m.publish(t)
	return t, nil
}

func (m *Threads) addEvent(t *db.Thread, e *db.ThreadEvent) {
	e.ThreadID = t.ID
	if err := m.store.AddThreadEvent(e); err != nil {
		logrus.WithError(err).Warn("save thread event")
		return
	}
	m.hub.Publish(Event{Type: EventThreadEvent, ProjectID: t.ProjectID, Data: e})
}

// addEventAs is addEvent for an event that already has its id (NewEventID).
func (m *Threads) addEventAs(t *db.Thread, e *db.ThreadEvent) {
	e.ThreadID = t.ID
	if err := m.store.AddThreadEventAs(e); err != nil {
		logrus.WithError(err).Warn("save thread event")
		return
	}
	m.hub.Publish(Event{Type: EventThreadEvent, ProjectID: t.ProjectID, Data: e})
}

func jsonString(v any) string {
	if v == nil {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

// StartSpec describes a new thread.
type StartSpec struct {
	Title string
	Task  string
	// Repo is the path of one of the project's repos; empty picks the first,
	// "none" works without a repository.
	Repo string
	// Base is the local branch the thread's branch starts from; empty uses
	// the repository's base branch. Branch names the new branch; empty
	// generates one. Both need a worktree.
	Base, Branch string
	Origin       string
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(s string) string {
	s = strings.Trim(slugRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 32 {
		s = strings.Trim(s[:32], "-")
	}
	if s == "" {
		s = "thread"
	}
	return s
}

// Start creates a thread, prepares its workspace and runs its first turn.
func (m *Threads) Start(ctx context.Context, p *db.Project, spec StartSpec) (*db.Thread, error) {
	if p.Type != db.ProjectProject || p.MainThreadID == "" {
		return nil, ErrNotProject
	}
	if p.ArchivedAt != nil {
		return nil, ErrArchived
	}
	if p.Paused {
		return nil, ErrPaused
	}
	title := strings.TrimSpace(spec.Title)
	if title == "" {
		title = firstLine(spec.Task, 60)
	}
	t := &db.Thread{
		ProjectID: p.ID,
		ParentID:  p.MainThreadID,
		Agent:     db.AgentClaudeCode,
		Title:     title,
		Task:      strings.TrimSpace(spec.Task),
		Status:    db.ThreadWorking,
		Origin:    spec.Origin,
		SessionID: uuid.NewString(),
	}
	pinThreadDefaults(p, t)
	repo, err := pickRepo(p, spec.Repo)
	if err != nil {
		return nil, err
	}
	var workspace string
	if repo != nil {
		// A thread runs in the directory the user selected. Its identity is that
		// directory's resolved path, not its Git state: see checkWorkspace.
		if workspace, err = checkWorkspace(ctx, p.EffectiveRepo(*repo)); err != nil {
			return nil, err
		}
	}
	base, branch, err := chooseBranch(ctx, p, repo, spec)
	if err != nil {
		return nil, err
	}
	if err := m.store.CreateThread(t); err != nil {
		return nil, err
	}
	t.Cwd = m.layout.ThreadDir(p.ID, t.ID)
	var note string
	if repo != nil {
		t.RepoPath, t.BaseBranch = repo.Path, repo.BaseBranch
		if base != "" {
			t.BaseBranch = base
		}
		if p.EffectiveRepo(*repo).WorkspaceMode == db.WorkspaceShared {
			t.Cwd = workspace
		} else {
			t.Branch = branch
			if note, err = addThreadWorktree(ctx, repo.Path, title, t.BaseBranch, t); err != nil {
				t.Status, t.WaitReason = db.ThreadWaiting, "Could not create the worktree: "+err.Error()
				_ = m.store.SaveThread(t)
				m.publish(t)
				return t, nil
			}
		}
	} else if err := os.MkdirAll(t.Cwd, 0o755); err != nil {
		return nil, err
	}
	if err := m.writeSettings(p, t); err != nil {
		return nil, err
	}
	if err := m.store.SaveThread(t); err != nil {
		return nil, err
	}
	m.publish(t)
	if note != "" {
		m.addEvent(t, &db.ThreadEvent{Kind: db.EvSystem, Content: note})
	}
	src := fromThread(p.MainThreadID)
	if spec.Origin == "user" {
		src = Source{}
	}
	m.enqueue(t.ID, queued{text: t.Task, src: src})
	return t, nil
}

// addThreadWorktree gives t its own worktree of repo on a new branch started
// from from: t.Branch, or tp/<title>-<id> when empty. It goes in the
// repository's own .claude/worktrees; if that cannot be used (read-only
// repository, ...) it falls back to t.Cwd, the data directory where threads
// used to live, and returns a note saying so. t.Cwd and t.Branch are set to
// what was made; on an error no worktree was made.
func addThreadWorktree(ctx context.Context, repo, title, from string, t *db.Thread) (note string, err error) {
	if t.Branch == "" {
		t.Branch = fmt.Sprintf("tp/%s-%s", slugify(title), t.ID[:6])
	}
	inRepo := RepoWorktreeDir(repo, slugify(title), t.ID)
	err = excludeWorktrees(ctx, repo)
	if err == nil {
		err = AddWorktree(ctx, repo, inRepo, t.Branch, from)
	}
	if err == nil {
		t.Cwd = inRepo
		return "", nil
	}
	note = fmt.Sprintf("Could not create the worktree in %s (%v); using %s instead.", filepath.Join(repo, ".claude", "worktrees"), err, t.Cwd)
	// A failed git worktree add can leave its branch behind. Use a fresh
	// name rather than deleting a branch we may not own.
	t.Branch += "-fallback-" + t.ID[6:12]
	if err := AddWorktree(ctx, repo, t.Cwd, t.Branch, from); err != nil {
		return "", err
	}
	return note, nil
}

// chooseBranch checks the base and branch name a caller asked for, before
// anything is created. Both empty means the defaults.
func chooseBranch(ctx context.Context, p *db.Project, repo *db.Repo, spec StartSpec) (base, branch string, err error) {
	base, branch = strings.TrimSpace(spec.Base), strings.TrimSpace(spec.Branch)
	if base == "" && branch == "" {
		return "", "", nil
	}
	if repo == nil || p.EffectiveRepo(*repo).WorkspaceMode == db.WorkspaceShared {
		return "", "", ErrNoOwnBranch
	}
	if base != "" && !BranchExists(ctx, repo.Path, base) {
		return "", "", fmt.Errorf("base %q is not a local branch of %s", base, repo.Path)
	}
	if branch != "" {
		if err := checkNewBranch(ctx, repo.Path, branch); err != nil {
			return "", "", err
		}
	}
	return base, branch, nil
}

// checkProposals refuses a proposed card Start would refuse later: the user
// cannot edit a card, so a bad base or a taken branch could never start. Two
// cards naming the same branch collide too, so the second is refused here.
func checkProposals(ctx context.Context, p *db.Project, threads []Suggestion) error {
	taken := map[string]bool{}
	for i, s := range threads {
		repo, err := pickRepo(p, s.Repo)
		if err != nil {
			return fmt.Errorf("thread %d: %w", i+1, err)
		}
		_, branch, err := chooseBranch(ctx, p, repo, StartSpec{Base: s.Base, Branch: s.Branch})
		if err != nil {
			return fmt.Errorf("thread %d: %w", i+1, err)
		}
		if branch != "" {
			key := repo.Path + "\x00" + branch
			if taken[key] {
				return fmt.Errorf("thread %d: branch %q is used by another proposed thread", i+1, branch)
			}
			taken[key] = true
		}
	}
	return nil
}

func pickRepo(p *db.Project, want string) (*db.Repo, error) {
	if want == "none" || len(p.Repos) == 0 {
		return nil, nil
	}
	if want == "" {
		return p.PrimaryRepo(), nil
	}
	clean := filepath.Clean(want)
	var match *db.Repo
	for i := range p.Repos {
		r := &p.Repos[i]
		if filepath.Clean(r.Path) == clean {
			return r, nil
		}
		if filepath.Base(r.Path) == want {
			if match != nil {
				return nil, fmt.Errorf("directory name %q is ambiguous; use its full path", want)
			}
			match = r
		}
	}
	if match != nil {
		return match, nil
	}
	return nil, fmt.Errorf("directory %q is not part of this project", want)
}

// writeSettings gives the thread's session access to the project's library,
// memory and other repositories, in the config file its agent reads.
func (m *Threads) writeSettings(p *db.Project, t *db.Thread) error {
	out, err := m.engine.RenderSessionConfig(m.threadConfig(p, t, ""))
	if err != nil {
		return err
	}
	path := m.layout.SettingsFile(p.ID, t.ID)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return writeFileIfChanged(path, out, 0o644)
}

// writeFileIfChanged replaces path with data only when its content differs,
// through a rename, so a reader never sees it half written. The resident
// process reads the file only when it starts; permission rules that changed
// reach it as a control request instead (agentboot/engine applyLive), and
// never restart it.
func writeFileIfChanged(path string, data []byte, perm os.FileMode) error {
	if old, err := os.ReadFile(path); err == nil && string(old) == string(data) {
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), perm)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// threadConfig is what every project thread is granted, on top of base (a
// profile's settings, "" for none): the library (the shared upload directory,
// writable in any permission mode), the memory, the project's other
// repositories, auto mode's git rules, the Projects tools, the closed native
// channel and what the user granted on a permission card. autoMemoryDirectory
// points the agent's own memory at the project's, so a project has one memory
// whatever each thread's cwd is.
func (m *Threads) threadConfig(p *db.Project, t *db.Thread, base string) agentboot.SessionConfig {
	library := m.layout.LibraryDir(p.ID)
	dirs := append([]string{library, m.layout.MemoryDir(p.ID)}, otherRepoDirs(p, t)...)
	allow, ask := autoGitRules(p, t)
	return agentboot.SessionConfig{
		Base:        base,
		MemoryDir:   m.layout.MemoryDir(p.ID),
		Directories: dirs,
		Shared:      []agentboot.SharedDir{librarySharedDir(library)},
		Allow:       allow,
		Ask:         ask,
		Isolated:    true,
		HostTools:   []string{builtinToolsServer},
		Granted:     liveGrants(t, time.Now()),
	}
}

// otherRepoDirs are the project's directories other than the one thread t
// works in.
func otherRepoDirs(p *db.Project, t *db.Thread) []string {
	var dirs []string
	for _, r := range p.Repos {
		if r.Path != t.RepoPath {
			dirs = append(dirs, r.Path)
		}
	}
	return dirs
}

// Send gives a Claude Code thread a message; src says who sent it. A busy
// thread runs it after its current turn. A main thread is not run here: its
// messages go through Service.Send to the coordinator.
func (m *Threads) Send(ctx context.Context, threadID, text string, src Source, atts []Attachment) (*db.Thread, error) {
	lock := m.lifecycleLock(threadID)
	lock.Lock()
	defer lock.Unlock()
	if _, err := m.sendable(threadID); err != nil {
		return nil, err
	}
	if err := m.enqueue(threadID, queued{text: text, src: src, atts: atts, relayed: src.Kind == db.SourceThread}); err != nil {
		return nil, err
	}
	return m.store.GetThread(threadID)
}

// SideQuestion asks a thread's conversation a /btw question. Service records the
// side pair separately. No turn is claimed: asking while a turn runs does not disturb
// it. If the thread's process is gone (idle-evicted or after a host restart)
// it is opened again for the question and left resident. A thread that has
// never run has no context to ask beside.
func (m *Threads) SideQuestion(ctx context.Context, threadID, question string) (SideAnswer, error) {
	question, err := checkBtwQuestion(question)
	if err != nil {
		return SideAnswer{}, err
	}
	t, err := m.sendable(threadID)
	if err != nil {
		return SideAnswer{}, err
	}
	sid := m.sessionOf(threadID)
	if sid == "" || t.ForkFrom != "" {
		// A fork before its first message has no session of its own yet.
		return SideAnswer{}, ErrBtwNoSession
	}
	p, err := m.store.GetProject(t.ProjectID)
	if err != nil {
		return SideAnswer{}, err
	}
	_, opts, err := m.turnLaunch(ctx, threadID, t, p, m.isFolder(p.ID))
	if err != nil {
		return SideAnswer{}, err
	}
	launch := func(context.Context) agentboot.ExecutionOptions { return opts }
	ans, err := m.engine.SideQuestion(ctx, sid, t.Cwd, question, t.Turns > 0, launch)
	switch {
	case errors.Is(err, agentboot.ErrNoProcess):
		return SideAnswer{}, ErrBtwNoSession
	case errors.Is(err, agentboot.ErrSideQuestionUnsupported), errors.Is(err, agentboot.ErrControlUnsupported):
		return SideAnswer{}, ErrBtwUnsupported
	case err != nil:
		return SideAnswer{}, err
	}
	return SideAnswer{Answer: ans.Response, Synthetic: ans.Synthetic}, nil
}

// sendable is the thread if a message may be sent to it now.
func (m *Threads) sendable(threadID string) (*db.Thread, error) {
	m.mu.Lock()
	restarting := m.restarting[threadID]
	m.mu.Unlock()
	if restarting {
		return nil, ErrRestarting
	}
	t, err := m.store.GetThread(threadID)
	if err != nil {
		return nil, err
	}
	if t.Agent == db.AgentLLM {
		return nil, ErrMainThread
	}
	p, err := m.store.GetProject(t.ProjectID)
	if err != nil {
		return nil, err
	}
	if p.ArchivedAt != nil {
		return nil, ErrArchived
	}
	if p.Paused {
		return nil, ErrPaused
	}
	if t.ArchivedAt != nil {
		return nil, ErrThreadArchived
	}
	if t.Status == db.ThreadResolved {
		return nil, ErrResolved
	}
	return t, nil
}

// enqueue records the message and starts a turn unless the thread is busy,
// in which case it runs after the current one.
func (m *Threads) enqueue(threadID string, q queued) error {
	m.startMu.Lock()
	defer m.startMu.Unlock()
	m.mu.Lock()
	restarting := m.restarting[threadID]
	m.mu.Unlock()
	if restarting {
		return ErrRestarting
	}
	t, err := m.store.GetThread(threadID)
	if err != nil {
		return err
	}
	if q.held && m.Running(threadID) {
		q.eventID = m.holdMessage(t, q)
	} else {
		q.held = false
		if !q.silent {
			ev := &db.ThreadEvent{Kind: db.EvUser, Content: q.text, Payload: AttachmentsPayload(q.atts)}
			q.src.stamp(ev)
			m.addEvent(t, ev)
			q.eventID = ev.ID
		}
	}
	followingUp := m.stateOf(threadID).Busy
	m.mu.Lock()
	if a, busy := m.active[threadID]; busy || followingUp {
		if !busy {
			// Claude is following up on a background task by itself; the
			// message goes after that turn.
			a = &activeThread{}
			m.active[threadID] = a
		}
		// A message sent after the work was cleared is new work, not part
		// of what was stopped: it runs once the stopped turn ends.
		a.cleared = false
		a.queue = append(a.queue, q)
		m.mu.Unlock()
		m.saveQueue(threadID)
		if !busy {
			// That turn may have ended since Busy said otherwise, with
			// nothing left to pick this message up.
			m.next(threadID)
		}
		return nil
	}
	a := &activeThread{current: &q, admitted: make(chan struct{})}
	m.active[threadID] = a
	m.mu.Unlock()
	// The turn ended while the message was being held: it goes now.
	m.releaseHeld(t, &q)
	go m.begin(threadID, a)
	return nil
}

var needsInputRe = regexp.MustCompile(`(?m)^\s*NEEDS_INPUT:\s*(.+)$`)

// turnLaunch builds one turn's launch options: env and settings (worker
// profile included), model, effort, permission mode and session tools.
// Shared by begin (a queued user message) and Retry (a failed turn). An
// error means the turn cannot launch (a worker profile is unavailable); the
// thread has already been marked failed and noted.
func (m *Threads) turnLaunch(ctx context.Context, threadID string, t *db.Thread, p *db.Project, folder bool) (model string, opts agentboot.ExecutionOptions, err error) {
	env, defModel, settings := m.launchEnv(ctx, t, folder)
	profile := threadProfile(p, t, folder)
	if !folder {
		if l, ok := m.env.(Launcher); ok && profile != "" {
			env, settings, err = l.LaunchEnv(ctx, profile)
			if err == nil {
				settings, err = m.workerSettings(p, t, settings)
			}
			if err != nil {
				m.addEvent(t, &db.ThreadEvent{Kind: db.EvSystem, Content: fmt.Sprintf("profile %s unavailable: %v", profile, err)})
				_, _ = m.update(t.ID, func(t *db.Thread) {
					t.Status, t.WaitReason = db.ThreadFailed, fmt.Sprintf("Failed: profile %s unavailable: %v", profile, err)
				})
				return "", opts, fmt.Errorf("profile %s unavailable: %w", profile, err)
			}
			defModel = ""
		} else if profile != "" {
			m.addEvent(t, &db.ThreadEvent{Kind: db.EvSystem, Content: "profile unavailable"})
			_, _ = m.update(t.ID, func(t *db.Thread) { t.Status, t.WaitReason = db.ThreadFailed, "Failed: profile unavailable" })
			return "", opts, errors.New("profile unavailable")
		}
	}
	// A worker's observed Model is history, not its launch choice: its own
	// pinned choice or the project default determines the next turn.
	model = t.Model
	if !folder {
		_, model = workerLaunch(p, t)
	}
	if model == "" {
		model = defModel
	}
	effort := t.EffortOverride
	env = m.withTmpEnv(env, p, t)
	opts = agentboot.ExecutionOptions{Model: model, Effort: effort, PermissionMode: threadPermissionMode(p, t), Env: env, SettingsPath: settings, Entrypoint: sessionEntrypoint, PromptSuggestions: p.PromptSuggestions}
	// A fork's first launch makes its session (.design/thread-fork.md).
	opts.ForkFrom, opts.ForkAt = t.ForkFrom, t.ForkAt
	if m.SessionToolsConfig != nil {
		if config, err := m.SessionToolsConfig(threadID); err == nil {
			opts.MCPConfigPath = config
		} else {
			logrus.WithError(err).Warn("projects: cannot start session tools")
		}
	}
	if host, ok := m.env.(MCPLauncher); ok {
		if path, err := host.LaunchMCP(ctx, profile); err != nil {
			m.addEvent(t, &db.ThreadEvent{Kind: db.EvSystem, Content: fmt.Sprintf("Cannot load MCP%s: %v", mcpProfileLabel(profile), err)})
		} else if path != "" {
			opts.AdditionalMCPConfigPaths = []string{path}
		}
	}
	if !folder {
		opts.AppendSystemPrompt = threadSystemPrompt(m.layout, p, t)
		opts.OutputStyle = OutputStyleFor(p, OutputStyleForThreads)
		// The settings already grant these directories, but Claude Code loads
		// their skills only when it is launched with them (--add-dir).
		opts.AddDirs = otherRepoDirs(p, t)
		if settings == "" {
			// The permission mode may have changed since Start wrote the file.
			if err := m.writeSettings(p, t); err != nil {
				logrus.WithError(err).WithField("thread_id", t.ID).Warn("projects: cannot refresh thread settings")
			}
			opts.SettingsPath = m.layout.SettingsFile(p.ID, t.ID)
		}
	} else if path, err := m.sessionSettings(p, t, settings); err == nil {
		opts.SettingsPath = path
	}
	sandbox, err := m.sandboxFor(ctx, p, t, &opts)
	if err != nil {
		// Never run on the host instead: the project asked for a sandbox.
		m.addEvent(t, &db.ThreadEvent{Kind: db.EvSystem, Content: err.Error()})
		_, _ = m.update(t.ID, func(t *db.Thread) { t.Status, t.WaitReason = db.ThreadFailed, "Failed: "+err.Error() })
		return "", opts, err
	}
	opts.Sandbox = sandbox
	return model, opts, nil
}

// begin waits for a slot in the project, then starts a's current message
// as a turn.
func (m *Threads) begin(threadID string, a *activeThread) {
	if m.isCoordinator(threadID) {
		// It takes no slot (worker-loop.md Q6), so it has no admission to report.
		m.coord.begin(threadID, a)
		return
	}
	m.mu.Lock()
	admitted := a.admitted
	m.mu.Unlock()
	var admitOnce sync.Once
	admit := func() {
		if admitted != nil {
			admitOnce.Do(func() { close(admitted) })
		}
	}
	defer admit()
	t, err := m.store.GetThread(threadID)
	if err != nil {
		m.drop(threadID)
		return
	}
	// A folder has no instructions, library or limit but the shared one.
	p, err := m.store.GetProject(t.ProjectID)
	if err != nil {
		m.drop(threadID)
		return
	}
	folder := p.Type == db.ProjectFolder

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.mu.Lock()
	a.cancel = cancel
	if a.cancelCurrent {
		cancel()
	}
	m.mu.Unlock()
	slot := m.slot(p)
	waited := false
	if m.takeBackgroundSlot(threadID, slot) {
		// The thread's background tasks already hold a slot: run under it.
		err = nil
	} else {
		err = slot.acquire(ctx, threadID, func() {
			waited = true
			at, _ := slot.place(threadID)
			m.addEvent(t, &db.ThreadEvent{Kind: db.EvSystem, Content: queuedNote(p, at)})
			m.setQueued(threadID, true)
			admit()
		})
	}
	admit()
	if waited {
		m.setQueued(threadID, false)
	}
	if err != nil {
		m.giveUp(threadID, a)
		return
	}

	m.mu.Lock()
	if a.cancelCurrent {
		m.mu.Unlock()
		slot.release()
		m.giveUp(threadID, a)
		return
	}
	a.slot = slot
	prompt := m.threadPrompt(*a.current, p, t)
	m.mu.Unlock()
	// Waiting for the slot can take a while: launch with what the owner
	// picked since (profile, model, permission mode).
	if fresh, err := m.store.GetThread(threadID); err == nil {
		t = fresh
	}
	if fresh, err := m.store.GetProject(t.ProjectID); err == nil {
		p = fresh
	}

	model, opts, lerr := m.turnLaunch(ctx, threadID, t, p, folder)
	if lerr != nil {
		m.mu.Lock()
		a.slot = nil
		m.mu.Unlock()
		slot.release()
		m.giveUp(threadID, a)
		return
	}
	m.startMu.Lock()
	if ctx.Err() != nil {
		m.startMu.Unlock()
		slot.release()
		m.giveUp(threadID, a)
		return
	}
	if req := a.current.compact; req != nil {
		m.startMu.Unlock()
		m.mu.Lock()
		m.turns[threadID] = &turnTally{launchModel: model, compact: true}
		m.mu.Unlock()
		launch := func(context.Context) agentboot.ExecutionOptions { return opts }
		res, err := m.engine.Compact(ctx, m.sessionOf(threadID), t.Cwd, req.instructions, launch)
		m.compactReturned(t, a, slot, res, err)
		return
	}
	m.mu.Lock()
	m.turns[threadID] = &turnTally{launchModel: model, quoted: quotesOf(*a.current)}
	cur := *a.current
	m.mu.Unlock()
	if !cur.silent && cur.eventID != "" {
		// Its message may have waited (behind a turn Claude started, a slot,
		// a launch): it shows where its turn starts (message_order.go).
		m.moveEvent(t, cur.eventID)
		if sid := m.sessionOf(threadID); m.unread.pending(sid) {
			m.unread.add(sid, cur.eventID, prompt)
		}
	}
	started := m.engine.Start(m.sessionOf(threadID), t.Cwd, prompt, t.Turns > 0, func(context.Context) agentboot.ExecutionOptions { return opts })
	m.startMu.Unlock()
	if !started {
		// Claude started a turn of its own in the meantime: nothing was sent,
		// which is what a NotSent end says too, so it is settled the same way
		// (the message waits for that turn; next picks it up).
		m.turnEnded(threadID, engine.TurnEnd{NotSent: true})
		return
	}
	// A Stop that landed while the turn was launching found nothing to
	// interrupt in the engine, and its cancel does not reach a turn the engine
	// owns. It left cancelCurrent for us: interrupt the turn now that it exists.
	m.mu.Lock()
	stopped := a.cancelCurrent
	m.mu.Unlock()
	if stopped {
		m.engine.BeginInterrupt(m.sessionOf(threadID))
	}
}

// withTmpEnv points the thread's TMPDIR (and TMP, TEMP) at its scratch
// directory in the shared library and creates it, whatever the launch mode:
// project, profile or folder. On error the thread keeps the global temp dir.
func (m *Threads) withTmpEnv(env []string, p *db.Project, t *db.Thread) []string {
	dir := m.layout.TmpDir(UploadOwner(p, t), t.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		logrus.WithError(err).WithField("thread_id", t.ID).Warn("projects: cannot create the thread's temp dir")
		return env
	}
	return setEnv(env, "TMPDIR", dir, "TMP", dir, "TEMP", dir)
}

// cleanTmp removes a finished thread's scratch directory. Files it sent with
// send_file were copied into uploads/ and stay. Tool caches left inside (a
// Go module cache marks its files read-only) are made writable first; a
// directory that still cannot be removed is reported, not fatal.
func (m *Threads) cleanTmp(t *db.Thread) {
	if t == nil {
		return
	}
	dir := m.layout.TmpDir(t.ProjectID, t.ID)
	makeWritable(dir)
	if err := os.RemoveAll(dir); err != nil {
		logrus.WithError(err).WithField("thread_id", t.ID).Warn("projects: cannot remove the thread's temp dir")
	}
}

// makeWritable adds the owner's write bit to everything under dir, so a
// RemoveAll can take read-only caches (0555 directories, 0444 files) down.
// A missing dir is fine; anything else is logged by the caller's remove.
func makeWritable(dir string) {
	if err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d == nil {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.Mode().Perm()&0o200 == 0 {
			_ = os.Chmod(p, info.Mode().Perm()|0o200)
		}
		return nil
	}); err != nil {
		logrus.WithError(err).WithField("dir", dir).Warn("projects: cannot make the temp dir writable")
	}
}

// workerSettings combines profile settings with the project's required access.
func (m *Threads) workerSettings(p *db.Project, t *db.Thread, host string) (string, error) {
	out, err := m.engine.RenderSessionConfig(m.threadConfig(p, t, host))
	if err != nil {
		return "", err
	}
	path := m.layout.SessionSettingsFile(t.ID)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", err
	}
	return path, writeFileIfChanged(path, out, 0600)
}

// sessionSettings lets a folder thread read the folder's uploads, which live
// outside the folder: the host's settings (a profile's), if any, plus that
// extra directory (and the thread's own legacy upload area when it has one).
// On error the thread keeps the host's settings.
func (m *Threads) sessionSettings(p *db.Project, t *db.Thread, host string) (string, error) {
	library := m.layout.LibraryDir(UploadOwner(p, t))
	dirs := []string{library}
	// Uploads of a thread from before they were shared per folder.
	if legacy := m.layout.LibraryDir(SessionOwner(t.ID)); dirExists(legacy) {
		dirs = append(dirs, legacy)
	}
	out, err := m.engine.RenderSessionConfig(agentboot.SessionConfig{
		Base:        host,
		MemoryDir:   m.layout.MemoryDir(p.ID),
		Directories: dirs,
		Shared:      []agentboot.SharedDir{librarySharedDir(library)},
		// A folder session has the Projects tools too: the permission rules
		// are the same as a project thread's, and what the user granted it
		// on a request_permission card.
		Isolated:  true,
		HostTools: []string{builtinToolsServer},
		Granted:   liveGrants(t, time.Now()),
	})
	if err != nil {
		return host, err
	}
	path := m.layout.SessionSettingsFile(t.ID)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return host, err
	}
	return path, writeFileIfChanged(path, out, 0o644)
}

// sessionEntrypoint is what Claude Code records as the way a session was
// started. A headless launch defaults to "sdk-cli", which the interactive
// /resume picker hides; this keeps a thread's session resumable from a
// terminal opened in its folder.
const sessionEntrypoint = "tingly-box"

// launchEnv is how t's turn reaches a model. A folder thread on a host
// with launch profiles runs under its profile, and an unset model is left to
// that profile; everything else runs in the host's thread environment.
func (m *Threads) launchEnv(ctx context.Context, t *db.Thread, folder bool) (env []string, defModel, settings string) {
	if l, ok := m.env.(Launcher); ok && folder {
		env, settings, err := l.LaunchEnv(ctx, t.Profile)
		if err == nil {
			return env, "", settings
		}
		m.addEvent(t, &db.ThreadEvent{Kind: db.EvSystem, Content: fmt.Sprintf("profile %s unavailable, running with the default routing: %v", orDefault(t.Profile), err)})
	}
	env, defModel = m.env.ThreadEnv(ctx)
	return env, defModel, ""
}

// drop forgets a thread's in-flight state after it gave up before a turn.
func (m *Threads) drop(threadID string) {
	m.mu.Lock()
	delete(m.active, threadID)
	m.mu.Unlock()
}

// giveUp drops a's current message after Stop caught it before its turn,
// and moves on to anything sent since.
func (m *Threads) giveUp(threadID string, a *activeThread) {
	m.mu.Lock()
	a.current, a.slot = nil, nil
	stopped, by, ending := a.cancelCurrent, a.stoppedBy, a.ending
	m.mu.Unlock()
	if stopped {
		m.stoppedBeforeTurn(threadID, by, ending)
	}
	m.next(threadID)
}

// stoppedBeforeTurn settles a thread whose Stop came before its turn did, as
// settle does a stopped turn: no turn ends to do it, and a new thread has
// shown working since Start.
func (m *Threads) stoppedBeforeTurn(threadID string, by Source, ending bool) {
	t, err := m.update(threadID, func(t *db.Thread) {
		if t.Status == db.ThreadWorking && !m.hasBackground(threadID) {
			t.Status, t.WaitReason = db.RestingStatus(t), ""
		}
	})
	if err != nil || ending || t.Status == db.ThreadResolved || t.ArchivedAt != nil {
		return
	}
	m.addEvent(t, &db.ThreadEvent{Kind: db.EvSystem, Content: "Stopped" + by.actor() + "."})
}

// turnEnded settles a finished turn: the thread's status and counters, its
// report to the coordinator, and the next queued message.
func (m *Threads) turnEnded(threadID string, end engine.TurnEnd) {
	m.closeCard(threadID)
	m.mu.Lock()
	a := m.active[threadID]
	own := a != nil && !end.Unsolicited
	out := outcomeOf(end, own && a.cancelCurrent)
	var slot *limiter
	var cur *queued
	if own {
		slot, a.slot = a.slot, nil
		if out == outcomeNotSent && a.current != nil {
			// Claude took the turn first; the message goes after it.
			a.queue = append([]queued{*a.current}, a.queue...)
		}
		cur, a.current = a.current, nil
	}
	tally := m.turns[threadID]
	delete(m.turns, threadID)
	m.mu.Unlock()
	if slot != nil {
		m.keepOrReleaseSlot(threadID, slot)
	} else if !own {
		m.freeBackgroundSlotIfIdle(threadID)
	}
	if out == outcomeNotSent {
		m.saveQueue(threadID)
	}

	if m.isCoordinator(threadID) {
		m.coord.ended(threadID, end, out, cur, own)
	} else if out.reached() {
		if t, err := m.store.GetThread(threadID); err == nil && len(t.Grants) > 0 {
			var called map[string]bool
			if tally != nil {
				called = tally.calledGrants
			}
			m.endTurnGrants(t, called)
		}
		m.settle(threadID, end, out, tally)
	}

	m.next(threadID)
}

// next starts the thread's next queued message, unless a turn is in
// flight (its end calls next again), or forgets the thread when nothing is
// left. A coordinator's message is also claimed in the ledger (running), so
// an app that stops during its turn finds it there (worker-loop.md Q4).
func (m *Threads) next(threadID string) {
	coordinator := m.isCoordinator(threadID)
	if coordinator {
		m.claimMu.Lock()
		defer m.claimMu.Unlock()
	}
	for {
		m.mu.Lock()
		a := m.active[threadID]
		// A restart holds the queue until the new process is in place (Restart
		// calls next when done).
		if a == nil || a.current != nil || m.restarting[threadID] {
			m.mu.Unlock()
			return
		}
		// On the way down what waits stays saved for the next start (queue.go)
		// instead of starting a turn now.
		if a.cleared || len(a.queue) == 0 || m.closing {
			delete(m.active, threadID)
			m.mu.Unlock()
			m.changed(threadID)
			return
		}
		m.mu.Unlock()
		if coordinator && m.coord.halted(threadID) {
			// A paused or archived project's coordinator answers nothing: its
			// inputs wait in the ledger for the project to resume.
			m.mu.Lock()
			if m.active[threadID] == a && a.current == nil {
				delete(m.active, threadID)
			}
			m.mu.Unlock()
			m.changed(threadID)
			return
		}
		if m.stateOf(threadID).Busy {
			return
		}
		m.mu.Lock()
		if a.current != nil || len(a.queue) == 0 {
			m.mu.Unlock()
			return
		}
		q := a.queue[0]
		a.queue = a.queue[1:]
		a.current = &q
		a.cancelCurrent = false
		a.admitted = make(chan struct{})
		m.mu.Unlock()
		if coordinator {
			id, err := m.store.StartWorkerInput(threadID, q.eventID)
			if err != nil {
				// Handled meanwhile (inserted, cleared or skipped): not ours to run.
				m.mu.Lock()
				a.current = nil
				m.mu.Unlock()
				m.saveQueue(threadID)
				continue
			}
			m.mu.Lock()
			a.current.inputID = id
			m.mu.Unlock()
		}
		m.saveQueue(threadID)
		if t, err := m.store.GetThread(threadID); err == nil {
			m.releaseHeld(t, a.current)
		}
		m.changed(threadID)
		go m.begin(threadID, a)
		return
	}
}

// moveEvent moves thread t's event id to the end of its transcript (message
// ordering, message_order.go) and tells open pages.
func (m *Threads) moveEvent(t *db.Thread, id string) {
	if ev := moveToNow(m.store, id); ev != nil {
		m.hub.Publish(Event{Type: EventThreadEvent, ProjectID: t.ProjectID, Data: ev})
	}
}

// settle records a finished turn on the thread and reports it.
func (m *Threads) settle(threadID string, end engine.TurnEnd, out outcome, tally *turnTally) {
	if tally == nil {
		tally = &turnTally{}
	}
	prevHeld := m.dropHeldReport(threadID)
	t, err := m.store.GetThread(threadID)
	if err != nil {
		return
	}
	stats := BranchStats{}
	if t.Branch != "" {
		stats = Stats(context.Background(), t.Cwd, t.BaseBranch)
	}
	session := m.isFolder(t.ProjectID)
	head := ""
	if session {
		head = HeadBranch(context.Background(), t.Cwd)
	}
	report := Report{Kind: ReportFinished, Text: strings.TrimSpace(tally.text)}
	if !session {
		report.Text = StripCites(report.Text)
		report.quoted = tally.quoted
		since := m.sinceReport(threadID)
		report.UserWords = userWordsOf(since)
		report.Files = sentFilesOf(since)
		if prevHeld != nil {
			// This turn's report replaces the held one: what that turn was
			// given is part of it, or the coordinator never hears it.
			report.quoted = append(slices.Clone(prevHeld.quoted), report.quoted...)
			report.UserWords = mergeUserWords(prevHeld.UserWords, report.UserWords)
			report.Files = mergeSentFiles(prevHeld.Files, report.Files)
		}
		report.Cites = m.turnCites(t, report.quoted)
		if r := tally.reply; r != nil && report.Text != strings.TrimSpace(r.Content) && strings.TrimSpace(r.Content) == strings.TrimSpace(tally.text) {
			// The CITES line is for the system: the reply in the transcript
			// reads as the report does, so the two show as one.
			e := *r
			e.Content = report.Text
			if err := m.store.UpdateThreadEvent(&e); err == nil {
				m.hub.Publish(Event{Type: EventThreadEvent, ProjectID: t.ProjectID, Data: &e})
			}
		}
	}
	held := false
	// A fork whose first turn never started may still have made its session
	// (the process started, then failed): launching the fork again would
	// clash with it.
	forkMade := false
	if cur, err := m.store.GetThread(threadID); err == nil && cur.ForkFrom != "" && end.NotStarted {
		forkMade = m.sessionMade(cur)
	}
	t, _ = m.update(threadID, func(t *db.Thread) {
		// A compaction is not a conversation turn and makes no model call: it
		// leaves the turn count, the model that answered and the last turn's
		// figures as they were.
		if !tally.compact && !end.NotStarted {
			t.Turns++
			tally.record(t, time.Now().UTC())
		}
		// A fork's session exists once its first turn ran: from now on it
		// resumes as its own.
		if t.ForkFrom != "" && (t.Turns > 0 || forkMade) {
			t.ForkFrom, t.ForkAt = "", ""
			if t.Turns == 0 {
				t.Turns = 1
			}
		}
		// A session's Model is the owner's pick; a project thread shows the
		// model that answered.
		switch {
		case session:
		case tally.model != "":
			t.Model = tally.model
		case t.Model == "":
			t.Model = tally.launchModel
		}
		// Commits made after a merge from the Overview are not merged: the
		// branch is no longer what was merged.
		if t.MergedAt != nil && stats.CommitsAhead > t.CommitsAhead {
			t.MergedAt = nil
		}
		t.CommitsAhead, t.FilesChanged, t.Uncommitted = stats.CommitsAhead, stats.FilesChanged, stats.Uncommitted
		if session {
			t.HeadBranch = head
		}
		if t.Status == db.ThreadResolved || t.ArchivedAt != nil {
			// A finish or archive decision made while the turn ended stands.
			return
		}
		t.WaitReason = ""
		switch out {
		case outcomeStopped, outcomeInterrupted:
			// A thread rests either way; the coordinator leaves an
			// interrupted input uncertain (worker-loop.md Q4 unifies this).
			t.Status = db.RestingStatus(t)
			report.Kind = ""
		case outcomeFailed:
			why := m.failureText(t, end.Err)
			t.Status, t.WaitReason = db.ThreadFailed, "Failed: "+why
			report.Kind, report.Text = ReportFailed, why
		default:
			if mm := needsInputRe.FindStringSubmatch(report.Text); mm != nil && !session {
				t.Status, t.WaitReason = db.ThreadWaiting, strings.TrimSpace(mm[1])
				report.Kind = ReportNeedsInput
			} else if m.hasBackground(threadID) {
				// The turn is over but its process still runs background tasks.
				// A worker's report waits for the follow-up turn Claude starts
				// when they end (background.go).
				t.Status = db.ThreadWorking
				held = !session
			} else {
				t.Status = db.RestingStatus(t)
			}
		}
		if report.Text != "" && !tally.compact {
			t.LastReport = report.Text
		}
	})
	// A turn Claude started by itself (a background task ended) that says
	// nothing has nothing to report: Claude Code 2.1.337 follows up once per
	// finished task, and the later ones often end empty. The coordinator heard
	// the turn that had the result; an empty report would only check it in
	// again with nothing new. A report still held for this thread goes out as
	// it would have, so a thread never goes unreported.
	if end.Unsolicited && out == outcomeDone && report.Kind == ReportFinished && report.Text == "" && !tally.compact && !session {
		if t == nil || t.Status == db.ThreadResolved || t.ArchivedAt != nil {
			return
		}
		if prevHeld != nil {
			m.hold(*prevHeld)
		}
		return
	}
	if t == nil || t.Status == db.ThreadResolved || t.ArchivedAt != nil {
		return
	}
	switch {
	case report.Kind == "":
		m.mu.Lock()
		var by Source
		ending := false
		if a := m.active[threadID]; a != nil {
			by, ending = a.stoppedBy, a.ending
		}
		m.mu.Unlock()
		if !ending {
			m.addEvent(t, &db.ThreadEvent{Kind: db.EvSystem, Content: "Stopped" + by.actor() + "."})
		}
	case end.Err != nil:
		m.addEvent(t, &db.ThreadEvent{Kind: db.EvError, Content: end.Err.Error()})
	case session, tally.compact:
		// The report is for the coordinator; a session shows the turn itself,
		// and a compaction shows its own card.
	default:
		m.addEvent(t, &db.ThreadEvent{Kind: db.EvReport, Content: report.Text, Payload: jsonString(map[string]any{
			"status": t.Status, "commits_ahead": stats.CommitsAhead, "files_changed": stats.FilesChanged, "uncommitted": stats.Uncommitted,
		})})
	}
	if held {
		report.Thread = *t
		m.hold(report)
		return
	}
	if report.Kind != "" && m.OnReply != nil {
		report.Thread = *t
		m.OnReply(report)
	}
	if session {
		// Nobody to report to; the session page shows the turn itself.
		return
	}
	_ = m.store.TouchProject(t.ProjectID)
	if tally.compact {
		return
	}
	if report.Kind != "" && m.OnReport != nil {
		report.Thread = *t
		m.OnReport(report)
	}
}

// Stop interrupts a thread's running turn: what it produced so far stays,
// and the messages waiting behind it stay queued and run after it, as a
// coordinator's do (worker-loop.md Q3). Its resident process, and the
// background work in it, survive. by is who asked, for the note in the
// thread; stopping a thread with nothing running does nothing.
func (m *Threads) Stop(threadID string, by Source) { m.stopTurn(threadID, by) }

// StopAndClear is Stop that also drops what waits behind the turn: the work
// stops as a whole (a /clear that starts a new session next, a pause).
func (m *Threads) StopAndClear(threadID string, by Source) { m.stop(threadID, by) }

// Retry re-runs a failed turn without adding anything to the transcript.
// A turn that crashed mid-turn (with staged output) resumes the interrupted
// turn — the CLI replays it from its own transcript, so the user's message
// is never re-sent and interrupted tool calls are not re-run; a turn that
// failed before reaching Claude re-sends its prompt.
//
// The engine only remembers a failure for the life of the process. When it
// no longer does (after a restart, or when the turn failed before it ran),
// Retry re-sends what the thread was last asked as a new turn, silently (no
// new user event): a failed thread can always be retried.
func (m *Threads) Retry(ctx context.Context, threadID string) (*db.Thread, error) {
	lock := m.lifecycleLock(threadID)
	lock.Lock()
	defer lock.Unlock()
	t, err := m.store.GetThread(threadID)
	if err != nil {
		return nil, err
	}
	if t.Status != db.ThreadFailed {
		return nil, ErrNoFailedTurn
	}
	// The same admission a message gets: a paused or archived project (or an
	// archived thread) refuses the retry too.
	if _, err := m.sendable(threadID); err != nil {
		return nil, err
	}
	p, err := m.store.GetProject(t.ProjectID)
	if err != nil {
		return nil, err
	}
	sid := m.sessionOf(threadID)
	if m.Running(threadID) {
		return nil, ErrBusy
	}
	if m.engine.CanRetry(sid) {
		model, opts, err := m.turnLaunch(ctx, threadID, t, p, p.Type == db.ProjectFolder)
		if err != nil {
			return nil, err
		}
		m.mu.Lock()
		m.turns[threadID] = &turnTally{launchModel: model}
		m.mu.Unlock()
		if m.engine.Retry(sid, t.Cwd, func(context.Context) agentboot.ExecutionOptions { return opts }) {
			return m.store.GetThread(threadID)
		}
		// Lost a race (busy) after CanRetry said yes: fall through to a new
		// turn, which will queue behind the one in flight.
		m.mu.Lock()
		delete(m.turns, threadID)
		m.mu.Unlock()
	}
	q, ok := m.lastAsked(t)
	if !ok {
		return nil, ErrNoFailedTurn
	}
	if err := m.enqueue(threadID, q); err != nil {
		return nil, err
	}
	return m.store.GetThread(threadID)
}

// lastAsked is what the thread was last told by a person or the coordinator,
// as the message it was: text, attachments and who sent it (a coordinator
// message stays marked as relayed, so the agent does not read it as the
// user's own approval). Without a message it is the thread's task. It is what
// Retry re-sends when the engine no longer holds the failed turn.
func (m *Threads) lastAsked(t *db.Thread) (queued, bool) {
	e, ok, err := m.store.LastUserEvent(t.ID)
	if err == nil && ok {
		atts := ParseAttachments(e.Payload)
		if strings.TrimSpace(e.Content) != "" || len(atts) > 0 {
			return queued{
				text: e.Content, atts: atts, silent: true,
				relayed: e.Source == db.SourceThread,
				src:     Source{Kind: e.Source, Ref: e.SourceRef, Platform: e.SourcePlatform, ChatID: e.SourceChatID},
			}, true
		}
	}
	if strings.TrimSpace(t.Task) == "" {
		return queued{}, false
	}
	return queued{text: t.Task, silent: true}, true
}

// stop is StopAndClear, returning a channel closed once the stopped turn
// has exited (nil when no turn was running).
func (m *Threads) stop(threadID string, by Source) <-chan struct{} {
	m.stopQueued(threadID, by)
	done, _ := m.engineOf(threadID).BeginInterrupt(m.sessionOf(threadID))
	return done
}

// stopTurn is Stop, returning a channel closed once the stopped turn has
// ended, or nil when no turn was in flight. The interrupt is sent before it
// returns; the channel only says when the turn finished.
func (m *Threads) stopTurn(threadID string, by Source) <-chan struct{} {
	m.markStopped(threadID, by)
	done, _ := m.engineOf(threadID).BeginInterrupt(m.sessionOf(threadID))
	return done
}

// StopAndWait stops the running turn and returns once the agent has ended it,
// or ctx expires with it still ending. It is the Stop button's call: the
// agent gets an interrupt control, and its process and background tasks
// survive. Use Restart for the explicit "kill the process" action.
func (m *Threads) StopAndWait(ctx context.Context, threadID string, by Source) (bool, error) {
	m.markStopped(threadID, by)
	return m.engineOf(threadID).InterruptTurn(ctx, m.sessionOf(threadID))
}

// markStopped stops the message in flight, or the one about to start: a turn
// that is launching is stopped once it exists (begin), one still waiting for
// a project slot gives up its wait.
func (m *Threads) markStopped(threadID string, by Source) {
	m.mu.Lock()
	if a, ok := m.active[threadID]; ok {
		a.stoppedBy, a.cancelCurrent = by, true
		if a.cancel != nil {
			a.cancel()
		}
	}
	m.mu.Unlock()
}

// stopQueued is markStopped that also drops what waits behind the turn.
func (m *Threads) stopQueued(threadID string, by Source) {
	m.markStopped(threadID, by)
	m.mu.Lock()
	if a, ok := m.active[threadID]; ok {
		a.cleared = true
		m.dropHeld(threadID, a.queue)
		a.queue = nil
	}
	m.mu.Unlock()
	m.saveQueue(threadID)
}

// stopEnding is stop on the way to resolving or archiving the thread. The
// stopped turn's bookkeeping runs after done closes and may come before or
// after the caller saves the end; either way it leaves no "Stopped" note.
func (m *Threads) stopEnding(threadID string) <-chan struct{} {
	m.mu.Lock()
	if a, ok := m.active[threadID]; ok {
		a.ending = true
	}
	m.mu.Unlock()
	return m.stop(threadID, Source{})
}

// Running reports whether a thread has a turn in flight or waiting.
func (m *Threads) Running(threadID string) bool {
	return m.runningWith(threadID, m.stateOf(threadID))
}

// runningWith is Running given the thread's session state, already read.
func (m *Threads) runningWith(threadID string, st engine.State) bool {
	m.mu.Lock()
	_, ok := m.active[threadID]
	restarting := m.restarting[threadID]
	m.mu.Unlock()
	return ok || restarting || st.Busy
}

// stateOf reads what the thread's session is doing now, in one read of the
// engine that runs it (a coordinator's thread runs on the coordinator's).
// Read it once where several of its fields go together.
func (m *Threads) stateOf(threadID string) engine.State {
	e := m.engineOf(threadID)
	if e == nil {
		return engine.State{Process: engine.ProcessNone}
	}
	return e.State(m.sessionOf(threadID))
}

// StopProject interrupts every running thread of a project (pause, archive,
// delete).
func (m *Threads) StopProject(projectID string) {
	threads, err := m.store.ListThreads(projectID)
	if err != nil {
		return
	}
	for _, t := range threads {
		m.StopAndClear(t.ID, Source{Kind: db.SourceSystem})
	}
}

func (m *Threads) revokeTools(threadID string) {
	if m.RevokeTools != nil {
		m.RevokeTools(threadID)
	}
}

// ReleaseProject ends every worker's and folder session's process and tool
// access in a project, for a pause or an archive: the threads stay readable,
// and a thread that runs again after a resume or an unarchive gets a fresh
// session and fresh tools. The project's main thread is the coordinator's and
// is left to it (ListThreads does not return it). Call it once the project
// refuses new messages, so nothing starts a session behind this.
func (m *Threads) ReleaseProject(projectID string) {
	threads, err := m.store.ListThreads(projectID)
	if err != nil {
		return
	}
	var wg sync.WaitGroup
	for _, t := range threads {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			lock := m.lifecycleLock(id)
			lock.Lock()
			defer lock.Unlock()
			if done := m.stop(id, Source{Kind: db.SourceSystem}); done != nil {
				select {
				case <-done:
				case <-time.After(agentboot.SessionCloseTimeout):
				}
			}
			m.engine.Evict(m.sessionOf(id))
			m.revokeTools(id)
		}(t.ID)
	}
	wg.Wait()
}

// PendingRequest returns the transcript event of a request the thread is
// still waiting on; ok is false once it is answered or given up.
func (m *Threads) PendingRequest(threadID, requestID string) (db.ThreadEvent, bool) {
	return m.prompter(threadID).request(requestID)
}

// PendingRequests returns the transcript events of every approval and
// question the thread is still waiting on, oldest first: what a card must
// show to be answered without opening the thread.
func (m *Threads) PendingRequests(threadID string) []db.ThreadEvent {
	return m.prompter(threadID).requests()
}

// PendingRequestsOf returns what any of the given threads is waiting on, in
// one list ordered oldest first (each event names its thread): a project
// page reads every card's requests at once instead of one read per thread.
// A thread that never asked anything has no prompter and is skipped without
// creating one.
func (m *Threads) PendingRequestsOf(threadIDs []string) []db.ThreadEvent {
	m.mu.Lock()
	ps := make([]*threadPrompter, 0, len(threadIDs))
	for _, id := range threadIDs {
		if p, ok := m.prompts[id]; ok {
			ps = append(ps, p)
		}
	}
	m.mu.Unlock()
	out := []db.ThreadEvent{}
	for _, p := range ps {
		out = append(out, p.requests()...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// Respond answers a pending approval or question in a thread.
func (m *Threads) Respond(threadID, requestID string, ans Answer) error {
	return m.prompter(threadID).resolve(requestID, ans)
}

// Resolve marks a thread done (it stays readable and can be reopened).
func (m *Threads) Resolve(threadID string) (*db.Thread, error) {
	lock := m.lifecycleLock(threadID)
	lock.Lock()
	defer lock.Unlock()
	m.endProcess(threadID)
	return m.close(threadID, nil)
}

// endProcess stops the thread's turn for good and closes its process: what a
// resolved or archived thread no longer needs. The caller holds the thread's
// lifecycle lock, so nothing can start a session until it is released.
func (m *Threads) endProcess(threadID string) {
	if done := m.stopEnding(threadID); done != nil {
		// Let the turn take its interrupt before its process is closed.
		select {
		case <-done:
		case <-time.After(agentboot.SessionCloseTimeout):
		}
	}
	m.engine.Evict(m.sessionOf(threadID))
}

// close is the one way a thread becomes resolved (Resolve, Archive): the status and resolved time, whatever mark adds to the
// same save, then what only an open thread holds — its chats go back to the
// parent, its scratch directory and its tool URL go. The caller holds the
// lifecycle lock and has called endProcess. See .design/thread-lifecycle.md.
func (m *Threads) close(threadID string, mark func(t *db.Thread, now time.Time)) (*db.Thread, error) {
	t, err := m.update(threadID, func(t *db.Thread) {
		now := time.Now()
		if t.ResolvedAt == nil {
			t.ResolvedAt = &now
		}
		t.Status, t.WaitReason = db.ThreadResolved, ""
		if mark != nil {
			mark(t, now)
		}
	})
	if err == nil {
		m.releaseChats(t)
		m.cleanTmp(t)
		// What the user granted was for this thread while it is open.
		if _, gerr := m.store.UpdateThreadGrants(threadID, func([]db.ThreadGrant) []db.ThreadGrant { return nil }); gerr != nil {
			logrus.WithError(gerr).Warn("projects: cannot drop a closed thread's grants")
		}
		// After the status is saved, not before: the stopped turn's own
		// bookkeeping races the save (it writes no "Stopped." once the
		// thread is resolved).
		m.revokeTools(threadID)
	}
	return t, err
}

// ArchiveSession stores an independent archive flag. A stopped waiting or
// working session rests (db.RestingStatus): there is no longer a live request
// to answer.
func (m *Threads) ArchiveSession(threadID string) (*db.Thread, error) {
	lock := m.lifecycleLock(threadID)
	lock.Lock()
	defer lock.Unlock()
	m.endProcess(threadID)
	t, err := m.update(threadID, func(t *db.Thread) {
		if t.ArchivedAt == nil {
			now := time.Now()
			t.ArchivedAt = &now
		}
		if t.Status == db.ThreadWaiting || t.Status == db.ThreadWorking {
			t.Status, t.WaitReason = db.RestingStatus(t), ""
		}
	})
	if err == nil {
		m.revokeTools(threadID) // after the save, as in Resolve
	}
	return t, err
}

// RestoreSession returns an archived session to the list in its stored state.
func (m *Threads) RestoreSession(threadID string) (*db.Thread, error) {
	return m.update(threadID, func(t *db.Thread) { t.ArchivedAt = nil })
}

// Pin pins the thread (at non-nil) to the top of its Overview, or unpins it
// (nil), and tells open pages. The pin is a metadata edit: the thread's
// UpdatedAt keeps its place in "recently updated", and SetThreadPinned writes
// the read-only column on its own.
func (m *Threads) Pin(threadID string, at *time.Time) (*db.Thread, error) {
	l := m.rowLock(threadID)
	l.Lock()
	defer l.Unlock()
	// As in updateWith: a model reset publishes before any snapshot read here,
	// so a pin cannot put the retired profile back on the page.
	m.launchMu.RLock()
	defer m.launchMu.RUnlock()
	t, err := m.store.GetThread(threadID)
	if err != nil {
		return nil, err
	}
	if err := m.store.SetThreadPinned(threadID, at); err != nil {
		return nil, err
	}
	t.PinnedAt = at
	m.publish(t)
	return t, nil
}

// releaseChats hands the chats focused on a finished thread back to its
// parent, so they do not keep writing to something that is done. A folder
// thread has no parent: its chat starts a new session instead (PostFromChannel).
func (m *Threads) releaseChats(t *db.Thread) {
	if t.ParentID == "" {
		return
	}
	if _, err := m.store.MoveChannelBindings(t.ID, t.ParentID); err != nil {
		logrus.WithError(err).WithField("thread_id", t.ID).Warn("move chats of a resolved thread to its parent")
	}
}

// ErrNotWorker is for an action that only makes sense on a worker or session,
// asked of a project's main thread (its conversation with the coordinator).
var ErrNotWorker = errors.New("not available on a project's main thread")

// Reopen brings a resolved thread back; by is who asked. A thread that is not
// resolved is returned as it is: there is nothing to reopen, and its status
// belongs to the turn that may be running.
func (m *Threads) Reopen(threadID string, by Source) (*db.Thread, error) {
	t, err := m.store.GetThread(threadID)
	if err != nil {
		return nil, err
	}
	if t.Agent == db.AgentLLM {
		return nil, ErrNotWorker
	}
	if t.Status != db.ThreadResolved {
		return t, nil
	}
	// update reads the row again under its lock, so check again there: a
	// Reopen or Resolve may have got in between.
	reopened := false
	t, err = m.update(threadID, func(t *db.Thread) {
		if t.Status != db.ThreadResolved {
			return
		}
		reopened = true
		t.ResolvedAt = nil
		t.Status = db.RestingStatus(t)
	})
	if err == nil && reopened {
		m.addEvent(t, &db.ThreadEvent{Kind: db.EvSystem, Content: "Reopened" + by.actor() + "."})
	}
	return t, err
}

// MaxTitleLength caps a thread's title, like the column that stores it.
const MaxTitleLength = 300

// SetTitle renames a thread. Like every metadata edit it does not bump the
// thread's UpdatedAt, so it keeps its place in "recently updated".
func (m *Threads) SetTitle(threadID, title string) (*db.Thread, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, ErrEmptyTitle
	}
	if runes := []rune(title); len(runes) > MaxTitleLength {
		title = string(runes[:MaxTitleLength])
	}
	l := m.rowLock(threadID)
	l.Lock()
	defer l.Unlock()
	t, err := m.store.GetThread(threadID)
	if err != nil {
		return nil, err
	}
	t.Title = title
	if err := m.store.SetThreadTitle(threadID, title); err != nil {
		return nil, err
	}
	m.publish(t)
	return t, nil
}

// How a thread's branch is merged, on GitHub: its PR is squash-merged there, or
// only opened (a merge request) and left for review. There is no third way, and
// nothing is merged in the local checkout.
const (
	MergeSquash       = "squash"
	MergeMergeRequest = "merge_request"
)

// MergeSpec says how and with which words a thread's branch is merged.
type MergeSpec struct {
	// Method is MergeSquash or MergeMergeRequest.
	Method string
	// Message is the squash commit's message; empty leaves it to GitHub.
	Message string
	// Title and Body describe the PR when one is opened; empty means the thread's
	// title and its last report.
	Title, Body string
}

// ErrBadMergeMethod is a merge asked for with a method that is neither of the two.
var ErrBadMergeMethod = errors.New(`method must be "squash" or "merge_request"`)

// Merge merges a thread's branch on GitHub the way spec says (Links.Merge does
// the GitHub side; the thread's merge tool calls the same). A squash records
// the branch merged; a merge request leaves it as it is: the branch is not
// merged until the PR is. Neither closes the thread: whether anything is left
// to do is the user's call (.design/thread-lifecycle.md).
func (m *Threads) Merge(ctx context.Context, threadID string, spec MergeSpec) (*db.Thread, error) {
	if spec.Method != MergeSquash && spec.Method != MergeMergeRequest {
		return nil, ErrBadMergeMethod
	}
	lock := m.lifecycleLock(threadID)
	lock.Lock()
	defer lock.Unlock()
	t, err := m.store.GetThread(threadID)
	if err != nil {
		return nil, err
	}
	if t.RepoPath == "" || t.Branch == "" {
		return nil, errors.New("this thread has no branch to merge")
	}
	if m.Running(threadID) {
		return nil, errors.New("the thread is still working; wait for it to finish or stop it")
	}
	// A merge tool call may have merged it already: only the record is left.
	if k := mergedAsPushed(t); k != nil {
		if spec.Method == MergeMergeRequest {
			return nil, fmt.Errorf("PR #%d for this branch is already merged", k.Number)
		}
		return m.markMerged(threadID, fmt.Sprintf("PR #%d was already squash-merged into %s: %s", k.Number, t.BaseBranch, k.URL))
	}
	var links *Links
	if m.links != nil {
		links = m.links()
	}
	if links == nil {
		return nil, errors.New("merging is not available here")
	}
	// The dialog is the user's own click: no card asks them again.
	out, err := links.Merge(byUser(ctx), t, MergeInput{Method: spec.Method, Message: spec.Message, Title: spec.Title, Body: spec.Body})
	if err != nil {
		return nil, err
	}
	switch {
	case out.Merged:
		return m.markMerged(threadID, fmt.Sprintf("Squash-merged PR #%d into %s on GitHub: %s", out.Item.Number, t.BaseBranch, out.Item.URL))
	case out.Existed:
		return m.noteLinks(threadID, fmt.Sprintf("PR #%d is already open for %s; the branch was pushed again: %s", out.Item.Number, t.Branch, out.Item.URL))
	}
	return m.noteLinks(threadID, fmt.Sprintf("Opened PR #%d for %s into %s: %s", out.Item.Number, t.Branch, t.BaseBranch, out.Item.URL))
}

// mergedAsPushed is the thread's merged PR when that merge holds the branch as
// it stands: a PR of the branch is merged, none is open, and the local branch
// has nothing origin does not (the merge pushed it). Commits made after the
// merge make it nil, so they are merged again rather than called merged.
func mergedAsPushed(t *db.Thread) *db.ThreadLink {
	var merged *db.ThreadLink
	for i, k := range t.Links {
		if k.Kind != db.LinkPR || k.Head != t.Branch {
			continue
		}
		switch k.State {
		case db.LinkStateOpen:
			return nil
		case db.LinkStateMerged:
			merged = &t.Links[i]
		}
	}
	if merged == nil || !branchPushed(t.RepoPath, t.Branch) {
		return nil
	}
	return merged
}

// markMerged records the thread's branch merged from the Overview and notes
// it. The thread stays open: a resting one rests again (merged work is not
// waiting for review), one that waits on the user still does. Merge holds
// the lifecycle lock and has checked no turn runs.
func (m *Threads) markMerged(threadID, note string) (*db.Thread, error) {
	t, err := m.update(threadID, func(t *db.Thread) {
		now := time.Now()
		t.MergedAt = &now
		if t.Status == db.ThreadReady || t.Status == db.ThreadIdle {
			t.Status = db.RestingStatus(t)
		}
	})
	if err == nil {
		m.addEvent(t, &db.ThreadEvent{Kind: db.EvSystem, Content: note})
	}
	return t, err
}

// noteLinks records a note in the thread and returns it as stored now (its
// links were written by the merge itself).
func (m *Threads) noteLinks(threadID, note string) (*db.Thread, error) {
	t, err := m.store.GetThread(threadID)
	if err != nil {
		return nil, err
	}
	m.addEvent(t, &db.ThreadEvent{Kind: db.EvSystem, Content: note})
	return t, nil
}

// Why a thread waits after a restart: its turn was cut off, or the question
// it asked can no longer be answered. Either way a message continues it.
const (
	interruptedReason = "Interrupted when tingly-project stopped. Send a message to continue."
	expiredReason     = "The question expired when tingly-project stopped. Send a message to continue."
)

// Recover runs at startup: turns that were running when the process stopped
// are gone, so their threads wait on the user to continue them. What waited
// behind those turns was saved and goes on (restoreQueues).
func (m *Threads) Recover() {
	defer m.restoreQueues()
	// No compaction is running yet: a card that says so was cut off.
	_ = m.store.StopRunningCompactions()
	threads, err := m.store.ListThreadsByStatus(db.ThreadWorking)
	if err != nil {
		return
	}
	for _, t := range threads {
		_, _ = m.update(t.ID, func(t *db.Thread) {
			t.Status, t.WaitReason, t.Queued = db.ThreadWaiting, interruptedReason, false
		})
	}
	// Failures were recorded as waiting before failed was a status.
	waiting, _ := m.store.ListThreadsByStatus(db.ThreadWaiting)
	for _, t := range waiting {
		if strings.HasPrefix(t.WaitReason, "Failed: ") {
			_, _ = m.update(t.ID, func(t *db.Thread) { t.Status = db.ThreadFailed })
		}
	}
	// Approvals pending at shutdown can no longer be answered. The thread
	// still needs the user, but its reason must not name a question nobody
	// can answer any more.
	waiting, _ = m.store.ListThreadsByStatus(db.ThreadWaiting)
	for _, t := range waiting {
		// A held message that was saved stays held: it is sent after restoreQueues.
		waits := map[string]bool{}
		if ids, err := m.store.PendingWorkerInputEventIDs(t.ID); err == nil {
			for _, id := range ids {
				waits[id] = true
			}
		}
		events, _ := m.store.ListThreadEvents(t.ID)
		expired := false
		for i := range events {
			e := &events[i]
			if e.Kind == db.EvQueued && strings.Contains(e.Payload, `"state":"held"`) && !waits[e.ID] {
				e.Payload = strings.Replace(e.Payload, `"state":"held"`, `"state":"removed"`, 1)
				_ = m.store.UpdateThreadEvent(e)
			}
			if (e.Kind == db.EvApproval || e.Kind == db.EvAsk) && strings.Contains(e.Payload, `"state":"pending"`) {
				e.Payload = strings.Replace(e.Payload, `"state":"pending"`, `"state":"expired"`, 1)
				_ = m.store.UpdateThreadEvent(e)
				expired = true
			}
		}
		if expired {
			_, _ = m.update(t.ID, func(t *db.Thread) { t.WaitReason = expiredReason })
		}
	}
}

func firstLine(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	r := []rune(s)
	if len(r) > n {
		return strings.TrimSpace(string(r[:n])) + "…"
	}
	return s
}

// ---- prompter ----

// Answer is the user's response to an approval or question.
type Answer struct {
	Allow bool
	// Scope "thread" also allows later calls of the same tool in this thread.
	Scope  string
	Answer string
	// Answers maps each question of an AskUserQuestion call to its answer
	// (an option's label, several joined by ", ", or the user's own words).
	Answers map[string]string
	// Via is where the answer came from: db.SourceIM for a chat, empty for
	// the web.
	Via string
}

// Auto-answer settings: when a question with a suggested answer is answered
// without the user.
const (
	AutoAnswerOff   = "off"
	AutoAnswerDelay = "delay"
	AutoAnswerNow   = "now"
)

// AutoAnswerAfter is how long a question waits under AutoAnswerDelay.
var AutoAnswerAfter = 5 * time.Minute

// MaxAutoAnswerMinutes caps a custom delay ("delay:<minutes>"). A question
// being waited on keeps the turn (and so the process) open, so the idle
// reclaim cannot take it meanwhile; the cap is a product limit.
const MaxAutoAnswerMinutes = 60

// parseAutoAnswer splits a setting into its mode and the delay it waits:
// "delay" is AutoAnswerAfter, "delay:<minutes>" a custom wait of 1 to
// MaxAutoAnswerMinutes. ok is false for anything else; empty is the default.
func parseAutoAnswer(setting string) (mode string, after time.Duration, ok bool) {
	switch setting {
	case "", AutoAnswerOff, AutoAnswerNow:
		return setting, 0, true
	case AutoAnswerDelay:
		return setting, AutoAnswerAfter, true
	}
	n, found := strings.CutPrefix(setting, AutoAnswerDelay+":")
	if !found {
		return "", 0, false
	}
	m, err := strconv.Atoi(n)
	if err != nil || m < 1 || m > MaxAutoAnswerMinutes || strconv.Itoa(m) != n {
		return "", 0, false
	}
	return AutoAnswerDelay, time.Duration(m) * time.Minute, true
}

// ValidAutoAnswer reports whether setting is one; empty is the default.
func ValidAutoAnswer(setting string) bool {
	_, _, ok := parseAutoAnswer(setting)
	return ok
}

// autoAnswerMode is the setting a thread's questions follow: its own, else
// delay for a project thread (its owner is usually away) and off for a
// folder session (its owner is usually watching).
func autoAnswerMode(t *db.Thread, folder bool) (string, time.Duration) {
	if mode, after, ok := parseAutoAnswer(t.AutoAnswer); ok && mode != "" {
		return mode, after
	}
	if folder {
		return AutoAnswerOff, 0
	}
	return AutoAnswerDelay, AutoAnswerAfter
}

// autoAnswerOn reports whether a mode answers by itself (delay or now).
func autoAnswerOn(mode string) bool {
	return mode == AutoAnswerDelay || mode == AutoAnswerNow
}

// askedBeforeEnabled reports whether a question asked at asked predates the
// moment auto-answer was turned on (since): it waits for the user. Turning
// the setting on applies to new questions, never to the backlog.
func askedBeforeEnabled(since *time.Time, asked time.Time) bool {
	return since != nil && asked.Before(*since)
}

var recommendedRe = regexp.MustCompile(`(?i)\s*\((recommended|推荐)\)\s*$`)

// suggestedAnswers answers every question of an AskUserQuestion input with
// the option Claude Code marked "(Recommended)". ok is false when a question
// has no such option or takes several picks: those are left to the user.
func suggestedAnswers(input map[string]any) (map[string]string, bool) {
	qs, _ := input["questions"].([]any)
	if len(qs) == 0 {
		return nil, false
	}
	out := map[string]string{}
	for _, q := range qs {
		m, _ := q.(map[string]any)
		question, _ := m["question"].(string)
		if question == "" {
			return nil, false
		}
		if multi, _ := m["multiSelect"].(bool); multi {
			return nil, false
		}
		opts, _ := m["options"].([]any)
		for _, o := range opts {
			om, _ := o.(map[string]any)
			if label, _ := om["label"].(string); recommendedRe.MatchString(label) {
				out[question] = label
				break
			}
		}
		if _, found := out[question]; !found {
			return nil, false
		}
	}
	return out, true
}

// askState is what a thread keeps about one of its asks while the engine
// holds it (agentboot/engine Ask): its card and how to settle it.
type askState struct {
	kind      string // db.EvApproval or db.EvAsk
	question  string
	payload   requestPayload
	suggested map[string]string // a question's suggested answers (auto-answer)
	// thread is the thread as it was asked, for OnSettled when it is gone.
	thread db.Thread
	// event is the card, kept up to date; opened is the card as it was asked.
	event  *db.ThreadEvent
	opened db.ThreadEvent
}

// threadPrompter routes a turn's approvals and questions to the thread view:
// the request becomes a transcript entry, the thread waits on the user, and
// the turn blocks until they answer in the thread (no timeout, as in the
// official Projects).
//
// The engine keeps the asks themselves (open, answer, auto-answer, retime,
// pause): the thread's book is keyed by its thread id. threadPrompter holds
// the policy (what needs no card) and, as the engine's AskHost, the cards.
type threadPrompter struct {
	m        *Threads
	threadID string

	mu   sync.Mutex
	asks map[string]*askState
}

func newThreadPrompter(m *Threads, threadID string) *threadPrompter {
	return &threadPrompter{m: m, threadID: threadID, asks: map[string]*askState{}}
}

// allowKey is what "allow for this thread" remembers about a request: the tool,
// except for Bash, which is the exact command. Allowing one Bash command must
// not allow every other the thread runs. False means there is nothing safe to
// remember (a Bash call without a command), so the answer allows this call only.
func allowKey(tool string, input map[string]any) (string, bool) {
	if tool != "Bash" {
		return tool, true
	}
	cmd, _ := input["command"].(string)
	if cmd = strings.TrimSpace(cmd); cmd == "" {
		return "", false
	}
	return tool + "\x00" + cmd, true
}

func (m *Threads) isAllowed(threadID, key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.allowed[threadID][key]
}

func (m *Threads) allow(threadID, key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.allowed[threadID] == nil {
		m.allowed[threadID] = map[string]bool{}
	}
	m.allowed[threadID][key] = true
}

type requestPayload struct {
	RequestID string         `json:"request_id"`
	Tool      string         `json:"tool,omitempty"`
	Input     map[string]any `json:"input,omitempty"`
	Reason    string         `json:"reason,omitempty"`
	// State is pending, allowed, denied, answered or expired.
	State   string            `json:"state"`
	Scope   string            `json:"scope,omitempty"`
	Answer  string            `json:"answer,omitempty"`
	Answers map[string]string `json:"answers,omitempty"`
	// AutoAt is when a pending question is answered with its suggestion.
	AutoAt *time.Time `json:"auto_at,omitempty"`
	// Auto says the suggestion answered it, not the user.
	Auto bool `json:"auto,omitempty"`
	// Via is where the answer came from (db.SourceIM), empty for the web.
	Via string `json:"via,omitempty"`
}

// retime makes every waiting question read the auto-answer setting again.
func (p *threadPrompter) retime() { p.m.engine.RetimeAsks(p.threadID) }

// autoDeadline is when a question asked at asked is answered with its
// suggestion under the thread's setting; nil when it waits for the user.
func (p *threadPrompter) autoDeadline(asked time.Time, suggested bool) *time.Time {
	if !suggested {
		return nil
	}
	t, err := p.m.store.GetThread(p.threadID)
	if err != nil || askedBeforeEnabled(t.AutoAnswerSince, asked) {
		return nil
	}
	var at time.Time
	mode, after := autoAnswerMode(t, p.m.isFolder(t.ProjectID))
	switch mode {
	case AutoAnswerNow:
		at = time.Now()
	case AutoAnswerDelay:
		at = asked.Add(after)
	default:
		return nil
	}
	return &at
}

func (p *threadPrompter) wait(ctx context.Context, kind, tool, question string, payload requestPayload) (Answer, error) {
	if err := ctx.Err(); err != nil {
		return Answer{}, err
	}
	t, err := p.m.store.GetThread(p.threadID)
	if err != nil {
		return Answer{}, err
	}
	st := &askState{kind: kind, question: question, payload: payload, thread: *t}
	// A question whose every part has a suggestion can answer itself.
	if kind == db.EvAsk {
		st.suggested, _ = suggestedAnswers(payload.Input)
	}
	askKind := engine.AskApproval
	if kind == db.EvAsk {
		askKind = engine.AskQuestion
	}
	p.mu.Lock()
	p.asks[payload.RequestID] = st
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.asks, payload.RequestID)
		p.mu.Unlock()
	}()
	ans, err := p.m.engine.Ask(ctx, p.threadID, engine.Ask{
		ID: payload.RequestID, Kind: askKind, Tool: tool, Input: payload.Input, Text: question, Reason: payload.Reason,
	})
	if errors.Is(err, engine.ErrAsksPaused) {
		return Answer{}, ErrRestarting
	}
	if err != nil {
		return Answer{}, err
	}
	return fromAskAnswer(ans), nil
}

func fromAskAnswer(a engine.AskAnswer) Answer {
	return Answer{Allow: a.Allow, Scope: a.Scope, Answer: a.Text, Answers: a.Answers, Via: a.Via}
}

func toAskAnswer(a Answer) engine.AskAnswer {
	return engine.AskAnswer{Allow: a.Allow, Scope: a.Scope, Text: a.Answer, Answers: a.Answers, Via: a.Via}
}

// state is the ask's state, nil once it is gone.
func (p *threadPrompter) state(id string) *askState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.asks[id]
}

// publish sends the card's current form to the page.
func (p *threadPrompter) publish(st *askState) {
	p.m.hub.Publish(Event{Type: EventThreadEvent, ProjectID: st.thread.ProjectID, Data: st.event})
}

// settled tells the host (IM) that the card is no longer waiting.
func (p *threadPrompter) settled(st *askState) {
	if p.m.OnSettled != nil {
		cur := st.thread
		if latest, err := p.m.store.GetThread(p.threadID); err == nil {
			cur = *latest
		}
		p.m.OnSettled(cur, *st.event)
	}
}

// threadAsks is the engine's AskHost for project threads: the engine calls it
// with the thread id the ask was opened under.
type threadAsks struct{ m *Threads }

func (h threadAsks) AskAutoAt(threadID string, a engine.Ask) *time.Time {
	p := h.m.prompter(threadID)
	st := p.state(a.ID)
	if st == nil {
		return nil
	}
	return p.autoDeadline(a.Asked, st.suggested != nil)
}

func (h threadAsks) AskOpened(threadID string, a engine.Ask) error {
	p := h.m.prompter(threadID)
	st := p.state(a.ID)
	if st == nil {
		return ErrNoPrompt
	}
	st.payload.AutoAt = a.AutoAt
	ev := &db.ThreadEvent{ThreadID: st.thread.ID, Kind: st.kind, Content: st.question, Payload: jsonString(st.payload)}
	// A reply must find the request even if it arrives via a transcript read.
	if err := h.m.store.AddThreadEvent(ev); err != nil {
		return err
	}
	st.event, st.opened = ev, *ev
	return nil
}

func (h threadAsks) AskWaiting(threadID string, a engine.Ask) {
	p := h.m.prompter(threadID)
	st := p.state(a.ID)
	if st == nil {
		return
	}
	p.publish(st)
	reason := st.question
	if st.kind == db.EvApproval {
		reason = "Approve: " + st.question
	}
	waiting, _ := h.m.update(threadID, func(t *db.Thread) { t.Status, t.WaitReason = db.ThreadWaiting, reason })
	if waiting != nil && h.m.OnWait != nil {
		h.m.OnWait(*waiting, *st.event)
	}
}

func (h threadAsks) AskRetimed(threadID string, a engine.Ask) {
	p := h.m.prompter(threadID)
	st := p.state(a.ID)
	if st == nil {
		return
	}
	st.payload.AutoAt = a.AutoAt
	st.event.Payload = jsonString(st.payload)
	_ = h.m.store.UpdateThreadEvent(st.event)
	p.publish(st)
}

func (h threadAsks) AskAutoAnswer(threadID string, a engine.Ask) engine.AskAnswer {
	st := h.m.prompter(threadID).state(a.ID)
	if st == nil {
		return engine.AskAnswer{}
	}
	return engine.AskAnswer{Allow: true, Answers: st.suggested}
}

func (h threadAsks) AskClosed(threadID string, a engine.Ask, got engine.AskAnswer, expired bool) engine.AskAnswer {
	p := h.m.prompter(threadID)
	st := p.state(a.ID)
	if st == nil {
		return got
	}
	payload := &st.payload
	payload.AutoAt = nil
	if expired {
		payload.State = "expired"
		st.event.Payload = jsonString(*payload)
		_ = h.m.store.UpdateThreadEvent(st.event)
		p.publish(st)
		p.settled(st)
		return got
	}
	payload.Auto = payload.Auto || got.Auto
	ans := fromAskAnswer(got)
	if st.kind == db.EvAsk {
		ans = settleAsk(st.question, payload.Input, ans)
	}
	switch {
	case st.kind == db.EvAsk:
		payload.State = "answered"
	case ans.Allow:
		payload.State = "allowed"
	default:
		payload.State = "denied"
	}
	payload.Scope, payload.Answer, payload.Answers, payload.Via = ans.Scope, ans.Answer, ans.Answers, ans.Via
	st.event.Payload = jsonString(*payload)
	_ = h.m.store.UpdateThreadEvent(st.event)
	p.publish(st)
	_, _ = h.m.update(threadID, func(t *db.Thread) { t.Status, t.WaitReason = db.ThreadWorking, "" })
	p.settled(st)
	out := toAskAnswer(ans)
	out.Auto = got.Auto
	return out
}

func (p *threadPrompter) OnApproval(ctx context.Context, req agentboot.ApprovalRequestEvent) (agentboot.ApprovalResponse, error) {
	if req.ToolName == toolSendMessage {
		// Decided here, never asked and never remembered: no card, no "allow
		// for this thread" that could widen it.
		ok, reason := sendMessageAllowed(req.Input)
		return agentboot.ApprovalResponse{Approved: ok, Reason: reason}, nil
	}
	if p.m.builtinToolAllowed(p.threadID, req.ToolName) {
		return agentboot.ApprovalResponse{Approved: true}, nil
	}
	key, scopable := allowKey(req.ToolName, req.Input)
	if scopable && p.m.isAllowed(p.threadID, key) {
		return agentboot.ApprovalResponse{Approved: true}, nil
	}
	id := req.ID
	if id == "" {
		id = uuid.NewString()
	}
	ans, err := p.wait(ctx, db.EvApproval, req.ToolName, describeTool(req.ToolName, req.Input), requestPayload{
		RequestID: id, Tool: req.ToolName, Input: req.Input, Reason: req.Reason, State: "pending",
	})
	if err != nil {
		return agentboot.ApprovalResponse{Approved: false, Reason: "not answered"}, nil
	}
	if ans.Allow && ans.Scope == "thread" && scopable {
		p.m.allow(p.threadID, key)
	}
	reason := ""
	if !ans.Allow {
		reason = "The user denied this action."
		if ans.Answer != "" {
			reason += " " + ans.Answer
		}
	}
	return agentboot.ApprovalResponse{Approved: ans.Allow, Reason: reason}, nil
}

// builtinToolAllowed is the answer for a Projects tool that reached the
// approval prompt anyway (a permission mode or a profile rule the settings
// file does not outrank): the tools are allowed as grantBuiltinTools says. The
// ones that write to GitHub ask on their own card when the project says so
// (Links.gate), so answering here never skips the user.
func (m *Threads) builtinToolAllowed(threadID, tool string) bool {
	if !strings.HasPrefix(tool, builtinToolsRule+"__") {
		return false
	}
	_, err := m.store.GetThread(threadID)
	return err == nil
}

func (p *threadPrompter) OnAsk(ctx context.Context, req agentboot.AskRequestEvent) (agentboot.AskResponse, error) {
	id := req.ID
	if id == "" {
		id = uuid.NewString()
	}
	question := req.Message
	if question == "" {
		question = describeQuestion(req.Input)
	}
	ans, err := p.wait(ctx, db.EvAsk, req.ToolName, question, requestPayload{RequestID: id, Tool: req.ToolName, Input: req.Input, State: "pending"})
	if err != nil {
		return agentboot.AskResponse{Approved: false, Reason: "not answered"}, nil
	}
	if len(ans.Answers) == 0 {
		return agentboot.AskResponse{Approved: false, Reason: "The user declined to answer."}, nil
	}
	// Claude Code reads the answers from the tool's input, keyed by
	// question; without them the call returns with nothing chosen.
	updated := make(map[string]any, len(req.Input)+1)
	maps.Copy(updated, req.Input)
	updated["answers"] = ans.Answers
	return agentboot.AskResponse{Approved: true, UpdatedInput: updated, Response: ans.Answer}, nil
}

// askQuestions lists the question texts of an AskUserQuestion input, in
// order; fallback stands in when the input carries none.
func askQuestions(input map[string]any, fallback string) []string {
	var out []string
	qs, _ := input["questions"].([]any)
	for _, q := range qs {
		if m, ok := q.(map[string]any); ok {
			if s, ok := m["question"].(string); ok && s != "" {
				out = append(out, s)
			}
		}
	}
	if len(out) == 0 && fallback != "" {
		out = []string{fallback}
	}
	return out
}

// settleAsk completes an answer to a question: a typed answer with no
// per-question answers goes to the first question, answers to questions
// that were not asked are dropped, and Answer becomes what the transcript
// shows (the answer itself, or one "question: answer" line each).
func settleAsk(question string, input map[string]any, ans Answer) Answer {
	questions := askQuestions(input, question)
	answers := map[string]string{}
	for _, q := range questions {
		if a := strings.TrimSpace(ans.Answers[q]); a != "" {
			answers[q] = a
		}
	}
	if len(answers) == 0 && len(questions) > 0 {
		if a := strings.TrimSpace(ans.Answer); a != "" {
			answers[questions[0]] = a
		}
	}
	if !ans.Allow && len(ans.Answers) == 0 {
		// Declined: nothing is chosen, whatever the box held.
		answers = map[string]string{}
	}
	var text []string
	for _, q := range questions {
		a, ok := answers[q]
		if !ok {
			continue
		}
		if len(questions) == 1 {
			text = append(text, a)
		} else {
			text = append(text, q+": "+a)
		}
	}
	ans.Answers, ans.Answer = answers, strings.Join(text, "\n")
	if len(answers) == 0 {
		ans.Answers = nil
	}
	return ans
}

func (p *threadPrompter) resolve(requestID string, ans Answer) error {
	if err := p.m.engine.Answer(p.threadID, requestID, toAskAnswer(ans)); err != nil {
		return ErrNoPrompt
	}
	return nil
}

// request returns the transcript event of a pending request, as it was asked.
func (p *threadPrompter) request(requestID string) (db.ThreadEvent, bool) {
	if _, ok := p.m.engine.PendingAsk(p.threadID, requestID); !ok {
		return db.ThreadEvent{}, false
	}
	st := p.state(requestID)
	if st == nil || st.event == nil {
		return db.ThreadEvent{}, false
	}
	return st.opened, true
}

// requests returns the transcript events of every pending request, oldest first.
func (p *threadPrompter) requests() []db.ThreadEvent {
	asks := p.m.engine.PendingAsks(p.threadID)
	out := make([]db.ThreadEvent, 0, len(asks))
	for _, a := range asks {
		if st := p.state(a.ID); st != nil && st.event != nil {
			out = append(out, st.opened)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// describeTool renders a permission request as the concrete thing the
// user is approving (the command, the file), not just the tool name.
func describeTool(tool string, input map[string]any) string {
	pick := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := input[k].(string); ok && v != "" {
				return v
			}
		}
		return ""
	}
	switch tool {
	case "Bash":
		if c := pick("command"); c != "" {
			return msgcat.Text(msgcat.KeyRelayToolRun, firstLine(c, 200))
		}
	case "Write", "Edit", "MultiEdit", "NotebookEdit":
		if f := pick("file_path", "notebook_path"); f != "" {
			return tool + " " + f
		}
	case "WebFetch":
		if u := pick("url"); u != "" {
			return msgcat.Text(msgcat.KeyRelayToolFetch, u)
		}
	}
	if v := pick("command", "file_path", "path", "url", "pattern", "query"); v != "" {
		return tool + ": " + firstLine(v, 200)
	}
	return msgcat.Text(msgcat.KeyRelayToolUse, tool)
}

func describeQuestion(input map[string]any) string {
	if qs, ok := input["questions"].([]any); ok && len(qs) > 0 {
		if q, ok := qs[0].(map[string]any); ok {
			if s, ok := q["question"].(string); ok {
				return s
			}
		}
	}
	return msgcat.Text(msgcat.KeyRelayQuestionFallback)
}

// mcpProfileLabel names the profile in an MCP load failure; the default launch
// has none.
func mcpProfileLabel(profile string) string {
	if profile == "" {
		return ""
	}
	return fmt.Sprintf(" for profile %q", profile)
}
