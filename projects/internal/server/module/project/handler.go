// Package project serves Projects: the project list and settings, the
// project conversation with its coordinator, the live event stream, memory,
// library and usage. Threads are served by the thread module.
package project

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	rt "github.com/tingly-dev/tingly-box/projects/internal/project"
	"github.com/tingly-dev/tingly-box/projects/internal/server/module"
	"github.com/tingly-dev/tingly-box/projects/internal/server/module/apierr"
	"github.com/tingly-dev/tingly-box/sandbox"
	"github.com/tingly-dev/tingly-box/swagger"
)

// ProjectSummary is a project card.
type ProjectSummary struct {
	db.Project
	Threads db.ThreadCounts `json:"threads"`
	// Decisions are the conversation's decision cards that still wait on the
	// user: how many, and the newest one's question.
	Decisions db.OpenDecisions `json:"decisions"`
}

// ProjectListResponse lists projects.
type ProjectListResponse struct {
	Projects []ProjectSummary `json:"projects"`
}

// ProjectDetailResponse is everything the project page needs at load.
type ProjectDetailResponse struct {
	Project db.Project      `json:"project"`
	Threads []db.Thread     `json:"threads"`
	Counts  db.ThreadCounts `json:"counts"`
	// CoordinatorBusy is true while the coordinator is working on a turn.
	CoordinatorBusy bool `json:"coordinator_busy"`
	// CoordinatorInsertable is true while a message sent now would join the
	// coordinator's running turn rather than wait for the next one.
	CoordinatorInsertable bool   `json:"coordinator_insertable"`
	CoordinatorRecovery   string `json:"coordinator_recovery,omitempty"`
	// Coordinator is the project's main thread: the conversation's session,
	// with its turns, token use and context fill, for the status panel.
	Coordinator *db.Thread `json:"coordinator,omitempty"`
	// CoordinatorQueued counts inputs (messages, thread reports, settings
	// changes) waiting behind the running turn.
	CoordinatorQueued int `json:"coordinator_queued"`
	// CoordinatorQueue lists the event ids of those inputs, oldest first, so
	// the page can offer each one a force-insert (a person's messages only).
	CoordinatorQueue []string `json:"coordinator_queue"`
	// GitHubRepos is owner/name on github.com of each git directory, by its
	// path, from its saved remote page: what "PR #12" in a message links to.
	GitHubRepos map[string]string `json:"github_repos"`
}

// CreateProjectRequest is the New project dialog, or opens a folder.
type CreateProjectRequest struct {
	// Type is project (the default) or folder.
	Type string `json:"type,omitempty" enum:"project,folder"`
	// Name is required for a project; a folder is named after its folder
	// unless a name is given.
	Name string `json:"name,omitempty"`
	// Path is the folder to open for type folder: it must exist, and the
	// folder's project is returned when it already has one.
	Path string `json:"path,omitempty"`
	// NewGroup, for type folder, adds another group for the folder even when
	// it has one, so the same directory can be managed apart; Name names it
	// (default "<folder> (N)"). Without it the folder's group is returned.
	NewGroup bool   `json:"new_group,omitempty"`
	Goal     string `json:"goal,omitempty"`
	// Repos are local repository paths; each thread branches from the
	// repository's current branch.
	Repos           []string            `json:"repos,omitempty"`
	Directories     *[]rt.DirectorySpec `json:"directories,omitempty"`
	PrimaryRepoPath *string             `json:"primary_repo_path,omitempty"`
	DisableWorktree *bool               `json:"disable_worktree,omitempty"`
}

// ProjectDefaultsResponse is what new projects start from
// (.design/project-defaults.md): the user's defaults over the built-in
// values, and the built-in values alone. Only the settings and grants of
// each are meaningful; the other fields are empty.
type ProjectDefaultsResponse struct {
	Defaults db.Project `json:"defaults"`
	Builtin  db.Project `json:"builtin"`
}

// ForkProjectRequest names the fork (empty is "<source name> (fork)") and
// says what it copies besides the basics. An option left out keeps what a
// fork copied before there were options: the library and memory, not the
// schedules.
type ForkProjectRequest struct {
	Name      string `json:"name,omitempty"`
	Library   *bool  `json:"library,omitempty"`
	Memory    *bool  `json:"memory,omitempty"`
	Schedules *bool  `json:"schedules,omitempty"`
}

// ForkProjectResponse is the new project and how far its library copy is
// (empty state when the library was not copied).
type ForkProjectResponse struct {
	Project     db.Project           `json:"project"`
	LibraryCopy rt.LibraryCopyStatus `json:"library_copy"`
}

// UpdateProjectRequest changes the fields that are set.
type UpdateProjectRequest struct {
	Name                 *string             `json:"name,omitempty"`
	Goal                 *string             `json:"goal,omitempty"`
	Instructions         *string             `json:"instructions,omitempty"`
	Repos                *[]string           `json:"repos,omitempty"`
	Directories          *[]rt.DirectorySpec `json:"directories,omitempty"`
	PrimaryRepoPath      *string             `json:"primary_repo_path,omitempty"`
	PrimaryDirectoryMode *rt.DirectorySpec   `json:"primary_directory_mode,omitempty"`
	CoordinatorProfile   *string             `json:"coordinator_profile,omitempty"`
	ThreadProfile        *string             `json:"thread_profile,omitempty"`
	CoordinatorModel     *string             `json:"coordinator_model,omitempty"`
	ThreadModel          *string             `json:"thread_model,omitempty"`
	CoordinatorEffort    *string             `json:"coordinator_effort,omitempty" enum:",low,medium,high,max"`
	ThreadEffort         *string             `json:"thread_effort,omitempty" enum:",low,medium,high,max"`
	// CoordinatorAutoAnswer is when the coordinator answers its own decision
	// card with the recommended option without the user: off, delay,
	// delay:<minutes> or now. Empty is off (the default).
	CoordinatorAutoAnswer *string `json:"coordinator_auto_answer,omitempty"`
	// DecisionExpiryHours closes a decision card still waiting after this many
	// hours, as expired (kept in the conversation). 0 is off (the default);
	// at most 720.
	DecisionExpiryHours *int `json:"decision_expiry_hours,omitempty"`
	// ThreadAutoAnswer is the auto-answer setting new threads start with
	// (off, delay, delay:<minutes> or now); empty keeps a thread's default.
	ThreadAutoAnswer *string `json:"thread_auto_answer,omitempty"`
	// AutoStartRequests lets proposals a thread asked for start without the
	// user, as running slots free. Off by default.
	AutoStartRequests *bool `json:"auto_start_requests,omitempty"`
	// SkillsRepoOff and SkillsHomeOff stop the composer from offering the
	// skills in a thread's working directory and in the user's home directory.
	SkillsRepoOff *bool `json:"skills_repo_off,omitempty"`
	SkillsHomeOff *bool `json:"skills_home_off,omitempty"`
	// PromptSuggestions has the coordinator and threads suggest the user's
	// next prompt after each turn, shown in the composer. Off by default.
	PromptSuggestions    *bool   `json:"prompt_suggestions,omitempty"`
	ThreadPermissionMode *string `json:"thread_permission_mode,omitempty" enum:"default,acceptEdits,auto,bypassPermissions"`
	// ThreadSandbox is the runtime threads run in: empty on the host, or a name
	// from /projects/runtime's sandboxes.
	ThreadSandbox *string `json:"thread_sandbox,omitempty"`
	// ThreadMemoryBytes, ThreadTasks and ThreadCPU (thousandths of a core) limit
	// what one thread may use in a sandbox; zero removes that limit. When set:
	// memory at least 512 MiB, tasks at least 64, CPU at least 100.
	ThreadMemoryBytes *int64 `json:"thread_memory_bytes,omitempty"`
	ThreadTasks       *int   `json:"thread_tasks,omitempty"`
	ThreadCPU         *int   `json:"thread_cpu,omitempty"`
	// GitHubAuto are the groups of GitHub actions threads' tools may do
	// without a card (publish, rewrite, others, close, merge); any other call
	// asks. The whole list is replaced. Only the owner sets it, here.
	GitHubAuto *[]string `json:"github_auto,omitempty"`
	// ThreadGitHubAccess is the setting GitHubAuto replaced, still taken: allow
	// turns publish on, ask turns every group off.
	ThreadGitHubAccess *string `json:"thread_github_access,omitempty" enum:"ask,allow"`
	DisableWorktree    *bool   `json:"disable_worktree,omitempty"`
	// NotifyPRConflicts wakes the coordinator when a thread's PR enters merge
	// conflicts (it asks the user on a decision card). Off by default: the
	// conflict shows on the thread's card, with a Resolve button.
	NotifyPRConflicts *bool `json:"notify_pr_conflicts,omitempty"`
	// MaxRunningThreads is how many threads of the project may run at once;
	// the rest wait. 1..100; a new project starts at 4.
	MaxRunningThreads *int  `json:"max_running_threads,omitempty"`
	Starred           *bool `json:"starred,omitempty"`
	Paused            *bool `json:"paused,omitempty"`
	Archived          *bool `json:"archived,omitempty"`
	// Config changes the project's wide config (db.ProjectConfig): the
	// notification preferences today. Only the settings it names change; an
	// unknown setting, kind or channel is a 400.
	Config *db.ConfigPatch `json:"config,omitempty"`
}

// RecoverCoordinatorRequest resolves an interrupted input after reviewing its effects.
type RecoverCoordinatorRequest struct {
	InputID string `json:"input_id" binding:"required"`
	Action  string `json:"action" binding:"required" enum:"retry,skip"`
}

// MemoryResponse lists memory files.
// SkillSourcesResponse lists the places the composer reads skills from.
type SkillSourcesResponse struct {
	Sources []rt.SkillSource `json:"sources"`
}

type MemoryResponse struct {
	Dir   string          `json:"dir"`
	Files []rt.MemoryFile `json:"files"`
}

// MemoryFileResponse is one memory file.
type MemoryFileResponse struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// WriteMemoryRequest writes a memory file.
type WriteMemoryRequest struct {
	Content string `json:"content"`
}

// LibraryResponse lists library files.
type LibraryResponse struct {
	Dir   string           `json:"dir"`
	Files []rt.LibraryFile `json:"files"`
}

// LibraryTreeResponse lists one directory of the library.
type LibraryTreeResponse struct {
	Dir     string            `json:"dir"`
	Path    string            `json:"path"`
	Entries []rt.LibraryEntry `json:"entries"`
}

// LibrarySearchResponse is one page of library search hits.
type LibrarySearchResponse struct {
	Query   string            `json:"query"`
	Path    string            `json:"path"`
	Entries []rt.LibraryEntry `json:"entries"`
	// Truncated is true when a cap or the deadline cut the walk short, so the
	// list may be missing hits.
	Truncated bool `json:"truncated"`
	// NextCursor, when set, asks for the next page.
	NextCursor string `json:"next_cursor,omitempty"`
}

