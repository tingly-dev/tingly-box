package db

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"gorm.io/gorm"
)

// This file is the one-shot move to the unified Thread model described in
// .design/projects-sessions.md ("迁移"). It runs inside a single transaction
// and verifies its own result before committing; any mismatch rolls back and
// Open fails, leaving the old database exactly as it was.

// migrationMarker is the settings key set once the move has been committed.
const migrationMarker = "migrations.unified_threads"

// pinnedSettingsMarker is the settings key set once every existing thread
// carries its own profile, model, effort and permission mode.
const pinnedSettingsMarker = "migrations.thread_settings_pinned"

// CanonicalPath is a folder path in the one spelling Projects stores: cleaned
// (no trailing slash, no "." or ".."), with symlinks resolved when the path
// exists.
func CanonicalPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return p
}

// PathKey is what two spellings of one folder have in common: the canonical
// path, folded to lower case on file systems that ignore case.
func PathKey(p string) string {
	return FoldPath(CanonicalPath(p))
}

// FoldPath is PathKey for a path already canonical (a stored directory, a
// resolved Git root): it does not touch the file system, so a slow or
// unmounted path costs nothing.
func FoldPath(p string) string {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		p = strings.ToLower(p)
	}
	return p
}

// FolderName is the name a folder project gets: the folder's own name.
func FolderName(path string) string {
	if path == "" {
		return "(unknown folder)"
	}
	if b := filepath.Base(path); b != "." && b != string(filepath.Separator) {
		return b
	}
	return path
}

// legacy rows of tables the new model no longer has. They stay in the file for
// one version, read-only.
type legacyMessage struct {
	ID             string
	ProjectID      string
	Role           string
	Kind           string
	Content        string
	Payload        string
	Source         string
	SourcePlatform string
	SourceChatID   string
	CreatedAt      time.Time
}

// threadSnapshot is a thread as it was before the move. Owned is false when
// its project_id pointed at a project that did not exist.
type threadSnapshot struct {
	ID, ProjectID, SessionID string
	Owned                    bool
}

type legacyWorkdir struct {
	Path       string
	CreatedAt  time.Time
	LastUsedAt time.Time
}

