// Package engine drives Claude Code sessions for a host that shows them on a
// page: it runs each turn (through a resident process when a pool is given,
// one-shot otherwise), turns what the CLI emits into transcript entries,
// holds approvals and questions until the user answers them, and tracks the
// background tasks a process runs between turns.
//
// It owns no storage. A host passes a Store, which receives every
// transcript entry and status change, and keeps its own session records and
// settings. Projects' threads and working-folder sessions are its host. The
// behaviour and the reasons for it are in tingly-box's .design/agentboot-runtime.md.
//
// The public methods are grouped by primitive (tingly-box's
// .design/agentboot-primitives.md): session.go (Open, Release, Restart, Evict,
// Shutdown, RenderSessionConfig), message.go (Start, Retry, Inject),
// control.go (Stop, StopTask, Compact, ContextUsage, SideQuestion,
// RefreshSettings, Support), ask.go (Ask, Answer, Respond and the pending
// asks), event.go (transcript entries) and state.go (Busy, CanRetry,
// AwaitingInput, Injectable, LastActivity, BackgroundTasks). turn.go,
// resident.go, activity.go and tasks.go are the machinery under them.
package engine

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/pool"
	"github.com/tingly-dev/tingly-box/agentboot/transcript"
)

// The transcript vocabulary lives in agentboot/transcript, where an agent
// adapter can produce it without importing the engine; these names keep the
// engine's API as it was.
type (
	// Entry is one transcript entry; see [transcript.Entry].
	Entry = transcript.Entry
	// TurnUsage is the payload of a "usage" entry; see [transcript.TurnUsage].
	TurnUsage = transcript.TurnUsage
	// TaskEvent is the payload of a "task" entry; see [transcript.TaskEvent].
	TaskEvent = transcript.TaskEvent
	TaskUsage = transcript.TaskUsage
	TaskRef   = transcript.TaskRef
	// Image is a picture of a tool result; see [transcript.Image].
	Image = transcript.Image
)

// Transcript entry kinds; see agentboot/transcript.
const (
	KindThinking         = transcript.KindThinking
	KindToolUse          = transcript.KindToolUse
	KindToolResult       = transcript.KindToolResult
	KindApprovalRequest  = transcript.KindApprovalRequest
	KindApprovalResponse = transcript.KindApprovalResponse
	KindAskRequest       = transcript.KindAskRequest
	KindAskResponse      = transcript.KindAskResponse
	KindTask             = transcript.KindTask
	KindUsage            = transcript.KindUsage
	KindCompact          = transcript.KindCompact
	KindSystem           = transcript.KindSystem
	KindError            = transcript.KindError
	KindPromptSuggestion = transcript.KindPromptSuggestion
	KindInputRead        = transcript.KindInputRead
)

// Store is where a host keeps its sessions. The engine writes to it and
// never reads from it.
type Store interface {
	// SetRunning, SetCompleted and SetFailed record a turn's status.
	agentboot.LifecycleStore
	// Append adds an entry to the session's transcript.
	Append(id string, e Entry)
	// SetInterrupted records a turn the user stopped: the session is idle
	// and resumable, with no error.
	SetInterrupted(id string)
}

// Launch builds a turn's launch options when the turn starts: permission
// mode, model, env and settings. The engine fills in the session id,
// resume and the permission prompt. It runs on the turn's goroutine, so it
// may resolve routing and append notes about it.
type Launch func(ctx context.Context) agentboot.ExecutionOptions