// UsageResponse is token use by model and by thread.
type UsageResponse struct {
	ByModel  []db.ModelUsage `json:"by_model"`
	ByThread []ThreadUsage   `json:"by_thread"`
}

// ThreadUsage is one thread's token use.
type ThreadUsage struct {
	ThreadID     string `json:"thread_id"`
	Title        string `json:"title"`
	Model        string `json:"model"`
	Turns        int    `json:"turns"`
	InputTokens  int64  `json:"input_tokens"`
	OutputTokens int64  `json:"output_tokens"`
}

// InspectRepoRequest checks a local repository path.
type InspectRepoRequest struct {
	Path string `json:"path" binding:"required"`
}

// InspectRepoResponse is the concrete repository a path resolves to.
type InspectRepoResponse struct {
	OK     bool   `json:"ok"`
	Root   string `json:"root,omitempty"`
	Branch string `json:"branch,omitempty"`
	Dirty  bool   `json:"dirty,omitempty"`
	// Empty is true when the repository has no commits yet.
	Empty bool `json:"empty,omitempty"`
	// RemoteURL is the web page of the repository's remote, if any.
	RemoteURL string `json:"remote_url,omitempty"`
	Error     string `json:"error,omitempty"`
}

// InspectDirectoryResponse describes a Git repository or a plain directory.
type InspectDirectoryResponse struct {
	OK     bool   `json:"ok"`
	Root   string `json:"root"`
	Kind   string `json:"kind" enum:",git,directory"`
	Branch string `json:"branch"`
	Dirty  bool   `json:"dirty"`
	// Empty is true when a Git repository has no commits yet.
	Empty bool `json:"empty"`
	// RemoteURL is the web page of a Git repository's remote, if any.
	RemoteURL string `json:"remote_url,omitempty"`
	Error     string `json:"error"`
}

// ProjectModelsResponse lists the models the host offers. Error is set (and
// Models may be empty) when the list could not be fetched; a model ID can
// still be typed by hand.
type ProjectModelsResponse struct {
	Models []rt.Model `json:"models"`
	Error  string     `json:"error,omitempty"`
}

// ProjectRuntimeResponse is what threads run on.
type ProjectRuntimeResponse struct {
	// CLIPath is the Claude Code CLI; empty when none is installed.
	CLIPath string `json:"cli_path"`
	// BaseURL is the gateway threads send model calls to; empty when
	// Claude Code uses its own login.
	BaseURL string `json:"base_url"`
	// MaxRunningThreadsLimit is the most threads a project can be limited to.
	MaxRunningThreadsLimit int `json:"max_running_threads_limit"`
	// Sandboxes are the runtimes a project's threads can run in, the host
	// first; thread_sandbox takes a name (empty is the host).
	Sandboxes []SandboxRuntime `json:"sandboxes"`
}

// SandboxRuntime is one runtime threads can run in.
type SandboxRuntime struct {
	Name string `json:"name"`
	// Isolation is how strong its boundary is: none, process, userkernel, vm, remote.
	Isolation string `json:"isolation"`
	// Available is false when it cannot run on this machine; Reason says why
	// and how to fix it.
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
	// Levels are what a project's threads get in it, axis by axis (storage,
	// network, exec, credentials, resources).
	Levels map[string]string `json:"levels"`
}

// DeleteProjectRequest confirms a delete with the project's name.
type DeleteProjectRequest struct {
	ConfirmName string `json:"confirm_name" binding:"required"`
}

// DeleteLibraryFolderRequest confirms a library folder delete.
type DeleteLibraryFolderRequest struct {
	ConfirmName string `json:"confirm_name" binding:"required"`
}

// DeletedProjectListResponse lists deleted projects, most recently deleted
// first.
type DeletedProjectListResponse struct {
	Projects []db.Project `json:"projects"`
}

// OKResponse acknowledges an action.
type OKResponse struct {
	OK bool `json:"ok"`
}

// Handler is the Projects HTTP module.
type Handler struct {
	svc      *rt.Service
	updateMu sync.Mutex
	streams  sync.Map // server-issued stream token -> *eventStream
}

// NewHandler builds the module.
func NewHandler(svc *rt.Service) *Handler { return &Handler{svc: svc} }

// resolved is a directory list inspected outside updateMu, against the
// project's directories at the time.
type resolved struct {
	previous []db.Repo
	disabled bool
	repos    []db.Repo
}

var _ module.Module = (*Handler)(nil)

