package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/gitcli"
	"github.com/tingly-dev/tingly-box/projects/internal/project/links"
	"github.com/tingly-dev/tingly-box/sandbox"
)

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
	// AutoReopen lets reopen_thread reopen and message a resolved thread
	// without first asking on a card. Off by default.
	AutoReopen *bool `json:"auto_reopen,omitempty"`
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

// validQuotas is why the per-thread limits in req are not acceptable, or "".
func validQuotas(req UpdateProjectRequest) string {
	if v := req.ThreadMemoryBytes; v != nil && *v != 0 && *v < MinThreadMemoryBytes {
		if *v < 0 {
			return "thread memory limit cannot be negative"
		}
		return "thread memory limit must be at least " + FormatBytes(MinThreadMemoryBytes) + ": Claude Code does not start in less"
	}
	if v := req.ThreadTasks; v != nil && *v != 0 && *v < MinThreadTasks {
		if *v < 0 {
			return "thread process limit cannot be negative"
		}
		return "thread process limit must be at least " + strconv.Itoa(MinThreadTasks)
	}
	if v := req.ThreadCPU; v != nil && *v != 0 && *v < MinThreadCPU {
		if *v < 0 {
			return "thread CPU limit cannot be negative"
		}
		return "thread CPU limit must be at least " + strconv.Itoa(MinThreadCPU) + " (a tenth of a core)"
	}
	return ""
}

// resolved is a directory list inspected outside the project's settings lock,
// against the project's directories at the time.
type resolved struct {
	previous []db.Repo
	disabled bool
	repos    []db.Repo
}

// ErrDirectoriesChanged refuses a change to the primary directory's mode when
// the request names a primary directory the project no longer has.
var ErrDirectoriesChanged = errors.New("primary directory changed; reload and try again")

// ErrResetNotActive refuses a thread model reset on a folder or an archived
// project.
var ErrResetNotActive = errors.New("only active projects can reset thread models")

// StoreError is a failure to read or write the store, as opposed to a value
// the caller got wrong. A missing project is one (it wraps db.ErrNotFound).
type StoreError struct{ Err error }

func (e *StoreError) Error() string { return e.Err.Error() }
func (e *StoreError) Unwrap() error { return e.Err }

// defaultsLock is the settings lock of the project defaults.
const defaultsLock = "\x00defaults"