type legacyBinding struct {
	ID            string
	Platform      string
	ChatID        string
	ChatTitle     string
	TargetKind    string
	ProjectID     string
	FocusThreadID string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// migrate brings the schema and data to the current model. It is idempotent.
func migrate(g *gorm.DB, o openOptions) (err error) {
	tx := g.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	defer func() {
		if err != nil {
			tx.Rollback()
		}
	}()
	m := tx.Migrator()

	done := false
	if m.HasTable("settings") {
		var n int64
		tx.Raw("SELECT COUNT(*) FROM settings WHERE key = ?", migrationMarker).Scan(&n)
		done = n > 0
	}

	// 1. Schema. Old bindings are read first and their table dropped: it is
	// rebuilt with thread_id below, and its columns cannot be reshaped in place.
	var oldBindings []legacyBinding
	if !done && m.HasTable("channel_bindings") && m.HasColumn("channel_bindings", "target_kind") {
		if err = tx.Raw(`SELECT id, platform, chat_id, COALESCE(chat_title,'') chat_title, COALESCE(target_kind,'') target_kind,
			COALESCE(project_id,'') project_id, COALESCE(focus_thread_id,'') focus_thread_id, created_at, updated_at FROM channel_bindings`).Scan(&oldBindings).Error; err != nil {
			return fmt.Errorf("read channel bindings: %w", err)
		}
		if err = tx.Exec("DROP TABLE channel_bindings").Error; err != nil {
			return err
		}
	}
	if m.HasTable("threads") && m.HasColumn("threads", "worktree") && !m.HasColumn("threads", "cwd") {
		if err = tx.Exec("ALTER TABLE threads RENAME COLUMN worktree TO cwd").Error; err != nil {
			return fmt.Errorf("rename threads.worktree: %w", err)
		}
	}
	if err = tx.AutoMigrate(&Project{}, &Thread{}, &ThreadEvent{}, &Conversation{}, &Message{}, &Setting{}, &ChannelBinding{}, &WorkerInput{}, &CoordinatorSettingsDelivery{}, &Schedule{}); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if m.HasTable("message_bookmarks") {
		if err = migrateBookmarks(tx); err != nil {
			return fmt.Errorf("migrate bookmarks: %w", err)
		}
	}
	// Columns added to old rows are NULL, not "".
	for _, q := range []string{
		"UPDATE projects SET type = 'project' WHERE type IS NULL OR type = ''",
		"UPDATE projects SET path = '' WHERE path IS NULL",
		"UPDATE projects SET main_thread_id = '' WHERE main_thread_id IS NULL",
		// A project from before coordinator auto-answer keeps it off: the empty
		// setting is off, and nothing turns it on by itself.
		"UPDATE projects SET coordinator_auto_answer = '' WHERE coordinator_auto_answer IS NULL",
		// Decision card expiry is off for a project from before the setting.
		"UPDATE projects SET decision_expiry_hours = 0 WHERE decision_expiry_hours IS NULL",
		// Auto-start is off, and new threads keep their kind's auto-answer
		// default, for a project from before the automation settings.
		"UPDATE projects SET auto_start_requests = false WHERE auto_start_requests IS NULL",
		"UPDATE projects SET auto_reopen = false WHERE auto_reopen IS NULL",
		// Next-prompt suggestions are off for a project from before the switch.
		"UPDATE projects SET prompt_suggestions = false WHERE prompt_suggestions IS NULL",
		"UPDATE projects SET thread_auto_answer = '' WHERE thread_auto_answer IS NULL",
		fmt.Sprintf("UPDATE projects SET max_running_threads = %d WHERE type = 'project' AND (max_running_threads IS NULL OR max_running_threads < 1)", DefaultMaxRunningThreads),
		"UPDATE threads SET parent_id = '' WHERE parent_id IS NULL",
		// A project from before the GitHub settings keeps what it had: the tools
		// that publish ran without a card unless it asked for one.
		`UPDATE projects SET github_auto = '["publish"]' WHERE github_auto IS NULL AND COALESCE(thread_git_hub_access, '') <> 'ask'`,
		"UPDATE projects SET github_auto = '[]' WHERE github_auto IS NULL",
		// A project from before the setting does not wake its coordinator about
		// conflicts: they show on the thread's card.
		"UPDATE projects SET notify_pr_conflicts = false WHERE notify_pr_conflicts IS NULL",
		// A project from before the wide config has none: every config setting
		// reads its default (notifications all on, as they were).
		"UPDATE projects SET config_json = '' WHERE config_json IS NULL",
		"UPDATE threads SET reported_model = '' WHERE reported_model IS NULL",
		"UPDATE threads SET effort_override = '' WHERE effort_override IS NULL",
		"UPDATE threads SET agent = '' WHERE agent IS NULL",
		"UPDATE threads SET seq = 0 WHERE seq IS NULL",
		"UPDATE threads SET cwd = '' WHERE cwd IS NULL",
		"UPDATE threads SET cache_read_tokens = 0 WHERE cache_read_tokens IS NULL",
		"UPDATE threads SET cache_write_tokens = 0 WHERE cache_write_tokens IS NULL",
		"UPDATE threads SET context_tokens = 0 WHERE context_tokens IS NULL",
		"UPDATE threads SET context_window = 0 WHERE context_window IS NULL",
		"UPDATE threads SET last_turn_ms = 0 WHERE last_turn_ms IS NULL",
		"UPDATE threads SET model_override = '' WHERE model_override IS NULL",
		"UPDATE thread_events SET source = '' WHERE source IS NULL",
		"UPDATE thread_events SET source_ref = '' WHERE source_ref IS NULL",
		"UPDATE thread_events SET source_platform = '' WHERE source_platform IS NULL",
		"UPDATE thread_events SET source_chat_id = '' WHERE source_chat_id IS NULL",
		"UPDATE thread_events SET source_role = '' WHERE source_role IS NULL",
		"UPDATE thread_events SET source_group = false WHERE source_group IS NULL",
		"UPDATE thread_events SET source_actor = '' WHERE source_actor IS NULL",
		"UPDATE thread_events SET parent = '' WHERE parent IS NULL",
		"UPDATE schedules SET version = 1 WHERE version IS NULL OR version < 1",
		"UPDATE schedules SET created_by = '' WHERE created_by IS NULL",
		"UPDATE schedules SET updated_by = '' WHERE updated_by IS NULL",
		"UPDATE channel_bindings SET new_thread = false WHERE new_thread IS NULL",
		`UPDATE channel_bindings SET target_project_id = COALESCE(CASE WHEN COALESCE(folder, '') <> '' THEN
			(SELECT id FROM projects WHERE type = 'folder' AND path = channel_bindings.folder AND archived_at IS NULL ORDER BY created_at, rowid LIMIT 1)
			ELSE (SELECT project_id FROM threads WHERE id = channel_bindings.thread_id) END, '') WHERE target_project_id IS NULL`,
		"UPDATE channel_bindings SET target_thread_id = '' WHERE target_thread_id IS NULL",
		// A folder can have several groups (.design/workdir-groups.md): the
		// path names the directory, not the group, so it is no longer unique.
		// Existing folders keep their one group, and path look-ups their result.
		"DROP INDEX IF EXISTS idx_projects_path",
		"CREATE INDEX IF NOT EXISTS idx_thread_events_starred ON thread_events(starred_at DESC, id DESC) WHERE starred_at IS NOT NULL",
		"CREATE INDEX IF NOT EXISTS idx_projects_folder_path ON projects(path) WHERE path <> ''",
		// Inputs from before they were keyed by thread were all the
		// coordinator's: the project's main thread.
		`UPDATE coordinator_inputs SET thread_id = COALESCE((SELECT main_thread_id FROM projects WHERE projects.id = coordinator_inputs.project_id), '')
			WHERE thread_id IS NULL OR thread_id = ''`,
	} {
		if err = tx.Exec(q).Error; err != nil {
			return err
		}
	}
	// A project that had coordinator auto-answer on before its enable time
	// was kept counts from now: cards already waiting stay for the user.
	if err = tx.Model(&Project{}).
		Where("coordinator_auto_answer NOT IN ('', 'off') AND coordinator_auto_answer_since IS NULL").
		UpdateColumn("coordinator_auto_answer_since", time.Now()).Error; err != nil {
		return fmt.Errorf("backfill coordinator auto-answer time: %w", err)
	}

	if !done {
		if err = migrateData(tx, o, oldBindings); err != nil {
			return err
		}
		if err = tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_threads_project_seq ON threads(project_id, seq) WHERE seq > 0").Error; err != nil {
			return err
		}
		if err = tx.Exec("INSERT INTO settings (key, value, updated_at) VALUES (?, '1', ?)", migrationMarker, time.Now()).Error; err != nil {
			return err
		}
	}
	// The thread-number watermark never regresses. On a database from before it
	// existed, initialize it to each project's highest number; on every later
	// open, leave it alone (it is already at least that high — a thread deleted
	// since must not lower it). Existing numbers are not touched or reassigned;
	// this only sets the point future numbers count from. See
	// .design/list-order-and-numbering.md.
	if err = tx.Exec(`UPDATE projects SET thread_seq_watermark = MAX(COALESCE(thread_seq_watermark, 0),
		(SELECT COALESCE(MAX(seq), 0) FROM threads WHERE threads.project_id = projects.id))
		WHERE COALESCE(thread_seq_watermark, 0) <
		(SELECT COALESCE(MAX(seq), 0) FROM threads WHERE threads.project_id = projects.id)`).Error; err != nil {
		return fmt.Errorf("migrate thread seq watermark: %w", err)
	}
	if err = pinThreadSettings(tx); err != nil {
		return fmt.Errorf("pin thread settings: %w", err)
	}
	// Events written before updated_at existed (or moved in above) were last written when created.
	if err = tx.Exec("UPDATE thread_events SET updated_at = created_at WHERE updated_at IS NULL").Error; err != nil {
		return err
	}
	return tx.Commit().Error
}

