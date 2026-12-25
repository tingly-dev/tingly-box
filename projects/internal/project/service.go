// Package project is the runtime behind Projects: a coordinator conversation
// per project that routes work to threads, each a Claude Code session on its
// own git worktree branch. See .design/projects.md.
package project

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/gitcli"
	"github.com/tingly-dev/tingly-box/projects/internal/project/github"
	"github.com/tingly-dev/tingly-box/projects/internal/project/links"
	"github.com/tingly-dev/tingly-box/remote/agent"
)

// Host is what the runtime needs from whoever runs it: the models the project
// settings offer and the environment the coordinator and threads run Claude
// Code in. The standalone app implements it with its own connection settings;
// an embedding host (Tingly Box) with its gateway.
type Host interface {
	ThreadEnv
	Models(ctx context.Context) ([]Model, error)
}

// Model is one model the project settings offer.
type Model struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	// ProviderModel / ProviderName are what the host routes ID to — the real
	// model an alias stands for, and the provider that serves it. Set by an
	// embedding host that can resolve its routing (Tingly Box does, the way
	// its status line does); empty when the host says nothing.
	ProviderModel string `json:"provider_model,omitempty"`
	ProviderName  string `json:"provider_name,omitempty"`
}

// Service bundles the project runtime for the HTTP modules.
type Service struct {
	Store       *db.Store
	Layout      Layout
	Hub         *Hub
	Threads     *Threads
	Coordinator *Coordinator
	Relay       *Relay
	// Links runs the thread's issue and PR tools; nil offers none.
	Links *links.Service
	// Scheduler fires the projects' scheduled prompts while Start's ctx lives.
	Scheduler *Scheduler
	Host      Host
	// globalCommands are the config.json commands the host supplied; the
	// project's own skills override them (see commandSet).
	globalCommands []CustomCommand
	// UserHome is the home directory whose .claude/skills and .agents/skills
	// the composer offers; empty means the process's home. Tests set it.
	UserHome string
	// skillLoaders holds one skills.Loader per project, so a repeated read
	// reuses parsed files and an edit on disk is seen without a restart.
	skillLoaders    sync.Map // projectID -> *skills.Loader
	sessionToolsMCP *sessionToolsMCP
	stopOnce        sync.Once
	// refreshMu guards the background config-refresh coalescing: one pass at a
	// time, and a save that lands during one is folded into a single next pass.
	refreshMu                    sync.Mutex
	refreshRunning, refreshAgain bool
	// libraryCopies copies forks' libraries in the background.
	libraryCopies *libraryCopies
	// settingsLocks holds one *sync.Mutex per project (and one for the
	// defaults): see lockProject.
	settingsLocks sync.Map
}

