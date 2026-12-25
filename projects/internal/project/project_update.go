package project

import "github.com/tingly-dev/tingly-box/projects/internal/db"

// UpdateProjectRequest changes the fields that are set.
type UpdateProjectRequest struct {
	Name                 *string          `json:"name,omitempty"`
	Goal                 *string          `json:"goal,omitempty"`
	Instructions         *string          `json:"instructions,omitempty"`
	Repos                *[]string        `json:"repos,omitempty"`
	Directories          *[]DirectorySpec `json:"directories,omitempty"`
	PrimaryRepoPath      *string          `json:"primary_repo_path,omitempty"`
	PrimaryDirectoryMode *DirectorySpec   `json:"primary_directory_mode,omitempty"`
	CoordinatorProfile   *string          `json:"coordinator_profile,omitempty"`
	ThreadProfile        *string          `json:"thread_profile,omitempty"`
	CoordinatorModel     *string          `json:"coordinator_model,omitempty"`
	ThreadModel          *string          `json:"thread_model,omitempty"`
	CoordinatorEffort    *string          `json:"coordinator_effort,omitempty" enum:",low,medium,high,max"`
	ThreadEffort         *string          `json:"thread_effort,omitempty" enum:",low,medium,high,max"`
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

// ProjectView is p as the API answers it: its directories with their
// defaults filled in and its effective config.
func ProjectView(p db.Project) db.Project {
	p.Repos = append([]db.Repo(nil), p.Repos...)
	p.ApplyDirectoryDefaults()
	// The stored config is sparse and may be empty; the API answers the
	// effective values so no client needs to know the defaults.
	cfg := db.ParseProjectConfig(p.ConfigJSON)
	p.Config = &cfg
	return p
}