// pinThreadSettings is the one-shot move from threads that follow their
// project's thread defaults to threads that own their settings (see Thread.
// ProfileOverride). A thread that followed gets the project's value as it is
// now: the best that can be known, since what it had when it started was never
// stored. Later changes to the defaults then stop reaching it. A thread that
// already pinned a field, such as a profile or a model chosen in its own panel,
// keeps it. An empty model or effort was indistinguishable from "follow", so it
// takes the project's value too.
func pinThreadSettings(tx *gorm.DB) error {
	var n int64
	tx.Raw("SELECT COUNT(*) FROM settings WHERE key = ?", pinnedSettingsMarker).Scan(&n)
	if n > 0 {
		return nil
	}
	workers := "agent <> '" + AgentLLM + "' AND project_id IN (SELECT id FROM projects WHERE type = '" + ProjectProject + "')"
	own := func(col string) string {
		return "COALESCE((SELECT " + col + " FROM projects WHERE projects.id = threads.project_id), '')"
	}
	for _, q := range []string{
		// The model goes before the profile: a thread with a profile of its own
		// chose its model (or the profile's default) with it.
		"UPDATE threads SET model_override = " + own("thread_model") + " WHERE " + workers + " AND profile_override IS NULL AND COALESCE(model_override, '') = ''",
		"UPDATE threads SET effort_override = " + own("thread_effort") + " WHERE " + workers + " AND COALESCE(effort_override, '') = ''",
		"UPDATE threads SET profile_override = " + own("thread_profile") + " WHERE " + workers + " AND profile_override IS NULL",
		"UPDATE threads SET permission_mode = COALESCE(NULLIF((SELECT thread_permission_mode FROM projects WHERE projects.id = threads.project_id), ''), '" + legacyThreadPermissionMode + "') WHERE agent <> '" + AgentLLM + "' AND COALESCE(permission_mode, '') = ''",
	} {
		if err := tx.Exec(q).Error; err != nil {
			return err
		}
	}
	return tx.Exec("INSERT INTO settings (key, value, updated_at) VALUES (?, '1', ?)", pinnedSettingsMarker, time.Now()).Error
}