// NewService wires the runtime. Call Start once the server is up.
func NewService(store *db.Store, layout Layout, agents Agents, host Host) *Service {
	hub := NewHub()
	hub.clip = func(e db.ThreadEvent) db.ThreadEvent {
		one := []db.ThreadEvent{e}
		if ClipEvents(store, e.ThreadID, one) != nil {
			return e
		}
		return one[0]
	}
	// Bindings and schedules change from many places (chat commands, handoffs,
	// the scheduler, coordinator tools): the store reports every write.
	store.OnChange(db.ChangeHooks{
		Bindings:  func() { hub.Publish(Event{Type: EventChannelBindings}) },
		Schedules: func(projectID string) { hub.Publish(Event{Type: EventSchedules, ProjectID: projectID}) },
	})
	threads := NewThreads(store, layout, hub, agents, host)
	coord := NewCoordinator(store, layout, hub, threads)
	// The chats bound to a project hear the coordinator when the host can
	// reach IM (Tingly Box); the standalone app has no sink.
	var sink agent.Outbox
	if h, ok := host.(OutboxHost); ok {
		sink = h.Outbox()
	}
	relay := NewRelay(store, sink)
	relay.OnFileError = func(threadID, platform, chatID, name string, err error) {
		t, getErr := store.GetThread(threadID)
		if getErr != nil {
			return
		}
		threads.addEvent(t, &db.ThreadEvent{Kind: db.EvError, Content: fmt.Sprintf("Could not send %s to %s (%s): %v", name, platform, chatID, err)})
	}
	coord.OnFinal = relay.Message
	coord.OnDecided = relay.Decided
	coord.OnCardSettled = relay.CardSettled
	threads.OnWait = relay.NeedsUser
	threads.OnSettled = relay.Settled
	threads.OnReply = relay.ThreadReply
	threads.OnStep = relay.Step
	svc := &Service{
		Store: store, Layout: layout, Hub: hub, Threads: threads,
		Coordinator: coord, Relay: relay,
		Host: host, libraryCopies: newLibraryCopies(),
	}
	// Global composer commands come from the embedding host (config.json);
	// a project's own skills override them by name.
	if cs, ok := host.(CommandSource); ok {
		if cmds, err := cs.CustomCommands(context.Background()); err != nil {
			logrus.WithError(err).Warn("read custom composer commands")
		} else {
			svc.globalCommands = ValidateCustomCommands(cmds)
		}
	}
	// A turn may have pushed to a PR whose card shows a conflict: read it again.
	threads.OnReply = func(r Report) {
		relay.ThreadReply(r)
		if l := svc.Links; l != nil {
			l.AfterTurn(r.Thread.ID)
		}
	}
	svc.Scheduler = NewScheduler(store, svc)
	svc.SetGitHub(nil)
	threads.links = func() *links.Service { return svc.Links }
	svc.sessionToolsMCP = &sessionToolsMCP{service: svc}
	threads.SessionToolsConfig = svc.sessionToolsMCP.config
	threads.RevokeTools = svc.sessionToolsMCP.revoke
	coord.sessions = newCoordinatorSessions(coord, host, svc.sessionToolsMCP, agents)
	svc.Threads.coord = coord.sessions
	svc.Threads.coordinatorInsertable = coord.insertableMain
	if agents.coordinatorHold != nil {
		agents.coordinatorHold.set(svc.coordinatorNeeded)
	}
	return svc
}

// SetGitHub replaces what the issue and PR tools talk to (the host's gh by
// default). Call it before any thread session starts: tests give a fake.
func (s *Service) SetGitHub(gh github.Client) {
	s.Links = newLinks(s.Store, gh, s.Threads.republish)
	s.Links.Approve = s.Threads.askApproval
	if s.Coordinator != nil {
		s.Links.Events = s.Coordinator.onPRChanges
	}
}

// Start recovers interrupted threads and runs housekeeping until ctx ends,
// then stops every thread's turn and process.
func (s *Service) Start(ctx context.Context) {
	s.recoverInterrupted()
	s.libraryCopies.resume(s.Layout)
	if s.Links != nil {
		go s.Links.Run(ctx)
	}
	if s.Scheduler != nil {
		go s.Scheduler.Run(ctx)
	}
	// Auto-answer timers live in memory; start them again from each pending
	// card's age so a restart does not lose a wait that was already running.
	s.Coordinator.ReconcileAutoAnswers()
	go func() {
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-tick.C:
				s.Threads.CheckStalled(now)
				// Proposals waiting for a running slot: a slot freeing starts
				// them at once, this is the next round after a restart or a
				// missed wake-up.
				s.Coordinator.RetryAutoStarts(ctx)
			}
		}
	}()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		s.Stop(shutdown)
		cancel()
	}()
}

