package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

// Create makes a project with its main thread and directories, or opens the
// folder a folder spec names (the group the path names when there is one;
// with NewGroup, always a new group of that folder).
func (s *Service) Create(ctx context.Context, spec NewProjectSpec) (*db.Project, error) {
	if spec.Type == db.ProjectFolder {
		path, err := CleanFolder(spec.Path)
		if err != nil {
			return nil, err
		}
		if spec.NewGroup {
			return s.Store.NewFolderGroup(path, spec.Name)
		}
		return s.Store.OpenFolder(path, spec.Name)
	}
	if spec.Type != "" && spec.Type != db.ProjectProject {
		return nil, fmt.Errorf("unknown project type %q", spec.Type)
	}
	name := strings.TrimSpace(spec.Name)
	if name == "" {
		return nil, errors.New("name is required")
	}
	var repos []db.Repo
	var err error
	if spec.Directories != nil {
		if len(spec.Repos) != 0 {
			return nil, errors.New("cannot specify both repos and directories")
		}
		repos, err = ResolveDirectories(ctx, *spec.Directories, nil, false)
	} else {
		repos, err = ResolveRepos(ctx, spec.Repos)
	}
	if err != nil {
		return nil, err
	}
	p := s.fromDefaults()
	p.Name, p.Goal = name, strings.TrimSpace(spec.Goal)
	primary := ""
	if spec.PrimaryRepoPath != nil {
		primary = *spec.PrimaryRepoPath
	}
	if err := SetProjectDirectories(p, repos, primary); err != nil {
		return nil, err
	}
	if err := s.validateDirectoryOverlap(p); err != nil {
		return nil, err
	}
	main := &db.Thread{Origin: "user"}
	if err := s.Store.CreateProjectWithMain(p, main, s.Layout.Root); err != nil {
		return nil, err
	}
	if err := s.Layout.Ensure(p.ID); err != nil {
		return nil, err
	}
	return p, nil
}

