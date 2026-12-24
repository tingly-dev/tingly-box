package db

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
)

// ---- Projects ----

// ListProjects returns active or archived projects of every type whose name
// or goal match q. It is ordered by creation, newest first (rowid breaks a
// tie), so a project's activity (or a star) never moves it in the sidebar or
// the IM /project list.
func (s *Store) ListProjects(q string, archived bool) ([]Project, error) {
	var out []Project
	tx := s.db.Model(&Project{}).Where("deleted_at IS NULL")
	if archived {
		tx = tx.Where("archived_at IS NOT NULL")
	} else {
		tx = tx.Where("archived_at IS NULL")
	}
	if q = strings.TrimSpace(q); q != "" {
		p := likePattern(q)
		tx = tx.Where(`name LIKE ? ESCAPE '\' OR goal LIKE ? ESCAPE '\' OR path LIKE ? ESCAPE '\'`, p, p, p)
	}
	err := tx.Order("created_at DESC, rowid DESC").Find(&out).Error
	return out, err
}

// CreateProject inserts a project.
func (s *Store) CreateProject(p *Project) error {
	p.ID = newID()
	if p.Type == "" {
		p.Type = ProjectProject
	}
	defaultGitHubAuto(p)
	return s.db.Create(p).Error
}

// defaultGitHubAuto gives a new project its GitHub settings when none were
// chosen: a project auto-approves nothing (every write asks), a folder, which
// has no settings to change it, keeps publishing without a card as before.
func defaultGitHubAuto(p *Project) {
	if p.GitHubAuto != nil {
		return
	}
	p.GitHubAuto = []string{}
	if p.Type == ProjectFolder {
		p.GitHubAuto = []string{"publish"}
	}
}

// CreateProjectWithMain inserts a project together with its main thread
// (agent llm; its cwd is the project directory under projectsDir) and points
// the project at it.
func (s *Store) CreateProjectWithMain(p *Project, main *Thread, projectsDir string) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		p.ID = newID()
		p.Type = ProjectProject
		main.ID = newID()
		main.ProjectID, main.Agent = p.ID, AgentLLM
		if main.Title == "" {
			main.Title = p.Name
		}
		if main.Status == "" {
			main.Status = ThreadIdle
		}
		defaultGitHubAuto(p)
		p.MainThreadID = main.ID
		if main.Cwd == "" && projectsDir != "" {
			main.Cwd = filepath.Join(projectsDir, p.ID)
		}
		if err := tx.Create(p).Error; err != nil {
			return err
		}
		return tx.Create(main).Error
	})
}

// GetProject loads a project. A deleted project is ErrNotFound: nothing
// that serves, routes or runs work sees it; GetProjectAny is for the few
// places that handle deleted projects themselves.
func (s *Store) GetProject(id string) (*Project, error) {
	var p Project
	if err := s.db.First(&p, "id = ? AND deleted_at IS NULL", id).Error; err != nil {
		return nil, notFound(err)
	}
	return &p, nil
}

// GetProjectAny loads a project, deleted or not: the cleanup report and
// Restore read deleted projects.
func (s *Store) GetProjectAny(id string) (*Project, error) {
	var p Project
	if err := s.db.First(&p, "id = ?", id).Error; err != nil {
		return nil, notFound(err)
	}
	return &p, nil
}

// ListDeletedProjects returns the deleted projects, most recently deleted
// first.
func (s *Store) ListDeletedProjects() ([]Project, error) {
	out := []Project{}
	err := s.db.Where("deleted_at IS NOT NULL").Order("deleted_at DESC, rowid DESC").Find(&out).Error
	return out, err
}

