package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/claude/session"
	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/gitcli"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// Local sessions: a Claude Code session started in a terminal, imported as a
// thread whose own session is a fork of it (agentboot ExecutionOptions.ForkFrom
// / ForkAt, made by the thread's first message, in the session's directory),
// leaving the terminal's session as it was. Only a person imports one, from
// the web, and only from a directory the project already has: a working
// folder, or a project directory threads share. Reading Claude Code's session
// files is agentboot's (claude/session); this file only lists and imports.
// See .design/local-sessions.md.

// Errors for importing a local session.
var (
	// ErrWorktreeDirectory: a worktree directory gives each thread its own
	// checkout, so the copy would not go on where the session worked.
	ErrWorktreeDirectory = errors.New("a session can be imported only from a shared directory")
	// ErrNotProjectDirectory: sessions are imported only from the project's
	// own directories.
	ErrNotProjectDirectory = errors.New("not one of the project's directories")
	// ErrSessionLive: a Claude Code process still has the session open, so a
	// copy would miss what it writes next (its turn may be half written).
	ErrSessionLive = errors.New("the session is still open in Claude Code")
)

// recentWrite is how recently a session file may have been written and still
// count as open: Claude Code before its session registry, and one run with
// -p, leave no other trace.
const recentWrite = time.Minute

// LocalSession is a Claude Code session of a directory, as the import dialog
// lists it.
type LocalSession struct {
	SessionID string `json:"session_id"`
	// Title is the first thing the user wrote; empty when the start of the
	// session holds none (only commands).
	Title     string    `json:"title"`
	StartedAt time.Time `json:"started_at"`
	// UpdatedAt is when the session was last written.
	UpdatedAt time.Time `json:"updated_at"`
	// Live says the session looks open in Claude Code: a process has it open
	// (Pid), or it was written to in the last minute (Pid 0).
	Live bool `json:"live,omitempty"`
	Pid  int  `json:"pid,omitempty"`
	// ThreadID is the thread the session was imported as (or is), in
	// ThreadProjectID: this project's when it has one.
	ThreadID        string `json:"thread_id,omitempty"`
	ThreadProjectID string `json:"thread_project_id,omitempty"`
}

// LocalImport asks to import a local session.
type LocalImport struct {
	SessionID string
	// Dir is the session's directory: one of the project's (empty for its
	// primary), or a folder's own.
	Dir string
	// Force imports a session that looks open in Claude Code.
	Force bool
}

// LocalSessions lists the Claude Code sessions of one of the project's
// directories (dir; empty for a folder's own, or the project's primary),
// most recently written first, and returns the directory it read.
func (m *Threads) LocalSessions(ctx context.Context, projectID, dir string) (string, []LocalSession, error) {
	p, err := m.store.GetProject(projectID)
	if err != nil {
		return "", nil, err
	}
	cwd, _, err := localDir(ctx, p, dir)
	if err != nil {
		return "", nil, err
	}
	config := m.importConfigDir(ctx, p)
	reader, err := session.NewStore(filepath.Join(config, "projects"))
	if err != nil {
		return "", nil, err
	}
	sessions := []LocalSession{}
	running := session.Running(config)
	// Today's directory first: a session also kept where an older Claude Code
	// put it is listed once.
	seen := map[string]bool{}
	for i, historyDir := range reader.LocalSessionDirs(cwd) {
		entries, err := os.ReadDir(historyDir)
		if err != nil {
			if os.IsNotExist(err) || i > 0 {
				continue
			}
			return "", nil, err
		}
		for _, e := range entries {
			id, ok := strings.CutSuffix(e.Name(), ".jsonl")
			if e.IsDir() || !ok || uuid.Validate(id) != nil || seen[id] {
				continue
			}
			seen[id] = true
			sum, ok := session.ReadSummary(filepath.Join(historyDir, e.Name()))
			if !ok {
				continue
			}
			threads, err := m.store.ThreadsOfSession(id)
			if err != nil {
				return "", nil, err
			}
			// An import's own session is that thread, not a terminal session.
			if slices.ContainsFunc(threads, func(t db.Thread) bool { return t.SessionID == id && t.ImportedFrom != "" }) {
				continue
			}
			s := LocalSession{SessionID: id, Title: sum.Title, StartedAt: sum.Started, UpdatedAt: sum.Updated, Pid: running[id]}
			s.Live = s.Pid > 0 || time.Since(s.UpdatedAt) < recentWrite
			if t := importedThread(threads, p.ID); t != nil {
				s.ThreadID, s.ThreadProjectID = t.ID, t.ProjectID
			}
			sessions = append(sessions, s)
		}
	}
	sort.SliceStable(sessions, func(i, j int) bool { return sessions[i].UpdatedAt.After(sessions[j].UpdatedAt) })
	return cwd, sessions, nil
}