func count(tx *gorm.DB, query string, args ...any) int64 {
	var n int64
	tx.Raw(query, args...).Scan(&n)
	return n
}

// migrateData is steps 2-7 of the design.
func migrateData(tx *gorm.DB, o openOptions, oldBindings []legacyBinding) error {
	m := tx.Migrator()
	var before []threadSnapshot
	if err := tx.Raw(`SELECT id, project_id, COALESCE(session_id,'') session_id,
		project_id IN (SELECT id FROM projects) AS owned FROM threads`).Scan(&before).Error; err != nil {
		return err
	}
	threadsBefore, eventsBefore := int64(len(before)), count(tx, "SELECT COUNT(*) FROM thread_events")
	bindingsBefore := count(tx, "SELECT COUNT(*) FROM channel_bindings")

	// 2. Folder projects, from workdirs and from threads without a project.
	if err := migrateFolders(tx); err != nil {
		return fmt.Errorf("folders: %w", err)
	}

	// A thread whose project is gone would fail verification forever, so it is
	// adopted by a recovered folder project instead.
	if err := recoverOrphanThreads(tx, o); err != nil {
		return fmt.Errorf("recover threads of missing projects: %w", err)
	}

	// 3. A main thread for every project; its other threads become children.
	if err := tx.Exec("UPDATE threads SET agent = ? WHERE agent = ''", AgentClaudeCode).Error; err != nil {
		return err
	}
	var needMain []Project
	if err := tx.Where("type = ? AND main_thread_id = ''", ProjectProject).Order("created_at, id").Find(&needMain).Error; err != nil {
		return err
	}
	for _, p := range needMain {
		main := Thread{
			ID: uuid.NewString(), ProjectID: p.ID, Title: p.Name, Status: ThreadIdle, Origin: "user", Agent: AgentLLM,
			CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
		}
		if o.projectsDir != "" {
			main.Cwd = filepath.Join(o.projectsDir, p.ID)
		}
		if err := tx.Create(&main).Error; err != nil {
			return err
		}
		if err := tx.Exec("UPDATE projects SET main_thread_id = ? WHERE id = ?", main.ID, p.ID).Error; err != nil {
			return err
		}
		if err := tx.Exec("UPDATE threads SET parent_id = ? WHERE project_id = ? AND agent = ? AND parent_id = '' AND id <> ?",
			main.ID, p.ID, AgentClaudeCode, main.ID).Error; err != nil {
			return err
		}
	}

	// 4. The old conversation and event senders.
	moved, err := migrateMessages(tx)
	if err != nil {
		return fmt.Errorf("messages: %w", err)
	}
	if m.HasColumn("thread_events", "from") {
		for _, q := range []string{
			`UPDATE thread_events SET source = 'thread', source_ref = COALESCE((SELECT p.main_thread_id FROM threads t JOIN projects p ON p.id = t.project_id WHERE t.id = thread_events.thread_id), '')
				WHERE "from" = 'coordinator' AND source = ''`,
			`UPDATE thread_events SET "from" = '' WHERE "from" IS NOT NULL AND "from" <> ''`,
		} {
			if err := tx.Exec(q).Error; err != nil {
				return err
			}
		}
	}

	// 5. Per-project numbering, in creation order.
	var projectIDs []string
	if err := tx.Raw("SELECT id FROM projects").Scan(&projectIDs).Error; err != nil {
		return err
	}
	for _, id := range projectIDs {
		var ts []struct {
			ID  string
			Seq int
		}
		if err := tx.Raw("SELECT id, seq FROM threads WHERE project_id = ? AND agent <> ? ORDER BY created_at, rowid", id, AgentLLM).Scan(&ts).Error; err != nil {
			return err
		}
		next := 1
		for _, t := range ts {
			if t.Seq >= next {
				next = t.Seq + 1
			}
		}
		for _, t := range ts {
			if t.Seq == 0 {
				if err := tx.Exec("UPDATE threads SET seq = ? WHERE id = ?", next, t.ID).Error; err != nil {
					return err
				}
				next++
			}
		}
	}

	// 6. Bindings point at a thread: the focused one, else the main thread.
	dropped := 0
	for _, b := range oldBindings {
		threadID := ""
		if b.FocusThreadID != "" {
			tx.Raw("SELECT id FROM threads WHERE id = ? AND project_id = ?", b.FocusThreadID, b.ProjectID).Scan(&threadID)
		}
		if threadID == "" {
			tx.Raw("SELECT main_thread_id FROM projects WHERE id = ?", b.ProjectID).Scan(&threadID)
		}
		if threadID == "" {
			dropped++
			continue
		}
		nb := ChannelBinding{ID: b.ID, Platform: b.Platform, ChatID: b.ChatID, ChatTitle: b.ChatTitle, ThreadID: threadID, CreatedAt: b.CreatedAt, UpdatedAt: b.UpdatedAt}
		if err := tx.Create(&nb).Error; err != nil {
			return err
		}
	}
	if dropped > 0 {
		logrus.Warnf("projects: dropped %d channel binding(s) whose project no longer exists", dropped)
	}

	// 7. Verify before committing.
	return verifyMigration(tx, before, threadsBefore, eventsBefore, int64(len(needMain)), moved,
		bindingsBefore, int64(len(oldBindings)), int64(dropped))
}