// RegisterRoutes mounts the Projects endpoints.
func (h *Handler) RegisterRoutes(r *module.Routes) {
	api := r.API
	tag := swagger.WithTags("projects")
	api.GET("/projects", h.list, tag,
		swagger.WithDescription("List projects and folders (each has a type) with thread counts per Overview group"),
		swagger.WithQuery("q", "string", "Search name, goal and folder path"),
		swagger.WithQuery("archived", "boolean", "List archived projects"),
		swagger.WithResponseModel(ProjectListResponse{}))
	api.POST("/projects", h.create, tag,
		swagger.WithDescription("Create a project, or open a folder (type folder with its path; the folder's existing group is returned when there is one, unless new_group asks for another)"),
		swagger.WithRequestModel(CreateProjectRequest{}),
		swagger.WithResponseModel(db.Project{}))
	api.GET("/projects/models", h.models, tag,
		swagger.WithDescription("Models the coordinator and threads can use"),
		swagger.WithResponseModel(ProjectModelsResponse{}))
	h.registerProfileRoutes(api, tag)
	api.GET("/projects/runtime", h.runtime, tag,
		swagger.WithDescription("What threads run on: the Claude Code CLI and the gateway it is pointed at"),
		swagger.WithResponseModel(ProjectRuntimeResponse{}))
	api.GET("/projects/defaults", h.getDefaults, tag,
		swagger.WithDescription("The settings new projects start from: the user's project defaults over the built-in values, and the built-in values"),
		swagger.WithResponseModel(ProjectDefaultsResponse{}))
	api.PATCH("/projects/defaults", h.updateDefaults, tag,
		swagger.WithDescription("Change the project defaults: the settings part of a project's PATCH, checked the same way. Fields that belong to one project (name, goal, instructions, directories, star, pause, archive) are a 400. Existing projects do not change."),
		swagger.WithRequestModel(UpdateProjectRequest{}),
		swagger.WithResponseModel(ProjectDefaultsResponse{}))
	api.DELETE("/projects/defaults", h.resetDefaults, tag,
		swagger.WithDescription("Forget the project defaults: new projects start from the built-in values again"),
		swagger.WithResponseModel(ProjectDefaultsResponse{}))
	api.POST("/projects/directories", h.browseDirectories, tag,
		swagger.WithDescription("Browse directories under the server user home or a directory the app already works in; hidden folders only when asked. The answer names the allowed root the directory was found under."),
		swagger.WithRequestModel(BrowseDirectoriesRequest{}),
		swagger.WithResponseModel(BrowseDirectoriesResponse{}))
	api.POST("/projects/directories/create", h.createDirectory, tag,
		swagger.WithDescription("Create one folder inside a directory the browser may list (same allowed roots); 409 when the name is taken"),
		swagger.WithRequestModel(CreateDirectoryRequest{}),
		swagger.WithResponseModel(CreateDirectoryResponse{}),
		swagger.WithErrorResponses(swagger.ErrorResponseConfig{Code: http.StatusConflict, Message: "a folder with that name already exists"}))
	api.POST("/projects/directories/inspect", h.inspectDirectory, tag,
		swagger.WithDescription("Inspect a local directory or Git repository"),
		swagger.WithRequestModel(InspectRepoRequest{}),
		swagger.WithResponseModel(InspectDirectoryResponse{}))
	api.POST("/projects/repos/inspect", h.inspectRepo, tag,
		swagger.WithDescription("Check a local repository path and return its root and current branch"),
		swagger.WithRequestModel(InspectRepoRequest{}),
		swagger.WithResponseModel(InspectRepoResponse{}))
	api.GET("/projects/:id", h.get, tag,
		swagger.WithDescription("Get a project with its threads"),
		swagger.WithResponseModel(ProjectDetailResponse{}))
	api.POST("/projects/:id/directories/remotes", h.readRemotes, tag,
		swagger.WithDescription("Read the remote web page of the project's Git directories again (adding a directory records it once; this catches up a changed remote). A directory that is not there keeps its page; the answer is the project."),
		swagger.WithResponseModel(db.Project{}))
	api.POST("/projects/:id/links/refresh", h.refreshLinks, tag,
		swagger.WithDescription("Read the project's open issues and PRs from GitHub again now: the least recently read first, at most 20 per call. An item read under 30 seconds ago answers recent without asking GitHub, and so does every item when the project was refreshed this way under a minute ago; while GitHub's request budget is nearly used up the answer is limited. The readings arrive on the threads' events; the answer only says what happened to each item."),
		swagger.WithResponseModel(rt.RefreshLinksResponse{}))
	api.POST("/projects/:id/coordinator/recover", h.recoverCoordinator, tag,
		swagger.WithDescription("Resolve an interrupted coordinator input; retry may repeat side effects"),
		swagger.WithRequestModel(RecoverCoordinatorRequest{}),
		swagger.WithResponseModel(ProjectDetailResponse{}))
	api.POST("/projects/:id/coordinator/stop", h.stopCoordinator, tag,
		swagger.WithDescription("Interrupt the running coordinator turn the way the user's stop button means it: the message and the reply produced so far stay, nothing needs recovery"),
		swagger.WithResponseModel(ProjectDetailResponse{}))
	api.POST("/projects/:id/coordinator/restart", h.restartCoordinator, tag,
		swagger.WithDescription("Restart the coordinator process: stop a running turn the way the stop button does, close the Claude process and release its session; the conversation and session are kept and the next message resumes in a fresh process. An interrupted input stays for the user to retry or skip."),
		swagger.WithResponseModel(ProjectDetailResponse{}),
		swagger.WithErrorResponses(swagger.ErrorResponseConfig{Code: http.StatusConflict, Message: "a restart is already in progress"}))
	api.POST("/projects/:id/coordinator/queue/:eid/insert", h.insertCoordinatorQueued, tag,
		swagger.WithDescription("Force a queued coordinator message into the running turn now: the model reads it at its next step, without stopping the turn, and it no longer starts a turn of its own. 409 when nothing is running that can take it, or the message was already sent."),
		swagger.WithResponseModel(ProjectDetailResponse{}),
		swagger.WithErrorResponses(swagger.ErrorResponseConfig{Code: http.StatusConflict, Message: "the message is no longer waiting, or the running turn cannot take it now"}))
	api.POST("/projects/:id/coordinator/queue/:eid/interrupt", h.interruptCoordinatorQueued, tag,
		swagger.WithDescription("Stop the running coordinator turn and answer a queued message in a new turn right away: the stopped turn keeps its partial reply and completed tool results, and nothing else is re-run. 409 when the message is no longer waiting."),
		swagger.WithResponseModel(ProjectDetailResponse{}),
		swagger.WithErrorResponses(swagger.ErrorResponseConfig{Code: http.StatusConflict, Message: "the message is no longer waiting"}))
	api.GET("/projects/:id/thread-model-reset", h.threadModelReset, tag,
		swagger.WithDescription("Preview resetting worker profiles and models to follow this project."), swagger.WithResponseModel(db.ThreadModelReset{}))
	api.POST("/projects/:id/thread-model-reset", h.threadModelReset, tag,
		swagger.WithDescription("Confirm the preview and reset this project's workers without interrupting turns."), swagger.WithRequestModel(db.ThreadModelReset{}), swagger.WithResponseModel(db.ThreadModelReset{}))
	api.PATCH("/projects/:id", h.update, tag,
		swagger.WithDescription("Update project settings; pause, resume, archive, unarchive, star. A folder has no repos or thread model: setting either on a folder is a 400."),
		swagger.WithRequestModel(UpdateProjectRequest{}),
		swagger.WithResponseModel(db.Project{}))
	api.DELETE("/projects/:id", h.delete, tag,
		swagger.WithDescription("Delete a project: a soft delete. It is archived (its threads and coordinator stop, its IM chats are unbound and told), then hidden from everything; its records stay and Restore brings it back. Nothing on disk is touched: GET /projects/{id}/leftovers lists what is left there. confirm_name must be the project's name. A folder cannot be deleted (400); remove it from the sidebar with PATCH archived=true."),
		swagger.WithRequestModel(DeleteProjectRequest{}),
		swagger.WithResponseModel(OKResponse{}))
	api.GET("/projects/deleted", h.listDeleted, tag,
		swagger.WithDescription("List deleted projects, most recently deleted first"),
		swagger.WithResponseModel(DeletedProjectListResponse{}))
	api.POST("/projects/:id/restore", h.restore, tag,
		swagger.WithDescription("Restore a deleted project. It comes back archived: nothing restarts until it is unarchived. What was removed from disk meanwhile stays removed."),
		swagger.WithResponseModel(db.Project{}))
	api.GET("/projects/:id/leftovers", h.leftovers, tag,
		swagger.WithDescription("What a project (deleted or not) still has on disk: its own directory, its threads' worktrees and their local branches, with sizes and whether a worktree has uncommitted changes or a branch unpushed commits. Read only: Projects removes none of it; the user does, by hand, if they want."),
		swagger.WithResponseModel(rt.ProjectLeftovers{}))
	api.GET("/projects/:id/fork", h.forkPreview, tag,
		swagger.WithDescription("What forking the project could copy: the library's files and size, the memory files and the schedules"),
		swagger.WithResponseModel(rt.ForkPreview{}))
	api.POST("/projects/:id/fork", h.fork, tag,
		swagger.WithDescription("Fork a project into a new one. Its settings and composer skills are always copied, its grants (GitHub approvals, auto-start) and IM chats never; the library, memory and schedules as the request says. Its conversation, threads and usage are not (the fork starts like a new project). The library is copied in the background: follow it at GET /projects/{id}/library/copy. A folder cannot be forked"),
		swagger.WithRequestModel(ForkProjectRequest{}),
		swagger.WithResponseModel(ForkProjectResponse{}))
	api.GET("/projects/:id/library/copy", h.libraryCopy, tag,
		swagger.WithDescription("How far a fork's library copy is; an empty state when no copy runs or ran since the server started"),
		swagger.WithResponseModel(rt.LibraryCopyStatus{}))

	api.PUT("/projects/events", h.watchEvents, tag,
		swagger.WithDescription("Subscribe or unsubscribe one project on a live multiplexed event stream. The stream token comes from the X-Projects-Stream response header."),
		swagger.WithRequestModel(WatchEventsRequest{}))
	api.GET("/projects/events", h.allEvents, tag,
		swagger.WithQuery("mux", "boolean", "Allow dynamic project subscriptions. Named project frames carry clipped events in addition to the ordinary sidebar frames."),
		swagger.WithDescription("Server-sent events for every project, for the sidebar and lists: project, thread and coordinator frames only. Transcript entries (thread_event) and streamed coordinator text are not sent here; subscribe to /projects/{id}/events for those"),
		swagger.WithResponseModel(rt.Event{}))
	api.GET("/projects/:id/events", h.events, tag,
		swagger.WithDescription("Server-sent events for one project: message_delta (streamed coordinator text), thread, thread_event (a main thread's are the project conversation), project, coordinator"),
		swagger.WithQuery("clip", "boolean", "Send transcript entries the way GET /projects/threads/{id}/events?clip=true reads them: long tool output and input cut and marked clipped"),
		swagger.WithResponseModel(rt.Event{}))

	api.GET("/projects/:id/skill-sources", h.skillSources, tag,
		swagger.WithDescription("The places the composer reads skills from for this project (its own folders, its repository, the user's home), whether each is on and how many skills it holds"),
		swagger.WithResponseModel(SkillSourcesResponse{}))

	api.GET("/projects/:id/memory", h.listMemory, tag,
		swagger.WithDescription("List memory files"),
		swagger.WithResponseModel(MemoryResponse{}))
	api.GET("/projects/:id/memory/:name", h.readMemory, tag,
		swagger.WithDescription("Read a memory file"),
		swagger.WithResponseModel(MemoryFileResponse{}))
	api.PUT("/projects/:id/memory/:name", h.writeMemory, tag,
		swagger.WithDescription("Write a memory file"),
		swagger.WithRequestModel(WriteMemoryRequest{}),
		swagger.WithResponseModel(MemoryFileResponse{}))
	api.DELETE("/projects/:id/memory/:name", h.deleteMemory, tag,
		swagger.WithDescription("Delete a memory file"),
		swagger.WithResponseModel(OKResponse{}))

	api.GET("/projects/:id/library", h.listLibrary, tag,
		swagger.WithDescription("List library files (uploads, thread outputs, and the threads' scratch under .tmp/)"),
		swagger.WithResponseModel(LibraryResponse{}))
	api.GET("/projects/:id/library/tree", h.libraryTree, tag,
		swagger.WithDescription("List one directory level of the library (folders first, then files by name); expand a folder by asking for its path. The threads' scratch (.tmp/) is listed too"),
		swagger.WithQuery("path", "string", "Library-relative directory; empty is the library root"),
		swagger.WithResponseModel(LibraryTreeResponse{}))
	api.GET("/projects/:id/library/search", h.searchLibrary, tag,
		swagger.WithDescription("Search file and folder names across the whole library tree (or below path). Names match as a case-insensitive substring (CJK as typed); results are exact-name first, then prefix, then substring, each by path. A depth/entry cap and a timeout bound the walk; truncated says the list may be incomplete. An empty q finds nothing."),
		swagger.WithQuery("q", "string", "Name substring to look for; empty finds nothing"),
		swagger.WithQuery("path", "string", "Library-relative folder to search below; empty is the whole library"),
		swagger.WithQuery("limit", "integer", "Hits per page (default 200, max 500)"),
		swagger.WithQuery("cursor", "string", "Opaque cursor from a previous page's next_cursor"),
		swagger.WithResponseModel(LibrarySearchResponse{}))
	api.GET("/projects/:id/library/archive", h.archiveLibrary, tag,
		swagger.WithDescription("Download a library folder as a zip (at most 200 files and 40 MB uncompressed; over that is 413 with the reason). Hidden entries — the scratch subtree excepted — and symlinks are left out."),
		swagger.WithQuery("path", "string", "Library-relative folder; empty is the library root"))
	api.POST("/projects/:id/library", h.uploadLibrary, tag,
		swagger.WithDescription("Upload files (multipart field \"files\") to the library"),
		swagger.WithMiddleware(module.UploadRequest(maxUpload)),
		swagger.WithResponseModel(LibraryResponse{}))
	api.POST("/projects/:id/attachments", h.uploadAttachments, tag,
		swagger.WithDescription("Upload files for a message (multipart field \"files\"); they are kept in the library under uploads/"),
		swagger.WithMiddleware(module.UploadRequest(maxUpload)),
		swagger.WithResponseModel(rt.AttachmentsResponse{}))
	api.GET("/projects/:id/library/file", h.downloadLibrary, tag,
		swagger.WithDescription("Download a library file"),
		swagger.WithQuery("path", "string", "Library-relative path"))
	api.DELETE("/projects/:id/library/file", h.deleteLibrary, tag,
		swagger.WithDescription("Delete a library file"),
		swagger.WithQuery("path", "string", "Library-relative path"),
		swagger.WithResponseModel(OKResponse{}))

	api.GET("/projects/:id/library/folder", h.libraryFolder, tag,
		swagger.WithDescription("Count what a library folder holds — files (symlinks and special files included, never followed), folders and the regular files' total size — so a delete can say what it removes. Same checks as DELETE: the library root and the scratch root (.tmp) are 400, as is any path through a symlink; truncated says the count stopped early and is a lower bound"),
		swagger.WithQuery("path", "string", "Library-relative folder"),
		swagger.WithResponseModel(rt.LibraryFolderSummary{}))
	api.DELETE("/projects/:id/library/folder", h.deleteLibraryFolder, tag,
		swagger.WithDescription("Delete a library folder and everything in it; it cannot be undone. confirm_name must be the folder's own name (its last path segment). The path is resolved inside the project's library: \"..\", a path through a symlink, the library root and the scratch root (.tmp) are 400; a missing folder (deleted by another request, say) is 404. Symlinks inside are removed themselves, never followed"),
		swagger.WithQuery("path", "string", "Library-relative folder"),
		swagger.WithRequestModel(DeleteLibraryFolderRequest{}),
		swagger.WithResponseModel(OKResponse{}))

	api.GET("/projects/:id/dirs/tree", h.dirsTree, tag,
		swagger.WithDescription("List one level of the directories the project covers (a folder's path, a project's repositories and directories). An empty path lists those directories (path \"<index>\", dir their absolute path); \"<index>/<relative path>\" lists a folder inside one. Symlinks are listed, never followed; nothing outside the directories is reachable. Tingly Box's data folders and names that usually hold secrets (.env, keys, .git, …) are listed with blocked set and are not opened (403). The whole route is 403 while the project's config.project_files is off (the default)"),
		swagger.WithQuery("path", "string", "\"<index>/<relative path>\"; empty lists the covered directories"),
		swagger.WithResponseModel(LibraryTreeResponse{}))
	api.GET("/projects/:id/dirs/file", h.downloadDir, tag,
		swagger.WithDescription("Download a file from the directories the project covers, as an attachment (nosniff). A blocked file is 403, and so is every file while config.project_files is off (the default)"),
		swagger.WithQuery("path", "string", "\"<index>/<relative path>\" from /projects/{id}/dirs/tree"))
	api.GET("/projects/:id/files", h.listFiles, tag,
		swagger.WithDescription("The files every thread of the project sent with send_file, the coordinator's included, newest first (at most 1000), each named by its thread; missing marks one no longer in the library. Download one through its thread's attachments/file"),
		swagger.WithResponseModel(rt.PublishedFilesResponse{}))
	api.GET("/projects/defaults/coordinator-prompt", h.defaultCoordinatorPrompt, tag,
		swagger.WithDescription("The coordinator system prompt new projects start with (the built-in one until the defaults set their own), and the built-in one"),
		swagger.WithResponseModel(CoordinatorPromptResponse{}))
	api.PUT("/projects/defaults/coordinator-prompt", h.setDefaultCoordinatorPrompt, tag,
		swagger.WithDescription("Set the coordinator system prompt new projects start with; empty, or the built-in text, follows the built-in one. Existing projects do not change"),
		swagger.WithRequestModel(CoordinatorPromptRequest{}),
		swagger.WithResponseModel(CoordinatorPromptResponse{}))
	api.GET("/projects/:id/coordinator-prompt", h.coordinatorPrompt, tag,
		swagger.WithDescription("The system prompt the project's coordinator runs with, and the built-in one"),
		swagger.WithResponseModel(CoordinatorPromptResponse{}))
	api.PUT("/projects/:id/coordinator-prompt", h.setCoordinatorPrompt, tag,
		swagger.WithDescription("Set the coordinator's system prompt from its next turn; empty, or the built-in text, follows the built-in one"),
		swagger.WithRequestModel(CoordinatorPromptRequest{}),
		swagger.WithResponseModel(CoordinatorPromptResponse{}))
	api.GET("/projects/defaults/output-style", h.defaultOutputStyle, tag,
		swagger.WithDescription("The output style new projects start with, and the presets' texts"),
		swagger.WithResponseModel(OutputStyleResponse{}))
	api.PUT("/projects/defaults/output-style", h.setDefaultOutputStyle, tag,
		swagger.WithDescription("Set the output style new projects start with. Existing projects do not change"),
		swagger.WithRequestModel(OutputStyleRequest{}),
		swagger.WithResponseModel(OutputStyleResponse{}))
	api.GET("/projects/:id/output-style", h.outputStyle, tag,
		swagger.WithDescription("How the project's agents write their messages: off, a preset or custom, and the presets' texts"),
		swagger.WithResponseModel(OutputStyleResponse{}))
	api.PUT("/projects/:id/output-style", h.setOutputStyle, tag,
		swagger.WithDescription("Set the output style from the agents' next turn; an empty style turns it off"),
		swagger.WithRequestModel(OutputStyleRequest{}),
		swagger.WithResponseModel(OutputStyleResponse{}))
	api.GET("/projects/:id/usage", h.usage, tag,
		swagger.WithDescription("Token use by model and by thread"),
		swagger.WithResponseModel(UsageResponse{}))
	h.registerScheduleRoutes(api, tag)
}

