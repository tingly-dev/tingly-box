// Package thread serves threads, by thread id whatever their project's type:
// a thread's state and events, messages to it (the one Send), approvals,
// settings, background tasks, attachments and review actions. Listing and
// creating threads is project-scoped (/projects/:id/threads); a thread itself
// is /projects/threads/:id.
package thread

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	rt "github.com/tingly-dev/tingly-box/projects/internal/project"
	"github.com/tingly-dev/tingly-box/projects/internal/project/gitcli"
	"github.com/tingly-dev/tingly-box/projects/internal/project/links"
	"github.com/tingly-dev/tingly-box/projects/internal/server/module"
	"github.com/tingly-dev/tingly-box/projects/internal/server/module/apierr"
	"github.com/tingly-dev/tingly-box/swagger"
)

// ThreadsResponse lists a project's threads, most recently updated first. The
// main thread is the project's conversation and is not in it.
type ThreadsResponse struct {
	Threads []db.Thread `json:"threads"`
}

// CreateThreadRequest starts a thread in a folder project. A project's own
// threads are started by its main thread.
type CreateThreadRequest struct {
	// Content is the first message; it may be empty when attachments are sent.
	Content string `json:"content"`
	// Attachments are paths returned by the project's attachments upload.
	Attachments []string `json:"attachments,omitempty"`
	Title       string   `json:"title,omitempty"`
	// Model is empty for the host's default.
	Model string `json:"model,omitempty"`
	// Effort applies to the first turn; empty uses the CLI default.
	Effort string `json:"effort,omitempty" enum:",low,medium,high,max"`
	// PermissionMode is empty to inherit the default (acceptEdits).
	PermissionMode string `json:"permission_mode,omitempty"`
	// Profile is the host's launch profile; empty for its default. Only
	// hosts with profiles (Tingly Box) accept one.
	Profile string `json:"profile,omitempty"`
}

// LocalSessionsResponse lists the Claude Code sessions of one of the
// project's directories, most recently written first.
type LocalSessionsResponse struct {
	// Dir is the directory read: the folder, or the project directory asked
	// for (its primary when none was).
	Dir      string            `json:"dir"`
	Sessions []rt.LocalSession `json:"sessions"`
}

// LoadLocalSessionRequest imports a Claude Code session as a thread.
type LoadLocalSessionRequest struct {
	SessionID string `json:"session_id" binding:"required"`
	// Dir is the session's directory: one of the project's shared
	// directories (empty for the primary); ignored for a folder.
	Dir string `json:"dir,omitempty"`
	// Force imports a session that looks open in Claude Code.
	Force bool `json:"force,omitempty"`
}

// ThreadDetailResponse is a thread as it is now.
type ThreadDetailResponse struct {
	Thread          db.Thread           `json:"thread"`
	Running         bool                `json:"running"`
	BackgroundTasks []rt.BackgroundTask `json:"background_tasks"`
}

// EventsResponse is a thread's events, oldest first. For a main thread they
// are the project conversation.
type EventsResponse struct {
	Events []db.ThreadEvent `json:"events"`
	// More says older events were left out (with limit).
	More bool `json:"more"`
}

// RequestsResponse is what a thread is waiting on: its pending approvals and
// questions as the transcript entries that asked them, oldest first.
type RequestsResponse struct {
	Requests []db.ThreadEvent `json:"requests"`
}

// DecisionsResponse is a thread's decision cards, newest first: with pending
// only those still waiting for an answer (neither answered nor closed), so a
// status bar can list them without reading the transcript.
type DecisionsResponse struct {
	Decisions []db.ThreadEvent `json:"decisions"`
}

// SubagentsResponse lists a thread's subagents.
type SubagentsResponse struct {
	Subagents []db.Subagent `json:"subagents"`
}

// ResolveConflictsRequest names the repository of the PR whose conflicts the
// user asks the thread to resolve (the number is in the path).
type ResolveConflictsRequest struct {
	// Repo is owner/name, as the link says.
	Repo string `json:"repo" binding:"required"`
}

// RefreshLinksRequest picks one of the thread's issues or PRs to read from
// GitHub again; with no field set, all of them are read.
type RefreshLinksRequest struct {
	// Repo is owner/name, as the link says; it goes with Number.
	Repo string `json:"repo,omitempty"`
	// Kind is issue or pr; empty matches either.
	Kind   string `json:"kind,omitempty" enum:",issue,pr"`
	Number int    `json:"number,omitempty"`
}

// SendRequest is a message to the thread.
type SendRequest struct {
	// Content may be empty when attachments are sent.
	Content string `json:"content"`
	// Attachments are paths returned by the thread's attachments upload.
	Attachments []string `json:"attachments,omitempty"`
	// Mode is what a message does while a turn runs: "insert" (the default)
	// puts it into the turn at the agent's next step, "next_turn" holds it
	// until the turn ends. An agent that cannot take input mid-turn holds an
	// insert like a next_turn. Stopping a turn is its own call. The names
	// used before (send, queue) are still accepted.
	Mode string `json:"mode,omitempty" enums:"insert,next_turn"`
}

// BtwRequest asks a side question beside the conversation.
type BtwRequest struct {
	// Question is what to ask; it may not be empty.
	Question string `json:"question"`
}

// BtwResponse is the side question's answer. It is not part of the thread's
// transcript.
type BtwResponse struct {
	QuestionID string `json:"question_id"`
	AnswerID   string `json:"answer_id"`
	Answer     string `json:"answer"`
	// Synthetic is set when the agent could not answer directly (it tried to
	// call a tool, say).
	Synthetic bool `json:"synthetic,omitempty"`
}

// CommandsResponse lists the composer commands a thread's composer offers.
// Built-ins (/compact, /clear, /btw) are not included; their strings live in
// the frontend. A custom command's prompt is included for the picker's hover
// preview and the editor. Source says where a command comes from: "skill" (the
// project's .agents/skills, editable), "claude-skill" or "claude-command"
// (Claude Code's own files, read for compatibility), or "global" (config.json,
// a read-only fallback).
type CommandsResponse struct {
	Commands []rt.CustomCommandInfo `json:"commands"`
	Editable bool                   `json:"editable"`
}

// SetCommandsRequest replaces the project's own composer commands.
type SetCommandsRequest struct {
	Commands []rt.CustomCommand `json:"commands"`
}

// StartSuggestionsRequest starts proposed threads; empty indexes start all.
type StartSuggestionsRequest struct {
	Indexes []int `json:"indexes,omitempty"`
}

// CardActionRequest runs an action a proposal card offers. Action is the
// card's action id (start, dismiss, start_all, dismiss_all, or one a service
// declared); empty Indexes applies it to every proposal still waiting.
type CardActionRequest struct {
	Action  string `json:"action" binding:"required"`
	Indexes []int  `json:"indexes,omitempty"`
}

// ChooseRequest picks an option of a decision card.
type ChooseRequest struct {
	// Index is the picked option, counted from 0.
	Index int `json:"index"`
	// Custom answers in the user's own words, none of the options; it
	// replaces Index.
	Custom string `json:"custom,omitempty"`
}

// DismissDecisionsRequest closes decision cards of a main thread for the
// user, without answering them.
type DismissDecisionsRequest struct {
	// IDs are the cards' event ids; cards already answered or closed are
	// skipped.
	IDs []string `json:"ids" binding:"required"`
	// Reason is handled (answered in the chat or done elsewhere) or dismissed
	// (no longer needed, the default).
	Reason string `json:"reason,omitempty" enum:",handled,dismissed"`
}