func verifyMigration(tx *gorm.DB, before []threadSnapshot, threadsBefore, eventsBefore, mains, moved, bindingsBefore, bindingsOld, bindingsDropped int64) error {
	fail := func(format string, a ...any) error {
		return fmt.Errorf("projects migration verification failed, database left unchanged: "+format, a...)
	}
	if n := count(tx, "SELECT COUNT(*) FROM threads"); n != threadsBefore+mains {
		return fail("threads: %d, want %d existing + %d main", n, threadsBefore, mains)
	}
	if n := count(tx, "SELECT COUNT(*) FROM thread_events"); n != eventsBefore+moved {
		return fail("events: %d, want %d existing + %d moved", n, eventsBefore, moved)
	}
	if n := count(tx, "SELECT COUNT(*) FROM channel_bindings"); n+bindingsDropped != bindingsBefore+bindingsOld {
		return fail("bindings: %d migrated + %d dropped, want %d old", n-bindingsBefore, bindingsDropped, bindingsOld)
	}
	if n := count(tx, "SELECT COUNT(*) FROM threads WHERE project_id = '' OR project_id NOT IN (SELECT id FROM projects)"); n > 0 {
		return fail("%d thread(s) without a project", n)
	}
	if n := count(tx, `SELECT COUNT(*) FROM projects p WHERE p.type = 'project' AND NOT EXISTS
		(SELECT 1 FROM threads t WHERE t.id = p.main_thread_id AND t.project_id = p.id AND t.agent = 'llm')`); n > 0 {
		return fail("%d project(s) without a main thread", n)
	}
	if n := count(tx, `SELECT COUNT(*) FROM threads t JOIN projects p ON p.id = t.project_id
		WHERE p.type = 'project' AND t.agent <> 'llm' AND t.parent_id <> p.main_thread_id`); n > 0 {
		return fail("%d project thread(s) not under their main thread", n)
	}
	if tx.Migrator().HasTable("project_messages") {
		if n := count(tx, `SELECT COUNT(*) FROM project_messages m WHERE m.project_id IN (SELECT id FROM projects)
			AND m.id NOT IN (SELECT id FROM thread_events)`); n > 0 {
			return fail("%d conversation message(s) not moved", n)
		}
	}
	for _, b := range before {
		var after struct{ ProjectID, SessionID string }
		if err := tx.Raw("SELECT project_id, COALESCE(session_id,'') session_id FROM threads WHERE id = ?", b.ID).Scan(&after).Error; err != nil {
			return err
		}
		if after.SessionID != b.SessionID {
			return fail("session_id of thread %s changed", b.ID)
		}
		if b.Owned && after.ProjectID != b.ProjectID {
			return fail("thread %s changed project", b.ID)
		}
	}
	return nil
}