func (h *Handler) project(c *gin.Context) (*db.Project, bool) {
	p, err := h.svc.Store.GetProject(c.Param("id"))
	if err != nil {
		apierr.Store(c, err, "project")
		return nil, false
	}
	return p, true
}

func projectView(p db.Project) db.Project {
	p.Repos = append([]db.Repo(nil), p.Repos...)
	p.ApplyDirectoryDefaults()
	// The stored config is sparse and may be empty; the API answers the
	// effective values so no client needs to know the defaults.
	cfg := db.ParseProjectConfig(p.ConfigJSON)
	p.Config = &cfg
	return p
}

func (h *Handler) list(c *gin.Context) {
	projects, err := h.svc.Store.ListProjects(c.Query("q"), c.Query("archived") == "true")
	if err != nil {
		apierr.Store(c, err, "projects")
		return
	}
	all, err := h.svc.Store.ThreadCounts()
	if err != nil {
		apierr.Store(c, err, "threads")
		return
	}
	decisions, err := h.svc.Store.OpenDecisions()
	if err != nil {
		apierr.Store(c, err, "decisions")
		return
	}
	out := make([]ProjectSummary, 0, len(projects))
	for _, p := range projects {
		out = append(out, ProjectSummary{Project: projectView(p), Threads: db.CountsOf(all[p.ID]), Decisions: decisions[p.ID]})
	}
	c.JSON(http.StatusOK, ProjectListResponse{Projects: out})
}

func (h *Handler) create(c *gin.Context) {
	var req CreateProjectRequest
	if !apierr.Bind(c, &req) {
		return
	}
	if req.Repos != nil && (req.Directories != nil || req.PrimaryRepoPath != nil) {
		apierr.BadRequest(c, "repos cannot be combined with directory settings")
		return
	}
	if req.Directories != nil && req.DisableWorktree != nil {
		apierr.BadRequest(c, "directories cannot be combined with disable_worktree")
		return
	}
	if req.Type == db.ProjectFolder && (req.Directories != nil || req.PrimaryRepoPath != nil || req.DisableWorktree != nil) {
		apierr.BadRequest(c, "directory settings do not apply to a folder")
		return
	}
	p, err := h.svc.Create(c.Request.Context(), rt.NewProjectSpec{Type: req.Type, Name: req.Name, Goal: req.Goal, Repos: req.Repos, Path: req.Path, NewGroup: req.NewGroup, Directories: req.Directories, PrimaryRepoPath: req.PrimaryRepoPath})
	if err != nil {
		apierr.BadRequest(c, err.Error())
		return
	}
	status := http.StatusCreated
	if p.Type == db.ProjectFolder && !req.NewGroup {
		// Opening a folder returns its project, new or not.
		status = http.StatusOK
	}
	c.JSON(status, projectView(*p))
}

func (h *Handler) refreshLinks(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	results, err := h.svc.Links.RefreshProject(c.Request.Context(), p.ID)
	if err != nil {
		apierr.Store(c, err, "project")
		return
	}
	c.JSON(http.StatusOK, rt.RefreshLinksResponse{Results: results})
}

func (h *Handler) forkPreview(c *gin.Context) {
	out, err := h.svc.ForkPreview(c.Param("id"))
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			apierr.Store(c, err, "project")
			return
		}
		apierr.BadRequest(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, out)
}

// readRemotes reads the remote web page of the project's Git directories
// again, for the settings' refresh button: adding a directory records it once,
// so a remote changed later (or a directory added before pages were recorded)
// is caught up by hand, not by a background job. A directory that is not
// there now keeps what it had.
func (h *Handler) readRemotes(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	var paths []string
	for _, r := range p.Repos {
		if p.EffectiveRepo(r).Kind != db.RepoGit {
			continue
		}
		if _, err := os.Stat(r.Path); err == nil {
			paths = append(paths, r.Path)
		}
	}
	urls := make([]string, len(paths))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i, path := range paths {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			urls[i] = rt.RemoteURL(c.Request.Context(), path)
		}()
	}
	wg.Wait()
	found := make(map[string]string, len(paths))
	for i, u := range urls {
		found[paths[i]] = u
	}
	h.updateMu.Lock()
	defer h.updateMu.Unlock()
	if p, ok = h.project(c); !ok {
		return
	}
	changed := false
	for i, r := range p.Repos {
		if u, ok := found[r.Path]; ok && u != r.RemoteURL {
			p.Repos[i].RemoteURL, changed = u, true
		}
	}
	if changed {
		if err := h.svc.Store.SetProjectRepos(p.ID, p.Repos); err != nil {
			apierr.Store(c, err, "project")
			return
		}
		view := projectView(*p)
		h.svc.Hub.Publish(rt.Event{Type: rt.EventProject, ProjectID: p.ID, Data: &view})
	}
	c.JSON(http.StatusOK, projectView(*p))
}

func (h *Handler) fork(c *gin.Context) {
	var req ForkProjectRequest
	if !apierr.Bind(c, &req) {
		return
	}
	on := func(b *bool, def bool) bool {
		if b == nil {
			return def
		}
		return *b
	}
	fork, err := h.svc.Fork(c.Param("id"), rt.ForkOptions{
		Name:      req.Name,
		Library:   on(req.Library, true),
		Memory:    on(req.Memory, true),
		Schedules: on(req.Schedules, false),
	})
	if err != nil {
		// An unknown project is 404; everything else (a folder, a failed
		// copy) is the caller's mistake in words.
		if errors.Is(err, db.ErrNotFound) {
			apierr.Store(c, err, "project")
			return
		}
		apierr.BadRequest(c, err.Error())
		return
	}
	c.JSON(http.StatusCreated, ForkProjectResponse{Project: projectView(*fork), LibraryCopy: h.svc.LibraryCopyStatus(fork.ID)})
}

func (h *Handler) libraryCopy(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, h.svc.LibraryCopyStatus(p.ID))
}

func defaultsView(p *db.Project) db.Project {
	v := *p
	v.Repos = []db.Repo{}
	if v.GitHubAuto == nil {
		v.GitHubAuto = []string{}
	}
	// Like a project, the defaults answer the effective config.
	cfg := db.ParseProjectConfig(v.ConfigJSON)
	v.Config = &cfg
	return v
}

func (h *Handler) writeDefaults(c *gin.Context) {
	d, err := h.svc.Defaults()
	if err != nil {
		apierr.BadRequest(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, ProjectDefaultsResponse{Defaults: defaultsView(d), Builtin: defaultsView(rt.BuiltinDefaults())})
}

func (h *Handler) getDefaults(c *gin.Context) { h.writeDefaults(c) }

func (h *Handler) updateDefaults(c *gin.Context) {
	var req UpdateProjectRequest
	if !apierr.Bind(c, &req) {
		return
	}
	if req.Name != nil || req.Goal != nil || req.Instructions != nil || req.Repos != nil || req.Directories != nil ||
		req.PrimaryRepoPath != nil || req.PrimaryDirectoryMode != nil || req.DisableWorktree != nil ||
		req.ThreadGitHubAccess != nil || req.Starred != nil || req.Paused != nil || req.Archived != nil {
		apierr.BadRequest(c, "only settings that carry over to new projects can be defaults")
		return
	}
	if req.Config != nil && req.Config.ProjectFiles != nil {
		apierr.BadRequest(c, "project_files is granted per project (it reads this project's directories) and cannot be a default")
		return
	}
	h.updateMu.Lock()
	defer h.updateMu.Unlock()
	d, err := h.svc.Defaults()
	if err != nil {
		apierr.BadRequest(c, err.Error())
		return
	}
	if code, msg := h.applySettings(c.Request.Context(), d, req); code != 0 {
		apierr.Message(c, code, msg)
		return
	}
	if err := h.svc.SaveDefaults(d); err != nil {
		apierr.BadRequest(c, err.Error())
		return
	}
	h.writeDefaults(c)
}

func (h *Handler) resetDefaults(c *gin.Context) {
	h.updateMu.Lock()
	defer h.updateMu.Unlock()
	if err := h.svc.ResetDefaults(); err != nil {
		apierr.BadRequest(c, err.Error())
		return
	}
	h.writeDefaults(c)
}

func (h *Handler) models(c *gin.Context) {
	models, err := h.svc.Host.Models(c.Request.Context())
	resp := ProjectModelsResponse{Models: models}
	if resp.Models == nil {
		resp.Models = []rt.Model{}
	}
	if err != nil {
		resp.Error = err.Error()
	}
	c.JSON(http.StatusOK, resp)
}

func (h *Handler) runtime(c *gin.Context) {
	env, _ := h.svc.Host.ThreadEnv(c.Request.Context())
	resp := ProjectRuntimeResponse{CLIPath: rt.ClaudeCLIPath(), MaxRunningThreadsLimit: rt.MaxRunningThreadsLimit, Sandboxes: sandboxRuntimes(c.Request.Context())}
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "ANTHROPIC_BASE_URL="); ok {
			resp.BaseURL = v
		}
	}
	c.JSON(http.StatusOK, resp)
}