// lockProject takes the settings lock of one project (or defaultsLock): the
// read-modify-write of its row by every settings edit runs under it, so two
// edits of one project never write each other's older copy. It returns the
// unlock.
func (s *Service) lockProject(id string) func() {
	v, _ := s.settingsLocks.LoadOrStore(id, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// getProject is the project's stored row, or a StoreError.
func (s *Service) getProject(id string) (*db.Project, error) {
	p, err := s.Store.GetProject(id)
	if err != nil {
		return nil, &StoreError{Err: err}
	}
	return p, nil
}

// EditProject runs edit on project id's stored row under its settings lock
// and returns the row as edit left it. edit saves what it changes (SaveSettings,
// SetCoordinatorPrompt, DeleteProject, ...); an error it returns is the call's.
func (s *Service) EditProject(id string, edit func(p *db.Project) error) (*db.Project, error) {
	defer s.lockProject(id)()
	p, err := s.getProject(id)
	if err != nil {
		return nil, err
	}
	if err := edit(p); err != nil {
		return nil, err
	}
	return p, nil
}

// UpdateProject applies req to project id: its name, goal, instructions,
// directories and settings, then a star, pause or archive. A value it refuses
// is an error in words; ErrDirectoriesChanged and a StoreError are the others.
// An added directory is inspected (it runs git) before the settings lock is
// taken, so a slow disk does not hold the project's other edits; under the
// lock that result is used if the project's directories did not change
// meanwhile.
func (s *Service) UpdateProject(ctx context.Context, id string, req UpdateProjectRequest) (*db.Project, error) {
	if req.PrimaryDirectoryMode != nil && (req.Repos != nil || req.Directories != nil || req.PrimaryRepoPath != nil || req.DisableWorktree != nil) {
		return nil, errors.New("primary_directory_mode cannot be combined with directory settings")
	}
	if req.Repos != nil && (req.Directories != nil || req.PrimaryRepoPath != nil) {
		return nil, errors.New("repos cannot be combined with directory settings")
	}
	if req.Directories != nil && req.DisableWorktree != nil {
		return nil, errors.New("directories cannot be combined with disable_worktree")
	}
	var specs []DirectorySpec
	if req.Repos != nil {
		var err error
		if specs, err = LegacyDirectorySpecs(*req.Repos); err != nil {
			return nil, err
		}
	} else if req.Directories != nil {
		specs = *req.Directories
	}
	var early *resolved
	if specs != nil {
		p, err := s.getProject(id)
		if err != nil {
			return nil, err
		}
		if p.Type != db.ProjectFolder {
			repos, err := ResolveDirectories(ctx, specs, p.Repos, p.DisableWorktree)
			if err != nil {
				return nil, err
			}
			early = &resolved{previous: p.Repos, disabled: p.DisableWorktree, repos: repos}
		}
	}
	defer s.lockProject(id)()
	p, err := s.getProject(id)
	if err != nil {
		return nil, err
	}
	if p.Type == db.ProjectFolder && (req.Repos != nil || req.Directories != nil || req.PrimaryRepoPath != nil || req.PrimaryDirectoryMode != nil || req.ThreadModel != nil || req.ThreadEffort != nil || req.ThreadProfile != nil || req.CoordinatorProfile != nil || req.DisableWorktree != nil || req.MaxRunningThreads != nil) {
		return nil, errors.New("repository and project thread settings do not apply to a folder")
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return nil, errors.New("name cannot be empty")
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
			} else if repos, err = ResolveDirectories(ctx, specs, p.Repos, p.DisableWorktree); err != nil {
				return nil, err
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
		if err := SetProjectDirectories(p, repos, primary); err != nil {
			return nil, err
		}
	}
	if req.PrimaryDirectoryMode != nil {
		primary := p.PrimaryRepo()
		change := req.PrimaryDirectoryMode
		if primary == nil || primary.Path != change.Path {
			return nil, ErrDirectoriesChanged
		}
		if change.WorkspaceMode != db.WorkspaceShared && change.WorkspaceMode != db.WorkspaceWorktree {
			return nil, errors.New("invalid workspace mode")
		}
		if p.EffectiveRepo(*primary).Kind == db.RepoDirectory && change.WorkspaceMode != db.WorkspaceShared {
			return nil, errors.New("non-Git directory must use shared mode")
		}
		primary.WorkspaceMode = change.WorkspaceMode
	}
	if err := s.applySettings(ctx, p, req); err != nil {
		return nil, err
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
	switch {
	case req.Archived != nil && (*req.Archived != (p.ArchivedAt != nil)):
		err = s.SetArchived(p, *req.Archived)
	case req.Paused != nil && *req.Paused != p.Paused:
		err = s.SetPaused(p, *req.Paused)
	default:
		// The form sends only the fields it edits. A tab other than Memory does
		// not send instructions, so the stored ones are kept: a coordinator
		// update_instructions that landed while this request was open must not
		// be put back by the row loaded here.
		if req.Instructions == nil {
			err = s.SaveSettings(p, "Instructions")
		} else {
			err = s.Save(p)
		}
	}
	if err != nil {
		return nil, err
	}
	return p, nil
}

// UpdateDefaults applies the settings part of req to the project defaults
// (.design/project-defaults.md) and saves them. A field that does not carry
// over to new projects is refused.
func (s *Service) UpdateDefaults(ctx context.Context, req UpdateProjectRequest) (*db.Project, error) {
	if req.Name != nil || req.Goal != nil || req.Instructions != nil || req.Repos != nil || req.Directories != nil ||
		req.PrimaryRepoPath != nil || req.PrimaryDirectoryMode != nil || req.DisableWorktree != nil ||
		req.ThreadGitHubAccess != nil || req.Starred != nil || req.Paused != nil || req.Archived != nil {
		return nil, errors.New("only settings that carry over to new projects can be defaults")
	}
	if req.Config != nil && req.Config.ProjectFiles != nil {
		return nil, errors.New("project_files is granted per project (it reads this project's directories) and cannot be a default")
	}
	defer s.lockProject(defaultsLock)()
	d, err := s.Defaults()
	if err != nil {
		return nil, err
	}
	if err := s.applySettings(ctx, d, req); err != nil {
		return nil, err
	}
	if err := s.SaveDefaults(d); err != nil {
		return nil, err
	}
	return d, nil
}

// ResetProjectThreadModels previews (confirm nil) or applies a reset of the
// project's threads to its current thread profile and model. A confirmed reset
// first checks that the profile can launch.
func (s *Service) ResetProjectThreadModels(ctx context.Context, id string, confirm *db.ThreadModelReset) (db.ThreadModelReset, error) {
	defer s.lockProject(id)()
	p, err := s.getProject(id)
	if err != nil {
		return db.ThreadModelReset{}, err
	}
	if p.Type != db.ProjectProject || p.ArchivedAt != nil {
		return db.ThreadModelReset{}, ErrResetNotActive
	}
	if confirm != nil {
		l, available := s.Host.(Launcher)
		if !available && p.ThreadProfile != "" {
			return db.ThreadModelReset{}, errors.New("profile unavailable")
		}
		if available && (p.ThreadProfile != "" || p.ThreadModel != "") {
			if err := l.CheckLaunch(ctx, p.ThreadProfile, p.ThreadModel); err != nil {
				return db.ThreadModelReset{}, err
			}
		}
	}
	result, err := s.Threads.ResetThreadModels(p.ID, confirm)
	if err != nil && !errors.Is(err, db.ErrResetChanged) {
		return result, &StoreError{Err: err}
	}
	return result, err
}

// ReadRemotes reads again the web page of each git directory's remote that is
// there now and saves the ones that changed, telling open pages. The reads run
// before the settings lock, at most four at a time; a directory that is not
// there keeps what it had.
func (s *Service) ReadRemotes(ctx context.Context, id string) (*db.Project, error) {
	p, err := s.getProject(id)
	if err != nil {
		return nil, err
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
			urls[i] = gitcli.RemoteURL(ctx, path)
		}()
	}
	wg.Wait()
	found := make(map[string]string, len(paths))
	for i, u := range urls {
		found[paths[i]] = u
	}
	defer s.lockProject(id)()
	if p, err = s.getProject(id); err != nil {
		return nil, err
	}
	changed := false
	for i, r := range p.Repos {
		if u, ok := found[r.Path]; ok && u != r.RemoteURL {
			p.Repos[i].RemoteURL, changed = u, true
		}
	}
	if changed {
		if err := s.Store.SetProjectRepos(p.ID, p.Repos); err != nil {
			return nil, &StoreError{Err: err}
		}
		view := ProjectView(*p)
		s.Hub.Publish(Event{Type: EventProject, ProjectID: p.ID, Data: &view})
	}
	return p, nil
}

// applySettings applies the settings part of req to p, checking each value:
// what both a project's PATCH and the project defaults take
// (.design/project-defaults.md). It returns why when a value is refused, and
// nil when all of them were applied.
func (s *Service) applySettings(ctx context.Context, p *db.Project, req UpdateProjectRequest) error {
	for _, item := range []struct {
		in  *string
		out *string
	}{{req.CoordinatorProfile, &p.CoordinatorProfile}, {req.ThreadProfile, &p.ThreadProfile}} {
		if item.in != nil {
			v := strings.TrimSpace(*item.in)
			if !s.Threads.Launchable(v) {
				return errors.New("profile unavailable")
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
	if l, ok := s.Host.(Launcher); ok {
		for _, item := range []struct {
			changed        bool
			profile, model string
		}{
			{req.CoordinatorProfile != nil || req.CoordinatorModel != nil, p.CoordinatorProfile, p.CoordinatorModel},
			{req.ThreadProfile != nil || req.ThreadModel != nil, p.ThreadProfile, p.ThreadModel},
		} {
			if item.changed && item.profile != "" {
				if err := l.CheckLaunch(ctx, item.profile, item.model); err != nil {
					return err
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
		if !ValidEffort(v) {
			return errors.New("unknown effort level")
		}
		*effort.dst = v
	}
	if req.ThreadPermissionMode != nil {
		switch *req.ThreadPermissionMode {
		case "default", "acceptEdits", "auto", "bypassPermissions":
			p.ThreadPermissionMode = *req.ThreadPermissionMode
		default:
			return errors.New("unknown permission mode")
		}
	}
	if req.CoordinatorAutoAnswer != nil {
		v := strings.TrimSpace(*req.CoordinatorAutoAnswer)
		if !ValidAutoAnswer(v) {
			return errors.New("unknown auto-answer setting")
		}
		SetCoordinatorAutoAnswer(p, v, time.Now())
	}
	if req.DecisionExpiryHours != nil {
		if h := *req.DecisionExpiryHours; h < 0 || h > MaxDecisionExpiryHours {
			return fmt.Errorf("decision expiry must be 0 (off) to %d hours", MaxDecisionExpiryHours)
		}
		p.DecisionExpiryHours = *req.DecisionExpiryHours
	}
	if req.ThreadAutoAnswer != nil {
		v := strings.TrimSpace(*req.ThreadAutoAnswer)
		if !ValidAutoAnswer(v) {
			return errors.New("unknown auto-answer setting")
		}
		p.ThreadAutoAnswer = v
	}
	if req.AutoStartRequests != nil {
		p.AutoStartRequests = *req.AutoStartRequests
	}
	if req.AutoReopen != nil {
		p.AutoReopen = *req.AutoReopen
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
		if !ValidSandbox(*req.ThreadSandbox) {
			return errors.New("unknown thread sandbox")
		}
		p.ThreadSandbox = *req.ThreadSandbox
		if p.ThreadSandbox == sandbox.HostName {
			p.ThreadSandbox = "" // one way to say "on the host"
		}
	}
	if msg := validQuotas(req); msg != "" {
		return errors.New(msg)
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
		case links.GitHubAsk:
			p.GitHubAuto = []string{}
		case links.GitHubAllow:
			if !slices.Contains(p.GitHubAuto, links.GitHubPublish) {
				p.GitHubAuto = append(slices.Clone(p.GitHubAuto), links.GitHubPublish)
			}
		default:
			return errors.New("unknown GitHub access")
		}
		p.ThreadGitHubAccess = *req.ThreadGitHubAccess
	}
	if req.GitHubAuto != nil {
		auto := []string{}
		for _, g := range *req.GitHubAuto {
			if !slices.Contains(links.GitHubGroups, g) {
				return errors.New("unknown GitHub group " + g)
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
		if !ValidMaxRunningThreads(*req.MaxRunningThreads) {
			return fmt.Errorf("max_running_threads must be a whole number from 1 to %d", MaxRunningThreadsLimit)
		}
		p.MaxRunningThreads = *req.MaxRunningThreads
	}
	if req.Config != nil {
		// One entry point for the wide config: it refuses keys this version
		// does not know (see db.ConfigPatch) and keeps the ones it does not.
		out, err := db.ApplyConfig(p.ConfigJSON, *req.Config)
		if err != nil {
			return err
		}
		p.ConfigJSON = out
	}
	return nil
}