// validateDirectoryOverlap prevents workspace files being placed inside the
// application-owned data tree, or making that tree part of a workspace.
func (s *Service) validateDirectoryOverlap(p *db.Project) error {
	if s.Layout.Root == "" {
		return nil
	}
	root, err := filepath.Abs(s.Layout.Root)
	if err != nil {
		return err
	}
	if resolved, e := filepath.EvalSymlinks(root); e == nil {
		root = resolved
	} else if !os.IsNotExist(e) {
		return e
	}
	inside := func(parent, child string) bool {
		rel, e := filepath.Rel(parent, child)
		return e == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	for _, repo := range p.Repos {
		if inside(root, repo.Path) || inside(repo.Path, root) {
			return fmt.Errorf("directory %q overlaps Projects data directory", repo.Path)
		}
	}
	return nil
}

// Save persists a project change and tells open pages and the coordinator.
func (s *Service) Save(p *db.Project) error { return s.SaveSettings(p) }

// SaveSettings persists a project change from a settings form. keep names the
// fields the form did not edit (Go struct names: "Instructions"): their stored
// values are kept, so an edit that landed from elsewhere while the form was
// open — the coordinator's update_instructions tool — is not put back by the
// form's older copy. Everything else is written as p says, as before.
// p is a row read under the project's settings lock: an edit from outside
// the runtime goes through EditProject or UpdateProject, which hold it.
func (s *Service) SaveSettings(p *db.Project, keep ...string) error {
	if len([]rune(p.Instructions)) > MaxInstructions {
		return fmt.Errorf("instructions exceed %d characters", MaxInstructions)
	}
	previous, err := s.Store.GetProject(p.ID)
	if err != nil {
		return err
	}
	// Unrelated edits to old projects remain possible even if their historical
	// directory overlaps the data root; newly selected directories are checked.
	if !slices.Equal(previous.Repos, p.Repos) {
		if err := s.validateDirectoryOverlap(p); err != nil {
			return err
		}
	}
	// What this save changes: p, with the kept fields taken from the stored row
	// so they neither trip the settings notice nor go back over a newer edit.
	saved := *p
	if slices.Contains(keep, "Instructions") {
		saved.Instructions = previous.Instructions
	}
	var notice *db.ThreadEvent
	if fields := configurationChanges(previous, &saved); len(fields) > 0 && p.Type == db.ProjectProject && p.MainThreadID != "" {
		notice = &db.ThreadEvent{ThreadID: p.MainThreadID, Kind: db.EvSystem, Source: db.SourceSystem,
			Content: "Project settings changed: " + strings.Join(fields, ", ") + ". Use the current project settings instead of older values in the conversation. Repository and worktree settings apply to new threads; existing threads keep their working directories.",
			Payload: utils.JSONString(map[string]bool{"settings_changed": true}),
		}
	}
	if err := s.Store.SaveProjectWithEvent(p, notice, keep...); err != nil {
		return err
	}
	// The effective config rides along (ProjectView), so another tab's
	// notification engine follows a save without reloading the list.
	view := ProjectView(saved)
	s.Hub.Publish(Event{Type: EventProject, ProjectID: p.ID, Data: &view})
	// An auto-answer setting change (or a pause/archive) re-times the cards
	// still waiting, as a thread's setting does.
	if s.Coordinator != nil {
		s.Coordinator.RetimeAutoAnswers(p.ID)
	}
	if s.Threads != nil {
		s.Threads.ApplyLimit(p)
	}
	if notice != nil {
		s.Coordinator.publishEvent(p.ID, notice)
	}
	return nil
}

// SetCoordinatorPrompt sets the system prompt p's coordinator runs with from
// its next turn. Empty, or the built-in text itself, follows the built-in
// prompt, updates included.
func (s *Service) SetCoordinatorPrompt(p *db.Project, text string) error {
	text, err := normalizeCoordinatorPrompt(text)
	if err != nil {
		return err
	}
	p.CoordinatorPrompt = text
	return s.SaveSettings(p, "Instructions")
}

// SetDefaultCoordinatorPrompt makes text the coordinator prompt new projects
// start with, under the same rules as a project's own.
func (s *Service) SetDefaultCoordinatorPrompt(text string) (*db.Project, error) {
	defer s.lockProject(defaultsLock)()
	text, err := normalizeCoordinatorPrompt(text)
	if err != nil {
		return nil, err
	}
	d, err := s.Defaults()
	if err != nil {
		return nil, err
	}
	d.CoordinatorPrompt = text
	return d, s.SaveDefaults(d)
}

// normalizeCoordinatorPrompt trims a prompt and turns the built-in text into
// "" (follow the built-in one); an over-long one is refused.
func normalizeCoordinatorPrompt(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == strings.TrimSpace(defaultCoordinatorPrompt) {
		text = ""
	}
	if n := len([]rune(text)); n > MaxCoordinatorPrompt {
		return "", fmt.Errorf("the coordinator system prompt has %d characters, more than %d", n, MaxCoordinatorPrompt)
	}
	return text, nil
}

// Navigation metadata does not change how work runs and must not wake a model.
func configurationChanges(a, b *db.Project) []string {
	var fields []string
	for _, field := range []struct {
		name string
		a, b string
	}{
		{"name", a.Name, b.Name}, {"goal", a.Goal, b.Goal},
		{"instructions", a.Instructions, b.Instructions},
		{"coordinator profile", a.CoordinatorProfile, b.CoordinatorProfile},
		{"thread profile", a.ThreadProfile, b.ThreadProfile},
		{"coordinator model", a.CoordinatorModel, b.CoordinatorModel},
		{"thread model", a.ThreadModel, b.ThreadModel},
		{"coordinator effort", a.CoordinatorEffort, b.CoordinatorEffort},
		{"coordinator system prompt", a.CoordinatorPrompt, b.CoordinatorPrompt},
		{"output style", outputStyleKey(a), outputStyleKey(b)},
		{"thread effort", a.ThreadEffort, b.ThreadEffort},
		{"thread permission mode", a.ThreadPermissionMode, b.ThreadPermissionMode},
		{"thread sandbox", a.ThreadSandbox, b.ThreadSandbox},
		{"thread memory limit", strconv.FormatInt(a.ThreadMemoryBytes, 10), strconv.FormatInt(b.ThreadMemoryBytes, 10)},
		{"thread process limit", strconv.Itoa(a.ThreadTasks), strconv.Itoa(b.ThreadTasks)},
		{"thread CPU limit", strconv.Itoa(a.ThreadCPU), strconv.Itoa(b.ThreadCPU)},
		{"thread GitHub access", a.ThreadGitHubAccess, b.ThreadGitHubAccess},
		{"GitHub auto-approval", strings.Join(a.GitHubAuto, ","), strings.Join(b.GitHubAuto, ",")},
	} {
		if field.a != field.b {
			fields = append(fields, field.name)
		}
	}
	if a.NotifyPRConflicts != b.NotifyPRConflicts {
		fields = append(fields, "PR conflict notifications")
	}
	if a.DisableWorktree != b.DisableWorktree {
		fields = append(fields, "thread worktree mode")
	}
	if a.MaxRunningThreads != b.MaxRunningThreads {
		fields = append(fields, "thread concurrency limit")
	}
	if !slices.Equal(a.Repos, b.Repos) || a.PrimaryRepoPath != b.PrimaryRepoPath {
		fields = append(fields, "repositories")
	}
	return fields
}

// SetPaused pauses (stopping every running thread) or resumes a project.
func (s *Service) SetPaused(p *db.Project, paused bool) error {
	p.Paused = paused
	if paused {
		s.Threads.StopProject(p.ID)
		s.Coordinator.stop(p)
	}
	// Pausing never edits the instructions: keep a concurrent update_instructions edit.
	if err := s.SaveSettings(p, "Instructions"); err != nil {
		return err
	}
	if paused {
		// A paused project answers nothing: close the threads' processes and
		// end their tools, as an archive does. Saved first, so the project
		// already refuses messages and nothing starts a session behind this.
		s.Threads.ReleaseProject(p.ID)
	}
	if !paused && s.Coordinator.live() && p.MainThreadID != "" {
		s.Coordinator.wake(p.ID)
	}
	return nil
}

// SetArchived archives (stopping its threads) or unarchives a project or a
// folder. Threads, worktrees, branches and memory stay. Its IM chats are
// unbound and told so, so they go back to what an unbound chat does instead
// of failing on every message; unarchiving does not bind them again.
func (s *Service) SetArchived(p *db.Project, archived bool) error {
	if archived {
		if err := s.archive(p); err != nil {
			return err
		}
		return s.unbindChats(p, "archived")
	}
	p.ArchivedAt = nil
	if err := s.SaveSettings(p, "Instructions"); err != nil {
		return err
	}
	if s.Coordinator.live() && p.MainThreadID != "" {
		s.Coordinator.wake(p.ID)
	}
	return nil
}

// archive marks p archived and stops everything it runs; its chats are the
// caller's (unbindChats), which tells them why.
func (s *Service) archive(p *db.Project) error {
	now := time.Now()
	p.ArchivedAt = &now
	s.Threads.StopProject(p.ID)
	s.Coordinator.stop(p)
	// Archiving never edits the instructions: keep a concurrent update_instructions edit.
	if err := s.SaveSettings(p, "Instructions"); err != nil {
		return err
	}
	// The project now refuses messages, so nothing can start a session
	// behind this: close the threads' processes and end their tools.
	s.Threads.ReleaseProject(p.ID)
	return nil
}

// unbindChats cuts the project's IM chats loose and tells each of them why,
// so a chat that goes quiet is not left guessing. what is "archived" or
// "deleted".
func (s *Service) unbindChats(p *db.Project, what string) error {
	removed, err := s.Store.DeleteProjectChannelBindings(p.ID)
	if err != nil {
		return err
	}
	key := msgcat.KeyRelayUnboundArchived
	if what == "deleted" {
		key = msgcat.KeyRelayUnboundDeleted
	}
	text := msgcat.Text(key, p.Name)
	for _, b := range removed {
		go s.Relay.tell(b.BotUUID, b.Platform, b.ChatID, text)
	}
	return nil
}

// Errors of DeleteProject.
var (
	ErrConfirmName  = errors.New("type the project's name to confirm")
	ErrDeleteFolder = errors.New("a folder cannot be deleted; remove it from the sidebar instead")
)

// DeleteProject soft-deletes a project: the archive steps (stop its threads
// and coordinator, release their processes and tools, unbind its chats), then
// the deleted mark, which hides it from everything the app serves, routes or
// runs. Its rows stay, so Restore can bring it back, and nothing on disk is
// touched: its worktrees, branches and project directory are the user's to
// remove.
// confirmName must be the project's name. See .design/project-deletion.md.
func (s *Service) DeleteProject(p *db.Project, confirmName string) error {
	if p.Type == db.ProjectFolder {
		return ErrDeleteFolder
	}
	if strings.TrimSpace(confirmName) != strings.TrimSpace(p.Name) {
		return ErrConfirmName
	}
	if p.ArchivedAt == nil {
		if err := s.archive(p); err != nil {
			return err
		}
	}
	// An archived project has no chats left, but one bound since (or the
	// active project's) goes now and hears the project is gone.
	if err := s.unbindChats(p, "deleted"); err != nil {
		return err
	}
	now := time.Now()
	if err := s.Store.SetProjectDeleted(p.ID, &now); err != nil {
		return err
	}
	p.DeletedAt = &now
	s.Hub.Publish(Event{Type: EventProject, ProjectID: p.ID, Data: p})
	return nil
}

// RestoreProject brings a deleted project back, archived: nothing restarts
// until the user unarchives it. What the user removed from disk meanwhile
// stays removed.
func (s *Service) RestoreProject(id string) (*db.Project, error) {
	defer s.lockProject(id)()
	p, err := s.Store.GetProjectAny(id)
	if err != nil {
		return nil, err
	}
	if p.DeletedAt != nil {
		if err := s.Store.SetProjectDeleted(id, nil); err != nil {
			return nil, err
		}
		if p, err = s.Store.GetProject(id); err != nil {
			return nil, err
		}
	}
	s.Hub.Publish(Event{Type: EventProject, ProjectID: p.ID, Data: p})
	return p, nil
}

// Send gives a thread a message, the one way anything talks to a thread: the
// web, an IM chat and another thread differ only in src. A main thread's
// message goes to its project's coordinator, any other thread's to its agent.
// While a turn runs the message is inserted into it, as SendWith does by
// default; both refuse an archived or paused project. It returns the thread
// as it is now.
func (s *Service) Send(ctx context.Context, threadID, text string, atts []Attachment, src Source) (*db.Thread, error) {
	return s.SendWith(ctx, threadID, text, atts, src, SendInsert)
}

// SendWith is Send with a mode: while a turn runs, mode says whether the
// message is inserted into it or waits for the next turn. The project's
// coordinator takes both modes like any thread (an insert into its turn is
// read at its next step; a next_turn message is queued).
func (s *Service) SendWith(ctx context.Context, threadID, text string, atts []Attachment, src Source, mode SendMode) (*db.Thread, error) {
	t, err := s.Store.GetThread(threadID)
	if err != nil {
		return nil, err
	}
	// Only a leading slash can be a command; the project's files are read then.
	if strings.HasPrefix(strings.TrimSpace(text), "/") {
		_, cmds := s.commandSet(t)
		names := make(map[string]bool, len(cmds))
		for name := range cmds {
			names[name] = true
		}
		if cmd, ok := personCommandWith(text, src, len(atts), names); ok {
			return s.runCommand(ctx, t, cmd, src, mode, cmds)
		}
	}
	return s.deliver(ctx, t, text, atts, src, mode)
}

// deliver sends text to thread t through the path its agent takes: the
// project conversation's coordinator, or the thread's own session. Commands
// call it with their expanded text; ordinary messages reach it directly.
func (s *Service) deliver(ctx context.Context, t *db.Thread, text string, atts []Attachment, src Source, mode SendMode) (*db.Thread, error) {
	if t.Agent == db.AgentLLM {
		if _, err := s.Coordinator.PostWith(t.ProjectID, text, atts, src, mode); err != nil {
			return nil, err
		}
		return s.Store.GetThread(t.ID)
	}
	return s.Threads.SendWith(ctx, t.ID, text, atts, src, mode)
}

// ClearQueued takes back the user's messages waiting behind thread threadID's
// running turn and returns their text for the box; a main thread's are the
// coordinator's.
func (s *Service) ClearQueued(threadID string) ([]string, error) {
	t, err := s.Store.GetThread(threadID)
	if err != nil {
		return nil, err
	}
	if t.Agent == db.AgentLLM {
		return s.Coordinator.ClearQueued(t.ProjectID)
	}
	return s.Threads.ClearQueued(threadID), nil
}

// SideQuestion asks thread tID's live session a /btw question: one model
// call with the conversation's context, not appended to the transcript, not
// queued, and not interrupting a running turn. A main thread asks its
// project's coordinator. It works while a turn runs.
func (s *Service) SideQuestion(ctx context.Context, threadID, question string, src Source) (SideAnswer, error) {
	question, err := checkBtwQuestion(question)
	if err != nil {
		return SideAnswer{}, err
	}
	if !byPerson(src) {
		return SideAnswer{}, ErrBtwNotMessage
	}
	t, err := s.Store.GetThread(threadID)
	if err != nil {
		return SideAnswer{}, err
	}
	var ans SideAnswer
	if t.Agent == db.AgentLLM {
		ans, err = s.Coordinator.SideQuestion(ctx, t.ProjectID, question)
	} else {
		ans, err = s.Threads.SideQuestion(ctx, threadID, question)
	}
	if err != nil {
		return SideAnswer{}, err
	}
	q := db.ThreadEvent{ThreadID: threadID, Content: question}
	src.stamp(&q)
	ans.QuestionID, ans.AnswerID, err = s.Store.RecordSideExchange(q, ans.Answer, ans.Synthetic)
	if err != nil {
		return SideAnswer{}, err
	}
	return ans, nil
}

// runCommand runs a slash command a person typed to thread t. Unsupported
// ones are refused with a reason; none is ever sent on to the agent as text.
func (s *Service) runCommand(ctx context.Context, t *db.Thread, cmd command, src Source, mode SendMode, cmds map[string]CustomCommand) (*db.Thread, error) {
	if cmd.kind == cmdCustom {
		// A project/config command: send its prompt as the message, with the
		// typed arguments folded in (repo root .design/custom-composer-commands.md).
		cc, ok := cmds[cmd.name]
		if !ok {
			return nil, &ErrCommandUnsupported{Name: cmd.name}
		}
		return s.deliver(ctx, t, expandCustomCommand(cc, cmd.args), nil, src, mode)
	}
	if cmd.kind == cmdUnsupported {
		return nil, &ErrCommandUnsupported{Name: cmd.name}
	}
	if cmd.kind == cmdBtw {
		// /btw is answered beside the conversation through its own call; it
		// must never reach the agent as a message.
		return nil, ErrBtwNotMessage
	}
	if cmd.kind == cmdClear {
		if cmd.args != "" {
			return nil, fmt.Errorf("/clear does not take arguments; send your next message separately")
		}
		if t.Agent == db.AgentLLM {
			return s.Coordinator.NewSession(t.ProjectID, src)
		}
		return s.Threads.NewSession(t.ID, src)
	}
	if t.Agent == db.AgentLLM {
		// The conversation is compacted by its own session: the command is
		// queued like any message and the coordinator runs it in its turn.
		if _, err := s.Coordinator.Post(t.ProjectID, compactText(cmd.args), nil, src); err != nil {
			return nil, err
		}
		return s.Store.GetThread(t.ID)
	}
	return s.Threads.Compact(ctx, t.ID, cmd.args, src)
}