func (h *Handler) inspectDirectory(c *gin.Context) {
	var req InspectRepoRequest
	if !apierr.Bind(c, &req) {
		return
	}
	info, err := rt.InspectDirectory(c.Request.Context(), req.Path)
	if err != nil {
		c.JSON(http.StatusOK, InspectDirectoryResponse{Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, InspectDirectoryResponse{OK: true, Root: info.Root, Kind: info.Kind, Branch: info.Branch, Dirty: info.Dirty, Empty: info.Empty, RemoteURL: info.RemoteURL})
}

func (h *Handler) inspectRepo(c *gin.Context) {
	var req InspectRepoRequest
	if !apierr.Bind(c, &req) {
		return
	}
	repos, err := rt.ResolveRepos(c.Request.Context(), []string{req.Path})
	if err != nil {
		c.JSON(http.StatusOK, InspectRepoResponse{Error: err.Error()})
		return
	}
	info, err := rt.InspectRepo(c.Request.Context(), repos[0].Path)
	if err != nil {
		c.JSON(http.StatusOK, InspectRepoResponse{Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, InspectRepoResponse{OK: true, Root: info.Root, Branch: info.Branch, Dirty: info.Dirty, Empty: info.Empty, RemoteURL: info.RemoteURL})
}

func (h *Handler) recoverCoordinator(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	var req RecoverCoordinatorRequest
	if !apierr.Bind(c, &req) {
		return
	}
	if req.Action != "retry" && req.Action != "skip" {
		apierr.BadRequest(c, "action must be retry or skip")
		return
	}
	if err := h.svc.Coordinator.RecoverInput(p.ID, req.InputID, req.Action == "retry"); err != nil {
		apierr.Message(c, http.StatusConflict, err.Error())
		return
	}
	h.get(c)
}

// restartCoordinator closes the coordinator's process so the next turn starts
// a fresh one on the same session.
func (h *Handler) restartCoordinator(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	if err := h.svc.Coordinator.Restart(p.ID); err != nil {
		if errors.Is(err, rt.ErrBusy) {
			apierr.Message(c, http.StatusConflict, err.Error())
			return
		}
		apierr.Message(c, http.StatusInternalServerError, err.Error())
		return
	}
	h.get(c)
}

// stopCoordinator interrupts the running coordinator turn the way the stop
// button means it: nothing is left uncertain, the conversation carries on.
func (h *Handler) stopCoordinator(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	// Send the coordinator an interrupt and wait for the turn to end; a turn
	// still ending when the grace period passes is reported as it is.
	ctx, cancel := context.WithTimeout(c.Request.Context(), agentboot.SessionCloseTimeout)
	defer cancel()
	if _, err := h.svc.Coordinator.StopTurnWait(ctx, p.ID); err != nil {
		apierr.BadRequest(c, err.Error())
		return
	}
	h.get(c)
}

// insertCoordinatorQueued forces a queued coordinator message into the running
// turn now.
func (h *Handler) insertCoordinatorQueued(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	if _, err := h.svc.Coordinator.InsertQueued(p.ID, c.Param("eid")); err != nil {
		if errors.Is(err, rt.ErrNotQueued) || errors.Is(err, rt.ErrNotInsertable) {
			apierr.Message(c, http.StatusConflict, err.Error())
			return
		}
		apierr.BadRequest(c, err.Error())
		return
	}
	h.get(c)
}

// interruptCoordinatorQueued stops the running coordinator turn and makes a
// queued message the next one answered.
func (h *Handler) interruptCoordinatorQueued(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	if err := h.svc.Coordinator.InterruptQueued(p.ID, c.Param("eid")); err != nil {
		if errors.Is(err, rt.ErrNotQueued) {
			apierr.Message(c, http.StatusConflict, err.Error())
			return
		}
		apierr.BadRequest(c, err.Error())
		return
	}
	h.get(c)
}

func (h *Handler) get(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	threads, err := h.svc.Store.ListThreads(p.ID)
	if err != nil {
		apierr.Store(c, err, "threads")
		return
	}
	m := map[string]int{}
	for _, t := range threads {
		m[t.Status]++
	}
	if threads == nil {
		threads = []db.Thread{}
	}
	h.svc.Threads.Annotate(threads)
	recovery, err := h.svc.Store.UncertainWorkerInput(p.MainThreadID)
	if err != nil {
		apierr.Store(c, err, "coordinator recovery")
		return
	}
	queue, err := h.svc.Store.PendingWorkerInputEventIDs(p.MainThreadID)
	if err != nil {
		apierr.Store(c, err, "coordinator queue")
		return
	}
	var coordinator *db.Thread
	if p.MainThreadID != "" {
		if coordinator, err = h.svc.Store.GetThread(p.MainThreadID); err != nil && !errors.Is(err, db.ErrNotFound) {
			apierr.Store(c, err, "coordinator")
			return
		}
	}
	busy := h.svc.Coordinator.Busy(p.ID)
	c.JSON(http.StatusOK, ProjectDetailResponse{Project: projectView(*p), Threads: threads, Counts: db.CountsOf(m), CoordinatorBusy: busy, CoordinatorInsertable: h.svc.Coordinator.Insertable(p.ID), CoordinatorRecovery: recovery, Coordinator: coordinator, CoordinatorQueued: len(queue), CoordinatorQueue: queue, GitHubRepos: rt.GitHubRepos(p)})
}

func (h *Handler) threadModelReset(c *gin.Context) {
	var confirm *db.ThreadModelReset
	if c.Request.Method == http.MethodPost {
		confirm = new(db.ThreadModelReset)
		if !apierr.Bind(c, confirm) {
			return
		}
	}
	h.updateMu.Lock()
	defer h.updateMu.Unlock()
	p, ok := h.project(c)
	if !ok {
		return
	}
	if p.Type != db.ProjectProject || p.ArchivedAt != nil {
		apierr.Message(c, http.StatusForbidden, "only active projects can reset thread models")
		return
	}
	if confirm != nil {
		l, available := h.svc.Host.(rt.Launcher)
		if !available && p.ThreadProfile != "" {
			apierr.BadRequest(c, "profile unavailable")
			return
		}
		if available && (p.ThreadProfile != "" || p.ThreadModel != "") {
			if err := l.CheckLaunch(c.Request.Context(), p.ThreadProfile, p.ThreadModel); err != nil {
				apierr.BadRequest(c, err.Error())
				return
			}
		}
	}
	result, err := h.svc.Threads.ResetThreadModels(p.ID, confirm)
	if errors.Is(err, db.ErrResetChanged) {
		apierr.Message(c, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		apierr.Store(c, err, "project")
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *Handler) update(c *gin.Context) {
	var req UpdateProjectRequest
	if !apierr.Bind(c, &req) {
		return
	}
	if req.PrimaryDirectoryMode != nil && (req.Repos != nil || req.Directories != nil || req.PrimaryRepoPath != nil || req.DisableWorktree != nil) {
		apierr.BadRequest(c, "primary_directory_mode cannot be combined with directory settings")
		return
	}
	if req.Repos != nil && (req.Directories != nil || req.PrimaryRepoPath != nil) {
		apierr.BadRequest(c, "repos cannot be combined with directory settings")
		return
	}
	if req.Directories != nil && req.DisableWorktree != nil {
		apierr.BadRequest(c, "directories cannot be combined with disable_worktree")
		return
	}
	var specs []rt.DirectorySpec
	if req.Repos != nil {
		var err error
		if specs, err = rt.LegacyDirectorySpecs(*req.Repos); err != nil {
			apierr.BadRequest(c, err.Error())
			return
		}
	} else if req.Directories != nil {
		specs = *req.Directories
	}
	// Inspect the directories before taking updateMu: an added directory runs
	// git, and a slow disk must not hold every project's settings. Under the
	// lock the result is used if the project's directories did not change
	// meanwhile.
	var early *resolved
	if specs != nil {
		p, ok := h.project(c)
		if !ok {
			return
		}
		if p.Type != db.ProjectFolder {
			repos, err := rt.ResolveDirectories(c.Request.Context(), specs, p.Repos, p.DisableWorktree)
			if err != nil {
				apierr.BadRequest(c, err.Error())
				return
			}
			early = &resolved{previous: p.Repos, disabled: p.DisableWorktree, repos: repos}
		}
	}
	h.updateMu.Lock()
	defer h.updateMu.Unlock()
	p, ok := h.project(c)
	if !ok {
		return
	}
	if p.Type == db.ProjectFolder && (req.Repos != nil || req.Directories != nil || req.PrimaryRepoPath != nil || req.PrimaryDirectoryMode != nil || req.ThreadModel != nil || req.ThreadEffort != nil || req.ThreadProfile != nil || req.CoordinatorProfile != nil || req.DisableWorktree != nil || req.MaxRunningThreads != nil) {
		apierr.BadRequest(c, "repository and project thread settings do not apply to a folder")
		return
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			apierr.BadRequest(c, "name cannot be empty")
			return
		}
		p.Name = name
	}
	if req.Goal != nil {
		p.Goal = strings.TrimSpace(*req.Goal)
	}
	if req.Instructions != nil {
		p.Instructions = *req.Instructions
	}
	if req.Repos != nil || req.Directories != nil || req.PrimaryRepoPath != nil {
		repos := p.Repos
		if specs != nil {
			if early != nil && early.disabled == p.DisableWorktree && slices.Equal(early.previous, p.Repos) {
				repos = early.repos
			} else {
				var err error
				if repos, err = rt.ResolveDirectories(c.Request.Context(), specs, p.Repos, p.DisableWorktree); err != nil {
					apierr.BadRequest(c, err.Error())
					return
				}
			}
		}
		primary := p.PrimaryRepoPath
		if req.PrimaryRepoPath != nil {
			primary = *req.PrimaryRepoPath
		} else if req.Repos != nil || req.Directories != nil {
			found := false
			for _, repo := range repos {
				if repo.Path == primary {
					found = true
					break
				}
			}
			if !found {
				primary = ""
				if len(repos) > 0 {
					primary = repos[0].Path
				}
			}
		}
		if err := rt.SetProjectDirectories(p, repos, primary); err != nil {
			apierr.BadRequest(c, err.Error())
			return
		}
	}
	if req.PrimaryDirectoryMode != nil {
		primary := p.PrimaryRepo()
		change := req.PrimaryDirectoryMode
		if primary == nil || primary.Path != change.Path {
			apierr.Message(c, http.StatusConflict, "primary directory changed; reload and try again")
			return
		}
		if change.WorkspaceMode != db.WorkspaceShared && change.WorkspaceMode != db.WorkspaceWorktree {
			apierr.BadRequest(c, "invalid workspace mode")
			return
		}
		if p.EffectiveRepo(*primary).Kind == db.RepoDirectory && change.WorkspaceMode != db.WorkspaceShared {
			apierr.BadRequest(c, "non-Git directory must use shared mode")
			return
		}
		primary.WorkspaceMode = change.WorkspaceMode
	}
	if code, msg := h.applySettings(c.Request.Context(), p, req); code != 0 {
		apierr.Message(c, code, msg)
		return
	}
	if req.DisableWorktree != nil {
		for i := range p.Repos {
			if p.EffectiveRepo(p.Repos[i]).Kind == db.RepoDirectory || *req.DisableWorktree {
				p.Repos[i].WorkspaceMode = db.WorkspaceShared
			} else {
				p.Repos[i].WorkspaceMode = db.WorkspaceWorktree
			}
		}
		p.DisableWorktree = *req.DisableWorktree
	}
	if req.Starred != nil {
		p.Starred = *req.Starred
	}
	var err error
	switch {
	case req.Archived != nil && (*req.Archived != (p.ArchivedAt != nil)):
		err = h.svc.SetArchived(p, *req.Archived)
	case req.Paused != nil && *req.Paused != p.Paused:
		err = h.svc.SetPaused(p, *req.Paused)
	default:
		// The form sends only the fields it edits. A tab other than Memory does
		// not send instructions, so the stored ones are kept: a coordinator
		// update_instructions that landed while this request was open must not
		// be put back by the row loaded here.
		if req.Instructions == nil {
			err = h.svc.SaveSettings(p, "Instructions")
		} else {
			err = h.svc.Save(p)
		}
	}
	if err != nil {
		apierr.BadRequest(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, projectView(*p))
}

// applySettings applies the settings part of req to p, checking each value:
// what both a project's PATCH and the project defaults take
// (.design/project-defaults.md). It returns a status and a message when a
// value is refused, and 0 when all of them were applied.
func (h *Handler) applySettings(ctx context.Context, p *db.Project, req UpdateProjectRequest) (int, string) {
	for _, item := range []struct {
		in  *string
		out *string
	}{{req.CoordinatorProfile, &p.CoordinatorProfile}, {req.ThreadProfile, &p.ThreadProfile}} {
		if item.in != nil {
			v := strings.TrimSpace(*item.in)
			if !h.svc.Threads.Launchable(v) {
				return http.StatusBadRequest, "profile unavailable"
			}
			*item.out = v
		}
	}
	if req.CoordinatorModel != nil {
		p.CoordinatorModel = strings.TrimSpace(*req.CoordinatorModel)
	}
	if req.ThreadModel != nil {
		p.ThreadModel = strings.TrimSpace(*req.ThreadModel)
	}
	if l, ok := h.svc.Host.(rt.Launcher); ok {
		for _, item := range []struct {
			changed        bool
			profile, model string
		}{
			{req.CoordinatorProfile != nil || req.CoordinatorModel != nil, p.CoordinatorProfile, p.CoordinatorModel},
			{req.ThreadProfile != nil || req.ThreadModel != nil, p.ThreadProfile, p.ThreadModel},
		} {
			if item.changed && item.profile != "" {
				if err := l.CheckLaunch(ctx, item.profile, item.model); err != nil {
					return http.StatusBadRequest, err.Error()
				}
			}
		}
	}
	for _, effort := range []struct {
		req *string
		dst *string
	}{
		{req.CoordinatorEffort, &p.CoordinatorEffort},
		{req.ThreadEffort, &p.ThreadEffort},
	} {
		if effort.req == nil {
			continue
		}
		v := strings.TrimSpace(*effort.req)
		if !rt.ValidEffort(v) {
			return http.StatusBadRequest, "unknown effort level"
		}
		*effort.dst = v
	}
	if req.ThreadPermissionMode != nil {
		switch *req.ThreadPermissionMode {
		case "default", "acceptEdits", "auto", "bypassPermissions":
			p.ThreadPermissionMode = *req.ThreadPermissionMode
		default:
			return http.StatusBadRequest, "unknown permission mode"
		}
	}
	if req.CoordinatorAutoAnswer != nil {
		v := strings.TrimSpace(*req.CoordinatorAutoAnswer)
		if !rt.ValidAutoAnswer(v) {
			return http.StatusBadRequest, "unknown auto-answer setting"
		}
		rt.SetCoordinatorAutoAnswer(p, v, time.Now())
	}
	if req.DecisionExpiryHours != nil {
		if h := *req.DecisionExpiryHours; h < 0 || h > rt.MaxDecisionExpiryHours {
			return http.StatusBadRequest, fmt.Sprintf("decision expiry must be 0 (off) to %d hours", rt.MaxDecisionExpiryHours)
		}
		p.DecisionExpiryHours = *req.DecisionExpiryHours
	}
	if req.ThreadAutoAnswer != nil {
		v := strings.TrimSpace(*req.ThreadAutoAnswer)
		if !rt.ValidAutoAnswer(v) {
			return http.StatusBadRequest, "unknown auto-answer setting"
		}
		p.ThreadAutoAnswer = v
	}
	if req.AutoStartRequests != nil {
		p.AutoStartRequests = *req.AutoStartRequests
	}
	if req.SkillsRepoOff != nil {
		p.SkillsRepoOff = *req.SkillsRepoOff
	}
	if req.SkillsHomeOff != nil {
		p.SkillsHomeOff = *req.SkillsHomeOff
	}
	if req.PromptSuggestions != nil {
		p.PromptSuggestions = *req.PromptSuggestions
	}
	if req.ThreadSandbox != nil {
		if !rt.ValidSandbox(*req.ThreadSandbox) {
			return http.StatusBadRequest, "unknown thread sandbox"
		}
		p.ThreadSandbox = *req.ThreadSandbox
		if p.ThreadSandbox == sandbox.HostName {
			p.ThreadSandbox = "" // one way to say "on the host"
		}
	}
	if msg := validQuotas(req); msg != "" {
		return http.StatusBadRequest, msg
	}
	if req.ThreadMemoryBytes != nil {
		p.ThreadMemoryBytes = *req.ThreadMemoryBytes
	}
	if req.ThreadTasks != nil {
		p.ThreadTasks = *req.ThreadTasks
	}
	if req.ThreadCPU != nil {
		p.ThreadCPU = *req.ThreadCPU
	}
	if req.ThreadGitHubAccess != nil {
		switch *req.ThreadGitHubAccess {
		case rt.GitHubAsk:
			p.GitHubAuto = []string{}
		case rt.GitHubAllow:
			if !slices.Contains(p.GitHubAuto, rt.GitHubPublish) {
				p.GitHubAuto = append(slices.Clone(p.GitHubAuto), rt.GitHubPublish)
			}
		default:
			return http.StatusBadRequest, "unknown GitHub access"
		}
		p.ThreadGitHubAccess = *req.ThreadGitHubAccess
	}
	if req.GitHubAuto != nil {
		auto := []string{}
		for _, g := range *req.GitHubAuto {
			if !slices.Contains(rt.GitHubGroups, g) {
				return http.StatusBadRequest, "unknown GitHub group " + g
			}
			if !slices.Contains(auto, g) {
				auto = append(auto, g)
			}
		}
		p.GitHubAuto = auto
	}
	if req.NotifyPRConflicts != nil {
		p.NotifyPRConflicts = *req.NotifyPRConflicts
	}
	if req.MaxRunningThreads != nil {
		if !rt.ValidMaxRunningThreads(*req.MaxRunningThreads) {
			return http.StatusBadRequest, fmt.Sprintf("max_running_threads must be a whole number from 1 to %d", rt.MaxRunningThreadsLimit)
		}
		p.MaxRunningThreads = *req.MaxRunningThreads
	}
	if req.Config != nil {
		// One entry point for the wide config: it refuses keys this version
		// does not know (see db.ConfigPatch) and keeps the ones it does not.
		out, err := db.ApplyConfig(p.ConfigJSON, *req.Config)
		if err != nil {
			return http.StatusBadRequest, err.Error()
		}
		p.ConfigJSON = out
	}
	return 0, ""
}

func (h *Handler) delete(c *gin.Context) {
	var req DeleteProjectRequest
	if !apierr.Bind(c, &req) {
		return
	}
	h.updateMu.Lock()
	defer h.updateMu.Unlock()
	p, ok := h.project(c)
	if !ok {
		return
	}
	if err := h.svc.DeleteProject(p, req.ConfirmName); err != nil {
		if errors.Is(err, rt.ErrConfirmName) || errors.Is(err, rt.ErrDeleteFolder) {
			apierr.BadRequest(c, err.Error())
			return
		}
		apierr.Store(c, err, "project")
		return
	}
	c.JSON(http.StatusOK, OKResponse{OK: true})
}

func (h *Handler) listDeleted(c *gin.Context) {
	projects, err := h.svc.Store.ListDeletedProjects()
	if err != nil {
		apierr.Store(c, err, "projects")
		return
	}
	for i := range projects {
		projects[i] = projectView(projects[i])
	}
	c.JSON(http.StatusOK, DeletedProjectListResponse{Projects: projects})
}

func (h *Handler) restore(c *gin.Context) {
	h.updateMu.Lock()
	defer h.updateMu.Unlock()
	p, err := h.svc.RestoreProject(c.Param("id"))
	if err != nil {
		apierr.Store(c, err, "project")
		return
	}
	c.JSON(http.StatusOK, projectView(*p))
}

func (h *Handler) leftovers(c *gin.Context) {
	r, err := h.svc.Leftovers(c.Request.Context(), c.Param("id"))
	if err != nil {
		if errors.Is(err, rt.ErrDeleteFolder) {
			apierr.BadRequest(c, err.Error())
			return
		}
		apierr.Store(c, err, "project")
		return
	}
	c.JSON(http.StatusOK, r)
}

func (h *Handler) events(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	h.stream(c, p.ID)
}

func (h *Handler) allEvents(c *gin.Context) { h.stream(c, rt.AllProjects) }

func (h *Handler) stream(c *gin.Context, key string) {
	subscribe := h.svc.Hub.Subscribe
	if clip, _ := strconv.ParseBool(c.Query("clip")); clip {
		subscribe = h.svc.Hub.SubscribeClipped
	}
	ch, cancel := subscribe(key)
	defer cancel()
	w := c.Writer
	// A stream outlives the server's WriteTimeout; cut at it, every page
	// would reconnect and re-fetch everything it shows.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	var changes chan watchChange
	var details chan detailFrame
	var stream *eventStream
	if key == rt.AllProjects && c.Query("mux") == "true" {
		stream = h.openStream(c)
		defer stream.close()
		changes, details = stream.changes, stream.details
	}
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, ": connected\n\n")
	w.Flush()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case change := <-changes:
			stream.apply(h, change)
		case frame := <-details:
			if stream.active[frame.project] != frame.source {
				continue
			}
			if frame.ready {
				fmt.Fprintf(w, "event: ready\ndata: %s\n\n", frame.project)
			} else if frame.data == nil {
				stream.stop(frame.project)
				fmt.Fprintf(w, "event: detached\ndata: %s\n\n", frame.project)
			} else {
				fmt.Fprintf(w, "event: project\ndata: %s\n\n", frame.data)
			}
			w.Flush()
		case b := <-ch:
			fmt.Fprintf(w, "data: %s\n\n", b)
			w.Flush()
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			w.Flush()
		}
	}
}

func (h *Handler) skillSources(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, SkillSourcesResponse{Sources: h.svc.SkillSources(p)})
}

// CoordinatorPromptResponse is a project's coordinator system prompt.
type CoordinatorPromptResponse struct {
	// Prompt is what the coordinator runs with: the project's own, or Default.
	Prompt string `json:"prompt"`
	// Custom says the project set its own; false follows Default and its updates.
	Custom bool `json:"custom"`
	// Default is the built-in prompt.
	Default string `json:"default"`
	// MaxLength is the longest prompt the server takes, in characters.
	MaxLength int `json:"max_length"`
}

// CoordinatorPromptRequest sets a project's coordinator system prompt.
type CoordinatorPromptRequest struct {
	// Prompt is the new system prompt; empty, or the built-in text, goes back
	// to the built-in one.
	Prompt string `json:"prompt"`
}

func coordinatorPromptView(p *db.Project) CoordinatorPromptResponse {
	return CoordinatorPromptResponse{Prompt: rt.CoordinatorPrompt(p), Custom: p.CoordinatorPrompt != "", Default: rt.DefaultCoordinatorPrompt(), MaxLength: rt.MaxCoordinatorPrompt}
}

func (h *Handler) coordinatorPrompt(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, coordinatorPromptView(p))
}

func (h *Handler) setCoordinatorPrompt(c *gin.Context) {
	var req CoordinatorPromptRequest
	if !apierr.Bind(c, &req) {
		return
	}
	h.updateMu.Lock()
	defer h.updateMu.Unlock()
	p, ok := h.project(c)
	if !ok {
		return
	}
	if err := h.svc.SetCoordinatorPrompt(p, req.Prompt); err != nil {
		apierr.BadRequest(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, coordinatorPromptView(p))
}

func (h *Handler) defaultCoordinatorPrompt(c *gin.Context) {
	d, err := h.svc.Defaults()
	if err != nil {
		apierr.BadRequest(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, coordinatorPromptView(d))
}

func (h *Handler) setDefaultCoordinatorPrompt(c *gin.Context) {
	var req CoordinatorPromptRequest
	if !apierr.Bind(c, &req) {
		return
	}
	h.updateMu.Lock()
	defer h.updateMu.Unlock()
	d, err := h.svc.SetDefaultCoordinatorPrompt(req.Prompt)
	if err != nil {
		apierr.BadRequest(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, coordinatorPromptView(d))
}

// OutputStyleResponse is a project's output style.
type OutputStyleResponse struct {
	// Style is "" (off: the agents write their own way), a preset's id, or
	// "custom".
	Style string `json:"style"`
	// Text is the custom style's text, kept while a preset is picked.
	Text string `json:"text"`
	// Scope is who follows it: "" both, "threads" or "coordinator".
	Scope string `json:"scope"`
	// Presets are the built-in styles and their texts.
	Presets []rt.OutputStylePreset `json:"presets"`
	// MaxLength is the longest custom text the server takes, in characters.
	MaxLength int `json:"max_length"`
}

// OutputStyleRequest sets a project's output style.
type OutputStyleRequest struct {
	// Style is "" (off), a preset's id, or "custom".
	Style string `json:"style"`
	// Text is the custom style's text; it is kept whichever style is picked.
	Text string `json:"text"`
	// Scope is "" (the coordinator and the threads), "threads" or "coordinator".
	Scope string `json:"scope"`
}

func outputStyleView(p *db.Project) OutputStyleResponse {
	return OutputStyleResponse{Style: p.OutputStyle, Text: p.OutputStyleText, Scope: p.OutputStyleScope, Presets: rt.OutputStylePresets(), MaxLength: rt.MaxOutputStyleText}
}

func (h *Handler) outputStyle(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, outputStyleView(p))
}

func (h *Handler) setOutputStyle(c *gin.Context) {
	var req OutputStyleRequest
	if !apierr.Bind(c, &req) {
		return
	}
	h.updateMu.Lock()
	defer h.updateMu.Unlock()
	p, ok := h.project(c)
	if !ok {
		return
	}
	if err := h.svc.SetOutputStyle(p, req.Style, req.Text, req.Scope); err != nil {
		apierr.BadRequest(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, outputStyleView(p))
}

func (h *Handler) defaultOutputStyle(c *gin.Context) {
	d, err := h.svc.Defaults()
	if err != nil {
		apierr.BadRequest(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, outputStyleView(d))
}

func (h *Handler) setDefaultOutputStyle(c *gin.Context) {
	var req OutputStyleRequest
	if !apierr.Bind(c, &req) {
		return
	}
	h.updateMu.Lock()
	defer h.updateMu.Unlock()
	d, err := h.svc.SetDefaultOutputStyle(req.Style, req.Text, req.Scope)
	if err != nil {
		apierr.BadRequest(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, outputStyleView(d))
}

func (h *Handler) listMemory(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	files, err := h.svc.Layout.ListMemory(p.ID)
	if err != nil {
		apierr.Message(c, http.StatusInternalServerError, err.Error())
		return
	}
	c.JSON(http.StatusOK, MemoryResponse{Dir: h.svc.Layout.MemoryDir(p.ID), Files: files})
}

func (h *Handler) readMemory(c *gin.Context) {
	if _, ok := h.project(c); !ok {
		return
	}
	content, err := h.svc.Layout.ReadMemory(c.Param("id"), c.Param("name"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			apierr.Message(c, http.StatusNotFound, "memory file not found")
			return
		}
		apierr.BadRequest(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, MemoryFileResponse{Name: c.Param("name"), Content: content})
}

func (h *Handler) writeMemory(c *gin.Context) {
	var req WriteMemoryRequest
	if !apierr.Bind(c, &req) {
		return
	}
	p, ok := h.project(c)
	if !ok {
		return
	}
	if err := h.svc.Layout.WriteMemory(p.ID, c.Param("name"), req.Content); err != nil {
		apierr.BadRequest(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, MemoryFileResponse{Name: c.Param("name"), Content: req.Content})
}

func (h *Handler) deleteMemory(c *gin.Context) {
	if _, ok := h.project(c); !ok {
		return
	}
	if err := h.svc.Layout.DeleteMemory(c.Param("id"), c.Param("name")); err != nil {
		apierr.BadRequest(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, OKResponse{OK: true})
}

func (h *Handler) listFiles(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	files, err := h.svc.ProjectFiles(p.ID)
	if err != nil {
		apierr.Message(c, http.StatusInternalServerError, err.Error())
		return
	}
	c.JSON(http.StatusOK, rt.PublishedFilesResponse{Files: files})
}

func (h *Handler) listLibrary(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	files, err := h.svc.Layout.ListLibrary(p.ID)
	if err != nil {
		apierr.Message(c, http.StatusInternalServerError, err.Error())
		return
	}
	c.JSON(http.StatusOK, LibraryResponse{Dir: h.svc.Layout.LibraryDir(p.ID), Files: files})
}

func (h *Handler) libraryTree(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	rel := c.Query("path")
	entries, err := h.svc.Layout.ListLibraryDir(p.ID, rel)
	switch {
	case errors.Is(err, rt.ErrInvalidLibraryPath), errors.Is(err, rt.ErrNotDirectory):
		apierr.BadRequest(c, err.Error())
		return
	case errors.Is(err, fs.ErrNotExist):
		apierr.Message(c, http.StatusNotFound, "folder not found")
		return
	case err != nil:
		apierr.Message(c, http.StatusInternalServerError, err.Error())
		return
	}
	// A scratch folder is named after its thread id; show the thread's title,
	// keeping Path (what downloads and deletes address) the real one.
	if rel == "" || rel == rt.ScratchDir {
		for i := range entries {
			e := &entries[i]
			id, ok := strings.CutPrefix(e.Path, rt.ScratchDir+"/")
			if e.Kind != "dir" || !ok || strings.Contains(id, "/") {
				continue
			}
			if t, err := h.svc.Store.GetThread(id); err == nil && t.Title != "" {
				e.Name = t.Title
			}
		}
	}
	c.JSON(http.StatusOK, LibraryTreeResponse{Dir: h.svc.Layout.LibraryDir(p.ID), Path: strings.Trim(rel, "/"), Entries: entries})
}

// maxUpload caps one uploaded library file; the limit lives once, in the project package.
const maxUpload = rt.MaxUploadBytes

// librarySearchTimeout bounds one search request's walk, so a pathological
// library answers with a truncated list rather than hanging the handler.
const librarySearchTimeout = 3 * time.Second

// searchLibrary searches file and folder names across the library tree (or
// below path). cursor is an offset into the ordered hits, taken from a previous
// page's next_cursor.
func (h *Handler) searchLibrary(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	q := c.Query("q")
	scope := c.Query("path")
	limit := queryInt(c, "limit", rt.MaxSearchResults)
	offset := queryInt(c, "cursor", 0)
	ctx, cancel := context.WithTimeout(c.Request.Context(), librarySearchTimeout)
	defer cancel()
	res, err := h.svc.Layout.SearchLibrary(ctx, p.ID, scope, q, limit, offset)
	switch {
	case errors.Is(err, rt.ErrInvalidLibraryPath), errors.Is(err, rt.ErrNotDirectory):
		apierr.BadRequest(c, err.Error())
		return
	case errors.Is(err, fs.ErrNotExist):
		apierr.Message(c, http.StatusNotFound, "folder not found")
		return
	case err != nil:
		apierr.Message(c, http.StatusInternalServerError, err.Error())
		return
	}
	// A scratch folder (.tmp/<thread>) is named after its thread, like the tree.
	for i := range res.Entries {
		e := &res.Entries[i]
		if e.Kind != "dir" {
			continue
		}
		id, ok := strings.CutPrefix(e.Path, rt.ScratchDir+"/")
		if !ok || strings.Contains(id, "/") {
			continue
		}
		if t, err := h.svc.Store.GetThread(id); err == nil && t.Title != "" {
			e.Name = t.Title
		}
	}
	resp := LibrarySearchResponse{Query: strings.TrimSpace(q), Path: strings.Trim(scope, "/"), Entries: res.Entries, Truncated: res.Truncated}
	if res.Truncated && len(res.Entries) > 0 {
		resp.NextCursor = strconv.Itoa(offset + len(res.Entries))
	}
	c.JSON(http.StatusOK, resp)
}

// queryInt reads an integer query parameter, falling back to def when it is
// missing or not a number.
func queryInt(c *gin.Context, key string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(c.Query(key)))
	if err != nil {
		return def
	}
	return n
}

func (h *Handler) uploadLibrary(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	files, ok := module.ParseUpload(c)
	if !ok {
		return
	}
	for _, fh := range files {
		if fh.Size > maxUpload {
			module.UploadError(c, &rt.TooLargeError{Name: fh.Filename, Limit: maxUpload})
			return
		}
		if err := h.saveUpload(p.ID, fh); err != nil {
			if errors.Is(err, rt.ErrInvalidLibraryPath) {
				apierr.BadRequest(c, err.Error())
			} else {
				apierr.Message(c, http.StatusInternalServerError, err.Error())
			}
			return
		}
	}
	h.listLibrary(c)
}

func (h *Handler) uploadAttachments(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	files, ok := module.ParseUpload(c)
	if !ok {
		return
	}
	// A folder's uploads go to its library like a project's: they are shared
	// by all of its threads, including the one the first message starts.
	atts, err := h.svc.Layout.SaveUploads(p.ID, files, maxUpload)
	if err != nil {
		module.UploadError(c, err)
		return
	}
	c.JSON(http.StatusCreated, rt.AttachmentsResponse{Attachments: atts})
}

func (h *Handler) saveUpload(projectID string, fh *multipart.FileHeader) error {
	src, err := fh.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	_, err = h.svc.Layout.WriteLibraryFile(projectID, filepath.Base(fh.Filename), src, false)
	return err
}

// libraryErr answers a failed library file lookup: 400 for a path the library
// refuses, 404 for one that does not exist.
func libraryErr(c *gin.Context, err error) {
	if errors.Is(err, rt.ErrInvalidLibraryPath) {
		apierr.BadRequest(c, err.Error())
		return
	}
	if errors.Is(err, rt.ErrBlockedPath) {
		apierr.Message(c, http.StatusForbidden, err.Error())
		return
	}
	apierr.Message(c, http.StatusNotFound, "file not found")
}

// downloadLibrary serves the file from the handle it opened under the
// library's access checks (not by re-opening its path), as an attachment.
func (h *Handler) downloadLibrary(c *gin.Context) {
	if _, ok := h.project(c); !ok {
		return
	}
	f, info, err := h.svc.Layout.OpenLibraryFile(c.Param("id"), c.Query("path"))
	if err != nil {
		libraryErr(c, err)
		return
	}
	defer f.Close()
	module.ServeDownload(c, f, info, rt.DownloadName(c.Query("path")))
}

// dirsTree lists one level of the project's covered directories
// (project.ListWorkspaceDir).
func (h *Handler) dirsTree(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	if !p.ProjectFilesOn() {
		apierr.Message(c, http.StatusForbidden, projectFilesOff)
		return
	}
	rel := c.Query("path")
	entries, err := h.svc.Layout.ListWorkspaceDir(rt.WorkspaceDirs(p), rel)
	switch {
	case errors.Is(err, rt.ErrBlockedPath):
		apierr.Message(c, http.StatusForbidden, err.Error())
		return
	case errors.Is(err, rt.ErrInvalidLibraryPath), errors.Is(err, rt.ErrNotDirectory):
		apierr.BadRequest(c, err.Error())
		return
	case errors.Is(err, fs.ErrNotExist):
		apierr.Message(c, http.StatusNotFound, "folder not found")
		return
	case err != nil:
		apierr.Message(c, http.StatusInternalServerError, err.Error())
		return
	}
	c.JSON(http.StatusOK, LibraryTreeResponse{Path: strings.Trim(rel, "/"), Entries: entries})
}

// projectFilesOff is the refusal while the project's Project files setting
// (config.project_files) is off, its default.
const projectFilesOff = "project files are turned off for this project (Settings → Project files)"

// downloadDir serves a file of the project's covered directories from the
// handle opened under their checks, as an attachment.
func (h *Handler) downloadDir(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	if !p.ProjectFilesOn() {
		apierr.Message(c, http.StatusForbidden, projectFilesOff)
		return
	}
	f, info, err := h.svc.Layout.OpenWorkspaceFile(rt.WorkspaceDirs(p), c.Query("path"))
	if err != nil {
		libraryErr(c, err)
		return
	}
	defer f.Close()
	module.ServeDownload(c, f, info, info.Name())
}

// archiveLibrary streams a library folder as a zip. The folder is counted
// first, so a refusal (bad path, missing, too big) is a JSON error before any
// of the zip is sent; nothing is written to disk.
func (h *Handler) archiveLibrary(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	a, err := h.svc.Layout.OpenLibraryArchive(p.ID, c.Query("path"))
	var tooBig *rt.ArchiveLimitError
	switch {
	case errors.As(err, &tooBig):
		apierr.Message(c, http.StatusRequestEntityTooLarge, err.Error())
		return
	case errors.Is(err, rt.ErrInvalidLibraryPath), errors.Is(err, rt.ErrNotDirectory):
		apierr.BadRequest(c, err.Error())
		return
	case errors.Is(err, fs.ErrNotExist):
		apierr.Message(c, http.StatusNotFound, "folder not found")
		return
	case err != nil:
		apierr.Message(c, http.StatusInternalServerError, err.Error())
		return
	}
	defer a.Close()
	if len(a.Files()) == 0 {
		apierr.BadRequest(c, "this folder has no files to download")
		return
	}
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", module.ContentDisposition(a.Filename()))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Status(http.StatusOK)
	// Headers are out by now. Ending the response normally would give the
	// client a truncated zip as a success, so the connection is closed
	// instead and the download fails (a panic with http.ErrAbortHandler would
	// do that too, but gin.Recovery swallows it).
	if err := a.Stream(c.Writer); err != nil {
		_ = c.Error(err)
		if conn, _, herr := c.Writer.Hijack(); herr == nil {
			_ = conn.Close()
		}
	}
}

func (h *Handler) deleteLibrary(c *gin.Context) {
	if _, ok := h.project(c); !ok {
		return
	}
	if err := h.svc.Layout.RemoveLibraryFile(c.Param("id"), c.Query("path")); err != nil {
		libraryErr(c, err)
		return
	}
	c.JSON(http.StatusOK, OKResponse{OK: true})
}

// libraryFolderErr answers an error of a library folder summary or delete.
func libraryFolderErr(c *gin.Context, err error) {
	switch {
	case errors.Is(err, rt.ErrInvalidLibraryPath), errors.Is(err, rt.ErrNotDirectory), errors.Is(err, rt.ErrConfirmFolderName):
		apierr.BadRequest(c, err.Error())
	case errors.Is(err, fs.ErrNotExist):
		apierr.Message(c, http.StatusNotFound, "folder not found")
	default:
		apierr.Message(c, http.StatusInternalServerError, err.Error())
	}
}

// librarySummaryTimeout bounds one folder count, like a search's walk.
const librarySummaryTimeout = 3 * time.Second

func (h *Handler) libraryFolder(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), librarySummaryTimeout)
	defer cancel()
	sum, err := h.svc.Layout.SummarizeLibraryFolder(ctx, p.ID, c.Query("path"))
	if err != nil {
		libraryFolderErr(c, err)
		return
	}
	c.JSON(http.StatusOK, sum)
}

func (h *Handler) deleteLibraryFolder(c *gin.Context) {
	var req DeleteLibraryFolderRequest
	if !apierr.Bind(c, &req) {
		return
	}
	p, ok := h.project(c)
	if !ok {
		return
	}
	rel := c.Query("path")
	log := logrus.WithFields(logrus.Fields{"project": p.ID, "path": rel, "remote": c.ClientIP()})
	if err := h.svc.Layout.RemoveLibraryFolder(p.ID, rel, req.ConfirmName); err != nil {
		log.WithError(err).Warn("library folder delete refused or failed")
		libraryFolderErr(c, err)
		return
	}
	log.Info("library folder deleted")
	c.JSON(http.StatusOK, OKResponse{OK: true})
}

func (h *Handler) usage(c *gin.Context) {
	p, ok := h.project(c)
	if !ok {
		return
	}
	byModel, err := h.svc.Store.ProjectUsage(p.ID)
	if err != nil {
		apierr.Store(c, err, "usage")
		return
	}
	threads, _ := h.svc.Store.ListThreads(p.ID)
	resp := UsageResponse{ByModel: byModel, ByThread: []ThreadUsage{}}
	if resp.ByModel == nil {
		resp.ByModel = []db.ModelUsage{}
	}
	for _, t := range threads {
		resp.ByThread = append(resp.ByThread, ThreadUsage{ThreadID: t.ID, Title: t.Title, Model: t.Model, Turns: t.Turns, InputTokens: t.InputTokens, OutputTokens: t.OutputTokens})
	}
	c.JSON(http.StatusOK, resp)
}

// validQuotas is why the per-thread limits in req are not acceptable, or "".
func validQuotas(req UpdateProjectRequest) string {
	if v := req.ThreadMemoryBytes; v != nil && *v != 0 && *v < rt.MinThreadMemoryBytes {
		if *v < 0 {
			return "thread memory limit cannot be negative"
		}
		return "thread memory limit must be at least " + rt.FormatBytes(rt.MinThreadMemoryBytes) + ": Claude Code does not start in less"
	}
	if v := req.ThreadTasks; v != nil && *v != 0 && *v < rt.MinThreadTasks {
		if *v < 0 {
			return "thread process limit cannot be negative"
		}
		return "thread process limit must be at least " + strconv.Itoa(rt.MinThreadTasks)
	}
	if v := req.ThreadCPU; v != nil && *v != 0 && *v < rt.MinThreadCPU {
		if *v < 0 {
			return "thread CPU limit cannot be negative"
		}
		return "thread CPU limit must be at least " + strconv.Itoa(rt.MinThreadCPU) + " (a tenth of a core)"
	}
	return ""
}