// SetProjectDeleted marks a project deleted (at non-nil) or restores it
// (nil). Deleting also archives a project that is not archived yet, so a
// restored project comes back quiet; restoring leaves it archived. It is the
// only writer of deleted_at (the column is read-only to Save).
func (s *Store) SetProjectDeleted(id string, at *time.Time) error {
	var res *gorm.DB
	if at != nil {
		res = s.db.Exec("UPDATE projects SET deleted_at = ?, archived_at = COALESCE(archived_at, ?) WHERE id = ?", *at, *at, id)
	} else {
		res = s.db.Exec("UPDATE projects SET deleted_at = NULL WHERE id = ?", id)
	}
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteProjectCascade removes a project's rows and everything scoped to it:
// its threads, their events and coordinator settings deliveries, its
// coordinator inputs, its schedules and its IM bindings (by project or by one
// of its threads). Deleting a project in the app is a soft delete
// (SetProjectDeleted) that keeps all of this; Fork calls this to roll back a
// copy that failed midway.
func (s *Store) DeleteProjectCascade(projectID string) error {
	err := s.db.Transaction(func(tx *gorm.DB) error {
		threads := tx.Model(&Thread{}).Select("id").Where("project_id = ?", projectID)
		if err := tx.Where("target_project_id = ? OR thread_id IN (?) OR target_thread_id IN (?)", projectID, threads, threads).Delete(&ChannelBinding{}).Error; err != nil {
			return err
		}
		if err := tx.Where("thread_id IN (?)", threads).Delete(&CoordinatorSettingsDelivery{}).Error; err != nil {
			return err
		}
		if err := tx.Where("project_id = ?", projectID).Delete(&WorkerInput{}).Error; err != nil {
			return err
		}
		if err := tx.Where("project_id = ?", projectID).Delete(&Schedule{}).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM thread_events WHERE thread_id IN (SELECT id FROM threads WHERE project_id = ?)", projectID).Error; err != nil {
			return err
		}
		if err := tx.Where("project_id = ?", projectID).Delete(&Thread{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", projectID).Delete(&Project{}).Error
	})
	if err == nil {
		s.bindingsChanged()
		s.schedulesChanged(projectID)
	}
	return err
}

// DeleteThreadCascade removes one thread and what is scoped to it: its
// events, its coordinator settings delivery and the IM bindings that still
// name it. Delete (of an archived thread) calls it; nothing else does.
func (s *Store) DeleteThreadCascade(threadID string) error {
	var bound int64
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("thread_id = ?", threadID).Delete(&ThreadEvent{}).Error; err != nil {
			return err
		}
		if err := tx.Where("thread_id = ?", threadID).Delete(&CoordinatorSettingsDelivery{}).Error; err != nil {
			return err
		}
		res := tx.Where("target_thread_id = ? OR thread_id = ?", threadID, threadID).Delete(&ChannelBinding{})
		if res.Error != nil {
			return res.Error
		}
		bound = res.RowsAffected
		return tx.Where("id = ?", threadID).Delete(&Thread{}).Error
	})
	if err == nil && bound > 0 {
		s.bindingsChanged()
	}
	return err
}

// SaveProject writes all fields of p.
func (s *Store) SaveProject(p *Project) error {
	return s.db.Save(p).Error
}

// SetProjectInstructions writes only the instructions column. A caller
// holding an older copy of the project cannot put its other columns back with
// it: the coordinator's update_instructions tool uses it so that a settings
// save that lands while the tool runs keeps its limit and other settings.
func (s *Store) SetProjectInstructions(id, instructions string) error {
	return s.db.Model(&Project{}).Where("id = ?", id).UpdateColumns(map[string]any{
		"instructions": instructions, "updated_at": time.Now(),
	}).Error
}

// SetProjectRepos writes only the directories column: filling in what was read
// about them (their remote's page) is not a settings change.
func (s *Store) SetProjectRepos(id string, repos []Repo) error {
	return s.db.Model(&Project{ID: id}).Select("repos").Updates(&Project{Repos: repos}).Error
}

// SaveProjectWithEvent keeps a configuration edit and its main-thread notice
// together: the coordinator must never hear about a change that was not saved.
// keep names fields (Go struct names) to leave as stored: a form that did not
// edit them must not put a concurrent edit from elsewhere back.
func (s *Store) SaveProjectWithEvent(p *Project, e *ThreadEvent, keep ...string) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		q := tx
		if len(keep) > 0 {
			q = q.Omit(keep...)
		}
		if err := q.Save(p).Error; err != nil {
			return err
		}
		if e == nil {
			return nil
		}
		return (&Store{db: tx}).AddThreadEvent(e)
	})
}

// TouchProject bumps a project's UpdatedAt (recent activity).
func (s *Store) TouchProject(id string) error {
	return s.db.Model(&Project{}).Where("id = ?", id).UpdateColumn("updated_at", time.Now()).Error
}

// OpenDecisions is how many of a project conversation's decision cards still
// wait on the user (neither answered nor closed), and the newest one's
// question and time.
type OpenDecisions struct {
	Open     int        `json:"open"`
	Question string     `json:"question,omitempty"`
	At       *time.Time `json:"at,omitempty"`
}

