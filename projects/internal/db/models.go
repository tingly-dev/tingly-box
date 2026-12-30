// Package db owns persistence for tingly-project: the gorm models and the
// Store that every HTTP module and the project runtime read and write through.
package db

import (
	"time"
)

// Repo describes a project directory. Empty Kind and WorkspaceMode are legacy
// Git entries whose mode comes from the project's DisableWorktree setting.
type Repo struct {
	Path          string `json:"path"`
	BaseBranch    string `json:"base_branch"`
	Kind          string `json:"kind,omitempty" enum:"git,directory"`
	WorkspaceMode string `json:"workspace_mode,omitempty" enum:"shared,worktree"`
	// RemoteURL is the web page of the repository's remote (origin, else the
	// first one), read when the directory was added; empty when it has none
	// or its shape is not one a browser can open.
	RemoteURL string `json:"remote_url,omitempty"`
}

const (
	RepoGit           = "git"
	RepoDirectory     = "directory"
	WorkspaceShared   = "shared"
	WorkspaceWorktree = "worktree"
)

// EffectiveRepo returns the meaning of a directory, including legacy defaults.
func (p *Project) EffectiveRepo(r Repo) Repo {
	if r.Kind == "" {
		r.Kind = RepoGit
	}
	if r.Kind == RepoDirectory {
		r.WorkspaceMode = WorkspaceShared
	} else if r.WorkspaceMode == "" {
		if p.DisableWorktree {
			r.WorkspaceMode = WorkspaceShared
		} else {
			r.WorkspaceMode = WorkspaceWorktree
		}
	}
	return r
}

// PrimaryRepo returns the configured primary directory, or the historical first.
func (p *Project) PrimaryRepo() *Repo {
	if len(p.Repos) == 0 {
		return nil
	}
	for i := range p.Repos {
		if p.Repos[i].Path == p.PrimaryRepoPath {
			return &p.Repos[i]
		}
	}
	return &p.Repos[0]
}

// ApplyDirectoryDefaults materializes legacy defaults in memory only. A
// project with no directories gets an empty list, not nil, so it reaches the
// web client as [] and not null.
func (p *Project) ApplyDirectoryDefaults() {
	if p.Repos == nil {
		p.Repos = []Repo{}
	}
	for i, r := range p.Repos {
		p.Repos[i] = p.EffectiveRepo(r)
	}
	if primary := p.PrimaryRepo(); primary != nil {
		p.PrimaryRepoPath = primary.Path
	}
}