// importConfigDir is the Claude Code config directory a new thread of p runs
// with (its default launch): where the session it imports must be, for its
// first launch to fork it.
func (m *Threads) importConfigDir(ctx context.Context, p *db.Project) string {
	return m.claudeConfigDir(ctx, &db.Thread{ProjectID: p.ID}, p.Type == db.ProjectFolder)
}

// importedThread is the one of threads in project, else the newest; nil for none.
func importedThread(threads []db.Thread, project string) *db.Thread {
	for i := range threads {
		if threads[i].ProjectID == project {
			return &threads[i]
		}
	}
	if len(threads) > 0 {
		return &threads[0]
	}
	return nil
}

// LoadLocalSession imports a local session as a thread of the project, or
// returns the thread this project already imported it as. The thread shows
// the session's conversation (the branch Claude Code would resume) and its
// first message forks the session there, in the session's directory: the
// terminal's session is only read, and goes its own way.
func (m *Threads) LoadLocalSession(ctx context.Context, projectID string, req LocalImport) (*db.Thread, error) {
	p, err := m.store.GetProject(projectID)
	if err != nil {
		return nil, err
	}
	if p.ArchivedAt != nil {
		return nil, ErrArchived
	}
	if p.Paused {
		return nil, ErrPaused
	}
	if p.Type == db.ProjectProject && p.MainThreadID == "" {
		return nil, ErrNotProject
	}
	cwd, repo, err := localDir(ctx, p, req.Dir)
	if err != nil {
		return nil, err
	}
	sid := strings.TrimSpace(req.SessionID)
	if uuid.Validate(sid) != nil {
		return nil, fmt.Errorf("%q is not a Claude Code session id", sid)
	}
	// Once per project: importing it again opens the thread already made (or
	// one from before imports were forks, which has the session's own id).
	// Held until the thread is made, so two imports at once make one.
	m.importing.Lock()
	defer m.importing.Unlock()
	threads, err := m.store.ThreadsOfSession(sid)
	if err != nil {
		return nil, err
	}
	for i := range threads {
		if threads[i].ProjectID == p.ID {
			return &threads[i], nil
		}
	}
	config := m.importConfigDir(ctx, p)
	reader, err := session.NewStore(filepath.Join(config, "projects"))
	if err != nil {
		return nil, err
	}
	// Only from this directory's history (today's or an older Claude Code's).
	path := ""
	for _, dir := range reader.LocalSessionDirs(cwd) {
		if _, err := os.Stat(filepath.Join(dir, sid+".jsonl")); err == nil {
			path = filepath.Join(dir, sid+".jsonl")
			break
		}
	}
	if path == "" {
		return nil, fmt.Errorf("no Claude Code session %s in %s: %w", sid, cwd, os.ErrNotExist)
	}
	if !req.Force {
		if pid := session.Running(config)[sid]; pid > 0 {
			return nil, fmt.Errorf("%w (process %d): the thread would go on from what it has written so far; exit it there first, or import anyway", ErrSessionLive, pid)
		}
		if info, err := os.Stat(path); err == nil && time.Since(info.ModTime()) < recentWrite {
			return nil, fmt.Errorf("%w: it was written to %s ago, and the thread would go on from what it has written so far; exit it there first, or import anyway", ErrSessionLive, time.Since(info.ModTime()).Round(time.Second))
		}
	}
	conv, err := session.ReadConversation(path, "")
	if err != nil {
		return nil, err
	}
	title := conv.Title
	if title == "" {
		title = sid
	}
	events := importedEvents(conv.Entries, m.layout.imagesOf(p.ID))
	events = append(events, db.ThreadEvent{Kind: db.EvSystem, Content: "Imported from the terminal session " + sid + ": the conversation above is a copy; the next message continues it here, and the session in the terminal is left as it is."})
	t := &db.Thread{
		ProjectID: p.ID, Agent: db.AgentClaudeCode,
		Title: utils.FirstLine(title, 60), Task: title, Status: db.ThreadIdle, Origin: "user",
		Cwd: cwd, HeadBranch: gitcli.HeadBranch(ctx, cwd),
		// The first launch forks the session, cut at the message shown last.
		SessionID: uuid.NewString(), ForkFrom: sid, ForkAt: conv.At, ImportedFrom: sid,
	}
	if repo != nil {
		t.ParentID, t.RepoPath, t.BaseBranch = p.MainThreadID, repo.Path, repo.BaseBranch
		pinThreadDefaults(p, t)
	} else {
		t.PermissionMode = permissionMode(p)
	}
	if err = m.store.CreateImportedThread(t, events); err != nil {
		return nil, err
	}
	if repo != nil {
		// Written again at every launch; this is the first one's head start.
		if err := m.writeSettings(p, t); err != nil {
			logrus.WithError(err).WithField("thread_id", t.ID).Warn("projects: cannot write imported thread settings")
		}
	}
	_ = m.store.TouchProject(p.ID)
	m.publish(t)
	return t, nil
}