// recoverInterrupted settles the turns a stopped process left in flight:
// threads wait on the user, coordinator inputs become uncertain, and what
// waited behind them goes on.
func (s *Service) recoverInterrupted() {
	// First what was running: a coordinator's input whose turn was cut off
	// waits for the user (worker-loop.md Q4). Then every Worker's turns and
	// queues, the coordinators' included (Threads.Recover).
	if err := s.Store.RecoverWorkerInputs(); err != nil {
		logrus.WithError(err).Error("recover coordinator inputs")
	}
	s.Threads.Recover()
	// A coordinator whose row still says it works (a turn of Claude's own was
	// cut off, with no input to wake it) or waits reads its state again.
	mains, err := s.Store.ListMainThreadsByStatus(db.ThreadWorking, db.ThreadWaiting)
	if err != nil {
		logrus.WithError(err).Error("list coordinators to recover")
	}
	for _, t := range mains {
		s.Coordinator.publishState(t.ProjectID)
	}
}

// Stop ends every coordinator and thread turn, waits until their bookkeeping
// is done (or ctx ends) and closes the local tools. Start calls it once its
// ctx ends; calling it again waits for that first stop to finish.
func (s *Service) Stop(ctx context.Context) {
	s.stopOnce.Do(func() {
		s.Coordinator.shutdown(ctx)
		s.Threads.Shutdown(ctx)
		s.Threads.waitIdle(ctx)
		s.libraryCopies.stop()
		_ = s.CloseTools(ctx)
	})
}

// CloseTools stops the local MCP service after the thread processes stop.
func (s *Service) CloseTools(ctx context.Context) error {
	if s.Coordinator != nil {
		s.Coordinator.shutdown(ctx)
	}
	if s.sessionToolsMCP != nil {
		return s.sessionToolsMCP.close(ctx)
	}
	return nil
}

// NewProjectSpec is the New project dialog (a project), or a folder to open.
type NewProjectSpec struct {
	// Type is project (the default) or folder.
	Type            string
	Name            string
	Goal            string
	Repos           []string
	Directories     *[]DirectorySpec
	PrimaryRepoPath *string
	// Path is the folder of a folder project.
	Path string
	// NewGroup adds another group for a folder that has one, instead of
	// opening the group the path names (.design/workdir-groups.md).
	NewGroup bool
}

// LegacyDirectorySpecs preserves the old path-list API's relative paths and blanks.
func LegacyDirectorySpecs(paths []string) ([]DirectorySpec, error) {
	specs := make([]DirectorySpec, 0, len(paths))
	for _, raw := range paths {
		path := strings.TrimSpace(raw)
		if path == "" {
			continue
		}
		if !filepath.IsAbs(path) && path != "~" && !strings.HasPrefix(path, "~/") {
			var err error
			path, err = filepath.Abs(path)
			if err != nil {
				return nil, err
			}
		}
		specs = append(specs, DirectorySpec{Path: path})
	}
	return specs, nil
}

func ResolveRepos(ctx context.Context, paths []string) ([]db.Repo, error) {
	specs, err := LegacyDirectorySpecs(paths)
	if err != nil {
		return nil, err
	}
	return ResolveDirectories(ctx, specs, nil, false)
}

// DirectorySpec is the user-editable part of a project directory.
type DirectorySpec struct {
	Path          string `json:"path"`
	WorkspaceMode string `json:"workspace_mode,omitempty" enum:",shared,worktree"`
}

// DirectoryInfo describes an existing directory and, when applicable, its Git root.
type DirectoryInfo struct {
	Root   string `json:"root"`
	Kind   string `json:"kind"`
	Branch string `json:"branch,omitempty"`
	Dirty  bool   `json:"dirty,omitempty"`
	// Empty is true for a Git repository with no commits yet.
	Empty bool `json:"empty,omitempty"`
	// RemoteURL is the web page of a Git repository's remote, if any.
	RemoteURL string `json:"remote_url,omitempty"`
}

func InspectDirectory(ctx context.Context, raw string) (DirectoryInfo, error) {
	return inspectDirectory(ctx, raw, gitcli.WantDirty|gitcli.WantRemote)
}