// Project is one ongoing stream of work: a goal, standing instructions, the
// repositories threads work in, and the coordinator conversation that routes
// work to threads. Memory and library files live on disk in the project dir.
//
// A Project of type folder is a plain folder: no goal, memory or main thread,
// just a path and the threads that work in it. See
// .design/projects-sessions.md.
type Project struct {
	ID string `gorm:"primaryKey;size:36" json:"id"`
	// Type is project or folder.
	Type string `gorm:"size:20;not null;default:project;index" json:"type"`
	// Path is a folder project's canonical path; empty for a project. A folder
	// can have several groups with the same path, told apart by id and Name
	// (.design/workdir-groups.md).
	Path string `gorm:"size:1000" json:"path,omitempty"`
	// MainThreadID is the project's conversation, the thread its coordinator
	// talks in; empty for a folder.
	MainThreadID string `gorm:"size:36" json:"main_thread_id,omitempty"`
	// ThreadSeqWatermark is the highest thread number ever handed out in this
	// project (see CreateThread). Deleting a thread never lowers it, so #N is
	// never reused. It is read-only to GORM (->): a settings save that holds an
	// older copy of the project can never put an older watermark back, which
	// would hand out a number twice. Only CreateThread's own UPDATE and the
	// migration's backfill write it.
	ThreadSeqWatermark int    `gorm:"->;not null;default:0" json:"-"`
	Name               string `gorm:"size:200;not null" json:"name"`
	Goal               string `gorm:"type:text" json:"goal"`
	Instructions       string `gorm:"type:text" json:"instructions"`
	Repos              []Repo `gorm:"serializer:json;type:text" json:"repos"`
	PrimaryRepoPath    string `gorm:"type:text" json:"primary_repo_path,omitempty"`
	// ThreadProfile, ThreadModel, ThreadEffort and ThreadPermissionMode are the
	// defaults a new thread starts with: copied onto the thread, not followed.
	// CoordinatorModel / ThreadModel are empty for "connection default".
	// CoordinatorEffort / ThreadEffort are the thinking effort beside each of
	// them (project.Efforts); empty for the endpoint's default.
	CoordinatorProfile string `gorm:"size:200" json:"coordinator_profile"`
	ThreadProfile      string `gorm:"size:200" json:"thread_profile"`
	CoordinatorModel   string `gorm:"size:200" json:"coordinator_model"`
	ThreadModel        string `gorm:"size:200" json:"thread_model"`
	CoordinatorEffort  string `gorm:"size:32" json:"coordinator_effort"`
	ThreadEffort       string `gorm:"size:32" json:"thread_effort"`
	// CoordinatorPrompt replaces the built-in system prompt of the project's
	// coordinator (project.CoordinatorPrompt); empty follows the built-in one.
	// It is read and written on its own route, so it stays out of the project
	// JSON every list carries.
	CoordinatorPrompt string `gorm:"type:text" json:"-"`
	// OutputStyle is how the project's agents write their messages, above all
	// the last one of each turn: "" (their own way), a preset (concise,
	// detailed, report) or custom (OutputStyleText). See project.OutputStyleFor.
	OutputStyle string `gorm:"size:32" json:"output_style"`
	// OutputStyleText is the custom style's text. It is kept while a preset is
	// picked, so switching back does not lose it, and like CoordinatorPrompt it
	// stays out of the project JSON.
	OutputStyleText string `gorm:"type:text" json:"-"`
	// OutputStyleScope says who follows the style: "" both the coordinator and
	// the threads, "threads" or "coordinator".
	OutputStyleScope string `gorm:"size:16" json:"output_style_scope"`
	// CoordinatorAutoAnswer says when the coordinator answers its own decision
	// card with the recommended option, without the user: off, delay,
	// delay:<minutes> or now, the same values a thread's AutoAnswer takes.
	// Empty is off: unlike a worker thread, the coordinator never answers for
	// the user until they turn it on here.
	CoordinatorAutoAnswer string `gorm:"size:20" json:"coordinator_auto_answer"`
	// CoordinatorAutoAnswerSince is when the setting was last turned on (from
	// off to any other value). Only cards asked at or after it are answered:
	// the backlog from before stays for the user, after a restart too.
	CoordinatorAutoAnswerSince *time.Time `json:"coordinator_auto_answer_since,omitempty"`
	// DecisionExpiryHours closes a decision card that waited this many hours
	// unanswered, as expired (kept in the conversation). Zero, the default, is
	// off: cards wait for the user.
	DecisionExpiryHours int `json:"decision_expiry_hours"`
	// ThreadAutoAnswer is the auto-answer setting copied onto each new thread
	// (a thread's AutoAnswer values). Empty leaves a new thread on its kind's
	// default, what threads did before the setting.
	ThreadAutoAnswer string `gorm:"size:20" json:"thread_auto_answer"`
	// AutoStartRequests lets proposals a thread asked for (through
	// notify_coordinator) start without the user, as running slots free.
	// Off, the default, leaves the proposal card for the user. See
	// .design/automation-settings.md.
	AutoStartRequests bool `json:"auto_start_requests"`
	// AutoReopen lets reopen_thread reopen a resolved thread and send its
	// message at once, instead of asking on a card. Off, the default: the
	// user sees every reopen. See .design/thread-lifecycle-tools.md.
	AutoReopen bool `json:"auto_reopen"`
	// SkillsRepoOff and SkillsHomeOff stop the composer from offering the
	// skills found in a thread's working directory and in the user's home
	// directory (.design/composer-skills.md). Both read false, the default,
	// so existing projects keep reading them.
	SkillsRepoOff bool `json:"skills_repo_off"`
	SkillsHomeOff bool `json:"skills_home_off"`
	// PromptSuggestions runs the coordinator and threads with Claude Code's
	// next-prompt suggestions: after a turn it predicts what the user will
	// type, and the composer offers it. Off, the default: each suggestion is
	// one more model request per turn.
	PromptSuggestions bool `json:"prompt_suggestions"`
	// ThreadPermissionMode is the Claude Code permission mode threads run in.
	ThreadPermissionMode string `gorm:"size:40" json:"thread_permission_mode"`
	// ThreadSandbox is the sandbox runtime threads run in (a name in the
	// sandbox registry); empty runs them on the host.
	ThreadSandbox string `gorm:"size:20" json:"thread_sandbox"`
	// ThreadMemoryBytes, ThreadTasks and ThreadCPU (thousandths of a core) are
	// what one thread may use in a sandbox; zero leaves that one unlimited.
	ThreadMemoryBytes int64 `json:"thread_memory_bytes"`
	ThreadTasks       int   `json:"thread_tasks"`
	ThreadCPU         int   `json:"thread_cpu"`
	// ThreadGitHubAccess is the setting GitHubAuto replaced (allow, the default
	// also when empty, or ask); it is read once, to migrate a project to it.
	ThreadGitHubAccess string `gorm:"size:10" json:"thread_github_access,omitempty"`
	// GitHubAuto are the groups of GitHub actions (project.GitHubGroups) that
	// threads' tools may do without asking the user; any other call asks on a
	// card. A new project has none; a project from before the setting was
	// migrated to what thread_github_access gave it.
	GitHubAuto []string `gorm:"column:github_auto;serializer:json" json:"github_auto"`
	// NotifyPRConflicts sends the coordinator a pr_conflicts event when a
	// thread's PR enters merge conflicts. Off (the default, and what a project
	// from before the setting gets): the conflict shows on the thread's card,
	// where the user resolves it, and the coordinator is not woken.
	NotifyPRConflicts bool `json:"notify_pr_conflicts"`
	// DisableWorktree makes new threads share the selected repository checkout.
	DisableWorktree bool `json:"disable_worktree,omitempty"`
	// MaxRunningThreads caps how many of the project's threads run at once
	// (1..100); the rest wait their turn. A project starts at
	// DefaultMaxRunningThreads, and Open gives rows from before the field the
	// same. A folder does not use it.
	MaxRunningThreads int `json:"max_running_threads"`
	// ConfigJSON is the project's one wide config field (project_config.go):
	// settings that belong to this project but do not need a column of their
	// own, starting with the notification preferences. It is stored sparse and
	// read through ParseProjectConfig, never as text.
	ConfigJSON string `gorm:"column:config_json;type:text" json:"-"`
	// Config is ConfigJSON as the API shows it: every setting present, with the
	// defaults applied. It is filled when a project is read for a response and
	// never stored; a project published without it (a memory change, a delete)
	// leaves the reader's copy of the config alone.
	Config     *ProjectConfig `gorm:"-" json:"config,omitempty"`
	Paused     bool           `json:"paused"`
	Starred    bool           `json:"starred"`
	ArchivedAt *time.Time     `json:"archived_at,omitempty"`
	// DeletedAt marks a deleted project: a soft delete that hides it from
	// everything the app reads (GetProject, lists, routing, schedules) while
	// its rows stay, so the cleanup view can say what is left on disk and
	// Restore can bring it back. It is read-only to GORM (->): a settings save
	// holding an older copy can never undelete a project; only
	// SetProjectDeleted writes it. See .design/project-deletion.md.
	DeletedAt *time.Time `gorm:"->;index" json:"deleted_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// DefaultThreadPermissionMode is the permission mode a thread starts in when
// its project names none.
const DefaultThreadPermissionMode = "auto"

// legacyThreadPermissionMode is what rows from before threads pinned a mode were backfilled with; the default has since moved to auto, but those threads keep this.
const legacyThreadPermissionMode = "acceptEdits"

// DefaultMaxRunningThreads is how many threads a project runs at once until
// its owner changes it.
const DefaultMaxRunningThreads = 4

// Project types.
const (
	ProjectProject = "project"
	ProjectFolder  = "folder"
)

// Event sources: where an event came from. Empty is the web.
const (
	SourceIM       = "im"     // an IM chat (SourcePlatform, SourceChatID)
	SourceThread   = "thread" // another thread (SourceRef is its id)
	SourceSystem   = "system"
	SourceSchedule = "schedule" // a project schedule (SourceRef is the schedule id)
)

// Source roles: how far an IM sender may go. A group chat that cannot be
// classified is unknown, and schedule writes fail closed rather than guess.
const (
	SourceRolePrivileged = "privileged"
	SourceRoleMember     = "member"
	SourceRoleUnknown    = "unknown"
)

// Thread agents: who runs a thread.
const (
	AgentLLM        = "llm"         // a project's main thread: the coordinator's loop
	AgentClaudeCode = "claude-code" // a Claude Code session
)

// Thread statuses, matching the Overview groups.
const (
	ThreadWorking = "working"
	ThreadWaiting = "waiting"
	// ThreadFailed: the last turn ended in an error; the user can send a
	// message to continue. WaitReason holds the error.
	ThreadFailed   = "failed"
	ThreadReady    = "ready"
	ThreadIdle     = "idle"
	ThreadResolved = "resolved"
)

// What a waiting thread waits for (Thread.WaitKind).
const (
	WaitApproval = "approval" // a permission request
	WaitAsk      = "ask"      // a question
)

// RestingStatus is where an open thread rests when nothing runs and nothing
// waits on the user: ready while its branch has commits that were not merged
// from the Overview, idle otherwise. It is the one rule for it; see
// projects/.design/thread-lifecycle.md.
func RestingStatus(t *Thread) string {
	if t.CommitsAhead > 0 && t.MergedAt == nil {
		return ThreadReady
	}
	return ThreadIdle
}

// Thread is the one unit of conversation: a project's main thread (the
// coordinator's loop, agent llm), a worker on its own branch (parent_id is the
// main thread) or a Claude Code session in a folder project. See
// .design/projects-sessions.md.
type Thread struct {
	ID        string `gorm:"primaryKey;size:36" json:"id"`
	ProjectID string `gorm:"size:36;index;not null" json:"project_id"`
	// ParentID is the main thread a worker was started from; empty for a
	// main thread and for a folder's threads.
	ParentID string `gorm:"size:36;index" json:"parent_id,omitempty"`
	// Seq numbers the project's threads from 1, never reused (0: a main thread).
	// It is assigned at creation from the project's watermark and never changes;
	// a deleted thread's number is retired, not handed to the next thread.
	Seq int `json:"seq"`
	// Agent is llm or claude-code.
	Agent  string `gorm:"size:20" json:"agent"`
	Title  string `gorm:"size:300" json:"title"`
	Task   string `gorm:"type:text" json:"task"`
	Status string `gorm:"size:20;index" json:"status"`
	// RunningTasks is how many background tasks (commands, subagents) the
	// thread's process runs right now. It is read from the live process when a
	// thread is sent out, never stored: the set dies with the process.
	RunningTasks int `gorm:"-" json:"running_tasks"`
	// BackgroundTasks are those tasks, as the process last reported them,
	// read with RunningTasks and never stored: a thread frame carries them,
	// so a page that shows them does not read the thread again when the set
	// changes. Empty (left out) when none run.
	BackgroundTasks []LiveTask `gorm:"-" json:"background_tasks,omitempty"`
	// Insertable is true while a message sent now would join the turn in
	// flight (a turn runs on a process whose agent reads input mid-turn). It
	// is read from the live process like RunningTasks and never stored; when
	// it is false a message sent while the thread works waits for the next
	// turn, whatever mode was asked for.
	Insertable bool `gorm:"-" json:"insertable"`
	// Queue is where the thread's turn waits for a running slot while Queued
	// (the project's thread concurrency limit is reached). It is read from the
	// live limiter like RunningTasks and never stored.
	Queue *ThreadQueue `gorm:"-" json:"queue,omitempty"`
	// Links are the issues and PRs the thread touched through its tools. They
	// are a JSON column of this row that SaveThread leaves alone: only
	// UpdateThreadLinks and what is built on it write it.
	Links []ThreadLink `gorm:"serializer:json;type:text" json:"links,omitempty"`
	// Grants are what the user allowed the thread when it asked with
	// request_permission (see UpdateThreadGrants, which alone writes them).
	Grants []ThreadGrant `gorm:"serializer:json;type:text" json:"grants,omitempty"`
	// WaitReason says why a waiting thread needs the user.
	WaitReason string `gorm:"type:text" json:"wait_reason,omitempty"`
	// WaitKind is what a waiting thread waits for (WaitApproval, WaitAsk), read
	// from its pending requests; empty when it waits for something else, or is
	// not waiting. Never stored: it is filled in by Threads.Annotate, so the
	// browser can tell an approval from a question without a second request.
	WaitKind string `gorm:"-" json:"wait_kind,omitempty"`
	// Queued is true while a working thread's turn waits for a free slot under
	// its project's running limit; it has not started yet.
	Queued bool `json:"queued,omitempty"`
	// Origin is coordinator, suggestion or user.
	Origin     string `gorm:"size:20" json:"origin"`
	RepoPath   string `gorm:"type:text" json:"repo_path,omitempty"`
	BaseBranch string `gorm:"size:200" json:"base_branch,omitempty"`
	Branch     string `gorm:"size:200" json:"branch,omitempty"`
	// Cwd is the directory the agent runs in: the folder itself for a folder
	// thread, the thread's worktree or scratch directory for a worker, the
	// project directory for a main thread.
	Cwd       string `gorm:"type:text" json:"cwd"`
	SessionID string `gorm:"size:64" json:"session_id,omitempty"`
	// ForkFrom and ForkAt are set on a fork until its first turn: that
	// launch creates SessionID as a fork of the session ForkFrom, cut at its
	// message ForkAt (agentboot ExecutionOptions.ForkFrom / ForkAt).
	ForkFrom string `gorm:"size:64" json:"-"`
	ForkAt   string `gorm:"size:64" json:"-"`
	// ImportedFrom is the Claude Code session, started in a terminal, this
	// thread was imported from (see project.LoadLocalSession): its own
	// session is a fork of that one. Empty otherwise.
	ImportedFrom string `gorm:"size:64;index" json:"imported_from,omitempty"`
	// Model is the observed model for a project worker, or a folder thread's
	// selected launch model. Never use a worker's observation as its choice.
	Model string `gorm:"size:200" json:"model,omitempty"`
	// ReportedModel is the model reported by the last turn, never a launch fallback.
	ReportedModel string `gorm:"size:200" json:"reported_model,omitempty"`
	// ProfileOverride, ModelOverride, EffortOverride and PermissionMode are a
	// project worker's own launch settings. They are copied from the project's
	// thread defaults at start. After a bulk reset, nil profile + empty model
	// follows both project defaults until an explicit worker choice.
	// Empty model and effort mean the profile's (or connection's) default.
	// ModelOverride is the requested model; folder threads keep theirs in Model.
	// PermissionMode is empty only for a folder thread that follows its folder.
	ProfileOverride *string `gorm:"size:200" json:"profile_override"`
	ModelOverride   string  `gorm:"size:200" json:"model_override,omitempty"`
	EffortOverride  string  `gorm:"size:32" json:"effort_override,omitempty"`
	PermissionMode  string  `gorm:"size:40" json:"permission_mode,omitempty"`
	LastReport      string  `gorm:"type:text" json:"last_report,omitempty"`
	CommitsAhead    int     `json:"commits_ahead"`
	FilesChanged    int     `json:"files_changed"`
	Uncommitted     bool    `json:"uncommitted"`
	Turns           int     `json:"turns"`
	// InputTokens is every prompt token sent, cache hits and writes included;
	// CacheReadTokens and CacheWriteTokens say how much of it they were.
	InputTokens      int64 `json:"input_tokens"`
	OutputTokens     int64 `json:"output_tokens"`
	CacheReadTokens  int64 `json:"cache_read_tokens"`
	CacheWriteTokens int64 `json:"cache_write_tokens"`
	// ContextTokens is how full the context was on the last turn's last call;
	// ContextWindow is the model's window when Claude Code reported it (0: unknown).
	ContextTokens int64 `json:"context_tokens"`
	ContextWindow int   `json:"context_window"`
	// LastTurnMS and LastTurnAt are how long the last turn took and when it ended.
	LastTurnMS int64      `json:"last_turn_ms"`
	LastTurnAt *time.Time `json:"last_turn_at,omitempty"`
	// Profile is a folder thread's launch profile, named by the host
	// (Tingly Box: a Claude Code profile); empty for the host's default.
	Profile string `gorm:"size:100" json:"profile,omitempty"`
	// AutoAnswer says when a question with a suggested answer is answered
	// without the user: off, delay, delay:<minutes> or now. Empty is the kind's default
	// (delay for a project thread, off for a folder thread).
	AutoAnswer string `gorm:"size:10" json:"auto_answer,omitempty"`
	// AutoAnswerSince is when the user last turned AutoAnswer on from off;
	// questions asked before it wait for the user. Nil when the thread's
	// questions were never off (a project thread's default).
	AutoAnswerSince *time.Time `json:"auto_answer_since,omitempty"`
	// HeadBranch is the branch a folder thread's folder is on, read when
	// the session starts and after each turn; empty outside a repository.
	HeadBranch string `gorm:"size:200" json:"head_branch,omitempty"`
	// MergedAt is set when the branch was merged from the Overview.
	MergedAt   *time.Time `json:"merged_at,omitempty"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
	// PinnedAt is when the user pinned the thread to the top of its Overview
	// (newest pin first), or nil when it is not pinned. It is read-only to
	// GORM (->): only SetThreadPinned writes it, so a status or settings save
	// holding an older copy of the row can never move a pin.
	PinnedAt *time.Time `gorm:"->;index" json:"pinned_at,omitempty"`
	// ArchivedAt hides a folder session from active work without resolving it.
	ArchivedAt *time.Time `gorm:"index" json:"archived_at,omitempty"`
	// WorktreeFreedAt is when the thread's worktree was freed (archive). Cwd
	// still names the old path, so restore can rebuild the worktree there.
	WorktreeFreedAt *time.Time `json:"worktree_freed_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// Thread event kinds.
const (
	EvBtwUser      = "btw_user"
	EvBtwAssistant = "btw_assistant"
	EvUser         = "user"        // a message to the thread (from the user or the coordinator)
	EvAssistant    = "assistant"   // the thread's text
	EvFile         = "file"        // a file published by the thread
	EvToolUse      = "tool_use"    // a tool call (content: tool name, payload: input)
	EvToolResult   = "tool_result" // a tool's output
	EvApproval     = "approval"    // a permission request (payload: request + answer)
	EvAsk          = "ask"         // a question for the user
	EvSystem       = "system"      // lifecycle notes
	// EvQueued is a message the user chose to send after the running turn,
	// held until then (payload: state "held", "sent" or "removed", and the
	// attachments). A held one shows above the composer; sending it adds the
	// EvUser entry.
	EvQueued = "queued"
	EvError  = "error"
	// The project conversation (a main thread's events).
	EvThreadStarted = "thread_started" // the coordinator started threads (payload: thread ids)
	EvSuggestions   = "suggestions"    // the coordinator proposed threads (payload: suggestions)
	EvDecision      = "decision"       // the coordinator asked the user to pick an option (payload: the decision)
	EvThreadUpdate  = "thread_update"  // a thread finished, failed or needs input
	EvReport        = "report"         // end-of-turn summary sent to the coordinator
	// Kept for folder threads only (their pages render subagents and
	// background tasks; project threads still show the plain transcript).
	EvTask  = "task"  // a task event of a subagent or background command (payload: the event)
	EvUsage = "usage" // one turn's token usage (payload: the usage)
	// EvCommand is a slash command's outcome, one card updated in place
	// (payload: name, state running|ok|failed, and the command's figures).
	EvCommand = "command"
)

// ThreadEvent is one step of a thread's transcript.
type ThreadEvent struct {
	StarredAt *time.Time `json:"-"` // Shared bookmark metadata, independent of transcript synchronization.
	ID        string     `gorm:"primaryKey;size:36" json:"id"`
	ThreadID  string     `gorm:"size:36;index;not null" json:"thread_id"`
	Kind      string     `gorm:"size:20;not null" json:"kind"`
	Content   string     `gorm:"type:text" json:"content"`
	Payload   string     `gorm:"type:text" json:"payload,omitempty"`
	// Source says where a user event came from: empty for the web, im,
	// thread (SourceRef is the sending thread) or system.
	Source         string `gorm:"size:10" json:"source,omitempty"`
	SourceRef      string `gorm:"size:36" json:"source_ref,omitempty"`
	SourcePlatform string `gorm:"size:40" json:"source_platform,omitempty"`
	SourceChatID   string `gorm:"size:200" json:"source_chat_id,omitempty"`
	// SourceRole, SourceGroup and SourceActor audit an IM message: the sender's
	// role at delivery time (privileged, member or unknown), whether the chat is
	// a group, and who sent it. They are empty for the web.
	SourceRole  string `gorm:"size:20" json:"source_role,omitempty"`
	SourceGroup bool   `json:"source_group,omitempty"`
	SourceActor string `gorm:"size:300" json:"source_actor,omitempty"`
	// RequestID ties a tool call to its result and task events.
	RequestID string `gorm:"size:100" json:"request_id,omitempty"`
	// Parent is the Agent call whose subagent produced this event; empty for
	// the main conversation.
	Parent    string    `gorm:"size:100;index" json:"parent,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	// UpdatedAt moves on every write (an approval answered changes an old
	// event), in UTC; a page catches up with ?since= on it.
	UpdatedAt time.Time `gorm:"index" json:"updated_at"`
	// Clipped says a read cut this event's long tool output or input
	// (project.ClipEvents); reading its call (?call=) returns it whole. Never
	// stored.
	Clipped bool `gorm:"-" json:"clipped,omitempty"`
}

