package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/agentboot/claude/session"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/gitcli"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// ErrNothingToFork is a fork of a thread whose session has no turn yet.
var ErrNothingToFork = errors.New("the thread has no conversation to fork yet")

// ErrForkPending is what needs a fork's own session before its first
// message made it.
var ErrForkPending = errors.New("the fork has no session of its own until its first message; send it one first")

// forkedEventKinds are the transcript entries a forked thread shows: the
// conversation and its tool calls. Requests, questions, held messages, usage
// and lifecycle notes belong to the source's own run and stay there.
var forkedEventKinds = map[string]bool{
	db.EvUser: true, db.EvAssistant: true, db.EvToolUse: true, db.EvToolResult: true,
	db.EvTask: true, db.EvFile: true,
}

// ForkThread starts a new thread in the same project whose Claude Code
// session is a fork of id's: a new session id that its first launch creates
// with --fork-session from the source's conversation as it is now, so the
// first message resumes from the same context. The source thread and its
// session file are only read. See .design/thread-fork.md.
//
// The workspace follows the directory's configured mode, not the source's
// own: a worktree directory gives the fork a new branch started from the
// source's branch (its commits come along, uncommitted changes do not); a
// shared directory, a working folder or a thread without a repository is
// shared with the source. A thread with a turn or background task running
// is refused: its transcript is still being written.
func (m *Threads) ForkThread(ctx context.Context, id string) (*db.Thread, error) {
	lock := m.lifecycleLock(id)
	lock.Lock()
	defer lock.Unlock()
	// A resolved thread forks too: picking a finished conversation up again
	// is what a fork is for, and the source stays resolved.
	src, err := m.sendable(id)
	if errors.Is(err, ErrResolved) {
		src, err = m.store.GetThread(id)
	}
	if err != nil {
		return nil, err
	}
	if m.Running(id) || m.hasBackground(id) {
		return nil, fmt.Errorf("cannot fork while the thread is working; wait for the turn to end or stop it: %w", ErrBusy)
	}
	if src.Turns == 0 || src.SessionID == "" {
		return nil, ErrNothingToFork
	}
	p, err := m.store.GetProject(src.ProjectID)
	if err != nil {
		return nil, err
	}
	folder := p.Type == db.ProjectFolder
	config := m.claudeConfigDir(ctx, src, folder)
	srcFile := session.FindFile(config, src.Cwd, src.SessionID)
	if srcFile == "" {
		return nil, fmt.Errorf("the thread's Claude Code session %s was not found under %s", src.SessionID, filepath.Join(config, "projects"))
	}

	t := &db.Thread{
		ProjectID: src.ProjectID, ParentID: src.ParentID, Agent: src.Agent,
		Title: forkTitle(src.Title), Task: src.Task, Status: db.ThreadIdle, Origin: "user",
		// The copy is made by the fork's first launch (Claude Code's
		// --fork-session), cut at the source's last message as of now.
		SessionID: uuid.NewString(), ForkFrom: src.SessionID, ForkAt: session.LastMessageID(srcFile),
		Model: src.Model, ProfileOverride: src.ProfileOverride, ModelOverride: src.ModelOverride,
		EffortOverride: src.EffortOverride, PermissionMode: src.PermissionMode, Profile: src.Profile,
		AutoAnswer: src.AutoAnswer, AutoAnswerSince: src.AutoAnswerSince,
		ContextTokens: src.ContextTokens, ContextWindow: src.ContextWindow,
		RepoPath: src.RepoPath, BaseBranch: src.BaseBranch, Cwd: src.Cwd, HeadBranch: src.HeadBranch,
	}
	events, err := m.store.ListThreadEvents(src.ID)
	if err != nil {
		return nil, err
	}
	copied := make([]db.ThreadEvent, 0, len(events)+1)
	for _, e := range events {
		if forkedEventKinds[e.Kind] {
			e.ID, e.ThreadID, e.StarredAt = "", "", nil // Stars belong to the source event.
			copied = append(copied, e)
		}
	}
	ref := src.Title
	if src.Seq > 0 {
		ref = fmt.Sprintf("#%d %s", src.Seq, src.Title)
	}
	copied = append(copied, db.ThreadEvent{Kind: db.EvSystem, Content: "Forked from " + ref + ": the conversation above is a copy; the next message continues it here."})
	if err := m.store.CreateImportedThread(t, copied); err != nil {
		return nil, err
	}
	// madeIn is the repository the fork's worktree and branch were made in,
	// once they are: a failure after that takes them back too.
	madeIn := ""
	fail := func(err error) (*db.Thread, error) {
		if madeIn != "" {
			if derr := gitcli.RemoveWorktree(ctx, madeIn, t.Cwd); derr != nil {
				logrus.WithError(derr).WithField("thread", t.ID).Error("roll back thread fork: remove its worktree")
			} else if _, derr := gitcli.Run(ctx, madeIn, "branch", "-D", t.Branch); derr != nil {
				logrus.WithError(derr).WithField("thread", t.ID).Error("roll back thread fork: delete its branch")
			}
		}
		if derr := m.store.DeleteThreadCascade(t.ID); derr != nil {
			logrus.WithError(derr).WithField("thread", t.ID).Error("roll back thread fork")
		}
		return nil, err
	}

	var note string
	var repo *db.Repo
	if !folder && src.RepoPath != "" {
		if repo = findRepo(p, src.RepoPath); repo == nil {
			return fail(fmt.Errorf("the directory %s is no longer part of this project", src.RepoPath))
		}
	}
	switch {
	case folder, repo == nil:
		// A working folder's threads all work in the folder itself, and a
		// thread without a repository shares its directory as it is.
	case p.EffectiveRepo(*repo).WorkspaceMode == db.WorkspaceWorktree:
		// The directory is set to give each thread a worktree: a new branch
		// from where the source's stands (its base when it had none).
		from := src.Branch
		if from == "" {
			from = t.BaseBranch
		}
		t.Cwd = m.layout.ThreadDir(p.ID, t.ID)
		if note, err = addThreadWorktree(ctx, repo.Path, t.Title, from, t); err != nil {
			return fail(fmt.Errorf("could not create the fork's worktree: %v", err))
		}
		madeIn = repo.Path
		stats := gitcli.Stats(ctx, t.Cwd, t.BaseBranch)
		t.CommitsAhead, t.FilesChanged = stats.CommitsAhead, stats.FilesChanged
		t.Status = db.RestingStatus(t)
		if src.Uncommitted {
			note = strings.TrimSpace(note + " The source's uncommitted changes are not in the fork: only its commits are.")
		}
	default:
		// The directory is shared: the fork works in it too, beside the source.
		workspace, err := checkWorkspace(ctx, p.EffectiveRepo(*repo))
		if err != nil {
			return fail(err)
		}
		t.Cwd = workspace
	}
	if !folder {
		if err := m.writeSettings(p, t); err != nil {
			return fail(err)
		}
	}
	if err := m.store.SaveThread(t); err != nil {
		return fail(err)
	}
	if note != "" {
		m.addEvent(t, &db.ThreadEvent{Kind: db.EvSystem, Content: note})
	}
	_ = m.store.TouchProject(p.ID)
	m.publish(t)
	return t, nil
}