// migrateFolders makes a type=folder project for every distinct folder in
// workdirs and in the working directory of threads that had no project, and
// gives those threads their project.
func migrateFolders(tx *gorm.DB) error {
	m := tx.Migrator()
	type group struct {
		path    string
		created time.Time
		used    time.Time
	}
	groups := map[string]*group{}
	add := func(path string, created, used time.Time) {
		key := PathKey(path)
		g, ok := groups[key]
		if !ok {
			groups[key] = &group{path: CanonicalPath(path), created: created, used: used}
			return
		}
		if created.Before(g.created) {
			g.created = created
		}
		if used.After(g.used) {
			g.used = used
		}
	}
	if m.HasTable("workdirs") {
		var ws []legacyWorkdir
		if err := tx.Raw("SELECT path, created_at, last_used_at FROM workdirs").Scan(&ws).Error; err != nil {
			return err
		}
		for _, w := range ws {
			add(w.Path, w.CreatedAt, w.LastUsedAt)
		}
	}
	var orphans []struct {
		ID        string
		Cwd       string
		CreatedAt time.Time
		UpdatedAt time.Time
	}
	if err := tx.Raw("SELECT id, cwd, created_at, updated_at FROM threads WHERE project_id = ''").Scan(&orphans).Error; err != nil {
		return err
	}
	for _, t := range orphans {
		add(t.Cwd, t.CreatedAt, t.UpdatedAt)
	}

	// Folder projects that already exist (a re-run) are reused.
	var existing []Project
	if err := tx.Where("type = ?", ProjectFolder).Find(&existing).Error; err != nil {
		return err
	}
	ids := map[string]string{}
	for _, p := range existing {
		ids[PathKey(p.Path)] = p.ID
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if _, ok := ids[k]; ok {
			continue
		}
		g := groups[k]
		p := Project{
			ID: uuid.NewString(), Type: ProjectFolder, Path: g.path, Name: FolderName(g.path),
			CreatedAt: g.created, UpdatedAt: g.used,
		}
		if err := tx.Create(&p).Error; err != nil {
			return err
		}
		ids[k] = p.ID
	}
	for _, t := range orphans {
		if err := tx.Exec("UPDATE threads SET project_id = ? WHERE id = ?", ids[PathKey(t.Cwd)], t.ID).Error; err != nil {
			return err
		}
	}
	return nil
}