// Config wires an Engine to its dependencies.
type Config struct {
	Agent *agentboot.AgentService
	Store Store
	// Pool, if set, drives turns through a long-lived Claude Code process
	// per session instead of spawning one per message. A setup failure
	// always falls back to a one-shot turn; nil keeps every turn one-shot.
	Pool *pool.Pool
	// PermissionMode is the session's current permission mode. A turn
	// Claude Code starts by itself consults it to decide whether its
	// approvals are answered by the host. Optional.
	PermissionMode func(id string) string
	// Prompter, if set, answers a session's approvals and questions in
	// place of the engine's own (which records them in the transcript and
	// waits for Respond). Respond and AwaitingInput then have nothing to
	// act on: the host answers through its prompter. bypassPermissions
	// still approves tool use without asking it. Optional.
	Prompter func(id string) agentboot.Prompter
	// AskHost shows and records the session's approvals and questions (Ask)
	// when the host gives one; without it they are transcript entries,
	// answered through Respond and denied after approvalTimeout. Optional.
	AskHost AskHost
	// OnTurnEnd is called once after every turn, solicited or not, once
	// its status is recorded and the session is free for the next Start.
	// Optional.
	OnTurnEnd func(id string, end TurnEnd)
	// OnLive is called once a session's resident process is registered, the
	// moment Inject can start landing on its running turn. A host uses it to
	// republish whether a message sent now would join the turn, instead of
	// learning it only from a later poll. Optional; also fired when a
	// resident is opened without a turn (a side question), so it must be
	// tolerant of no turn in flight.
	OnLive func(id string)
	// OnUnsolicitedTurn is called when Claude Code starts a turn by itself
	// (a finished background task, or a message it read only after the
	// previous turn's result), on the goroutine that appends the turn's
	// entries and before the first of them: what follows belongs to that
	// turn. Its end is reported through OnTurnEnd with Unsolicited set.
	// Optional.
	OnUnsolicitedTurn func(id string)
	// TurnIdleTimeout cancels a turn that shows no activity for this long
	// (activity.go). Zero uses DefaultTurnIdleTimeout; negative never
	// cancels a silent turn.
	TurnIdleTimeout time.Duration
}

// TurnEnd is how a turn ended.
type TurnEnd struct {
	// Err is the turn's failure; nil when it completed or was stopped.
	Err error
	// Stopped: the user stopped it (Stop, Shutdown).
	Stopped bool
	// NotStarted means cancellation prevented even the first process launch.
	NotStarted bool
	// NotSent: the message never reached Claude, because Claude had just
	// started a turn of its own (a background task finished). The host
	// may send it again once that turn ends.
	NotSent bool
	// Unsolicited: Claude Code started this turn by itself.
	Unsolicited bool
}

// Engine runs the turns of any number of sessions, keyed by session id.
type Engine struct {
	agent          *agentboot.AgentService
	store          Store
	pool           *pool.Pool
	permissionMode func(id string) string
	hostPrompter   func(id string) agentboot.Prompter
	onTurnEnd      func(id string, end TurnEnd)
	onLive         func(id string)
	onUnsolicited  func(id string)
	turnIdle       time.Duration

	mu   sync.Mutex
	runs map[string]*run // session id -> live turn, while one is in flight
	// waiting is a turn Claude Code started by itself while the session's
	// run was still held by another turn: the previous one settling after
	// its result, or a Start that its Send will refuse. It takes that run's
	// place once it is released (releaseRun), so the session never reads as
	// free while Claude works.
	waiting map[string]*run
	// settling tracks callbacks after the engine has released the turn claim.
	settling   map[string]int
	settled    map[string]chan struct{}
	restarting map[string]bool
	// lastTurn remembers each session's latest turn for Retry (turn.go).
	lastTurn map[string]lastTurn
	// residents holds each pooled process: its Conductor and what it was
	// started with, so a changed setting restarts it instead of being
	// silently ignored (resident.go).
	residents map[string]*resident
	// starting counts the processes being launched for each session (State's
	// ProcessStarting).
	starting map[string]int
	// shuttingDown: Shutdown has begun; processes ending now need no note.
	shuttingDown bool
	// opening marks a session whose process is being opened for a side
	// question (no turn). begin waits for it so a message and a side question
	// never open two processes on one session.
	opening map[string]bool
	// sideMu serializes side-question opens; they are rare and short.
	sideMu sync.Mutex
	// live is each session's running background tasks (tasks.go).
	live map[string][]TaskBrief
	// actMu guards activity on its own: Touch is called with mu held.
	actMu     sync.Mutex
	activity  map[string]time.Time // session id -> last sign of life (activity.go)
	prompting map[string]int       // session id -> approvals/questions a host prompter holds (activity.go)
	// promptReleased, set by tests only, runs once a host prompter's wait
	// stops counting (activity.go).
	promptReleased func(id string)
	// asks are each session's pending approvals and questions (asks.go).
	askMu   sync.Mutex
	asks    map[string]*askBook
	askHost AskHost

	stopKeepAlive chan struct{}
	shutdownOnce  sync.Once
}