// forkTitle is "<title> (fork)", once: a fork of a fork keeps one suffix.
func forkTitle(title string) string {
	title = strings.TrimSpace(title)
	if strings.HasSuffix(title, ForkNameSuffix) {
		return title
	}
	return utils.FirstLine(title, 280) + ForkNameSuffix
}

// findRepo is the project's repository at path, or nil.
func findRepo(p *db.Project, path string) *db.Repo {
	for i := range p.Repos {
		if filepath.Clean(p.Repos[i].Path) == filepath.Clean(path) {
			return &p.Repos[i]
		}
	}
	return nil
}

// claudeConfigDir is the Claude Code config directory t's turns run with:
// CLAUDE_CONFIG_DIR of its launch environment (a folder thread's profile, or
// the host's thread environment), else of this process, else ~/.claude.
func (m *Threads) claudeConfigDir(ctx context.Context, t *db.Thread, folder bool) string {
	var env []string
	if l, ok := m.env.(Launcher); ok && folder {
		env, _, _ = l.LaunchEnv(ctx, t.Profile)
	} else if m.env != nil {
		env, _ = m.env.ThreadEnv(ctx)
	}
	if dir := envValue(env, "CLAUDE_CONFIG_DIR"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

// sessionMade reports whether t's own session file exists.
func (m *Threads) sessionMade(t *db.Thread) bool {
	p, err := m.store.GetProject(t.ProjectID)
	if err != nil {
		return false
	}
	return session.FindFile(m.claudeConfigDir(context.Background(), t, p.Type == db.ProjectFolder), t.Cwd, t.SessionID) != ""
}