// importedEvents are the thread events a session's conversation shows as: its
// messages, tool calls and notes, and a compaction as its card.
func importedEvents(entries []engine.Entry, images imageSaver) []db.ThreadEvent {
	out := make([]db.ThreadEvent, 0, len(entries))
	for _, e := range entries {
		var ev *db.ThreadEvent
		switch {
		case e.Kind == "" && e.Role == "user":
			ev = &db.ThreadEvent{Kind: db.EvUser, Content: e.Content}
		case e.Kind == "" && e.Role == "assistant":
			ev = &db.ThreadEvent{Kind: db.EvAssistant, Content: e.Content}
		case e.Kind == engine.KindCompact:
			var ce agentboot.CompactEvent
			if json.Unmarshal(e.Payload, &ce) != nil {
				continue
			}
			keep := func(c *db.ThreadEvent) { ev = c }
			stepCard(nil, ce, false, keep, keep)
		default:
			ev = entryEvent(e, images)
		}
		if ev == nil {
			continue
		}
		ev.CreatedAt = e.Timestamp
		out = append(out, *ev)
	}
	return out
}

// localDir is the directory a session is imported from: a folder's own, or
// one of the project's directories that threads share (empty dir is the
// primary). A worktree directory is refused: its threads each work in a
// checkout of their own, and a copy goes on only where the session worked.
func localDir(ctx context.Context, p *db.Project, dir string) (string, *db.Repo, error) {
	dir = strings.TrimSpace(dir)
	if p.Type == db.ProjectFolder {
		folder, err := CleanFolder(p.Path)
		if err != nil {
			return "", nil, err
		}
		if dir != "" && db.PathKey(dir) != db.PathKey(folder) {
			return "", nil, fmt.Errorf("%w: %s is not this folder", ErrNotProjectDirectory, dir)
		}
		return folder, nil, nil
	}
	var repo *db.Repo
	if dir == "" {
		repo = p.PrimaryRepo()
	} else {
		for i := range p.Repos {
			if db.PathKey(p.Repos[i].Path) == db.PathKey(dir) {
				repo = &p.Repos[i]
				break
			}
		}
	}
	if repo == nil {
		if dir == "" {
			return "", nil, fmt.Errorf("%w: the project has no directories", ErrNotProjectDirectory)
		}
		return "", nil, fmt.Errorf("%w: %s", ErrNotProjectDirectory, dir)
	}
	eff := p.EffectiveRepo(*repo)
	if eff.WorkspaceMode != db.WorkspaceShared {
		return "", nil, fmt.Errorf("%w: %s gives each thread its own worktree, without the changes the session worked on. Switch it to shared in the project's settings, or open it as a working folder and import the session there", ErrWorktreeDirectory, repo.Path)
	}
	cwd, err := checkWorkspace(ctx, eff)
	if err != nil {
		return "", nil, err
	}
	return cwd, repo, nil
}