// inspectDirectory is InspectDirectory reading what want asks for
// (inspectRoot): Dirty is only for the inspect endpoint to show.
func inspectDirectory(ctx context.Context, raw string, want int) (DirectoryInfo, error) {
	path, err := CleanFolder(raw)
	if err != nil {
		return DirectoryInfo{}, err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return DirectoryInfo{}, err
	}
	root, err := gitcli.Run(ctx, path, "rev-parse", "--show-toplevel")
	if err != nil {
		if strings.Contains(err.Error(), "not a git repository") {
			return DirectoryInfo{Root: path, Kind: db.RepoDirectory}, nil
		}
		return DirectoryInfo{}, err
	}
	info := gitcli.InspectRoot(ctx, root, want)
	root, err = filepath.EvalSymlinks(info.Root)
	if err != nil {
		return DirectoryInfo{}, err
	}
	return DirectoryInfo{Root: root, Kind: db.RepoGit, Branch: info.Branch, Dirty: info.Dirty, Empty: info.Empty, RemoteURL: info.RemoteURL}, nil
}

// checkWorkspace refuses a new thread that would not run where the project
// configured it, and returns that workspace: the directory's resolved path, the
// one form its spellings share (symlink, "..", trailing slash). A shared
// thread runs in the directory itself, so only its existence matters; what Git
// says about it (git init in it, a removed .git, a repository created around
// it) is not part of its identity. A worktree thread's branch and worktree are
// created at the directory, so it must still be a Git repository root; the
// message says which setting to change when it is not.
func checkWorkspace(ctx context.Context, repo db.Repo) (string, error) {
	path, err := CleanFolder(repo.Path)
	if err != nil {
		return "", fmt.Errorf("directory %q is not available any more (%v); select it again in the project's settings", repo.Path, err)
	}
	workspace := db.CanonicalPath(path)
	if repo.WorkspaceMode == db.WorkspaceShared {
		return workspace, nil
	}
	info, err := inspectDirectory(ctx, workspace, 0)
	if err != nil {
		return "", fmt.Errorf("directory %q is no longer a Git repository (%v); switch it to shared mode or select a Git repository in the project's settings", repo.Path, err)
	}
	if info.Kind != db.RepoGit || db.PathKey(info.Root) != db.PathKey(workspace) {
		return "", fmt.Errorf("directory %q is no longer the Git repository it was configured as; switch it to shared mode or select a Git repository in the project's settings", repo.Path)
	}
	if info.Empty {
		return "", fmt.Errorf("directory %q has no commits yet: worktree mode needs an initial commit to branch from; make an initial commit, or use shared mode", repo.Path)
	}
	return workspace, nil
}

// probeLimit bounds the directories inspected at once (a new project, or a
// paste of several paths): each inspection is up to three git processes.
const probeLimit = 4