// migrateMessages moves the old project conversation into its main thread's
// events, keeping ids, order and timestamps, and returns how many it moved.
// Messages of a project that no longer exists have nowhere to go and are
// skipped (and not counted).
func migrateMessages(tx *gorm.DB) (int64, error) {
	if !tx.Migrator().HasTable("project_messages") {
		return 0, nil
	}
	// A database from before IM bindings has no source columns on the table.
	col := func(name string) string {
		if tx.Migrator().HasColumn("project_messages", name) {
			return "COALESCE(m." + name + ",'')"
		}
		return "''"
	}
	var msgs []legacyMessage
	err := tx.Raw(`SELECT m.id, m.project_id, m.role, m.kind, COALESCE(m.content,'') content, COALESCE(m.payload,'') payload,
		` + col("source") + ` source, ` + col("source_platform") + ` source_platform, ` + col("source_chat_id") + ` source_chat_id, m.created_at
		FROM project_messages m WHERE m.id NOT IN (SELECT id FROM thread_events) ORDER BY m.created_at, m.rowid`).Scan(&msgs).Error
	if err != nil {
		return 0, err
	}
	mains := map[string]string{}
	var moved int64
	for _, m := range msgs {
		main, ok := mains[m.ProjectID]
		if !ok {
			if err := tx.Raw("SELECT main_thread_id FROM projects WHERE id = ?", m.ProjectID).Scan(&main).Error; err != nil {
				return 0, err
			}
			mains[m.ProjectID] = main
		}
		if main == "" {
			continue
		}
		kind := m.Kind
		if kind == "text" {
			kind = EvAssistant
			if m.Role == RoleUser {
				kind = EvUser
			}
		}
		ev := ThreadEvent{
			ID: m.ID, ThreadID: main, Kind: kind, Content: m.Content, Payload: m.Payload,
			Source: m.Source, SourcePlatform: m.SourcePlatform, SourceChatID: m.SourceChatID, CreatedAt: m.CreatedAt, UpdatedAt: m.CreatedAt,
		}
		if err := tx.Create(&ev).Error; err != nil {
			return 0, err
		}
		moved++
	}
	return moved, nil
}

