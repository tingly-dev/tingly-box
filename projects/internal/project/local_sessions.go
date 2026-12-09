package project

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/agentboot/claude/session"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// Local sessions: a Claude Code session started in a terminal, imported as a
// thread that goes on with a copy of it (the conversation under a session id
// of its own, resumed in the session's directory), leaving the terminal's
// session as it was. Only a person imports one, from the web, and only from a
// directory the project already has: a working folder, or a project directory
// threads share. See .design/local-sessions.md.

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

// titleScanLines bounds how far a listing reads into a session for its title.
const titleScanLines = 400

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
	sessions := []LocalSession{}
	reader, err := session.NewStore("")
	if err != nil {
		return "", nil, err
	}
	running := session.Running(session.ConfigDir())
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
			s, ok := readLocalSummary(filepath.Join(historyDir, e.Name()))
			if !ok {
				continue
			}
			threads, err := m.store.ThreadsOfSession(id)
			if err != nil {
				return "", nil, err
			}
			// An import's copy is that thread, not a terminal session.
			if slices.ContainsFunc(threads, func(t db.Thread) bool { return t.SessionID == id && t.ImportedFrom != "" }) {
				continue
			}
			s.SessionID = id
			s.Pid = running[id]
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

// readLocalSummary reads a session's title and start; ok is false for a file
// with no conversation (a session left before its first message).
func readLocalSummary(path string) (LocalSession, bool) {
	var s LocalSession
	f, err := os.Open(path)
	if err != nil {
		return s, false
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil {
		s.UpdatedAt = info.ModTime()
	}
	seen := false
	scanner := newLineScanner(f)
	for n := 0; n < titleScanLines && scanner.Scan(); n++ {
		row, ok := parseLocalRow(scanner.Bytes())
		if !ok {
			continue
		}
		if s.StartedAt.IsZero() && !row.Timestamp.IsZero() {
			s.StartedAt = row.Timestamp
		}
		if row.Type != "user" && row.Type != "assistant" {
			continue
		}
		seen = true
		if row.Type == "user" && !row.IsMeta && !row.IsCompactSummary {
			if title := firstPlainText(row.Message.Content); title != "" {
				s.Title = title
				break
			}
		}
	}
	return s, seen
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

// LoadLocalSession imports a copy of a local session as a thread of the
// project, or returns the thread this project already imported it as. The
// thread's first message resumes the copy in the session's directory; the
// terminal's session is left as it was.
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
	// Once per project: importing it again opens the copy already made (or a
	// thread from before imports were copies, which has the session's own id).
	threads, err := m.store.ThreadsOfSession(sid)
	if err != nil {
		return nil, err
	}
	for i := range threads {
		if threads[i].ProjectID == p.ID {
			return &threads[i], nil
		}
	}
	reader, err := session.NewStore("")
	if err != nil {
		return nil, err
	}
	path, err := reader.FindLocalSession(cwd, sid)
	if err != nil {
		return nil, err
	}
	if !req.Force {
		if pid := session.Running(session.ConfigDir())[sid]; pid > 0 {
			return nil, fmt.Errorf("%w (process %d): the copy would hold only what it has written so far; exit it there first, or import anyway", ErrSessionLive, pid)
		}
		if info, err := os.Stat(path); err == nil && time.Since(info.ModTime()) < recentWrite {
			return nil, fmt.Errorf("%w: it was written to %s ago, and the copy would hold only what it has written so far; exit it there first, or import anyway", ErrSessionLive, time.Since(info.ModTime()).Round(time.Second))
		}
	}
	data, err := reader.ReadLocalSession(cwd, sid)
	if err != nil {
		return nil, err
	}
	events, title, err := localTranscript(data)
	if err != nil {
		return nil, err
	}
	if title == "" {
		title = sid
	}
	copyID := uuid.NewString()
	if err := reader.CopyLocalSession(cwd, sid, copyID); err != nil {
		return nil, fmt.Errorf("copy the session: %w", err)
	}
	t := &db.Thread{
		ProjectID: p.ID, Agent: db.AgentClaudeCode,
		Title: firstLine(title, 60), Task: title, Status: db.ThreadIdle, Origin: "user",
		Cwd: cwd, SessionID: copyID, ImportedFrom: sid, Turns: 1, HeadBranch: HeadBranch(ctx, cwd),
	}
	if repo != nil {
		t.ParentID, t.RepoPath, t.BaseBranch = p.MainThreadID, repo.Path, repo.BaseBranch
		pinThreadDefaults(p, t)
	} else {
		t.PermissionMode = permissionMode(p)
	}
	if err = m.store.CreateImportedThread(t, events); err != nil {
		reader.RemoveLocalSession(cwd, copyID)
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

// localRow is the part of a Claude Code session line an import reads.
type localRow struct {
	Type             string    `json:"type"`
	Subtype          string    `json:"subtype"`
	Timestamp        time.Time `json:"timestamp"`
	IsSidechain      bool      `json:"isSidechain"`
	Parent           string    `json:"parentToolUseID"`
	IsMeta           bool      `json:"isMeta"`
	IsCompactSummary bool      `json:"isCompactSummary"`
	// Content is a system line's text (a local command).
	Content         string `json:"content"`
	CompactMetadata struct {
		Trigger    string `json:"trigger"`
		PreTokens  int64  `json:"preTokens"`
		PostTokens int64  `json:"postTokens"`
	} `json:"compactMetadata"`
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// localBlock is one content block of a message.
type localBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
}

func newLineScanner(r io.Reader) *bufio.Scanner {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), 32<<20)
	return scanner
}

// parseLocalRow decodes a line of the main conversation; subagent lines and
// lines that are not JSON are skipped.
func parseLocalRow(line []byte) (localRow, bool) {
	var row localRow
	if json.Unmarshal(line, &row) != nil || row.IsSidechain || row.Parent != "" {
		return row, false
	}
	return row, true
}

// contentText is a message content's text: the string, or its text blocks
// joined, with a mark for each image.
func contentText(raw json.RawMessage) string {
	var plain string
	if json.Unmarshal(raw, &plain) == nil {
		return plain
	}
	var blocks []localBlock
	if json.Unmarshal(raw, &blocks) != nil {
		return string(raw)
	}
	var parts []string
	for _, b := range blocks {
		switch b.Type {
		case "text":
			parts = append(parts, b.Text)
		case "image":
			parts = append(parts, "[image]")
		}
	}
	return strings.Join(parts, "\n")
}

// firstPlainText is the first text of a user message the user wrote
// themselves (not a command, its output or a note), or "".
func firstPlainText(raw json.RawMessage) string {
	var plain string
	if json.Unmarshal(raw, &plain) == nil {
		if kind, text := userLine(plain); kind == db.EvUser && !strings.HasPrefix(text, "/") && !strings.HasPrefix(text, "!") {
			return text
		}
		return ""
	}
	var blocks []localBlock
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	for _, b := range blocks {
		if b.Type != "text" {
			continue
		}
		if kind, text := userLine(b.Text); kind == db.EvUser && !strings.HasPrefix(text, "/") && !strings.HasPrefix(text, "!") {
			return text
		}
	}
	return ""
}

var (
	commandNameRe = regexp.MustCompile(`(?s)<command-name>(.*?)</command-name>`)
	commandArgsRe = regexp.MustCompile(`(?s)<command-args>(.*?)</command-args>`)
	outputTagRe   = regexp.MustCompile(`</?(?:local-command-stdout|local-command-stderr|bash-stdout|bash-stderr)>`)
	bashInputRe   = regexp.MustCompile(`(?s)<bash-input>(.*?)</bash-input>`)
)

// userLine says how a user text of a terminal session reads in a thread: the
// user's own message (kind EvUser), a slash command or ! shell line as the
// user typed it (EvUser, "/model opus", "!ls"), their output or an
// interruption (EvSystem), or nothing (kind "") for Claude Code's own notes.
func userLine(text string) (kind, out string) {
	s := strings.TrimSpace(text)
	switch {
	case s == "":
		return "", ""
	case strings.HasPrefix(s, "<local-command-caveat>"), strings.HasPrefix(s, "<system-reminder>"), strings.HasPrefix(s, "<task-notification>"):
		return "", ""
	case strings.Contains(s, "<command-name>"):
		name := ""
		if m := commandNameRe.FindStringSubmatch(s); m != nil {
			name = strings.TrimSpace(m[1])
		}
		if name != "" && !strings.HasPrefix(name, "/") {
			name = "/" + name
		}
		if m := commandArgsRe.FindStringSubmatch(s); m != nil && strings.TrimSpace(m[1]) != "" {
			name += " " + strings.TrimSpace(m[1])
		}
		if name == "" {
			return "", ""
		}
		return db.EvUser, name
	case strings.HasPrefix(s, "<bash-input>"):
		if m := bashInputRe.FindStringSubmatch(s); m != nil {
			return db.EvUser, "!" + strings.TrimSpace(m[1])
		}
		return "", ""
	case strings.HasPrefix(s, "<local-command-std"), strings.HasPrefix(s, "<bash-std"):
		out := strings.TrimSpace(outputTagRe.ReplaceAllString(s, ""))
		if out == "" {
			return "", ""
		}
		return db.EvSystem, out
	case strings.HasPrefix(s, "[Request interrupted by user"):
		return db.EvSystem, "Interrupted by the user"
	}
	return db.EvUser, text
}

// localToolOutput is as much of a tool's output as a thread keeps, as for a
// turn run here (agentboot/engine).
const localToolOutput = 4 * 1024

// localTranscript turns a Claude Code session file into thread events: the
// conversation as a thread run here would show it, and its title (the first
// thing the user wrote).
func localTranscript(data []byte) ([]db.ThreadEvent, string, error) {
	var events []db.ThreadEvent
	title := ""
	lastCompact := -1
	scanner := newLineScanner(bytes.NewReader(data))
	for scanner.Scan() {
		row, ok := parseLocalRow(scanner.Bytes())
		if !ok {
			continue
		}
		add := func(kind, content, payload, request string) {
			if content != "" || payload != "" {
				events = append(events, db.ThreadEvent{Kind: kind, Content: content, Payload: payload, RequestID: request, CreatedAt: row.Timestamp})
			}
		}
		addCompact := func(card commandPayload) {
			lastCompact = len(events)
			add(db.EvCommand, "compact", jsonString(card), "")
		}
		// A user line: the user's message, a command or its output.
		addUser := func(text string) {
			kind, out := userLine(text)
			if kind == "" {
				return
			}
			add(kind, out, "", "")
			if kind == db.EvUser && title == "" && !strings.HasPrefix(out, "/") && !strings.HasPrefix(out, "!") {
				title = strings.TrimSpace(strings.ReplaceAll(out, "[image]", ""))
			}
		}
		switch row.Type {
		case "system":
			switch row.Subtype {
			case "compact_boundary":
				// The card shows the figures only as a pair; a session that
				// recorded the size before alone keeps it unshown.
				meta := row.CompactMetadata
				addCompact(commandPayload{Name: "compact", State: "ok", Trigger: meta.Trigger, TokensBefore: meta.PreTokens, TokensAfter: meta.PostTokens, TokensReported: meta.PreTokens > 0 && meta.PostTokens > 0})
			case "local_command":
				addUser(row.Content)
			}
			continue
		case "user", "assistant":
		default:
			continue
		}
		if row.IsMeta {
			continue
		}
		if row.IsCompactSummary {
			summary := strings.TrimSpace(contentText(row.Message.Content))
			if lastCompact < 0 {
				addCompact(commandPayload{Name: "compact", State: "ok"})
			}
			var card commandPayload
			if json.Unmarshal([]byte(events[lastCompact].Payload), &card) == nil && card.Summary == "" {
				card.Summary = summary
				events[lastCompact].Payload = jsonString(card)
			}
			continue
		}
		var plain string
		if json.Unmarshal(row.Message.Content, &plain) == nil {
			if row.Type == "user" {
				addUser(plain)
			} else {
				add(db.EvAssistant, plain, "", "")
			}
			continue
		}
		var blocks []localBlock
		if json.Unmarshal(row.Message.Content, &blocks) != nil {
			continue
		}
		// The user's text and images of one message are one message here.
		var said []string
		flush := func() {
			if len(said) > 0 {
				addUser(strings.Join(said, "\n"))
				said = nil
			}
		}
		for _, b := range blocks {
			switch b.Type {
			case "text":
				if row.Type == "assistant" {
					add(db.EvAssistant, b.Text, "", "")
				} else if kind, out := userLine(b.Text); kind == db.EvUser && out == b.Text {
					said = append(said, b.Text)
				} else {
					flush()
					addUser(b.Text)
				}
			case "image":
				if row.Type == "user" {
					said = append(said, "[image]")
				}
			case "tool_use":
				add(db.EvToolUse, b.Name, string(b.Input), b.ID)
			case "tool_result":
				flush()
				out := contentText(b.Content)
				if len(out) > localToolOutput {
					out = out[:localToolOutput] + "\n… (truncated)"
				}
				add(db.EvToolResult, out, jsonString(map[string]bool{"is_error": b.IsError}), b.ToolUseID)
			}
		}
		flush()
	}
	if err := scanner.Err(); err != nil {
		return nil, "", err
	}
	if len(events) == 0 {
		return nil, "", errors.New("session contains no readable messages")
	}
	return events, title, nil
}