// ThreadRespondRequest answers a pending approval or question.
type ThreadRespondRequest struct {
	RequestID string `json:"request_id" binding:"required"`
	Allow     bool   `json:"allow"`
	// Scope "thread" also allows later calls of the same tool in this thread.
	Scope  string `json:"scope,omitempty" enum:"once,thread"`
	Answer string `json:"answer,omitempty"`
	// Answers answers a question with several parts: question text to
	// the chosen option's label (several joined by ", ") or typed words.
	Answers map[string]string `json:"answers,omitempty"`
}

// AutoAnswerRequest sets when the thread's questions with a suggested
// answer are answered without the user; empty is the default (delay for a
// project thread, off for a folder thread). "delay:<minutes>" (1 to 60)
// waits that long instead of the default delay.
type AutoAnswerRequest struct {
	AutoAnswer string `json:"auto_answer"`
}

// PermissionModeRequest sets the mode of the thread's next turn.
type PermissionModeRequest struct {
	PermissionMode string `json:"permission_mode"`
}

// ProfileRequest sets the launch profile of a folder thread's next turn.
type ProfileRequest struct {
	Profile string `json:"profile"`
	Inherit bool   `json:"inherit,omitempty"`
}

// ModelRequest sets the model of the thread's next turn. Empty restores the
// project default for a worker, or the host profile's default for a folder.
type ModelRequest struct {
	Model string `json:"model"`
}

// EffortRequest selects the next turn's effort; empty restores inheritance.
type EffortRequest struct {
	Effort string `json:"effort" enum:",low,medium,high,max"`
}

// TitleRequest renames a thread.
type TitleRequest struct {
	Title string `json:"title"`
}

// HandoffResponse is the command that continues the thread in a terminal.
type HandoffResponse struct {
	Command string `json:"command"`
}

// PermissionModesResponse lists the selectable modes.
type PermissionModesResponse struct {
	Modes []string `json:"modes"`
}

// TaskOutputResponse is the end of a background task's output.
type TaskOutputResponse struct {
	Content   string `json:"content"`
	Truncated bool   `json:"truncated"`
	Size      int64  `json:"size"`
}

// MergeRequest says how a thread's branch is merged.
type MergeRequest struct {
	// Method is "squash" (squash-merge the thread's PR on GitHub, opening it
	// first if needed) or "merge_request" (push the branch and open the PR only).
	Method string `json:"method" binding:"required,oneof=squash merge_request" enums:"squash,merge_request"`
	// Message is the squash commit's message (first line is the title); empty
	// is the PR's own title with its number, and its description.
	Message string `json:"message,omitempty"`
	// Title and Body describe the PR when one is opened; empty is taken from
	// the branch's commits, as `gh pr create --fill` does.
	Title string `json:"title,omitempty"`
	Body  string `json:"body,omitempty"`
}

// maxUpload caps one uploaded file; the limit lives once, in the project package.
const maxUpload = rt.MaxUploadBytes

// threadRoutes mounts a thread route at /projects<path>, in the spec, and,
// for one release, at its old <path> (/threads…) outside the spec, so a
// client built before the move keeps working. Drop the old path after it.
type threadRoutes struct{ api *swagger.RouteGroup }

func (t threadRoutes) handle(method, path string, h swagger.Handler, opts ...func(*swagger.RouteConfig)) {
	cfg := swagger.RouteConfig{Method: method, Path: "/projects" + path, Handler: h}
	for _, o := range opts {
		o(&cfg)
	}
	t.api.RegisterRoute(cfg)
	legacy := append(append([]gin.HandlerFunc{}, cfg.Middleware...), gin.HandlerFunc(h))
	t.api.Router.Handle(method, path, legacy...)
}

func (t threadRoutes) GET(path string, h swagger.Handler, opts ...func(*swagger.RouteConfig)) {
	t.handle(http.MethodGet, path, h, opts...)
}

func (t threadRoutes) POST(path string, h swagger.Handler, opts ...func(*swagger.RouteConfig)) {
	t.handle(http.MethodPost, path, h, opts...)
}

func (t threadRoutes) PUT(path string, h swagger.Handler, opts ...func(*swagger.RouteConfig)) {
	t.handle(http.MethodPut, path, h, opts...)
}

func (t threadRoutes) DELETE(path string, h swagger.Handler, opts ...func(*swagger.RouteConfig)) {
	t.handle(http.MethodDelete, path, h, opts...)
}

// Handler is the thread HTTP module.
type Handler struct {
	svc *rt.Service
}

// NewHandler builds the module.
func NewHandler(svc *rt.Service) *Handler {
	return &Handler{svc: svc}
}

var _ module.Module = (*Handler)(nil)

