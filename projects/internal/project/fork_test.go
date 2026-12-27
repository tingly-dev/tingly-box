package project

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/links"
)

// forkFixture is a service over an in-memory store and a fresh layout root.
func forkFixture(t *testing.T) (*Service, *db.Store, Layout) {
	t.Helper()
	store, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })
	layout := Layout{Root: realTempDir(t)}
	svc := NewService(store, layout, Agents{}, testHost{})
	t.Cleanup(func() { svc.Stop(context.Background()) })
	return svc, store, layout
}

// TestForkCopiesAssetsButNotConversations forks a project that has settings,
// a library, memory, threads and a conversation, and checks what came along
// and what did not.
func TestForkCopiesAssetsButNotConversations(t *testing.T) {
	svc, store, layout := forkFixture(t)
	repo := newRepo(t)
	p := mkProject(t, store, &db.Project{
		Name: "Origin", Goal: "Ship v1", Instructions: "Be careful.",
		Repos:                []db.Repo{{Path: repo, BaseBranch: "main"}},
		CoordinatorModel:     "coord-x",
		ThreadModel:          "thread-x",
		ThreadPermissionMode: "auto",
		MaxRunningThreads:    7,
		DisableWorktree:      true,
		Starred:              true,
		Paused:               true,
	})
	require.NoError(t, layout.Ensure(p.ID))
	write := func(rel, content string) {
		path := filepath.Join(layout.LibraryDir(p.ID), filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	write("uploads/brief.md", "# brief")
	write("outputs/draft/report.md", "the report")
	require.NoError(t, os.MkdirAll(layout.TmpDir(p.ID, "old-thread"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(layout.TmpDir(p.ID, "old-thread"), "scratch.txt"), []byte("scratch"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(layout.LibraryDir(p.ID), ".cache", "go-mod"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(layout.LibraryDir(p.ID), ".cache", "go-mod", "cache.bin"), []byte("cache"), 0o644))
	require.NoError(t, layout.WriteMemory(p.ID, "style.md", "Keep it short."))
	require.NoError(t, layout.WriteMemory(p.ID, MemoryIndex, "# Project memory\n\n- [Style](style.md) — how to write\n"))

	// A worker thread with a transcript, and a conversation on the main thread.
	worker := &db.Thread{ProjectID: p.ID, Title: "Draft the report", Status: db.ThreadReady, Origin: "coordinator"}
	require.NoError(t, store.CreateThread(worker))
	require.NoError(t, store.AddThreadEvent(&db.ThreadEvent{ThreadID: worker.ID, Kind: db.EvAssistant, Content: "done"}))
	require.NoError(t, store.AddThreadEvent(&db.ThreadEvent{ThreadID: mainThread(t, store, p.ID), Kind: db.EvUser, Content: "please draft the report"}))

	fork, err := svc.Fork(p.ID, ForkOptions{Library: true, Memory: true})
	require.NoError(t, err)
	svc.libraryCopies.wait()
	require.Equal(t, LibraryCopyStatus{State: LibraryCopyDone, SourceProjectID: p.ID, Files: 2, FilesTotal: 2, Bytes: 17, BytesTotal: 17}, svc.LibraryCopyStatus(fork.ID))

	// Settings came along; the fork is an active, unstarred project.
	require.Equal(t, "Origin (fork)", fork.Name)
	require.NotEqual(t, p.ID, fork.ID)
	require.Equal(t, p.Goal, fork.Goal)
	require.Equal(t, p.Instructions, fork.Instructions)
	require.Equal(t, p.Repos, fork.Repos)
	require.Equal(t, p.CoordinatorModel, fork.CoordinatorModel)
	require.Equal(t, p.ThreadModel, fork.ThreadModel)
	require.Equal(t, p.ThreadPermissionMode, fork.ThreadPermissionMode)
	require.Equal(t, p.MaxRunningThreads, fork.MaxRunningThreads)
	require.Equal(t, p.DisableWorktree, fork.DisableWorktree)
	require.False(t, fork.Starred)
	require.False(t, fork.Paused)
	require.Nil(t, fork.ArchivedAt)

	// The conversation and threads did not: a fresh main thread, no events,
	// no workers, no coordinator session.
	require.NotEqual(t, p.MainThreadID, fork.MainThreadID)
	main, err := store.GetThread(fork.MainThreadID)
	require.NoError(t, err)
	require.Equal(t, db.AgentLLM, main.Agent)
	require.Empty(t, main.SessionID)
	evs, err := store.ListThreadEvents(fork.MainThreadID)
	require.NoError(t, err)
	require.Empty(t, evs)
	threads, err := store.ListThreads(fork.ID)
	require.NoError(t, err)
	require.Empty(t, threads)

	// The library came along, scratch space and caches did not.
	for rel, want := range map[string]string{
		"uploads/brief.md":        "# brief",
		"outputs/draft/report.md": "the report",
	} {
		f, _, err := layout.OpenLibraryFile(fork.ID, rel)
		require.NoError(t, err, rel)
		buf := make([]byte, 64)
		n, _ := f.Read(buf)
		require.NoError(t, f.Close())
		require.Equal(t, want, string(buf[:n]), rel)
	}
	_, err = os.Stat(layout.TmpDir(fork.ID, "old-thread"))
	require.True(t, os.IsNotExist(err), "scratch space must not be copied")
	_, err = os.Stat(filepath.Join(layout.LibraryDir(fork.ID), ".cache"))
	require.True(t, os.IsNotExist(err), "the shared cache must not be copied")

	// Memory came along, index included.
	got, err := layout.ReadMemory(fork.ID, "style.md")
	require.NoError(t, err)
	require.Equal(t, "Keep it short.", got)
	got, err = layout.ReadMemory(fork.ID, MemoryIndex)
	require.NoError(t, err)
	require.Contains(t, got, "[Style](style.md)")

	// The origin is untouched: its rows and its files are as they were.
	src, err := store.GetProject(p.ID)
	require.NoError(t, err)
	require.Equal(t, "Origin", src.Name)
	require.True(t, src.Starred)
	require.True(t, src.Paused)
	srcThreads, err := store.ListThreads(p.ID)
	require.NoError(t, err)
	require.Len(t, srcThreads, 1)
	srcConvo, err := store.ListThreadEvents(mainThread(t, store, p.ID))
	require.NoError(t, err)
	require.Len(t, srcConvo, 1)
	for _, rel := range []string{"uploads/brief.md", "outputs/draft/report.md", ".tmp/old-thread/scratch.txt", ".cache/go-mod/cache.bin"} {
		_, err := os.Stat(filepath.Join(layout.LibraryDir(p.ID), filepath.FromSlash(rel)))
		require.NoError(t, err, rel)
	}
}

// TestForkCopiesEverySetting gives every field of a project a value and checks
// the fork by projectFields: settings and content come along, grants do not.
// With TestEveryProjectFieldIsClassified it keeps a new setting from being
// silently left out of a fork.
func TestForkCopiesEverySetting(t *testing.T) {
	svc, store, layout := forkFixture(t)
	src := filledProject(t)
	repo := newRepo(t)
	src.Repos = []db.Repo{{Path: repo, BaseBranch: "main"}}
	src.PrimaryRepoPath = repo
	mkProject(t, store, src)
	require.NoError(t, layout.Ensure(src.ID))

	fork, err := svc.Fork(src.ID, ForkOptions{})
	require.NoError(t, err)
	stored, err := store.GetProject(fork.ID)
	require.NoError(t, err)
	reread, err := store.GetProject(src.ID)
	require.NoError(t, err)

	a, b := reflect.ValueOf(reread).Elem(), reflect.ValueOf(stored).Elem()
	typ := a.Type()
	for i := 0; i < typ.NumField(); i++ {
		name := typ.Field(i).Name
		switch projectFields[name] {
		case FieldSetting, FieldContent:
			require.Equal(t, a.Field(i).Interface(), b.Field(i).Interface(), "Fork did not copy %s", name)
		case FieldGrant:
			require.True(t, b.Field(i).IsZero() || b.Field(i).Len() == 0, "Fork copied the grant %s", name)
		}
	}
}

// A fork keeps the notification switches but starts without the grant to read
// the directories from the web.
func TestForkKeepsNotificationsButNotProjectFiles(t *testing.T) {
	svc, store, layout := forkFixture(t)
	src := filledProject(t)
	repo := newRepo(t)
	src.Repos = []db.Repo{{Path: repo, BaseBranch: "main"}}
	src.PrimaryRepoPath = repo
	src.ConfigJSON = `{"v":1,"notifications":{"failures":{"im":false}},"project_files":true}`
	mkProject(t, store, src)
	require.NoError(t, layout.Ensure(src.ID))
	fork, err := svc.Fork(src.ID, ForkOptions{})
	require.NoError(t, err)
	stored, err := store.GetProject(fork.ID)
	require.NoError(t, err)
	cfg := db.ParseProjectConfig(stored.ConfigJSON)
	require.False(t, cfg.ProjectFiles)
	require.False(t, cfg.Notifications.Enabled(db.NotifyFailures, db.ChannelIM))
}

// TestForkNamesExplicit forks under the name the caller gave.
func TestForkNamesExplicit(t *testing.T) {
	svc, store, layout := forkFixture(t)
	p := mkProject(t, store, &db.Project{Name: "Origin"})
	require.NoError(t, layout.Ensure(p.ID))
	fork, err := svc.Fork(p.ID, ForkOptions{Name: "  Custom name  "})
	require.NoError(t, err)
	require.Equal(t, "Custom name", fork.Name)
}

// TestForkFillsRowDefaults forks a row from before the permission-mode default
// existed: the fork starts where a new project would. max_running_threads
// needs no fill here — migrate backfills every row to >= 1 at open.
func TestForkFillsRowDefaults(t *testing.T) {
	svc, store, layout := forkFixture(t)
	p := mkProject(t, store, &db.Project{Name: "Origin"})
	require.NoError(t, layout.Ensure(p.ID))
	fork, err := svc.Fork(p.ID, ForkOptions{Library: true, Memory: true})
	require.NoError(t, err)
	require.Equal(t, DefaultPermissionMode, fork.ThreadPermissionMode)
}

// TestForkRejectsFolder refuses a working folder: its assets are the folder's
// own files, not the project's.
func TestForkRejectsFolder(t *testing.T) {
	svc, store, _ := forkFixture(t)
	folder, err := store.OpenFolder(realTempDir(t), "")
	require.NoError(t, err)
	_, err = svc.Fork(folder.ID, ForkOptions{})
	require.Error(t, err)
}

// TestForkRollsBackWhenCopyFails removes the source's directory, so the copy
// step fails after the fork's rows and directory were made: nothing of the
// fork may stay behind.
func TestForkRollsBackWhenCopyFails(t *testing.T) {
	svc, store, layout := forkFixture(t)
	p := mkProject(t, store, &db.Project{Name: "Origin"})
	require.NoError(t, layout.Ensure(p.ID))
	// A memory directory that cannot be read: the copy fails after the
	// fork's rows and directory were made.
	require.NoError(t, os.Chmod(layout.MemoryDir(p.ID), 0))
	t.Cleanup(func() { _ = os.Chmod(layout.MemoryDir(p.ID), 0o755) })

	_, err := svc.Fork(p.ID, ForkOptions{Library: true, Memory: true})
	require.Error(t, err)

	left, err := store.ListProjects("", false)
	require.NoError(t, err)
	require.Len(t, left, 1)
	require.Equal(t, p.ID, left[0].ID)
	entries, err := os.ReadDir(layout.Root)
	require.NoError(t, err)
	require.Len(t, entries, 1, "the fork's directory must be cleaned up")
	require.Equal(t, p.ID, entries[0].Name())
}

// TestForkOfAProjectWithNoMemoryDirectory forks a project whose memory
// directory is missing with the default options: the preview counts no
// memory, so the fork must succeed with a fresh index, not roll back.
func TestForkOfAProjectWithNoMemoryDirectory(t *testing.T) {
	svc, store, layout := forkFixture(t)
	p := mkProject(t, store, &db.Project{Name: "Origin"})
	require.NoError(t, layout.Ensure(p.ID))
	require.NoError(t, os.RemoveAll(layout.MemoryDir(p.ID)))

	preview, err := svc.ForkPreview(p.ID)
	require.NoError(t, err)
	require.Zero(t, preview.MemoryFiles)
	fork, err := svc.Fork(p.ID, ForkOptions{Library: true, Memory: true})
	require.NoError(t, err)
	svc.libraryCopies.wait()
	idx, err := layout.ReadMemory(fork.ID, MemoryIndex)
	require.NoError(t, err)
	require.Equal(t, memoryIndexHeader, idx)
}

// readLib reads a library file of a project, or "" when it is missing.
func readLib(t *testing.T, layout Layout, projectID, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(layout.LibraryDir(projectID), filepath.FromSlash(rel)))
	if os.IsNotExist(err) {
		return ""
	}
	require.NoError(t, err)
	return string(b)
}

// TestForkWithoutLibraryOrMemory leaves both behind: the fork's library is
// empty and its memory is the fresh index, while the basics (settings and
// composer skills) still come along. GitHub approvals are a grant: they are
// given per project and stay behind whatever the options (projectFields).
func TestForkWithoutLibraryOrMemory(t *testing.T) {
	svc, store, layout := forkFixture(t)
	p := mkProject(t, store, &db.Project{Name: "Origin", GitHubAuto: []string{links.GitHubPublish, links.GitHubMerge}, NotifyPRConflicts: true})
	require.NoError(t, layout.Ensure(p.ID))
	require.NoError(t, os.MkdirAll(filepath.Join(layout.LibraryDir(p.ID), "uploads"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(layout.LibraryDir(p.ID), "uploads", "brief.md"), []byte("# brief"), 0o644))
	require.NoError(t, layout.WriteMemory(p.ID, "style.md", "Keep it short."))
	skill := filepath.Join(layout.SkillsDir(p.ID), "review", "SKILL.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(skill), 0o755))
	require.NoError(t, os.WriteFile(skill, []byte("---\nname: review\n---\nReview it."), 0o644))

	fork, err := svc.Fork(p.ID, ForkOptions{})
	require.NoError(t, err)
	svc.libraryCopies.wait()

	require.Equal(t, LibraryCopyStatus{}, svc.LibraryCopyStatus(fork.ID), "no copy ran")
	files, err := layout.ListLibrary(fork.ID)
	require.NoError(t, err)
	require.Empty(t, files)
	mem, err := layout.ListMemory(fork.ID)
	require.NoError(t, err)
	require.Len(t, mem, 1)
	idx, err := layout.ReadMemory(fork.ID, MemoryIndex)
	require.NoError(t, err)
	require.Equal(t, memoryIndexHeader, idx)

	got, err := store.GetProject(fork.ID)
	require.NoError(t, err)
	require.Empty(t, got.GitHubAuto, "a grant is not copied")
	require.True(t, got.NotifyPRConflicts)
	b, err := os.ReadFile(filepath.Join(layout.SkillsDir(fork.ID), "review", "SKILL.md"))
	require.NoError(t, err)
	require.Contains(t, string(b), "Review it.")
}

// TestForkPointsPathsAtTheFork rewrites a path into the source's directory,
// in the instructions, the goal, memory and schedule prompts, to the fork's.
func TestForkPointsPathsAtTheFork(t *testing.T) {
	svc, store, layout := forkFixture(t)
	p := mkProject(t, store, &db.Project{Name: "Origin"})
	require.NoError(t, layout.Ensure(p.ID))
	srcBrief := filepath.Join(layout.LibraryDir(p.ID), "uploads", "brief.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(srcBrief), 0o755))
	require.NoError(t, os.WriteFile(srcBrief, []byte("# brief"), 0o644))
	p.Instructions = "Read " + srcBrief + " first."
	p.Goal = "Ship what " + srcBrief + " asks."
	require.NoError(t, store.SaveProject(p))
	require.NoError(t, layout.WriteMemory(p.ID, "where.md", "The brief is at "+srcBrief))
	require.NoError(t, store.CreateSchedule(&db.Schedule{ProjectID: p.ID, Prompt: "Re-read " + srcBrief, Cron: "0 9 * * *", Timezone: "UTC", Enabled: true}, 0))

	fork, err := svc.Fork(p.ID, ForkOptions{Library: true, Memory: true, Schedules: true})
	require.NoError(t, err)
	svc.libraryCopies.wait()

	forkBrief := filepath.Join(layout.LibraryDir(fork.ID), "uploads", "brief.md")
	got, err := store.GetProject(fork.ID)
	require.NoError(t, err)
	require.Equal(t, "Read "+forkBrief+" first.", got.Instructions)
	require.Equal(t, "Ship what "+forkBrief+" asks.", got.Goal)
	mem, err := layout.ReadMemory(fork.ID, "where.md")
	require.NoError(t, err)
	require.Equal(t, "The brief is at "+forkBrief, mem)
	scs, err := store.ListSchedules(fork.ID)
	require.NoError(t, err)
	require.Len(t, scs, 1)
	require.Equal(t, "Re-read "+forkBrief, scs[0].Prompt)
	// And the path names a file that is there.
	b, err := os.ReadFile(forkBrief)
	require.NoError(t, err)
	require.Equal(t, "# brief", string(b))
	// The source still names its own.
	src, err := store.GetProject(p.ID)
	require.NoError(t, err)
	require.Equal(t, "Read "+srcBrief+" first.", src.Instructions)
}

// TestForkCopiesSchedulesOnlyWhenAsked copies each schedule with its enabled
// state and a fresh next run, and none without the option.
func TestForkCopiesSchedulesOnlyWhenAsked(t *testing.T) {
	svc, store, layout := forkFixture(t)
	p := mkProject(t, store, &db.Project{Name: "Origin"})
	require.NoError(t, layout.Ensure(p.ID))
	past := time.Now().Add(-48 * time.Hour)
	require.NoError(t, store.CreateSchedule(&db.Schedule{ProjectID: p.ID, Prompt: "daily", Cron: "0 9 * * *", Timezone: "Asia/Shanghai", Enabled: true, NextRunAt: &past, LastRunAt: &past, LastStatus: db.ScheduleOK}, 0))
	require.NoError(t, store.CreateSchedule(&db.Schedule{ProjectID: p.ID, Prompt: "weekly", Cron: "0 9 * * 1", Timezone: "UTC", Enabled: false}, 0))

	without, err := svc.Fork(p.ID, ForkOptions{})
	require.NoError(t, err)
	none, err := store.ListSchedules(without.ID)
	require.NoError(t, err)
	require.Empty(t, none)

	with, err := svc.Fork(p.ID, ForkOptions{Schedules: true})
	require.NoError(t, err)
	got, err := store.ListSchedules(with.ID)
	require.NoError(t, err)
	require.Len(t, got, 2)
	byPrompt := map[string]db.Schedule{}
	for _, sc := range got {
		byPrompt[sc.Prompt] = sc
	}
	daily, weekly := byPrompt["daily"], byPrompt["weekly"]
	require.True(t, daily.Enabled)
	require.False(t, weekly.Enabled)
	require.Equal(t, "Asia/Shanghai", daily.Timezone)
	require.Nil(t, daily.LastRunAt, "a copy has not run yet")
	require.Equal(t, "fork:"+p.ID, daily.CreatedBy)
	require.NotNil(t, daily.NextRunAt)
	require.True(t, daily.NextRunAt.After(time.Now()), "no catch-up of the source's missed run")
	srcList, err := store.ListSchedules(p.ID)
	require.NoError(t, err)
	require.Len(t, srcList, 2)
}

// TestForkPreviewCountsWhatACopyTakes counts the library files a fork would
// copy (not scratch, cache or symlinks), the memory files and the schedules.
func TestForkPreviewCountsWhatACopyTakes(t *testing.T) {
	svc, store, layout := forkFixture(t)
	p := mkProject(t, store, &db.Project{Name: "Origin"})
	require.NoError(t, layout.Ensure(p.ID))
	lib := layout.LibraryDir(p.ID)
	for rel, content := range map[string]string{"uploads/a.md": "12345", "outputs/x/b.md": "123", ".tmp/t1/s.txt": "scratch", ".cache/c.bin": "cache"} {
		path := filepath.Join(lib, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	require.NoError(t, os.Symlink("/etc/passwd", filepath.Join(lib, "link")))
	require.NoError(t, layout.WriteMemory(p.ID, "a.md", "a"))
	require.NoError(t, store.CreateSchedule(&db.Schedule{ProjectID: p.ID, Prompt: "x", Cron: "0 9 * * *", Timezone: "UTC"}, 0))

	got, err := svc.ForkPreview(p.ID)
	require.NoError(t, err)
	require.Equal(t, ForkPreview{LibraryFiles: 2, LibraryBytes: 8, MemoryFiles: 1, Schedules: 1}, got)
}

// TestLibraryCopyKeepsTheForksOwnFiles skips a file the fork already has:
// its own upload (or a file a resumed copy wrote before) is not overwritten.
func TestLibraryCopyKeepsTheForksOwnFiles(t *testing.T) {
	svc, store, layout := forkFixture(t)
	p := mkProject(t, store, &db.Project{Name: "Origin"})
	require.NoError(t, layout.Ensure(p.ID))
	fork := mkProject(t, store, &db.Project{Name: "Fork"})
	require.NoError(t, layout.Ensure(fork.ID))
	for _, side := range []struct{ id, content string }{{p.ID, "source"}, {fork.ID, "fork's own"}} {
		path := filepath.Join(layout.LibraryDir(side.id), "uploads", "a.md")
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(side.content), 0o644))
	}
	require.NoError(t, os.WriteFile(filepath.Join(layout.LibraryDir(p.ID), "b.md"), []byte("b"), 0o644))

	require.NoError(t, svc.libraryCopies.start(layout, p.ID, fork.ID))
	svc.libraryCopies.wait()

	require.Equal(t, "fork's own", readLib(t, layout, fork.ID, "uploads/a.md"))
	require.Equal(t, "b", readLib(t, layout, fork.ID, "b.md"))
	require.Equal(t, LibraryCopyDone, svc.LibraryCopyStatus(fork.ID).State)
	_, err := os.Stat(filepath.Join(layout.LibraryDir(fork.ID), libraryCopyStaging))
	require.True(t, os.IsNotExist(err), "the staging directory is removed")
	_, err = os.Stat(filepath.Join(layout.Dir(fork.ID), libraryCopyMarker))
	require.True(t, os.IsNotExist(err), "the marker is removed")
}

// TestLibraryCopyResumesAfterARestart leaves a marker as a stopped process
// does; the next Start finishes the copy.
func TestLibraryCopyResumesAfterARestart(t *testing.T) {
	svc, store, layout := forkFixture(t)
	p := mkProject(t, store, &db.Project{Name: "Origin"})
	require.NoError(t, layout.Ensure(p.ID))
	fork := mkProject(t, store, &db.Project{Name: "Fork"})
	require.NoError(t, layout.Ensure(fork.ID))
	for _, rel := range []string{"one.md", "deep/two.md"} {
		path := filepath.Join(layout.LibraryDir(p.ID), filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(rel), 0o644))
	}
	// The stopped copy got one file in and left a half-written one in staging.
	require.NoError(t, os.WriteFile(filepath.Join(layout.LibraryDir(fork.ID), "one.md"), []byte("one.md"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(layout.LibraryDir(fork.ID), libraryCopyStaging), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(layout.LibraryDir(fork.ID), libraryCopyStaging, "1"), []byte("de"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(layout.Dir(fork.ID), libraryCopyMarker), []byte(`{"source":"`+p.ID+`"}`), 0o644))

	svc.libraryCopies.resume(layout)
	svc.libraryCopies.wait()

	require.Equal(t, "deep/two.md", readLib(t, layout, fork.ID, "deep/two.md"))
	st := svc.LibraryCopyStatus(fork.ID)
	require.Equal(t, LibraryCopyDone, st.State)
	require.Equal(t, 2, st.Files)
	files, err := layout.ListLibrary(fork.ID)
	require.NoError(t, err)
	require.Len(t, files, 2, "no staging file shows in the Library")
}

// TestLibraryCopyStopsWithTheService cancels a running copy at Stop and
// keeps the marker, so the copy resumes later rather than being lost.
func TestLibraryCopyStopsWithTheService(t *testing.T) {
	svc, store, layout := forkFixture(t)
	p := mkProject(t, store, &db.Project{Name: "Origin"})
	require.NoError(t, layout.Ensure(p.ID))
	require.NoError(t, os.WriteFile(filepath.Join(layout.LibraryDir(p.ID), "a.md"), []byte("a"), 0o644))
	fork := mkProject(t, store, &db.Project{Name: "Fork"})
	require.NoError(t, layout.Ensure(fork.ID))

	svc.libraryCopies.cancel() // as Stop does, before the copy gets going
	require.NoError(t, svc.libraryCopies.start(layout, p.ID, fork.ID))
	svc.libraryCopies.wait()

	_, err := os.Stat(filepath.Join(layout.Dir(fork.ID), libraryCopyMarker))
	require.NoError(t, err, "the marker stays for the next start")
	require.Equal(t, LibraryCopyStatus{}, svc.LibraryCopyStatus(fork.ID), "a stopped copy does not read as running")
	require.Equal(t, "", readLib(t, layout, fork.ID, "a.md"))
}

// writeForkLib writes a file into a project's library, making its folders.
func writeForkLib(t *testing.T, layout Layout, projectID, rel, content string) {
	t.Helper()
	path := filepath.Join(layout.LibraryDir(projectID), filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

// TestForkKeepsTheHiddenRule pins what a fork leaves out of the library now
// that the Library tab shows every dot entry: dot folders (the threads'
// scratch .tmp, the tool .cache, a .git, a copy's own staging) and links are
// skipped whole, as before; a dot file in a copied folder is a plain file and
// comes along, as before. The preview counts exactly what the copy takes.
func TestForkKeepsTheHiddenRule(t *testing.T) {
	svc, store, layout := forkFixture(t)
	p := mkProject(t, store, &db.Project{Name: "Origin"})
	require.NoError(t, layout.Ensure(p.ID))
	for rel, content := range map[string]string{
		"uploads/a.md":            "a",
		".env":                    "TOKEN=1",
		"outputs/r/.notes":        "n",
		".tmp/t1/scratch.txt":     "scratch",
		".cache/go/mod.bin":       "cache",
		".git/HEAD":               "ref",
		"outputs/.drafts/d.md":    "draft",
		libraryCopyStaging + "/0": "half",
	} {
		writeForkLib(t, layout, p.ID, rel, content)
	}
	outside := realTempDir(t)
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret"), []byte("secret"), 0o644))
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret"), filepath.Join(layout.LibraryDir(p.ID), "leak.txt")))
	require.NoError(t, os.Symlink(outside, filepath.Join(layout.LibraryDir(p.ID), "linked")))

	preview, err := svc.ForkPreview(p.ID)
	require.NoError(t, err)
	fork, err := svc.Fork(p.ID, ForkOptions{Library: true})
	require.NoError(t, err)
	svc.libraryCopies.wait()

	var got []string
	require.NoError(t, filepath.WalkDir(layout.LibraryDir(fork.ID), func(path string, d fs.DirEntry, err error) error {
		require.NoError(t, err)
		if !d.IsDir() {
			rel, _ := filepath.Rel(layout.LibraryDir(fork.ID), path)
			got = append(got, filepath.ToSlash(rel))
		}
		return nil
	}))
	require.ElementsMatch(t, []string{"uploads/a.md", ".env", "outputs/r/.notes"}, got)
	require.Equal(t, 3, preview.LibraryFiles, "the preview counts what the copy takes")
	st := svc.LibraryCopyStatus(fork.ID)
	require.Equal(t, LibraryCopyDone, st.State)
	require.Equal(t, preview.LibraryFiles, st.FilesTotal)
	require.Equal(t, preview.LibraryBytes, st.BytesTotal)
}

// TestLibraryCopyNeverWritesThroughALink plants links in the fork's library,
// as a thread of the fork could while the copy runs: a folder that points
// outside, and a file name that points outside. The copy (which the server
// writes, not the sandbox) must write nothing outside the library and leave
// the targets alone; the files it cannot place are skipped like links.
func TestLibraryCopyNeverWritesThroughALink(t *testing.T) {
	svc, store, layout := forkFixture(t)
	p := mkProject(t, store, &db.Project{Name: "Origin"})
	require.NoError(t, layout.Ensure(p.ID))
	writeForkLib(t, layout, p.ID, "outputs/r/report.md", "the report")
	writeForkLib(t, layout, p.ID, "notes.md", "notes")
	writeForkLib(t, layout, p.ID, "keep.md", "keep")
	fork := mkProject(t, store, &db.Project{Name: "Fork"})
	require.NoError(t, layout.Ensure(fork.ID))
	outside := realTempDir(t)
	victim := filepath.Join(outside, "victim.md")
	require.NoError(t, os.WriteFile(victim, []byte("untouched"), 0o644))
	lib := layout.LibraryDir(fork.ID)
	require.NoError(t, os.Symlink(outside, filepath.Join(lib, "outputs")))
	require.NoError(t, os.Symlink(victim, filepath.Join(lib, "notes.md")))

	require.NoError(t, svc.libraryCopies.start(layout, p.ID, fork.ID))
	svc.libraryCopies.wait()

	require.Equal(t, LibraryCopyDone, svc.LibraryCopyStatus(fork.ID).State, svc.LibraryCopyStatus(fork.ID).Error)
	entries, err := os.ReadDir(outside)
	require.NoError(t, err)
	require.Len(t, entries, 1, "nothing was written into the link's target")
	b, err := os.ReadFile(victim)
	require.NoError(t, err)
	require.Equal(t, "untouched", string(b))
	require.Equal(t, "keep", readLib(t, layout, fork.ID, "keep.md"), "the rest is copied")
}

// TestLibraryCopyRefusesALinkedStagingFolder refuses a staging folder that is a link: a
// copy into a fork whose .fork-copy points outside fails rather than writing
// there.
func TestLibraryCopyRefusesALinkedStagingFolder(t *testing.T) {
	svc, store, layout := forkFixture(t)
	p := mkProject(t, store, &db.Project{Name: "Origin"})
	require.NoError(t, layout.Ensure(p.ID))
	writeForkLib(t, layout, p.ID, "a.md", "a")
	fork := mkProject(t, store, &db.Project{Name: "Fork"})
	require.NoError(t, layout.Ensure(fork.ID))
	outside := realTempDir(t)
	require.NoError(t, os.Symlink(outside, filepath.Join(layout.LibraryDir(fork.ID), libraryCopyStaging)))

	require.NoError(t, svc.libraryCopies.start(layout, p.ID, fork.ID))
	svc.libraryCopies.wait()

	require.Equal(t, LibraryCopyFailed, svc.LibraryCopyStatus(fork.ID).State)
	entries, err := os.ReadDir(outside)
	require.NoError(t, err)
	require.Empty(t, entries)
}

// TestForkLeavesBindingsAndGrantsBehind checks what a fork never takes, with
// every option on: the source's IM chats stay bound to the source (a chat is
// bound to one thread; the fork's conversation starts unbound), and grants
// (GitHub approvals, auto-start of requested threads) are given per project.
func TestForkLeavesBindingsAndGrantsBehind(t *testing.T) {
	svc, store, layout := forkFixture(t)
	p := mkProject(t, store, &db.Project{Name: "Origin", GitHubAuto: []string{links.GitHubPublish}, AutoStartRequests: true})
	require.NoError(t, layout.Ensure(p.ID))
	require.NoError(t, store.UpsertChannelBinding(&db.ChannelBinding{Platform: "feishu", ChatID: "oc_1", ThreadID: mainThread(t, store, p.ID)}))

	fork, err := svc.Fork(p.ID, ForkOptions{Library: true, Memory: true, Schedules: true})
	require.NoError(t, err)
	svc.libraryCopies.wait()

	mine, err := store.ListChannelBindings(db.BindingFilter{ProjectID: fork.ID})
	require.NoError(t, err)
	require.Empty(t, mine)
	theirs, err := store.ListChannelBindings(db.BindingFilter{ProjectID: p.ID})
	require.NoError(t, err)
	require.Len(t, theirs, 1, "the source keeps its chat")
	got, err := store.GetProject(fork.ID)
	require.NoError(t, err)
	require.Empty(t, got.GitHubAuto)
	require.False(t, got.AutoStartRequests)
}

// TestForkOfADeletedProjectIsNotFound: a deleted project is gone from the
// app, so it cannot be previewed or forked (restore it first).
func TestForkOfADeletedProjectIsNotFound(t *testing.T) {
	svc, store, layout := forkFixture(t)
	p := mkProject(t, store, &db.Project{Name: "Origin"})
	require.NoError(t, layout.Ensure(p.ID))
	now := time.Now()
	require.NoError(t, store.SetProjectDeleted(p.ID, &now))

	_, err := svc.ForkPreview(p.ID)
	require.ErrorIs(t, err, db.ErrNotFound)
	_, err = svc.Fork(p.ID, ForkOptions{Library: true})
	require.ErrorIs(t, err, db.ErrNotFound)
}

// TestForkOfAProjectWithNoLibraryDirectory forks a project whose library
// directory is missing (never made, or removed by hand) with the default
// options: the preview says the library is empty, so the fork must succeed
// with an empty library and no copy, not roll back.
func TestForkOfAProjectWithNoLibraryDirectory(t *testing.T) {
	svc, store, layout := forkFixture(t)
	p := mkProject(t, store, &db.Project{Name: "Origin"})
	require.NoError(t, layout.Ensure(p.ID))
	require.NoError(t, os.RemoveAll(layout.LibraryDir(p.ID)))

	preview, err := svc.ForkPreview(p.ID)
	require.NoError(t, err)
	require.Zero(t, preview.LibraryFiles)
	fork, err := svc.Fork(p.ID, ForkOptions{Library: true, Memory: true})
	require.NoError(t, err)
	svc.libraryCopies.wait()
	require.Equal(t, LibraryCopyStatus{}, svc.LibraryCopyStatus(fork.ID))
	_, err = os.Stat(filepath.Join(layout.Dir(fork.ID), libraryCopyMarker))
	require.True(t, os.IsNotExist(err), "no copy was started")
}

// ctxAfter is a context that is done after its Err has been asked n times.
type ctxAfter struct {
	context.Context
	n int
}

func (c *ctxAfter) Err() error {
	if c.n--; c.n < 0 {
		return context.Canceled
	}
	return nil
}

// TestCopyChunksStopsBetweenChunks: a copy whose context ends while a large
// file is going stops at the next chunk instead of finishing the file, so a
// server shutting down does not wait for it; an uncancelled one copies all.
func TestCopyChunksStopsBetweenChunks(t *testing.T) {
	old := copyChunk
	copyChunk = 4
	t.Cleanup(func() { copyChunk = old })
	dir := realTempDir(t)
	src := filepath.Join(dir, "src")
	require.NoError(t, os.WriteFile(src, []byte("0123456789abcdef"), 0o644))
	copyWith := func(ctx context.Context) (int64, string, error) {
		in, err := os.Open(src)
		require.NoError(t, err)
		defer in.Close()
		out, err := os.Create(filepath.Join(dir, "dst"))
		require.NoError(t, err)
		n, cerr := copyChunks(ctx, out, in)
		require.NoError(t, out.Close())
		b, err := os.ReadFile(filepath.Join(dir, "dst"))
		require.NoError(t, err)
		return n, string(b), cerr
	}

	n, got, err := copyWith(&ctxAfter{Context: context.Background(), n: 2})
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, int64(8), n, "two chunks, then it stopped")
	require.Equal(t, "01234567", got)

	n, got, err = copyWith(context.Background())
	require.NoError(t, err)
	require.Equal(t, int64(16), n)
	require.Equal(t, "0123456789abcdef", got)
}