// Conversation is a standalone chat, outside any project.
type Conversation struct {
	ID        string    `gorm:"primaryKey;size:36" json:"id"`
	Title     string    `gorm:"size:300" json:"title"`
	Model     string    `gorm:"size:200" json:"model"`
	Starred   bool      `json:"starred"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Message roles.
const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleSystem    = "system"
)

// Message is one turn in a standalone chat.
type Message struct {
	ID             string    `gorm:"primaryKey;size:36" json:"id"`
	ConversationID string    `gorm:"size:36;index;not null" json:"conversation_id"`
	Role           string    `gorm:"size:20;not null" json:"role"`
	Content        string    `gorm:"type:text" json:"content"`
	Model          string    `gorm:"size:200" json:"model,omitempty"`
	InputTokens    int       `json:"input_tokens,omitempty"`
	OutputTokens   int       `json:"output_tokens,omitempty"`
	StopReason     string    `gorm:"size:50" json:"stop_reason,omitempty"`
	Error          string    `gorm:"type:text" json:"error,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

// Setting is a key/value row holding a JSON-encoded settings section.
type Setting struct {
	Key       string `gorm:"primaryKey;size:100"`
	Value     string `gorm:"type:text"`
	UpdatedAt time.Time
}

// ChannelBinding says which thread an IM chat talks to: one row per
// (platform, chat). A thread can have many chats; a chat has exactly one
// binding, and binding it again moves it.
type ChannelBinding struct {
	ID       string `gorm:"primaryKey;size:36" json:"id"`
	Platform string `gorm:"size:40;not null;uniqueIndex:idx_channel_chat" json:"platform"`
	ChatID   string `gorm:"size:200;not null;uniqueIndex:idx_channel_chat" json:"chat_id"`
	BotUUID  string `gorm:"size:100" json:"bot_uuid,omitempty"`
	// ChatTitle is a display name for the chat, when the caller knows one.
	ChatTitle string `gorm:"size:300" json:"chat_title"`
	ThreadID  string `gorm:"size:36;index" json:"thread_id"`
	// TargetProjectID identifies the bound project or folder independently of
	// ThreadID, which follows the chat's current focus.
	TargetProjectID string `gorm:"size:36;index" json:"target_project_id,omitempty"`
	// TargetThreadID is set only when explicitly binding a folder session.
	TargetThreadID string `gorm:"size:36" json:"target_thread_id,omitempty"`
	// NewThread makes the chat's next message start a new thread in the
	// folder of ThreadID instead of continuing it (/new in a folder chat).
	NewThread bool `gorm:"not null;default:false" json:"-"`
	// Folder, when set, is a folder (an absolute path) the chat's next
	// message starts a new thread in, the chat moving there: a chat that never
	// talked yet (ThreadID empty) or one that changed folder (/cd).
	Folder string `gorm:"size:1000" json:"folder,omitempty"`
	// Profile is the launch profile a chat that never talked starts its
	// first thread under: the profile of the bot that brought it in. Later
	// threads keep the profile of the one before.
	Profile string `gorm:"size:100" json:"-"`
	// Verbose makes the chat also hear each step of its thread's turns (what
	// it says between tool calls, and each call), not only the reply.
	Verbose bool `gorm:"not null;default:false" json:"verbose"`
	// ProjectID is the thread's project, filled in when read.
	ProjectID   string    `gorm:"->;-:migration" json:"project_id"`
	FocusTitle  string    `gorm:"->;-:migration" json:"focus_title,omitempty"`
	FocusSeq    int       `gorm:"->;-:migration" json:"focus_seq,omitempty"`
	FocusAgent  string    `gorm:"->;-:migration" json:"focus_agent,omitempty"`
	TargetTitle string    `gorm:"->;-:migration" json:"target_title,omitempty"`
	TargetSeq   int       `gorm:"->;-:migration" json:"target_seq,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// EventRole is the role a conversation event plays in the coordinator's
// history (what a project message's role used to say).
func EventRole(kind string) string {
	switch kind {
	case EvUser:
		return RoleUser
	case EvThreadUpdate:
		return RoleSystem
	}
	return RoleAssistant
}

// Usage is what one turn spent, as it lands on a thread.
type Usage struct {
	// Input counts every prompt token, cached ones included.
	Input, Output, CacheRead, CacheWrite int64
	ContextTokens                        int64
	ContextWindow                        int
	DurationMS                           int64
}

// AddUsage adds a finished turn's usage to the thread. The context figures
// are the latest turn's, and a turn that never reached the model leaves them.
func (t *Thread) AddUsage(u Usage, at time.Time) {
	t.InputTokens += u.Input
	t.OutputTokens += u.Output
	t.CacheReadTokens += u.CacheRead
	t.CacheWriteTokens += u.CacheWrite
	if u.ContextTokens > 0 {
		t.ContextTokens = u.ContextTokens
	}
	if u.ContextWindow > 0 {
		t.ContextWindow = u.ContextWindow
	}
	t.LastTurnMS = u.DurationMS
	t.LastTurnAt = &at
}

// LiveTask is one background task (a command, a subagent) of a thread's live
// process (Thread.BackgroundTasks).
type LiveTask struct {
	TaskID      string `json:"task_id"`
	TaskType    string `json:"task_type"`
	Description string `json:"description"`
}

// ThreadQueue is where a queued thread's turn waits: Position 1 starts next,
// of Waiting in line, while Running of Limit turns run.
type ThreadQueue struct {
	Position int `json:"position"`
	Waiting  int `json:"waiting"`
	Running  int `json:"running"`
	Limit    int `json:"limit"`
}