// ResolveDirectories checks paths and applies defaults, preserving previously
// configured modes and base branches for unchanged directories.
//
// A directory already configured, named by its saved path and kept in its saved
// mode, is taken as saved without looking at it again: a save then costs only
// the directories it adds or switches, not every one the project has (a project
// with a hundred directories made each added one wait on a hundred `git
// status`es, and a configured directory that had gone away blocked every
// edit). Whether such a directory is still usable is checked where it matters,
// when a thread starts in it (checkWorkspace).
func ResolveDirectories(ctx context.Context, specs []DirectorySpec, previous []db.Repo, disabled bool) ([]db.Repo, error) {
	oldProject := db.Project{DisableWorktree: disabled}
	saved := make(map[string]db.Repo, len(previous))
	for _, old := range previous {
		key := db.FoldPath(old.Path)
		if _, ok := saved[key]; !ok {
			saved[key] = oldProject.EffectiveRepo(old)
		}
	}
	keep := func(spec DirectorySpec) (db.Repo, bool) {
		old, ok := saved[db.FoldPath(filepath.Clean(strings.TrimSpace(spec.Path)))]
		return old, ok && (spec.WorkspaceMode == "" || spec.WorkspaceMode == old.WorkspaceMode)
	}
	infos, errs := make([]DirectoryInfo, len(specs)), make([]error, len(specs))
	var wg sync.WaitGroup
	slots := make(chan struct{}, probeLimit)
	for i, spec := range specs {
		if _, ok := keep(spec); ok {
			continue
		}
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			infos[i], errs[i] = inspectDirectory(ctx, spec.Path, gitcli.WantRemote)
		}()
	}
	wg.Wait()

	seen := map[string]bool{}
	result := []db.Repo{}
	for i, spec := range specs {
		if old, ok := keep(spec); ok {
			key := db.FoldPath(old.Path)
			if seen[key] {
				if err := conflictingMode(result, key, spec, old.Path); err != nil {
					return nil, err
				}
				continue
			}
			seen[key] = true
			result = append(result, old)
			continue
		}
		if errs[i] != nil {
			return nil, errs[i]
		}
		info := infos[i]
		key := db.FoldPath(info.Root)
		if seen[key] {
			if err := conflictingMode(result, key, spec, info.Root); err != nil {
				return nil, err
			}
			continue
		}
		seen[key] = true
		r := db.Repo{Path: info.Root, BaseBranch: info.Branch, Kind: info.Kind, RemoteURL: info.RemoteURL}
		if old, ok := saved[key]; ok && old.Kind == r.Kind {
			r.BaseBranch, r.WorkspaceMode = old.BaseBranch, old.WorkspaceMode
		}
		if spec.WorkspaceMode != "" {
			r.WorkspaceMode = spec.WorkspaceMode
		}
		if r.WorkspaceMode == "" {
			// An empty repository has no branch to worktree from yet, so it can
			// only start in shared mode; the user can switch to worktree after
			// the first commit.
			if r.Kind == db.RepoDirectory || disabled || info.Empty {
				r.WorkspaceMode = db.WorkspaceShared
			} else {
				r.WorkspaceMode = db.WorkspaceWorktree
			}
		}
		if r.WorkspaceMode != db.WorkspaceShared && r.WorkspaceMode != db.WorkspaceWorktree {
			return nil, fmt.Errorf("invalid workspace mode %q", r.WorkspaceMode)
		}
		if r.Kind == db.RepoDirectory && r.WorkspaceMode != db.WorkspaceShared {
			return nil, fmt.Errorf("non-Git directory %q must use shared mode", r.Path)
		}
		if info.Empty && r.WorkspaceMode == db.WorkspaceWorktree {
			return nil, fmt.Errorf("directory %q has no commits yet: worktree mode needs an initial commit to branch from; make an initial commit, or use shared mode", r.Path)
		}
		result = append(result, r)
	}
	return result, nil
}

// conflictingMode refuses a directory listed twice in two different modes.
func conflictingMode(result []db.Repo, key string, spec DirectorySpec, path string) error {
	if spec.WorkspaceMode == "" {
		return nil
	}
	for _, existing := range result {
		if db.FoldPath(existing.Path) == key && existing.WorkspaceMode != spec.WorkspaceMode {
			return fmt.Errorf("conflicting modes for directory %q", path)
		}
	}
	return nil
}

// SetProjectDirectories atomically validates the selected primary before mutation.
// repos are resolved (canonical) paths; only primary needs resolving.
func SetProjectDirectories(p *db.Project, repos []db.Repo, primary string) error {
	if len(repos) == 0 {
		if primary != "" {
			return fmt.Errorf("primary directory is not part of this project")
		}
		p.Repos, p.PrimaryRepoPath = repos, ""
		return nil
	}
	if primary == "" {
		primary = repos[0].Path
	}
	key := db.PathKey(primary)
	for _, r := range repos {
		if db.FoldPath(r.Path) == key {
			p.Repos, p.PrimaryRepoPath = repos, r.Path
			return nil
		}
	}
	return fmt.Errorf("primary directory %q is not part of this project", primary)
}