// run is what Stop and Respond need for a session with a turn in flight.
// It is removed once the turn ends.
type run struct {
	cancel context.CancelFunc
	done   chan struct{} // closed once the turn goroutine has fully exited
	// unsolicited marks a turn Claude Code started by itself (resident.go):
	// no goroutine of ours waits on it, so stopping it means interrupting
	// the process directly.
	unsolicited bool
	stopped     atomic.Bool // the user stopped it, so its error result is expected
	// oneShot: no resident process could take the turn (no pool, the pool
	// full, the launch failed), so it runs on a process of its own.
	oneShot atomic.Bool
	// compact collects the compaction events of a turn started by Compact.
	compact *compactCapture
	// end is how the turn ended; set before done closes.
	end TurnEnd
	// statusMu orders a waiting turn's takeOver with its end, which sets
	// ended: a turn that has ended is not recorded running again.
	statusMu sync.Mutex
	ended    bool
}

var (
	// ErrNoTurn: the session has no turn in flight.
	ErrNoTurn = errors.New("no turn in progress")
	// ErrBusy: the session has a turn in flight.
	ErrBusy = errors.New("a turn is in progress")
	// ErrNotSent: Compact's request never reached the agent, because it had
	// just started a turn of its own. The host's OnTurnEnd already saw this
	// (TurnEnd.NotSent); a host that re-queues on that must not do so again.
	ErrNotSent = errors.New("the agent started a turn of its own first")
	// ErrUnknownRequest: no pending approval or question has that id.
	ErrUnknownRequest = errors.New("no such pending request")
	// ErrTaskNotRunning: the session has no live background task by that id.
	ErrTaskNotRunning = errors.New("task is not running")
)

// New builds an Engine. Call Shutdown when done with it.
func New(cfg Config) *Engine {
	e := &Engine{
		agent:          cfg.Agent,
		store:          cfg.Store,
		pool:           cfg.Pool,
		permissionMode: cfg.PermissionMode,
		hostPrompter:   cfg.Prompter,
		askHost:        cfg.AskHost,
		onTurnEnd:      cfg.OnTurnEnd,
		onLive:         cfg.OnLive,
		onUnsolicited:  cfg.OnUnsolicitedTurn,
		waiting:        map[string]*run{},
		turnIdle:       cfg.TurnIdleTimeout,
		runs:           map[string]*run{},
		settling:       map[string]int{},
		settled:        map[string]chan struct{}{},
		restarting:     map[string]bool{},
		lastTurn:       map[string]lastTurn{},
		residents:      map[string]*resident{},
		opening:        map[string]bool{},
		starting:       map[string]int{},
		live:           map[string][]TaskBrief{},
		stopKeepAlive:  make(chan struct{}),
	}
	if e.pool != nil {
		go e.keepAlive(e.stopKeepAlive)
	}
	return e
}

// releaseRun ends id's run claim; a turn Claude Code started meanwhile
// takes it over and is returned (see takeOver). The caller holds e.mu.
func (e *Engine) releaseRun(id string) *run {
	delete(e.runs, id)
	w := e.waiting[id]
	if w != nil {
		delete(e.waiting, id)
		e.runs[id] = w
	}
	return w
}

// takeOver records the turn that took id's released run over as running,
// once the previous turn's end has been reported (its host may have recorded
// the session idle), unless that turn has ended by now.
func (e *Engine) takeOver(id string, w *run) {
	w.statusMu.Lock()
	defer w.statusMu.Unlock()
	if !w.ended {
		e.store.SetRunning(id)
	}
}

func (e *Engine) appendSystem(id, text string) {
	e.store.Append(id, Entry{Kind: KindSystem, Content: text, Timestamp: time.Now()})
}

func (e *Engine) appendError(id, text string) {
	e.store.Append(id, Entry{Kind: KindError, Content: text, Timestamp: time.Now()})
}

func (e *Engine) turnEnded(id string, end TurnEnd) {
	if e.onTurnEnd != nil {
		e.onTurnEnd(id, end)
	}
}

// startSettling records a host callback before releasing the turn claim.
func (e *Engine) startSettling(id string) {
	if e.settling[id] == 0 {
		e.settled[id] = make(chan struct{})
	}
	e.settling[id]++
}

func (e *Engine) finishSettling(id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.settling[id]--
	if e.settling[id] == 0 {
		close(e.settled[id])
		delete(e.settled, id)
		delete(e.settling, id)
	}
}