// recoverOrphanThreads gives the threads of a project that no longer exists a
// folder project to live in, one per missing project id: the folder they all
// ran in when they share one (reusing its folder project if there is one),
// else a synthetic, stable path. The project is named "(recovered) ...", so the
// user can see what happened and archive it.
func recoverOrphanThreads(tx *gorm.DB, o openOptions) error {
	var ts []struct {
		ID        string
		ProjectID string
		Cwd       string
		CreatedAt time.Time
		UpdatedAt time.Time
	}
	if err := tx.Raw(`SELECT id, project_id, COALESCE(cwd,'') cwd, created_at, updated_at FROM threads
		WHERE project_id <> '' AND project_id NOT IN (SELECT id FROM projects) ORDER BY created_at, rowid`).Scan(&ts).Error; err != nil {
		return err
	}
	if len(ts) == 0 {
		return nil
	}
	byGhost := map[string][]int{}
	var ghosts []string
	for i, t := range ts {
		if _, ok := byGhost[t.ProjectID]; !ok {
			ghosts = append(ghosts, t.ProjectID)
		}
		byGhost[t.ProjectID] = append(byGhost[t.ProjectID], i)
	}
	sort.Strings(ghosts)
	for _, ghost := range ghosts {
		idx := byGhost[ghost]
		shared := PathKey(ts[idx[0]].Cwd)
		for _, i := range idx {
			if PathKey(ts[i].Cwd) != shared {
				shared = ""
				break
			}
		}
		created, used := ts[idx[0]].CreatedAt, ts[idx[0]].UpdatedAt
		for _, i := range idx {
			if ts[i].CreatedAt.Before(created) {
				created = ts[i].CreatedAt
			}
			if ts[i].UpdatedAt.After(used) {
				used = ts[i].UpdatedAt
			}
		}
		var pid string
		path := CanonicalPath(ts[idx[0]].Cwd)
		if shared == "" {
			path = filepath.Join(o.projectsDir, "recovered", ghost)
		}
		var existing []Project
		if err := tx.Where("type = ?", ProjectFolder).Find(&existing).Error; err != nil {
			return err
		}
		for _, p := range existing {
			if PathKey(p.Path) == PathKey(path) {
				pid = p.ID
			}
		}
		if pid == "" {
			name := "(recovered) " + FolderName(path)
			if shared == "" {
				name = "(recovered) " + ghost
			}
			p := Project{ID: uuid.NewString(), Type: ProjectFolder, Path: path, Name: name, CreatedAt: created, UpdatedAt: used}
			if err := tx.Create(&p).Error; err != nil {
				return err
			}
			pid = p.ID
		}
		if err := tx.Exec("UPDATE threads SET project_id = ? WHERE project_id = ?", pid, ghost).Error; err != nil {
			return err
		}
		logrus.Warnf("projects: %d thread(s) belonged to project %s, which no longer exists; moved to folder project %q", len(idx), ghost, path)
	}
	return nil
}

// BackupSuffix is appended to the database path for the copy made before the
// first migration to the unified Thread model.
const BackupSuffix = ".pre-unified-threads"

// backupBeforeMigration copies an existing, not yet migrated database to
// <path>.pre-unified-threads, once. The copy is a consistent snapshot (VACUUM
// INTO, so the WAL is included). An existing backup is never overwritten.
func backupBeforeMigration(g *gorm.DB, path string) error {
	m := g.Migrator()
	if !m.HasTable("projects") && !m.HasTable("threads") {
		return nil // new or empty file: nothing to protect
	}
	if m.HasTable("settings") {
		var n int64
		if err := g.Raw("SELECT COUNT(*) FROM settings WHERE key = ?", migrationMarker).Scan(&n).Error; err == nil && n > 0 {
			return nil // already migrated
		}
	}
	dst := path + BackupSuffix
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	if err := g.Exec("VACUUM INTO ?", dst).Error; err != nil {
		os.Remove(dst)
		return fmt.Errorf("back up database before migrating: %w", err)
	}
	logrus.Infof("projects: copied the database to %s before migrating it", dst)
	return nil
}