// OpenDecisions maps project ID → its waiting decision cards; a project with
// none is absent. One query over the decision rows of every main thread.
func (s *Store) OpenDecisions() (map[string]OpenDecisions, error) {
	var rows []struct {
		ProjectID string
		Question  string
		CreatedAt time.Time
	}
	err := s.db.Table("thread_events AS e").
		Select("p.id AS project_id, COALESCE(json_extract(e.payload, '$.question'), '') AS question, e.created_at AS created_at").
		Joins("JOIN projects AS p ON p.main_thread_id = e.thread_id").
		Where("e.kind = ? AND json_valid(e.payload)", EvDecision).
		Where("json_extract(e.payload, '$.chosen') IS NULL").
		Where("COALESCE(json_extract(e.payload, '$.custom'), '') = ''").
		Where("COALESCE(json_extract(e.payload, '$.closed'), '') = ''").
		Order("e.created_at ASC, e.rowid ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := map[string]OpenDecisions{}
	for _, r := range rows {
		at := r.CreatedAt
		o := out[r.ProjectID]
		o.Open++
		o.Question, o.At = r.Question, &at
		out[r.ProjectID] = o
	}
	return out, nil
}

// ThreadCounts is how many threads a project has in each Overview group.
type ThreadCounts struct {
	Working  int `json:"working"`
	Waiting  int `json:"waiting"`
	Failed   int `json:"failed"`
	Ready    int `json:"ready"`
	Idle     int `json:"idle"`
	Resolved int `json:"resolved"`
}

// CountsOf turns a status → count map into ThreadCounts.
func CountsOf(m map[string]int) ThreadCounts {
	return ThreadCounts{Working: m[ThreadWorking], Waiting: m[ThreadWaiting], Failed: m[ThreadFailed], Ready: m[ThreadReady], Idle: m[ThreadIdle], Resolved: m[ThreadResolved]}
}

// ProjectThreadCounts is ThreadCounts for one project.
func (s *Store) ProjectThreadCounts(projectID string) (ThreadCounts, error) {
	var rows []struct {
		Status string
		N      int
	}
	if err := s.db.Model(&Thread{}).Select("status, COUNT(*) AS n").Where("project_id = ? AND agent <> ? AND archived_at IS NULL", projectID, AgentLLM).Group("status").Scan(&rows).Error; err != nil {
		return ThreadCounts{}, err
	}
	m := map[string]int{}
	for _, r := range rows {
		m[r.Status] = r.N
	}
	return CountsOf(m), nil
}

// ThreadCounts maps project ID → thread status → count. A main thread is the
// project's conversation, not one of its threads, and is not counted.
func (s *Store) ThreadCounts() (map[string]map[string]int, error) {
	var rows []struct {
		ProjectID string
		Status    string
		N         int
	}
	if err := s.db.Model(&Thread{}).Select("project_id, status, COUNT(*) AS n").Where("agent <> ? AND archived_at IS NULL", AgentLLM).Group("project_id, status").Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := map[string]map[string]int{}
	for _, r := range rows {
		if out[r.ProjectID] == nil {
			out[r.ProjectID] = map[string]int{}
		}
		out[r.ProjectID][r.Status] = r.N
	}
	return out, nil
}

// ---- Folders ----

// FolderGroups returns the folder projects at path, matching spellings of the
// same folder (trailing slash, symlink, case on case-insensitive systems). A
// folder can have several groups, each its own project with its own sessions,
// settings and chats (.design/workdir-groups.md); deleted ones are left out.
// They come in path-lookup order: live groups before archived ones, then the
// oldest first, so the first is the one a path alone means (FindFolder).
func (s *Store) FolderGroups(path string) ([]Project, error) {
	return s.folderGroups(CanonicalPath(path))
}

// Stored paths are canonical. Never resolve symlinks on unrelated mounts
// while holding the write transaction.
func (s *Store) folderGroups(path string) ([]Project, error) {
	key := FoldPath(path)
	var folders []Project
	err := s.db.Where("type = ? AND deleted_at IS NULL", ProjectFolder).
		Order("archived_at IS NOT NULL, created_at, rowid").Find(&folders).Error
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(folders, func(f Project) bool { return FoldPath(f.Path) != key }), nil
}

// FindFolder returns the group a path alone names: the oldest live group of
// the folder, else (all archived) the oldest archived one. A caller that knows
// the group (a binding's target, a URL's id) reads it by id instead.
func (s *Store) FindFolder(path string) (*Project, error) {
	groups, err := s.FolderGroups(path)
	if err != nil {
		return nil, err
	}
	if len(groups) == 0 {
		return nil, ErrNotFound
	}
	return &groups[0], nil
}

// OpenFolder returns the folder project for path (FindFolder's group),
// creating it when there is none. An archived folder is brought back: asking
// for it is using it.
func (s *Store) OpenFolder(path, name string) (*Project, error) {
	return s.openFolder(path, name, false)
}

// NewFolderGroup adds a group for path even when the folder has one already,
// so the same directory can be managed apart (its own sessions, settings and
// chats). An empty name is the folder's name, or "<folder> (N)" once that is
// taken.
func (s *Store) NewFolderGroup(path, name string) (*Project, error) {
	return s.openFolder(path, name, true)
}

// With no unique path constraint, serialize lookup, naming and insertion
// in the same immediate transaction, including across database connections.
func (s *Store) openFolder(path, name string, newGroup bool) (*Project, error) {
	path = CanonicalPath(path)
	var p *Project
	err := s.db.Transaction(func(tx *gorm.DB) error {
		store := &Store{db: tx}
		groups, err := store.folderGroups(path)
		if err != nil {
			return err
		}
		if !newGroup && len(groups) > 0 {
			p = &groups[0]
			if p.ArchivedAt != nil {
				p.ArchivedAt = nil
				return store.SaveProject(p)
			}
			return nil
		}
		if name = strings.TrimSpace(name); name == "" {
			name = suggestGroupName(FolderName(path), groups)
		}
		p = &Project{Type: ProjectFolder, Path: path, Name: name}
		return store.CreateProject(p)
	})
	if err != nil {
		return nil, err
	}
	return p, nil
}

func suggestGroupName(base string, groups []Project) string {
	taken := map[string]bool{}
	for _, g := range groups {
		if g.ArchivedAt == nil {
			taken[strings.ToLower(g.Name)] = true
		}
	}
	if !taken[strings.ToLower(base)] {
		return base
	}
	for n := 2; ; n++ {
		name := fmt.Sprintf("%s (%d)", base, n)
		if !taken[strings.ToLower(name)] {
			return name
		}
	}
}

// ---- Threads ----

// GetMainThread loads a project's main thread.
func (s *Store) GetMainThread(projectID string) (*Thread, error) {
	var t Thread
	if err := s.db.Where("project_id = ? AND agent = ?", projectID, AgentLLM).First(&t).Error; err != nil {
		return nil, notFound(err)
	}
	return &t, nil
}

// CreateThread inserts a thread. A thread that is not a main thread gets the
// next number from its project's watermark, which only ever moves up: a
// deleted thread's number (even the highest) is retired for good, so #N always
// names the same thread. The increment and the insert share one transaction, so
// concurrent creates cannot take the same number and a failed insert gives its
// number back rather than leaving a hole.
func (s *Store) CreateThread(t *Thread) error {
	t.ID = newID()
	if t.Agent == "" {
		t.Agent = AgentClaudeCode
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		if t.Agent != AgentLLM && t.Seq == 0 {
			// A raw UPDATE, not a struct save: ThreadSeqWatermark is read-only to
			// GORM so a stale project copy can never lower it (see models.go).
			// UPDATE ... = x + 1 reads and writes the row under the transaction's
			// write lock, so two creators cannot both see the same value.
			res := tx.Exec("UPDATE projects SET thread_seq_watermark = COALESCE(thread_seq_watermark, 0) + 1 WHERE id = ?", t.ProjectID)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return ErrNotFound
			}
			var wm int
			if err := tx.Model(&Project{}).Where("id = ?", t.ProjectID).Pluck("thread_seq_watermark", &wm).Error; err != nil {
				return err
			}
			t.Seq = wm
		}
		return tx.Create(t).Error
	})
}