// RegisterRoutes mounts thread endpoints. A thread is addressed under
// /projects/threads/:id, so every Projects route lives under /projects.
func (h *Handler) RegisterRoutes(r *module.Routes) {
	api := r.API
	th := threadRoutes{api}
	tag := swagger.WithTags("threads")
	projectScope := swagger.WithQuery("project", "string", "Restrict access to this source project")
	api.GET("/projects/bookmarks", h.bookmarks, tag, projectScope,
		swagger.WithDescription("Shared bookmarks of readable sessions, newest saved first"),
		swagger.WithQuery("thread", "string", "Restrict to this thread and include its saved side messages"),
		swagger.WithResponseModel(BookmarksResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	api.PUT("/projects/threads/:id/bookmarks/:target", h.changeBookmark, tag, projectScope,
		swagger.WithDescription("Bookmark an existing message or side event by ID"),
		swagger.WithResponseModel(OKResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	api.DELETE("/projects/threads/:id/bookmarks/:target", h.changeBookmark, tag, projectScope,
		swagger.WithDescription("Clear the shared star without deleting the event"),
		swagger.WithResponseModel(OKResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	api.GET("/projects/:id/threads", h.list, tag,
		swagger.WithDescription("A project's threads, most recently updated first (not its main thread)"),
		swagger.WithResponseModel(ThreadsResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	api.GET("/projects/:id/requests", h.projectRequests, tag,
		swagger.WithDescription("The approvals and questions any of the project's threads is waiting on right now, oldest first, each naming its thread (thread_id): one read for a page that lists the threads, instead of /projects/threads/{id}/requests per thread. Answer one with /projects/threads/{id}/respond"),
		swagger.WithResponseModel(RequestsResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.GET("/threads", h.needing, tag,
		swagger.WithDescription("The threads in any of the given statuses across every project and folder that is not archived (archived threads and main threads left out), most recently updated first"),
		swagger.WithQuery("status", "string", "Comma-separated thread statuses, e.g. waiting,failed (required)"),
		swagger.WithQuery("brief", "boolean", "Leave out each thread's task and last report (empty), for a list that shows only rows"),
		swagger.WithResponseModel(ThreadsResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	api.POST("/projects/:id/threads", h.create, tag,
		swagger.WithDescription("Start a thread in a folder project"),
		swagger.WithRequestModel(CreateThreadRequest{}),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	api.GET("/projects/:id/local-sessions", h.localSessions, tag,
		swagger.WithDescription("List the Claude Code sessions of a folder, or of one of a project's shared directories (?dir=, default its primary): each with whether it looks open in Claude Code and the thread it was imported as. Imports' copies are not listed. A worktree directory is refused with 400"),
		swagger.WithQuery("dir", "string", "One of the project's directories (default its primary); ignored for a folder"),
		swagger.WithResponseModel(LocalSessionsResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	api.POST("/projects/:id/local-sessions", h.loadLocalSession, tag,
		swagger.WithDescription("Import a copy of a Claude Code session of the folder or of a shared project directory as a thread that resumes the copy in that directory (the session itself is left as it was), or return the thread this project already imported it as. Refused with 409 when it looks open in Claude Code (unless force), and with 400 for a worktree directory"),
		swagger.WithRequestModel(LoadLocalSessionRequest{}), swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.GET("/threads/permission-modes", h.permissionModes, tag,
		swagger.WithDescription("The Claude Code permission modes a thread can run in"),
		swagger.WithResponseModel(PermissionModesResponse{}),
		swagger.WithRemoteClass(swagger.RemotePlain))

	th.GET("/threads/:id", h.get, tag,
		swagger.WithDescription("A thread: its state, whether a turn is running and its background tasks"),
		swagger.WithResponseModel(ThreadDetailResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.GET("/threads/:id/events", h.events, tag,
		swagger.WithDescription("A thread's events, oldest first; for a main thread, the project conversation"),
		swagger.WithQuery("parent", "string", "An Agent call's request id: page through that subagent's steps instead of the thread's own conversation"),
		swagger.WithQuery("limit", "integer", "Latest N events (of those before `before`); on the conversation, every older usage event comes too"),
		swagger.WithQuery("before", "string", "An event id: only events older than it"),
		swagger.WithQuery("from", "string", "An event id: every event from it on (up to `before`), to extend a loaded page back to it in one read; limit does not apply"),
		swagger.WithQuery("call", "string", "A tool call's request id: that call's own events (the call, its result, its task events), on the conversation or among a subagent's steps, never clipped; nothing else applies"),
		swagger.WithQuery("since", "string", "RFC 3339 time: every event added or changed at or after it (its updated_at), subagent steps included; parent, limit, before and from do not apply"),
		swagger.WithQuery("tools", "string", "Comma-separated tool names: every call of those tools on the conversation and its result; nothing else applies"),
		swagger.WithQuery("clip", "boolean", "Cut tool output to its first 256 bytes and, in a tool input over 512 bytes, the path, command and other summary fields to 512 bytes and every other string to 64, marking the event clipped; `call` returns one whole. Calls a page reads unopened (Agent, the checklist tools) are never cut"),
		swagger.WithResponseModel(EventsResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.GET("/threads/:id/subagents", h.subagents, tag,
		swagger.WithDescription("A thread's subagents (its Agent calls), oldest first: to find one in a long transcript without reading it"),
		swagger.WithResponseModel(SubagentsResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.GET("/threads/:id/requests", h.requests, tag,
		swagger.WithDescription("The approvals and questions the thread is waiting on right now, oldest first (empty once answered, expired or the turn ended): what to show to answer without opening the thread. Answer one with /projects/threads/{id}/respond"),
		swagger.WithResponseModel(RequestsResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.GET("/threads/:id/decisions", h.decisions, tag,
		swagger.WithDescription("A thread's decision cards, newest first: on a main thread the cards its coordinator asked; on a worker thread the cards its coordinator asked about it (answer and dismiss them on the main thread). With pending=true only those still waiting for an answer, without reading the transcript"),
		swagger.WithQuery("pending", "boolean", "Only cards still waiting for an answer (neither answered nor closed)"),
		swagger.WithResponseModel(DecisionsResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/decisions/dismiss", h.dismissDecisions, tag,
		swagger.WithDescription("Close decision cards of a main thread without answering them: marked handled (the user answered in the chat or did it elsewhere) or dismissed. The cards stay in the conversation with that state; the coordinator is not woken, and reads the state in its history. Returns the cards it closed"),
		swagger.WithRequestModel(DismissDecisionsRequest{}),
		swagger.WithResponseModel(DecisionsResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/messages", h.send, tag,
		swagger.WithDescription("Send a message to the thread; while a turn runs, mode says whether it is inserted into the turn or waits for the next one. To a main thread it goes to the coordinator, whose reply arrives on the event stream"),
		swagger.WithRequestModel(SendRequest{}),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/btw", h.btw, tag,
		swagger.WithDescription("Ask a side question beside the conversation: one model call with the thread's context and prompt cache, stored as two side events outside the transcript, not queued and not interrupting a running turn. Canceling the request withdraws the question"),
		swagger.WithRequestModel(BtwRequest{}),
		swagger.WithResponseModel(BtwResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.GET("/threads/:id/commands", h.commands, tag,
		swagger.WithDescription("The composer commands (Agent Skills) for this thread: the project's .agents/skills, then its .claude/skills and .claude/commands for compatibility, with config.json commands as the lowest fallback. Built-ins are not included; a command's prompt is included for the picker's hover preview and the editor"),
		swagger.WithResponseModel(CommandsResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.PUT("/threads/:id/commands", h.setCommands, tag,
		swagger.WithDescription("Replace the project's own composer skills, writing its .agents/skills/<name>/SKILL.md; effective at once. .claude/skills, .claude/commands and config.json commands remain readable fallbacks and are overridden by name"),
		swagger.WithRequestModel(SetCommandsRequest{}),
		swagger.WithResponseModel(CommandsResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.DELETE("/threads/:id/queue", h.clearQueue, tag,
		swagger.WithDescription("Take back every message of the user's waiting behind the running turn, a thread's or the coordinator's (a project's main thread), and return their text, oldest first, for the message box. Stop leaves them waiting; this is how they are dropped. Thread reports waiting for the coordinator are not taken back"),
		swagger.WithResponseModel(ClearQueueResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.DELETE("/threads/:id/queue/:qid", h.unqueue, tag,
		swagger.WithDescription("Take back a message held for after the running turn"),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/queue/:qid/insert", h.insertQueued, tag,
		swagger.WithDescription("Add a message held for after the running turn to that turn now: the model reads it at its next step, without stopping the turn. 409 when the turn cannot take it (an agent that reads only between turns), is not running, or the message was already sent or taken back"),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithErrorResponses(swagger.ErrorResponseConfig{Code: http.StatusConflict, Message: "the message is no longer waiting, or the running turn cannot take it now"}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/queue/:qid/interrupt", h.interruptQueued, tag,
		swagger.WithDescription("Stop the running turn and answer a message held for after it in a new turn right away: the stopped turn keeps its partial reply and completed tool results, and nothing else is re-run. 409 when the message is no longer waiting"),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithErrorResponses(swagger.ErrorResponseConfig{Code: http.StatusConflict, Message: "the message is no longer waiting"}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/events/:eid/start", h.startSuggestions, tag,
		swagger.WithDescription("Start threads the coordinator proposed in a suggestions event of a main thread"),
		swagger.WithRequestModel(StartSuggestionsRequest{}),
		swagger.WithResponseModel(db.ThreadEvent{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/events/:eid/action", h.cardAction, tag,
		swagger.WithDescription("Run an action a proposal card offers: start or dismiss its proposals (empty indexes applies to all), or a custom action its service handles. The card keeps the result, so a dismissed proposal stays dismissed"),
		swagger.WithRequestModel(CardActionRequest{}),
		swagger.WithResponseModel(db.ThreadEvent{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/events/:eid/choose", h.chooseDecision, tag,
		swagger.WithDescription("Answer a decision card the coordinator asked in a main thread, by an option or (custom) in the user's own words; the answer reaches the coordinator as the user's message"),
		swagger.WithRequestModel(ChooseRequest{}),
		swagger.WithResponseModel(db.ThreadEvent{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/respond", h.respond, tag,
		swagger.WithDescription("Answer a permission request or question the thread is waiting on"),
		swagger.WithRequestModel(ThreadRespondRequest{}),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/stop", h.stop, tag,
		swagger.WithDescription("Interrupt the running turn; the process and its background tasks survive"),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/restart", h.restart, tag,
		swagger.WithDescription("Stop the agent process and its work; the next message resumes the same session in a fresh process"),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/retry", h.retry, tag,
		swagger.WithDescription("Re-run the failed turn: a crashed turn resumes from the agent's own transcript (the message is not re-sent), a turn that never reached the agent is sent again"),
		swagger.WithErrorResponses(swagger.ErrorResponseConfig{Code: http.StatusConflict, Message: "no failed turn"}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/resolve", h.resolve, tag,
		swagger.WithDescription("Resolve the thread; it stays readable and can be reopened"),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/archive", h.archiveSession, tag,
		swagger.WithDescription("Archive the thread: stop it, free its worktree (its scratch too) and hide it, keeping the branch, the record and the transcript. Restore rebuilds the worktree. Refused with 409 and the blockers when the turn is running or the worktree is dirty"),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/restore", h.restoreSession, tag,
		swagger.WithDescription("Restore an archived thread: it returns to the list and its worktree is rebuilt from the branch at the same path"),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/pin", h.pinThread, tag,
		swagger.WithDescription("Pin the thread to the top of its Overview (newest pin first), stored on the backend so it follows the user across browsers; a metadata edit, so the thread keeps its place in recently updated. Idempotent"),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/unpin", h.unpinThread, tag,
		swagger.WithDescription("Unpin the thread; idempotent"),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.GET("/threads/:id/cleanup", h.cleanup, tag,
		swagger.WithDescription("What archiving (or deleting, once archived) would free right now: sizes, blockers, warnings and what is kept"),
		swagger.WithResponseModel(CleanupResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.DELETE("/threads/:id", h.deleteThread, tag,
		swagger.WithDescription("Delete an archived thread for good: the branch (only with a merged PR, or force with confirm_branch; its commits stay under refs/tingly/trash/<branch>), scratch and settings files, and its rows. The project's library is kept"),
		swagger.WithRequestModel(DeleteThreadRequest{}),
		swagger.WithResponseModel(OKResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/reopen", h.reopen, tag,
		swagger.WithDescription("Reopen a resolved thread"),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.PUT("/threads/:id/auto-answer", h.setAutoAnswer, tag,
		swagger.WithDescription("Set when the thread answers a question with its suggested option by itself"),
		swagger.WithRequestModel(AutoAnswerRequest{}),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.PUT("/threads/:id/permission-mode", h.setPermissionMode, tag,
		swagger.WithDescription("Set the permission mode of the thread's next turn"),
		swagger.WithRequestModel(PermissionModeRequest{}),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.PUT("/threads/:id/profile", h.setProfile, tag,
		swagger.WithDescription("Set the launch profile of a folder thread's next turn (hosts with profiles only)"),
		swagger.WithRequestModel(ProfileRequest{}),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.PUT("/threads/:id/model", h.setModel, tag,
		swagger.WithDescription("Set the model of the thread's next turn; empty restores its project or host profile default"),
		swagger.WithRequestModel(ModelRequest{}),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.PUT("/threads/:id/effort", h.setEffort, tag,
		swagger.WithDescription("Set the thread's next-turn effort; empty restores its default"),
		swagger.WithRequestModel(EffortRequest{}),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.PUT("/threads/:id/title", h.setTitle, tag,
		swagger.WithDescription("Rename the thread"),
		swagger.WithRequestModel(TitleRequest{}),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/fork", h.fork, tag,
		swagger.WithDescription("Fork the thread into a new one in the same project whose Claude Code session is a fork of this one's, made by its first message (a new session id, cut at this session's last message; this session is only read). The fork's workspace follows the directory's configured mode: worktree gives it a new branch from this thread's branch, shared (and a folder) the same directory. Refused while a turn or background task runs"),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/handoff", h.handoff, tag,
		swagger.WithDescription("Release the thread to a terminal: closes its process and returns the command that resumes it"),
		swagger.WithResponseModel(HandoffResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/tasks/:task_id/stop", h.stopTask, tag,
		swagger.WithDescription("Stop one background task"),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.GET("/threads/:id/tasks/:task_id/output", h.taskOutput, tag,
		swagger.WithDescription("The end of a background task's output"),
		swagger.WithQuery("tail", "int", "Bytes from the end (default 8192)"),
		swagger.WithResponseModel(TaskOutputResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/attachments", h.uploadAttachments, tag,
		swagger.WithDescription("Upload files for a message to the thread (multipart field \"files\")"),
		swagger.WithMiddleware(module.UploadRequest(maxUpload)),
		swagger.WithResponseModel(rt.AttachmentsResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.GET("/threads/:id/files", h.listFiles, tag,
		swagger.WithDescription("The files the thread sent with send_file, newest first (at most 1000); missing marks one no longer in the library. Download one through the thread's attachments/file"),
		swagger.WithResponseModel(rt.PublishedFilesResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.GET("/threads/:id/attachments/file", h.downloadAttachment, tag,
		swagger.WithDescription("Download an attachment of the thread"),
		swagger.WithQuery("path", "string", "Path returned by the upload"),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.GET("/threads/:id/prs/:number/diff", h.prDiff, tag,
		swagger.WithDescription("The changes of one of the thread's open PRs, head against its base: read from this checkout's refs, or from GitHub when they are not here (`source` says which)"),
		swagger.WithResponseModel(gitcli.Diff{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.GET("/threads/:id/merge/draft", h.mergeDraft, tag,
		swagger.WithDescription("The title and description a merge starts from: the open PR's own, or the branch's commits as `gh pr create --fill` takes them"),
		swagger.WithResponseModel(rt.MergeDraft{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/links/refresh", h.refreshLinks, tag,
		swagger.WithDescription("Read the thread's issues and PRs from GitHub again now (the one named in the body, or all). Finished ones are read too. An item read under 30 seconds ago, or being read, answers recent without asking GitHub; while GitHub's request budget is nearly used up nothing is asked and the answer is limited. The readings arrive on the thread's event, as the background refresh's do; the answer only says what happened to each item. 404 when the thread has no such link."),
		swagger.WithRequestModel(RefreshLinksRequest{}),
		swagger.WithResponseModel(links.RefreshLinksResponse{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/prs/:number/resolve-conflicts", h.resolveConflicts, tag,
		swagger.WithDescription("The user's Resolve on a PR's conflict mark: sends the thread, as the user's own message, the request to merge the base into the PR's branch, resolve the conflicts, re-run its checks and push without force. Nothing else is recorded: the mark stays while GitHub says the PR conflicts, and the readings after the thread's turn and GitHub calls take it away. 404 when the thread has no such link; 409 when it is not the thread's own open PR that GitHub last said conflicts, or the thread cannot take a message"),
		swagger.WithRequestModel(ResolveConflictsRequest{}),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithErrorResponses(swagger.ErrorResponseConfig{Code: http.StatusConflict, Message: "no conflict to resolve now, or the thread cannot take a message"}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.GET("/threads/:id/prs/:number/diff/file", h.prDiffFile, tag,
		swagger.WithDescription("One file of a PR's changes: its patch, left out when it is binary or too large"),
		swagger.WithQuery("path", "string", "File path as listed by the diff"),
		swagger.WithQuery("old_path", "string", "Where a renamed file came from"),
		swagger.WithResponseModel(gitcli.FileDiff{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
	th.POST("/threads/:id/merge", h.merge, tag,
		swagger.WithDescription("Merge the thread's branch on GitHub: push it and open its PR (or find the open one), then squash-merge that PR, or leave it open as a merge request. The PR is recorded among the thread's links. Nothing changes in the local checkout."),
		swagger.WithRequestModel(MergeRequest{}),
		swagger.WithResponseModel(db.Thread{}),
		swagger.WithRemoteClass(swagger.RemoteRewrite))
}

// resolveConflicts sends the thread the user's Resolve of a PR's conflicts.
func (h *Handler) resolveConflicts(c *gin.Context) {
	cur, ok := h.worker(c)
	if !ok {
		return
	}
	number, err := strconv.Atoi(c.Param("number"))
	if err != nil || number <= 0 {
		apierr.BadRequest(c, "invalid PR number")
		return
	}
	var req ResolveConflictsRequest
	if !apierr.Bind(c, &req) {
		return
	}
	t, err := h.svc.ResolveConflicts(c.Request.Context(), cur.ID, req.Repo, number)
	switch {
	case errors.Is(err, db.ErrNotFound):
		apierr.Message(c, http.StatusNotFound, "this thread has no such PR")
		return
	case errors.Is(err, rt.ErrNoConflict):
		apierr.Message(c, http.StatusConflict, err.Error())
		return
	case err != nil:
		fail(c, err)
		return
	}
	h.svc.Threads.AnnotateOne(t)
	c.JSON(http.StatusOK, t)
}

// refreshLinks reads a thread's issues and PRs from GitHub on request.
func (h *Handler) refreshLinks(c *gin.Context) {
	t, ok := h.thread(c)
	if !ok {
		return
	}
	var req RefreshLinksRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		apierr.BadRequest(c, err.Error())
		return
	}
	var only *links.LinkRef
	if req.Repo != "" || req.Number != 0 {
		if req.Repo == "" || req.Number <= 0 {
			apierr.BadRequest(c, "repo and number go together")
			return
		}
		only = &links.LinkRef{Repo: req.Repo, Kind: req.Kind, Number: req.Number}
	}
	results, err := h.svc.Links.RefreshThread(c.Request.Context(), t.ID, only)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			apierr.Message(c, http.StatusNotFound, "this thread has no such issue or PR")
			return
		}
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, links.RefreshLinksResponse{Results: results})
}

func fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		apierr.Store(c, err, "thread")
	case errors.Is(err, rt.ErrPaused), errors.Is(err, rt.ErrArchived), errors.Is(err, rt.ErrThreadArchived), errors.Is(err, rt.ErrResolved), errors.Is(err, rt.ErrNoPrompt), errors.Is(err, rt.ErrRestarting),
		errors.Is(err, rt.ErrTaskNotRunning), errors.Is(err, rt.ErrBusy), errors.Is(err, rt.ErrNoFailedTurn),
		errors.Is(err, rt.ErrNotQueued), errors.Is(err, rt.ErrNotInsertable),
		errors.Is(err, rt.ErrBtwNoSession), errors.Is(err, rt.ErrBtwUnsupported), errors.Is(err, rt.ErrNothingToFork), errors.Is(err, rt.ErrForkPending),
		errors.Is(err, rt.ErrSessionLive):
		apierr.Message(c, http.StatusConflict, err.Error())
	case errors.Is(err, rt.ErrTaskOutputUnset), errors.Is(err, os.ErrNotExist):
		// The output file may be gone; never echo its path.
		apierr.Message(c, http.StatusNotFound, rt.ErrTaskOutputUnset.Error())
	default:
		apierr.BadRequest(c, err.Error())
	}
}

// thread loads the thread named in the path.
func (h *Handler) thread(c *gin.Context) (*db.Thread, bool) {
	t, ok := h.visibleThread(c, c.Param("id"))
	if ok {
		h.svc.Threads.AnnotateOne(t)
	}
	return t, ok
}

func (h *Handler) visibleThread(c *gin.Context, id string) (*db.Thread, bool) {
	t, err := h.svc.Store.GetThread(id)
	if err == nil {
		// A deleted project's threads are gone from the app with it.
		_, err = h.svc.Store.GetProject(t.ProjectID)
	}
	if err != nil {
		fail(c, err)
		return nil, false
	}
	return t, true
}

// worker loads the thread named in the path for an action that only makes
// sense on a thread that runs an agent session. A project's main thread is its
// conversation with the coordinator: it cannot be archived, stopped, merged,
// answered or configured like a worker, so those requests are refused (400)
// instead of acting on the conversation.
func (h *Handler) worker(c *gin.Context) (*db.Thread, bool) {
	t, ok := h.thread(c)
	if !ok {
		return nil, false
	}
	if t.Agent == db.AgentLLM {
		apierr.BadRequest(c, "not available on a project's main thread; use the project's own settings and messages")
		return nil, false
	}
	return t, true
}

// owner is whose uploads the thread's messages read.
func (h *Handler) owner(t *db.Thread) (string, error) {
	p, err := h.svc.Store.GetProject(t.ProjectID)
	if err != nil {
		return "", err
	}
	return rt.UploadOwner(p, t), nil
}

func (h *Handler) list(c *gin.Context) {
	if _, err := h.svc.Store.GetProject(c.Param("id")); err != nil {
		apierr.Store(c, err, "project")
		return
	}
	threads, err := h.svc.Store.ListThreads(c.Param("id"))
	if err != nil {
		fail(c, err)
		return
	}
	if threads == nil {
		threads = []db.Thread{}
	}
	h.svc.Threads.Annotate(threads)
	c.JSON(http.StatusOK, ThreadsResponse{Threads: threads})
}

func (h *Handler) needing(c *gin.Context) {
	var statuses []string
	for _, st := range strings.Split(c.Query("status"), ",") {
		if st = strings.TrimSpace(st); st != "" {
			statuses = append(statuses, st)
		}
	}
	if len(statuses) == 0 {
		apierr.BadRequest(c, "status is required")
		return
	}
	threads, err := h.svc.Store.ListThreadsNeeding(statuses...)
	if err != nil {
		fail(c, err)
		return
	}
	if threads == nil {
		threads = []db.Thread{}
	}
	h.svc.Threads.Annotate(threads)
	// A list of rows (the Workspace home) shows neither the task nor the
	// last report, which are most of each thread's bytes.
	if c.Query("brief") == "true" {
		for i := range threads {
			threads[i].Task, threads[i].LastReport = "", ""
		}
	}
	c.JSON(http.StatusOK, ThreadsResponse{Threads: threads})
}

func (h *Handler) create(c *gin.Context) {
	var req CreateThreadRequest
	if !apierr.Bind(c, &req) {
		return
	}
	atts, err := h.svc.Layout.ResolveAttachments(c.Param("id"), req.Attachments)
	if err != nil {
		apierr.BadRequest(c, err.Error())
		return
	}
	t, err := h.svc.Threads.StartFolderThread(rt.FolderThreadSpec{
		ProjectID: c.Param("id"), Task: req.Content, Attachments: atts, Title: req.Title, Model: req.Model, Effort: req.Effort,
		PermissionMode: req.PermissionMode, Profile: req.Profile,
	})
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, t)
}

func (h *Handler) localSessions(c *gin.Context) {
	dir, sessions, err := h.svc.Threads.LocalSessions(c.Request.Context(), c.Param("id"), c.Query("dir"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, LocalSessionsResponse{Dir: dir, Sessions: sessions})
}
func (h *Handler) loadLocalSession(c *gin.Context) {
	var req LoadLocalSessionRequest
	if !apierr.Bind(c, &req) {
		return
	}
	t, err := h.svc.Threads.LoadLocalSession(c.Request.Context(), c.Param("id"), rt.LocalImport{SessionID: req.SessionID, Dir: req.Dir, Force: req.Force})
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, t)
}

func (h *Handler) permissionModes(c *gin.Context) {
	c.JSON(http.StatusOK, PermissionModesResponse{Modes: rt.PermissionModes})
}

func (h *Handler) get(c *gin.Context) {
	t, ok := h.thread(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, ThreadDetailResponse{Thread: *t, Running: h.svc.Threads.Running(t.ID), BackgroundTasks: h.svc.Threads.BackgroundTasks(t.ID)})
}

func (h *Handler) events(c *gin.Context) {
	t, ok := h.thread(c)
	if !ok {
		return
	}
	page := db.EventPage{Parent: c.Query("parent"), Before: c.Query("before"), From: c.Query("from"), Call: c.Query("call")}
	page.Limit, _ = strconv.Atoi(c.Query("limit"))
	if v := c.Query("tools"); v != "" {
		page.Tools = strings.Split(v, ",")
	}
	if v := c.Query("since"); v != "" {
		since, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			apierr.BadRequest(c, "since must be an RFC 3339 time")
			return
		}
		page.Since = since
	}
	events, more, err := h.svc.Store.PageThreadEvents(t.ID, page)
	if errors.Is(err, db.ErrNotFound) {
		apierr.Store(c, err, "event")
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	if events == nil {
		events = []db.ThreadEvent{}
	}
	if clip, _ := strconv.ParseBool(c.Query("clip")); clip && page.Call == "" && len(page.Tools) == 0 {
		if err := rt.ClipEvents(h.svc.Store, t.ID, events); err != nil {
			fail(c, err)
			return
		}
	}
	c.JSON(http.StatusOK, EventsResponse{Events: events, More: more})
}

func (h *Handler) requests(c *gin.Context) {
	t, ok := h.worker(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, RequestsResponse{Requests: h.svc.Threads.PendingRequests(t.ID)})
}

func (h *Handler) projectRequests(c *gin.Context) {
	if _, err := h.svc.Store.GetProject(c.Param("id")); err != nil {
		apierr.Store(c, err, "project")
		return
	}
	threads, err := h.svc.Store.ListThreads(c.Param("id"))
	if err != nil {
		fail(c, err)
		return
	}
	ids := make([]string, len(threads))
	for i, t := range threads {
		ids[i] = t.ID
	}
	c.JSON(http.StatusOK, RequestsResponse{Requests: h.svc.Threads.PendingRequestsOf(ids)})
}

func (h *Handler) decisions(c *gin.Context) {
	t, ok := h.thread(c)
	if !ok {
		return
	}
	// A main thread asks the cards; a worker reads the ones its project's
	// coordinator asked about it, so its own view can show and answer them.
	asker, about := t.ID, ""
	if t.Agent != db.AgentLLM {
		p, err := h.svc.Store.GetProject(t.ProjectID)
		if err != nil {
			fail(c, err)
			return
		}
		if p.MainThreadID == "" || p.MainThreadID == t.ID {
			c.JSON(http.StatusOK, DecisionsResponse{Decisions: []db.ThreadEvent{}})
			return
		}
		asker, about = p.MainThreadID, t.ID
	}
	events, err := h.svc.Store.ListDecisionEvents(asker)
	if err != nil {
		fail(c, err)
		return
	}
	pending, _ := strconv.ParseBool(c.Query("pending"))
	// Newest first: the card most likely to be acted on leads.
	out := make([]db.ThreadEvent, 0, len(events))
	for i := len(events) - 1; i >= 0; i-- {
		if about != "" && rt.DecisionThread(events[i]) != about {
			continue
		}
		if !pending || rt.PendingDecision(events[i]) {
			out = append(out, events[i])
		}
	}
	c.JSON(http.StatusOK, DecisionsResponse{Decisions: out})
}

func (h *Handler) dismissDecisions(c *gin.Context) {
	var req DismissDecisionsRequest
	if !apierr.Bind(c, &req) {
		return
	}
	t, ok := h.thread(c)
	if !ok {
		return
	}
	closed, err := h.svc.Coordinator.DismissDecisions(t.ID, req.IDs, req.Reason)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, DecisionsResponse{Decisions: closed})
}

func (h *Handler) subagents(c *gin.Context) {
	t, ok := h.thread(c)
	if !ok {
		return
	}
	list, err := h.svc.Store.ThreadSubagents(t.ID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, SubagentsResponse{Subagents: list})
}

func (h *Handler) send(c *gin.Context) {
	var req SendRequest
	if !apierr.Bind(c, &req) {
		return
	}
	if strings.TrimSpace(req.Content) == "" && len(req.Attachments) == 0 {
		apierr.BadRequest(c, "message is empty")
		return
	}
	if !rt.SendMode(req.Mode).Valid() {
		apierr.BadRequest(c, "mode must be insert or next_turn")
		return
	}
	cur, ok := h.thread(c)
	if !ok {
		return
	}
	var atts []rt.Attachment
	if len(req.Attachments) > 0 {
		owner, err := h.owner(cur)
		if err == nil {
			atts, err = h.svc.Layout.ResolveAttachments(owner, req.Attachments)
		}
		if err != nil {
			apierr.BadRequest(c, err.Error())
			return
		}
	}
	t, err := h.svc.SendWith(c.Request.Context(), cur.ID, req.Content, atts, rt.Source{}, rt.SendMode(req.Mode).Canonical())
	if err != nil {
		fail(c, err)
		return
	}
	h.svc.Threads.AnnotateOne(t)
	c.JSON(http.StatusOK, t)
}

// btw answers a side question beside the conversation. The pair is stored
// outside the main transcript. Canceling the HTTP
// request withdraws the question from the agent.
func (h *Handler) btw(c *gin.Context) {
	var req BtwRequest
	if !apierr.Bind(c, &req) {
		return
	}
	if strings.TrimSpace(req.Question) == "" {
		apierr.BadRequest(c, rt.ErrBtwEmpty.Error())
		return
	}
	cur, ok := h.thread(c)
	if !ok {
		return
	}
	ans, err := h.svc.SideQuestion(c.Request.Context(), cur.ID, req.Question, rt.Source{})
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, BtwResponse{QuestionID: ans.QuestionID, AnswerID: ans.AnswerID, Answer: ans.Answer, Synthetic: ans.Synthetic})
}

// commands lists the composer skills for the thread's composer: the project's
// own .agents/skills, then its .claude/skills and .claude/commands for
// compatibility, with config.json commands as the lowest fallback (a higher
// source overrides by name).
func (h *Handler) commands(c *gin.Context) {
	t, ok := h.thread(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, CommandsResponse{Commands: h.svc.CommandsForThread(t), Editable: true})
}

// setCommands replaces the project's own composer skills, writing its
// .agents/skills/<name>/SKILL.md. A validation problem is a 400 with the reason.
func (h *Handler) setCommands(c *gin.Context) {
	var req SetCommandsRequest
	if !apierr.Bind(c, &req) {
		return
	}
	t, ok := h.thread(c)
	if !ok {
		return
	}
	cmds, err := h.svc.SetProjectCommands(t, req.Commands)
	if err != nil {
		var invalid *rt.CommandInvalidError
		if errors.As(err, &invalid) {
			apierr.BadRequest(c, err.Error())
			return
		}
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, CommandsResponse{Commands: cmds, Editable: true})
}

// ClearQueueResponse is the text of the messages taken back, oldest first.
type ClearQueueResponse struct {
	Returned []string `json:"returned"`
}

func (h *Handler) clearQueue(c *gin.Context) {
	cur, ok := h.thread(c)
	if !ok {
		return
	}
	texts, err := h.svc.ClearQueued(cur.ID)
	if err != nil {
		fail(c, err)
		return
	}
	if texts == nil {
		texts = []string{}
	}
	c.JSON(http.StatusOK, ClearQueueResponse{Returned: texts})
}

func (h *Handler) unqueue(c *gin.Context) {
	cur, ok := h.thread(c)
	if !ok {
		return
	}
	if !h.svc.Threads.RemoveQueued(cur.ID, c.Param("qid")) {
		apierr.Message(c, http.StatusConflict, "the message was already sent")
		return
	}
	h.reply(c, cur.ID)
}

// insertQueued writes a held message into the running turn now.
func (h *Handler) insertQueued(c *gin.Context) {
	cur, ok := h.thread(c)
	if !ok {
		return
	}
	if _, _, err := h.svc.Threads.InsertQueued(cur.ID, c.Param("qid")); err != nil {
		fail(c, err)
		return
	}
	h.reply(c, cur.ID)
}

// interruptQueued stops the running turn and answers a held message in a new
// turn right away.
func (h *Handler) interruptQueued(c *gin.Context) {
	cur, ok := h.thread(c)
	if !ok {
		return
	}
	if _, err := h.svc.Threads.InterruptQueued(cur.ID, c.Param("qid"), rt.Source{}); err != nil {
		fail(c, err)
		return
	}
	h.reply(c, cur.ID)
}

func (h *Handler) startSuggestions(c *gin.Context) {
	var req StartSuggestionsRequest
	if !apierr.Bind(c, &req) {
		return
	}
	m, err := h.svc.Coordinator.StartSuggestions(c.Request.Context(), c.Param("id"), c.Param("eid"), req.Indexes, rt.Source{})
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, m)
}

func (h *Handler) cardAction(c *gin.Context) {
	var req CardActionRequest
	if !apierr.Bind(c, &req) {
		return
	}
	m, err := h.svc.Coordinator.PerformCardAction(c.Request.Context(), c.Param("id"), c.Param("eid"), req.Action, req.Indexes, rt.Source{})
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, m)
}

func (h *Handler) chooseDecision(c *gin.Context) {
	var req ChooseRequest
	if !apierr.Bind(c, &req) {
		return
	}
	var m *db.ThreadEvent
	var err error
	if req.Custom != "" {
		m, err = h.svc.Coordinator.ChooseCustom(c.Request.Context(), c.Param("id"), c.Param("eid"), req.Custom, rt.Source{})
	} else {
		m, err = h.svc.Coordinator.Choose(c.Request.Context(), c.Param("id"), c.Param("eid"), req.Index, rt.Source{})
	}
	if err != nil {
		if errors.Is(err, rt.ErrDecided) || errors.Is(err, rt.ErrDecisionClosed) {
			apierr.Message(c, http.StatusConflict, err.Error())
			return
		}
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, m)
}

func (h *Handler) respond(c *gin.Context) {
	var req ThreadRespondRequest
	if !apierr.Bind(c, &req) {
		return
	}
	cur, ok := h.worker(c)
	if !ok {
		return
	}
	if err := h.svc.Threads.Respond(cur.ID, req.RequestID, rt.Answer{Allow: req.Allow, Scope: req.Scope, Answer: req.Answer, Answers: req.Answers}); err != nil {
		fail(c, err)
		return
	}
	h.reply(c, cur.ID)
}

func (h *Handler) stop(c *gin.Context) {
	cur, ok := h.worker(c)
	if !ok {
		return
	}
	// Send the agent an interrupt and wait for the turn to end. A turn still
	// ending when the grace period passes is reported as it is: the events
	// settle it. The process is never closed here — Restart is that action.
	ctx, cancel := context.WithTimeout(c.Request.Context(), agentboot.SessionCloseTimeout)
	defer cancel()
	_, _ = h.svc.Threads.StopAndWait(ctx, cur.ID, rt.Source{})
	h.reply(c, cur.ID)
}

// retry re-runs a failed turn through the agent's own recovery.
func (h *Handler) retry(c *gin.Context) {
	cur, ok := h.worker(c)
	if !ok {
		return
	}
	if _, err := h.svc.Threads.Retry(c.Request.Context(), cur.ID); err != nil {
		fail(c, err)
		return
	}
	h.reply(c, cur.ID)
}

func (h *Handler) restart(c *gin.Context) {
	cur, ok := h.worker(c)
	if !ok {
		return
	}
	t, err := h.svc.Threads.Restart(cur.ID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, t)
}

// reply answers with the thread as it is now.
func (h *Handler) reply(c *gin.Context, id string) {
	t, err := h.svc.Store.GetThread(id)
	if err != nil {
		fail(c, err)
		return
	}
	h.svc.Threads.AnnotateOne(t)
	c.JSON(http.StatusOK, t)
}

func (h *Handler) resolve(c *gin.Context) {
	cur, ok := h.worker(c)
	if !ok {
		return
	}
	t, err := h.svc.Threads.Resolve(cur.ID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, t)
}

// folderSession used to limit the archive flag to folder sessions; archive
// and restore now serve every thread (project threads free their worktree).

// BlockersResponse says why an archive or a delete was refused, item by
// item, so the dialog can list them instead of one string.
type BlockersResponse struct {
	Error    string   `json:"error"`
	Blockers []string `json:"blockers"`
}

// OKResponse acknowledges an action.
type OKResponse struct {
	OK bool `json:"ok"`
}

type DeleteThreadRequest struct {
	// Force deletes a branch that no merged PR proves merged. Its commits
	// stay under refs/tingly/trash/<branch>.
	Force bool `json:"force,omitempty"`
	// ConfirmBranch must repeat the branch name when Force is set.
	ConfirmBranch string `json:"confirm_branch,omitempty"`
}

// blocked answers with the blockers of a refused archive or delete.
func blocked(c *gin.Context, err error) {
	var b *rt.BlockedArchive
	if errors.As(err, &b) {
		c.JSON(http.StatusConflict, BlockersResponse{Error: err.Error(), Blockers: b.Blockers})
		return
	}
	fail(c, err)
}

func (h *Handler) archiveSession(c *gin.Context) {
	t, ok := h.worker(c)
	if !ok {
		return
	}
	out, err := h.svc.Threads.Archive(t.ID)
	if err != nil {
		blocked(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) restoreSession(c *gin.Context) {
	t, ok := h.worker(c)
	if !ok {
		return
	}
	out, err := h.svc.Threads.Restore(t.ID)
	if err != nil {
		blocked(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) pinThread(c *gin.Context) { h.setPinned(c, true) }

func (h *Handler) unpinThread(c *gin.Context) { h.setPinned(c, false) }

// setPinned pins or unpins the thread, returning it as stored.
func (h *Handler) setPinned(c *gin.Context, pinned bool) {
	t, ok := h.worker(c)
	if !ok {
		return
	}
	var at *time.Time
	if pinned {
		now := time.Now()
		at = &now
	}
	out, err := h.svc.Threads.Pin(t.ID, at)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

// CleanupResponse is what archive (or delete) would free right now.
type CleanupResponse struct {
	Report rt.CleanupReport `json:"report"`
}

func (h *Handler) cleanup(c *gin.Context) {
	t, ok := h.worker(c)
	if !ok {
		return
	}
	report, err := h.svc.Threads.Cleanup(t.ID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, CleanupResponse{Report: *report})
}

func (h *Handler) deleteThread(c *gin.Context) {
	t, ok := h.worker(c)
	if !ok {
		return
	}
	var req DeleteThreadRequest
	// A DELETE may carry a body; empty is fine (no force).
	_ = c.ShouldBindJSON(&req)
	if err := h.svc.Threads.Delete(t.ID, rt.DeleteSpec{Force: req.Force, ConfirmBranch: req.ConfirmBranch}); err != nil {
		blocked(c, err)
		return
	}
	c.JSON(http.StatusOK, OKResponse{OK: true})
}

func (h *Handler) reopen(c *gin.Context) {
	cur, ok := h.worker(c)
	if !ok {
		return
	}
	t, err := h.svc.Threads.Reopen(cur.ID, rt.Source{})
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, t)
}

func prNumber(c *gin.Context) (int, bool) {
	n, err := strconv.Atoi(c.Param("number"))
	if err != nil || n <= 0 {
		apierr.BadRequest(c, "number must be a PR number")
		return 0, false
	}
	return n, true
}

func (h *Handler) prDiff(c *gin.Context) {
	cur, ok := h.thread(c)
	if !ok {
		return
	}
	n, ok := prNumber(c)
	if !ok {
		return
	}
	d, err := h.svc.Threads.PRDiff(c.Request.Context(), cur.ID, n)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, d)
}

func (h *Handler) prDiffFile(c *gin.Context) {
	cur, ok := h.thread(c)
	if !ok {
		return
	}
	n, ok := prNumber(c)
	if !ok {
		return
	}
	d, err := h.svc.Threads.PRDiffFile(c.Request.Context(), cur.ID, n, c.Query("path"), c.Query("old_path"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, d)
}

func (h *Handler) mergeDraft(c *gin.Context) {
	cur, ok := h.thread(c)
	if !ok {
		return
	}
	d, err := h.svc.Threads.MergeDraft(c.Request.Context(), cur.ID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, d)
}

func (h *Handler) merge(c *gin.Context) {
	cur, ok := h.worker(c)
	if !ok {
		return
	}
	var req MergeRequest
	if !apierr.Bind(c, &req) {
		return
	}
	t, err := h.svc.Threads.Merge(c.Request.Context(), cur.ID, rt.MergeSpec{Method: req.Method, Message: req.Message, Title: req.Title, Body: req.Body})
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, t)
}

func (h *Handler) setAutoAnswer(c *gin.Context) {
	var req AutoAnswerRequest
	if !apierr.Bind(c, &req) {
		return
	}
	t, ok := h.worker(c)
	if !ok {
		return
	}
	out, err := h.svc.Threads.SetAutoAnswer(t.ID, req.AutoAnswer)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) setPermissionMode(c *gin.Context) {
	var req PermissionModeRequest
	if !apierr.Bind(c, &req) {
		return
	}
	t, ok := h.worker(c)
	if !ok {
		return
	}
	out, err := h.svc.Threads.SetPermissionMode(t.ID, req.PermissionMode)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) setProfile(c *gin.Context) {
	var req ProfileRequest
	if !apierr.Bind(c, &req) {
		return
	}
	t, ok := h.worker(c)
	if !ok {
		return
	}
	var out *db.Thread
	var err error
	if p, e := h.svc.Store.GetProject(t.ProjectID); e == nil && p.Type == db.ProjectProject {
		out, err = h.svc.Threads.SetWorkerProfile(c.Request.Context(), t.ID, req.Profile, req.Inherit)
	} else {
		out, err = h.svc.Threads.SetProfile(c.Request.Context(), t.ID, req.Profile)
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) setModel(c *gin.Context) {
	var req ModelRequest
	if !apierr.Bind(c, &req) {
		return
	}
	t, ok := h.worker(c)
	if !ok {
		return
	}
	out, err := h.svc.Threads.SetModel(c.Request.Context(), t.ID, req.Model)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) setEffort(c *gin.Context) {
	var req EffortRequest
	if !apierr.Bind(c, &req) {
		return
	}
	t, ok := h.worker(c)
	if !ok {
		return
	}
	out, err := h.svc.Threads.SetEffort(t.ID, req.Effort)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) setTitle(c *gin.Context) {
	var req TitleRequest
	if !apierr.Bind(c, &req) {
		return
	}
	t, ok := h.thread(c)
	if !ok {
		return
	}
	out, err := h.svc.Threads.SetTitle(t.ID, req.Title)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) fork(c *gin.Context) {
	t, ok := h.worker(c)
	if !ok {
		return
	}
	fork, err := h.svc.Threads.ForkThread(c.Request.Context(), t.ID)
	if err != nil {
		fail(c, err)
		return
	}
	h.svc.Threads.AnnotateOne(fork)
	c.JSON(http.StatusOK, fork)
}

func (h *Handler) handoff(c *gin.Context) {
	t, ok := h.worker(c)
	if !ok {
		return
	}
	cmd, err := h.svc.Threads.Handoff(t.ID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, HandoffResponse{Command: cmd})
}

func (h *Handler) stopTask(c *gin.Context) {
	t, ok := h.thread(c)
	if !ok {
		return
	}
	if err := h.svc.Threads.StopTask(c.Request.Context(), t.ID, c.Param("task_id")); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) taskOutput(c *gin.Context) {
	t, ok := h.thread(c)
	if !ok {
		return
	}
	tail := 0
	if v := c.Query("tail"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			apierr.BadRequest(c, "tail must be a non-negative integer")
			return
		}
		tail = n
	}
	out, err := h.svc.Threads.TaskOutput(t.ID, c.Param("task_id"), tail)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, TaskOutputResponse{Content: out.Content, Truncated: out.Truncated, Size: out.Size})
}

func (h *Handler) uploadAttachments(c *gin.Context) {
	t, ok := h.thread(c)
	if !ok {
		return
	}
	owner, err := h.owner(t)
	if err != nil {
		fail(c, err)
		return
	}
	files, ok := module.ParseUpload(c)
	if !ok {
		return
	}
	atts, err := h.svc.Layout.SaveUploads(owner, files, maxUpload)
	if err != nil {
		module.UploadError(c, err)
		return
	}
	c.JSON(http.StatusCreated, rt.AttachmentsResponse{Attachments: atts})
}

func (h *Handler) listFiles(c *gin.Context) {
	files, err := h.svc.ThreadFiles(c.Param("id"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, rt.PublishedFilesResponse{Files: files})
}

func (h *Handler) downloadAttachment(c *gin.Context) {
	t, ok := h.thread(c)
	if !ok {
		return
	}
	p, err := h.svc.Store.GetProject(t.ProjectID)
	if err != nil {
		fail(c, err)
		return
	}
	rel := filepath.ToSlash(filepath.Clean(c.Query("path")))
	if !strings.HasPrefix(rel, rt.UploadsDir+"/") {
		apierr.BadRequest(c, "invalid attachment path")
		return
	}
	f, info, err := h.svc.Layout.OpenAttachment(p, t, rel)
	if err != nil {
		if errors.Is(err, rt.ErrInvalidLibraryPath) {
			apierr.BadRequest(c, err.Error())
		} else {
			apierr.Message(c, http.StatusNotFound, "file not found")
		}
		return
	}
	defer f.Close()
	module.ServeDownload(c, f, info, rt.DownloadName(rel))
}