// GetThread loads a thread.
func (s *Store) GetThread(id string) (*Thread, error) {
	var t Thread
	if err := s.db.First(&t, "id = ?", id).Error; err != nil {
		return nil, notFound(err)
	}
	return &t, nil
}

// SaveThread cannot restore stale links, grants or worker launch choices.
func (s *Store) SaveThread(t *Thread) error {
	return s.db.Omit("Links", "Grants", "ProfileOverride", "ModelOverride").Save(t).Error
}

// SaveThreadUsage writes only what a turn's usage changed. A caller holding an
// older copy of the thread cannot clobber its other columns with it.
func (s *Store) SaveThreadUsage(t *Thread) error {
	return s.db.Model(&Thread{}).Where("id = ?", t.ID).UpdateColumns(map[string]any{
		"input_tokens": t.InputTokens, "output_tokens": t.OutputTokens,
		"cache_read_tokens": t.CacheReadTokens, "cache_write_tokens": t.CacheWriteTokens,
		"context_tokens": t.ContextTokens, "context_window": t.ContextWindow,
		"last_turn_ms": t.LastTurnMS, "last_turn_at": t.LastTurnAt, "reported_model": t.ReportedModel,
	}).Error
}

// SetThreadStatus writes only a thread's status and wait reason, so it
// cannot undo a concurrent write of its other columns (the coordinator's
// session, turns and usage are written by their own calls).
func (s *Store) SetThreadStatus(id, status, waitReason string) error {
	return s.db.Model(&Thread{}).Where("id = ?", id).UpdateColumns(map[string]any{"status": status, "wait_reason": waitReason}).Error
}

// SetThreadTitle renames a thread without bumping its UpdatedAt: a metadata
// edit keeps the thread's place in "recently updated".
func (s *Store) SetThreadTitle(id, title string) error {
	return s.db.Model(&Thread{}).Where("id = ?", id).UpdateColumn("title", title).Error
}

// SetThreadPinned pins a thread (at non-nil) or unpins it (nil), writing the
// read-only PinnedAt column alone: neither UpdatedAt nor any other column
// moves, so a pin never reorders "recently updated" and a save holding an
// older copy of the row cannot undo it.
func (s *Store) SetThreadPinned(id string, at *time.Time) error {
	res := s.db.Exec("UPDATE threads SET pinned_at = ? WHERE id = ?", at, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// ListThreads returns a project's threads, most recently updated first. The
// main thread is the project's conversation and is not listed.
func (s *Store) ListThreads(projectID string) ([]Thread, error) {
	var out []Thread
	err := s.db.Where("project_id = ? AND agent <> ?", projectID, AgentLLM).Order("updated_at DESC").Find(&out).Error
	return out, err
}

// MainThreadBySession returns the main thread whose coordinator session is
// sessionID, or ErrNotFound.
func (s *Store) MainThreadBySession(sessionID string) (*Thread, error) {
	var t Thread
	if sessionID == "" {
		return nil, ErrNotFound
	}
	err := s.db.Where("session_id = ? AND agent = ?", sessionID, AgentLLM).First(&t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &t, err
}

// ThreadsOfSession returns the Claude Code threads, in any project and
// archived or not, that are sessionID or a copy of it (ImportedFrom), newest
// first.
func (s *Store) ThreadsOfSession(sessionID string) ([]Thread, error) {
	out := []Thread{}
	if sessionID == "" {
		return out, nil
	}
	err := s.db.Where("agent = ? AND (session_id = ? OR imported_from = ?)", AgentClaudeCode, sessionID, sessionID).Order("created_at DESC").Find(&out).Error
	return out, err
}

// ListThreadsByStatus returns threads in any of the given statuses across
// all projects.
func (s *Store) ListThreadsByStatus(statuses ...string) ([]Thread, error) {
	var out []Thread
	err := s.db.Where("status IN ? AND agent <> ? AND archived_at IS NULL", statuses, AgentLLM).Find(&out).Error
	return out, err
}

// ListMainThreadsByStatus returns the projects' main threads (their
// coordinators) in one of statuses.
func (s *Store) ListMainThreadsByStatus(statuses ...string) ([]Thread, error) {
	var out []Thread
	err := s.db.Where("status IN ? AND agent = ?", statuses, AgentLLM).Find(&out).Error
	return out, err
}

// ListThreadsNeeding returns the threads in one of statuses across every
// project and folder that is not archived (archived threads left out, main
// threads too), most recently updated first: what waits on the user, read in
// one go instead of every project's whole list.
func (s *Store) ListThreadsNeeding(statuses ...string) ([]Thread, error) {
	var out []Thread
	err := s.db.Where("status IN ? AND agent <> ? AND archived_at IS NULL AND project_id IN (?)", statuses, AgentLLM,
		s.db.Model(&Project{}).Select("id").Where("archived_at IS NULL")).Order("updated_at DESC").Find(&out).Error
	return out, err
}

// OtherThreadOnBranch returns a thread other than exceptID that was started on
// branch in the repository at repoPath (archived ones too: the branch stays
// theirs until the thread is deleted), or ErrNotFound.
func (s *Store) OtherThreadOnBranch(repoPath, branch, exceptID string) (*Thread, error) {
	var t Thread
	err := s.db.Where("branch = ? AND repo_path = ? AND id <> ? AND agent <> ?", branch, repoPath, exceptID, AgentLLM).First(&t).Error
	if err != nil {
		return nil, notFound(err)
	}
	return &t, nil
}

// Lineage returns a thread and its ancestors, the thread first.
func (s *Store) Lineage(id string) ([]Thread, error) {
	var out []Thread
	for i := 0; id != "" && i < 16; i++ {
		t, err := s.GetThread(id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				break
			}
			return nil, err
		}
		out = append(out, *t)
		id = t.ParentID
	}
	return out, nil
}

// ---- Thread events ----

// AddThreadEvent appends to a thread's transcript.
func (s *Store) AddThreadEvent(e *ThreadEvent) error {
	e.ID = newID()
	return s.AddThreadEventAs(e)
}

// NewEventID is an id for an event whose text must name it before it is saved
// (AddThreadEventAs).
func (s *Store) NewEventID() string { return newID() }

// AddThreadEventAs is AddThreadEvent for an event that already has its id
// from NewEventID.
func (s *Store) AddThreadEventAs(e *ThreadEvent) error {
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now()
	}
	e.UpdatedAt = time.Now().UTC()
	return s.db.Create(e).Error
}

// UpdateThreadEvent rewrites an event's kind, content and payload (e.g. an
// approval once answered).
func (s *Store) UpdateThreadEvent(e *ThreadEvent) error {
	e.UpdatedAt = time.Now().UTC()
	return s.db.Model(&ThreadEvent{}).Where("id = ?", e.ID).
		UpdateColumns(map[string]any{"kind": e.Kind, "content": e.Content, "payload": e.Payload, "updated_at": e.UpdatedAt}).Error
}

// MoveThreadEventToNow moves event id to the end of its transcript, as if it
// were written now, and returns it as stored: a user message shown where it
// was sent is moved to where the agent actually took it up.
func (s *Store) MoveThreadEventToNow(id string) (*ThreadEvent, error) {
	now := time.Now()
	if err := s.db.Model(&ThreadEvent{}).Where("id = ?", id).
		UpdateColumns(map[string]any{"created_at": now, "updated_at": now.UTC()}).Error; err != nil {
		return nil, err
	}
	return s.GetThreadEvent(id)
}

// StopRunningCompactions settles the compaction cards still running, which
// only a turn of a process that is gone could have ended (the app stopped
// mid-compaction, or an older build left them open): they read stopped.
func (s *Store) StopRunningCompactions() error {
	return s.db.Model(&ThreadEvent{}).
		Where("kind = ? AND content = ? AND json_extract(payload, '$.state') = ?", EvCommand, "compact", "running").
		UpdateColumns(map[string]any{"payload": gorm.Expr("json_set(payload, '$.state', ?)", "stopped"), "updated_at": time.Now().UTC()}).Error
}

// EventPage asks for part of a thread's transcript.
type EventPage struct {
	// Parent picks the line to page through: empty is the thread's own
	// conversation, an Agent call's request id is that subagent's steps.
	// A subagent can run hundreds of steps; they are read when it is opened.
	Parent string
	// Limit keeps the latest Limit events (of those before Before); 0 is
	// all. On the conversation, every older usage event comes along.
	Limit int
	// Before, an event id, keeps the events older than it.
	Before string
	// Call, a tool call's request id, picks that call's own events (the
	// call, its result, its task events), all of them, whether on the
	// conversation or among a subagent's steps; nothing else applies. A
	// subagent opened on its own reads them when its call is not on a loaded
	// page, and an opened call that was read clipped reads itself whole.
	Call string
	// From, an event id, keeps the events from it on (up to Before);
	// Limit does not apply. It extends a loaded page back to an event at
	// once, so the window stays contiguous.
	From string
	// Since keeps the events written (added or changed) at or after it, all
	// of them and of every line; Parent, Limit, Before and From do not apply.
	Since time.Time
	// Tools, tool names, picks the conversation's calls of those tools and
	// their results, all of them; nothing else applies. The progress panel
	// reads the checklist calls of a transcript it has only a page of.
	Tools []string
}

// RecentThreadEventsOfKinds returns the latest limit events of the thread's
// own conversation (no subagent steps) of the given kinds, oldest first. It
// reaches back past the many tool events a long thread piles up between two
// of the user's messages.
func (s *Store) RecentThreadEventsOfKinds(threadID string, kinds []string, limit int) ([]ThreadEvent, error) {
	var out []ThreadEvent
	err := s.db.Where("thread_id = ? AND parent = '' AND kind IN ?", threadID, kinds).
		Order("created_at DESC, rowid DESC").Limit(limit).Find(&out).Error
	slices.Reverse(out)
	return out, err
}

// Side exchanges live on the source host but are never transcript entries.
func transcriptEvents(tx *gorm.DB) *gorm.DB {
	return tx.Where("kind NOT IN ?", []string{EvBtwUser, EvBtwAssistant})
}

// PageThreadEvents returns part of a thread's transcript in order, and
// whether older events were left out.
func (s *Store) PageThreadEvents(threadID string, p EventPage) ([]ThreadEvent, bool, error) {
	var out []ThreadEvent
	if len(p.Tools) > 0 {
		calls := s.db.Model(&ThreadEvent{}).Select("request_id").Where("thread_id = ? AND parent = '' AND kind = ? AND content IN ?", threadID, EvToolUse, p.Tools)
		err := s.db.Where("thread_id = ? AND parent = '' AND ((kind = ? AND content IN ?) OR (kind = ? AND request_id IN (?)))", threadID, EvToolUse, p.Tools, EvToolResult, calls).
			Order("created_at ASC, rowid ASC").Find(&out).Error
		return out, false, err
	}
	if !p.Since.IsZero() {
		err := transcriptEvents(s.db).Where("thread_id = ? AND updated_at >= ?", threadID, p.Since.UTC()).Order("created_at ASC, rowid ASC").Find(&out).Error
		return out, false, err
	}
	type position struct {
		CreatedAt time.Time
		Rowid     int64
	}
	at := func(id string) (position, error) {
		var pos position
		if err := s.db.Raw("SELECT created_at, rowid FROM thread_events WHERE id = ? AND thread_id = ? AND kind NOT IN (?, ?)", id, threadID, EvBtwUser, EvBtwAssistant).Scan(&pos).Error; err != nil {
			return pos, err
		}
		if pos.Rowid == 0 {
			return pos, ErrNotFound
		}
		return pos, nil
	}
	if p.Call != "" {
		err := transcriptEvents(s.db).Where("thread_id = ? AND request_id = ?", threadID, p.Call).Order("created_at ASC, rowid ASC").Find(&out).Error
		return out, false, err
	}
	q := transcriptEvents(s.db).Where("thread_id = ? AND parent = ?", threadID, p.Parent)
	if p.Before != "" {
		pos, err := at(p.Before)
		if err != nil {
			return nil, false, err
		}
		q = q.Where("created_at < ? OR (created_at = ? AND rowid < ?)", pos.CreatedAt, pos.CreatedAt, pos.Rowid)
	}
	var more bool
	switch {
	case p.From != "":
		pos, err := at(p.From)
		if err != nil {
			return nil, false, err
		}
		if err := q.Where("created_at > ? OR (created_at = ? AND rowid >= ?)", pos.CreatedAt, pos.CreatedAt, pos.Rowid).Order("created_at ASC, rowid ASC").Find(&out).Error; err != nil {
			return nil, false, err
		}
		var older int64
		if err := transcriptEvents(s.db).Model(&ThreadEvent{}).Where("thread_id = ? AND parent = ? AND (created_at < ? OR (created_at = ? AND rowid < ?))",
			threadID, p.Parent, pos.CreatedAt, pos.CreatedAt, pos.Rowid).Limit(1).Count(&older).Error; err != nil {
			return nil, false, err
		}
		more = older > 0
	case p.Limit <= 0:
		err := q.Order("created_at ASC, rowid ASC").Find(&out).Error
		return out, false, err
	default:
		if err := q.Order("created_at DESC, rowid DESC").Limit(p.Limit + 1).Find(&out).Error; err != nil {
			return nil, false, err
		}
		more = len(out) > p.Limit
		if more {
			out = out[:p.Limit]
		}
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	if more && p.Parent == "" && len(out) > 0 {
		// The usage events before the page come too (one small event per
		// turn): the status line totals every turn, not the ones on the page.
		var usage []ThreadEvent
		first := out[0]
		if err := s.db.Where("thread_id = ? AND kind = ? AND (created_at < ? OR (created_at = ? AND rowid < (SELECT rowid FROM thread_events WHERE id = ?)))",
			threadID, EvUsage, first.CreatedAt, first.CreatedAt, first.ID).Order("created_at ASC, rowid ASC").Find(&usage).Error; err != nil {
			return nil, false, err
		}
		out = append(usage, out...)
	}
	return out, more, nil
}

// FindThreadEvent loads the event of a thread whose id starts with prefix; an
// ambiguous or unknown prefix is not found.
func (s *Store) FindThreadEvent(threadID, prefix string) (*ThreadEvent, error) {
	if prefix == "" || strings.ContainsAny(prefix, "%_") {
		return nil, ErrNotFound
	}
	var out []ThreadEvent
	if err := transcriptEvents(s.db).Where("thread_id = ? AND id LIKE ?", threadID, prefix+"%").Limit(2).Find(&out).Error; err != nil {
		return nil, err
	}
	if len(out) != 1 {
		return nil, ErrNotFound
	}
	return &out[0], nil
}

// GetThreadEvent loads one event.
func (s *Store) GetThreadEvent(id string) (*ThreadEvent, error) {
	var e ThreadEvent
	if err := transcriptEvents(s.db).First(&e, "id = ?", id).Error; err != nil {
		return nil, notFound(err)
	}
	return &e, nil
}

// ListThreadEvents returns a thread's transcript in order.
func (s *Store) ListThreadEvents(threadID string) ([]ThreadEvent, error) {
	return s.ListRecentThreadEvents(threadID, 0)
}

// LastUserEvent returns the thread's most recent user message, if there is
// one. It reads one row rather than the whole transcript.
func (s *Store) LastUserEvent(threadID string) (ThreadEvent, bool, error) {
	var e ThreadEvent
	err := s.db.Where("thread_id = ? AND kind = ?", threadID, EvUser).
		Order("created_at DESC, rowid DESC").First(&e).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ThreadEvent{}, false, nil
	}
	if err != nil {
		return ThreadEvent{}, false, err
	}
	return e, true, nil
}

// ListRequestEvents reads a thread's approvals and questions, including subagents'.
func (s *Store) ListRequestEvents(threadID string) ([]ThreadEvent, error) {
	var out []ThreadEvent
	err := s.db.Where("thread_id = ? AND kind IN ?", threadID, []string{EvApproval, EvAsk}).Find(&out).Error
	return out, err
}

// ListDecisionEvents reads a thread's decision cards, newest last. Re-arming
// auto answers needs only these rows; the full transcript's tool output and
// usage entries are not read.
func (s *Store) ListDecisionEvents(threadID string) ([]ThreadEvent, error) {
	out := []ThreadEvent{}
	err := s.db.Where("thread_id = ? AND kind = ?", threadID, EvDecision).Order("created_at ASC, rowid ASC").Find(&out).Error
	return out, err
}

// ListPublishedFileEvents returns the files a thread published itself, or
// with projectID every thread of that project's, newest first, at most limit
// (all when limit <= 0). A main thread's copies of its threads' files
// (source thread) are left out: each file is listed once, by its sender.
func (s *Store) ListPublishedFileEvents(projectID, threadID string, limit int) ([]ThreadEvent, error) {
	out := []ThreadEvent{}
	q := s.db.Where("kind = ? AND (source IS NULL OR source <> ?)", EvFile, SourceThread)
	if threadID != "" {
		q = q.Where("thread_id = ?", threadID)
	} else {
		q = q.Where("thread_id IN (?)", s.db.Model(&Thread{}).Select("id").Where("project_id = ?", projectID))
	}
	q = q.Order("created_at DESC, rowid DESC")
	if limit > 0 {
		q = q.Limit(limit)
	}
	return out, q.Find(&out).Error
}

// ListRecentThreadEvents returns the latest limit events of a thread in
// chronological order (all when limit <= 0).
func (s *Store) ListRecentThreadEvents(threadID string, limit int) ([]ThreadEvent, error) {
	var out []ThreadEvent
	if limit <= 0 {
		err := transcriptEvents(s.db).Where("thread_id = ?", threadID).Order("created_at ASC, rowid ASC").Find(&out).Error
		return out, err
	}
	if err := transcriptEvents(s.db).Where("thread_id = ?", threadID).Order("created_at DESC, rowid DESC").Limit(limit).Find(&out).Error; err != nil {
		return nil, err
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// ProjectUsage sums thread token usage by model for a project.
func (s *Store) ProjectUsage(projectID string) ([]ModelUsage, error) {
	var out []ModelUsage
	err := s.db.Model(&Thread{}).
		Select("model, COUNT(*) AS threads, COALESCE(SUM(input_tokens),0) AS input_tokens, COALESCE(SUM(output_tokens),0) AS output_tokens").
		Where("project_id = ? AND agent <> ?", projectID, AgentLLM).Group("model").Scan(&out).Error
	return out, err
}

// ModelUsage is token use aggregated per model.
type ModelUsage struct {
	Model        string `json:"model"`
	Threads      int    `json:"threads"`
	InputTokens  int64  `json:"input_tokens"`
	OutputTokens int64  `json:"output_tokens"`
}

// CreateImportedThread creates a thread and its transcript atomically.
func (s *Store) CreateImportedThread(t *Thread, events []ThreadEvent) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		store := &Store{db: tx}
		if err := store.CreateThread(t); err != nil {
			return err
		}
		for i := range events {
			events[i].ThreadID = t.ID
			if err := store.AddThreadEvent(&events[i]); err != nil {
				return err
			}
		}
		return nil
	})
}
