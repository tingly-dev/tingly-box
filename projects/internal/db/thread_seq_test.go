package db

import (
	"fmt"
	"path/filepath"
	"sort"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/sqlite"
	"gorm.io/gorm"
)

// TestCreateThreadSeqIsUniqueUnderConcurrency checks that creates racing in one
// project get distinct numbers, that every number from 1 to N is used, and that
// each caller reads the number its own row got from the struct CreateThread
// fills in. The main thread keeps #0.
func TestCreateThreadSeqIsUniqueUnderConcurrency(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "threads.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	p := &Project{Name: "P"}
	require.NoError(t, s.CreateProjectWithMain(p, &Thread{}, ""))

	const n = 20
	seqs := make(chan int, n)
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			th := &Thread{ProjectID: p.ID, Agent: AgentClaudeCode, Title: fmt.Sprintf("T%d", i), Status: ThreadWorking}
			if err := s.CreateThread(th); err != nil {
				errs <- err
				return
			}
			seqs <- th.Seq
		}(i)
	}
	wg.Wait()
	close(seqs)
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}

	seen := map[int]bool{}
	for seq := range seqs {
		require.Positive(t, seq, "a worker thread is numbered from 1")
		require.False(t, seen[seq], "number %d was assigned twice", seq)
		seen[seq] = true
	}
	require.Len(t, seen, n)
	for want := 1; want <= n; want++ {
		require.True(t, seen[want], "number %d is missing", want)
	}

	main, err := s.GetMainThread(p.ID)
	require.NoError(t, err)
	require.Zero(t, main.Seq, "the main thread is #0")
}

// These tests pin the other promise a thread number makes: #N is an identity
// assigned once and never handed to another thread, even after a delete. See
// .design/list-order-and-numbering.md.

func seqTestProject(t *testing.T, store *Store) *Project {
	t.Helper()
	p := &Project{Name: "P", Type: ProjectProject}
	require.NoError(t, store.CreateProject(p))
	return p
}

func seqTestThread(t *testing.T, store *Store, projectID string) *Thread {
	t.Helper()
	th := &Thread{ProjectID: projectID, Agent: AgentClaudeCode, Status: ThreadIdle}
	require.NoError(t, store.CreateThread(th))
	return th
}

func TestThreadNumberIsNotReusedAfterDeletingTheHighest(t *testing.T) {
	store, err := Open(":memory:")
	require.NoError(t, err)
	defer store.Close()
	p := seqTestProject(t, store)

	var threads []*Thread
	for i := 0; i < 3; i++ {
		threads = append(threads, seqTestThread(t, store, p.ID))
	}
	require.Equal(t, []int{1, 2, 3}, []int{threads[0].Seq, threads[1].Seq, threads[2].Seq})

	// Delete the highest-numbered thread: the regression was that MAX(seq) fell
	// back to 2 and the next thread was handed #3 again.
	require.NoError(t, store.DeleteThreadCascade(threads[2].ID))

	next := seqTestThread(t, store, p.ID)
	assert.Equal(t, 4, next.Seq, "#3 was used once; a deleted number is retired, not reassigned")
}

func TestThreadNumberIsNotReusedAfterDeletingAMiddle(t *testing.T) {
	store, err := Open(":memory:")
	require.NoError(t, err)
	defer store.Close()
	p := seqTestProject(t, store)

	first := seqTestThread(t, store, p.ID)
	middle := seqTestThread(t, store, p.ID)
	last := seqTestThread(t, store, p.ID)
	require.Equal(t, []int{1, 2, 3}, []int{first.Seq, middle.Seq, last.Seq})

	require.NoError(t, store.DeleteThreadCascade(middle.ID))

	next := seqTestThread(t, store, p.ID)
	assert.Equal(t, 4, next.Seq)
	// Deleting a middle thread leaves the others exactly where they were.
	gotFirst, err := store.GetThread(first.ID)
	require.NoError(t, err)
	gotLast, err := store.GetThread(last.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, gotFirst.Seq)
	assert.Equal(t, 3, gotLast.Seq)
}

func TestFirstThreadInAnEmptyProjectIsOne(t *testing.T) {
	store, err := Open(":memory:")
	require.NoError(t, err)
	defer store.Close()

	// A project with a main thread: the main thread is #0 and does not use up a
	// worker number.
	p := &Project{Name: "P", Type: ProjectProject}
	require.NoError(t, store.CreateProjectWithMain(p, &Thread{Origin: "user"}, ""))

	assert.Equal(t, 1, seqTestThread(t, store, p.ID).Seq)

	// A folder project has no main thread and numbers the same way.
	folder, err := store.OpenFolder(t.TempDir(), "F")
	require.NoError(t, err)
	assert.Equal(t, 1, seqTestThread(t, store, folder.ID).Seq)
}

func TestThreadNumbersAreIndependentPerProject(t *testing.T) {
	store, err := Open(":memory:")
	require.NoError(t, err)
	defer store.Close()
	a := seqTestProject(t, store)
	b := seqTestProject(t, store)

	assert.Equal(t, 1, seqTestThread(t, store, a.ID).Seq)
	assert.Equal(t, 2, seqTestThread(t, store, a.ID).Seq)
	// b starts its own sequence; the same number in another project is not a clash.
	assert.Equal(t, 1, seqTestThread(t, store, b.ID).Seq)
	assert.Equal(t, 3, seqTestThread(t, store, a.ID).Seq)
}

// TestThreadWatermarkIsBackfilledFromExistingNumbers covers a database from
// before the watermark existed: the column is added, its value is initialized to
// each project's highest number, and no existing thread is renumbered.
func TestThreadWatermarkIsBackfilledFromExistingNumbers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.db")
	store, err := Open(path)
	require.NoError(t, err)
	p := seqTestProject(t, store)
	var ids []string
	for i := 0; i < 5; i++ {
		ids = append(ids, seqTestThread(t, store, p.ID).ID)
	}
	// A hole in the middle, as an earlier delete would leave: existing {1,3,4,5}.
	require.NoError(t, store.DeleteThreadCascade(ids[1]))
	require.NoError(t, store.Close())

	// Make the database look like one from before the column existed.
	g, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, g.Exec("ALTER TABLE projects DROP COLUMN thread_seq_watermark").Error)
	sqlDB, err := g.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())

	store, err = Open(path)
	require.NoError(t, err)
	defer store.Close()

	// The old numbers are untouched and the gap stays a gap.
	threads, err := store.ListThreads(p.ID)
	require.NoError(t, err)
	var seqs []int
	for _, th := range threads {
		seqs = append(seqs, th.Seq)
	}
	sort.Ints(seqs)
	assert.Equal(t, []int{1, 3, 4, 5}, seqs, "migration must not renumber existing threads")

	// The watermark is now MAX(seq)=5, so the next thread is #6.
	assert.Equal(t, 6, seqTestThread(t, store, p.ID).Seq)
}

// TestThreadWatermarkSurvivesReopenWithADeletedHighest is the end-to-end
// regression: the number of a deleted highest thread must not come back even
// after the process restarts.
func TestThreadWatermarkSurvivesReopenWithADeletedHighest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.db")
	store, err := Open(path)
	require.NoError(t, err)
	p := seqTestProject(t, store)
	seqTestThread(t, store, p.ID)
	seqTestThread(t, store, p.ID)
	third := seqTestThread(t, store, p.ID)
	require.Equal(t, 3, third.Seq)
	require.NoError(t, store.DeleteThreadCascade(third.ID))
	require.NoError(t, store.Close())

	// Reopening runs the watermark backfill again; it must not lower it to the
	// remaining MAX(seq)=2.
	store, err = Open(path)
	require.NoError(t, err)
	defer store.Close()
	assert.Equal(t, 4, seqTestThread(t, store, p.ID).Seq)
}

// The unique (project_id, seq) index is the backstop behind the watermark: a
// number given twice in one project, by any path, fails the insert.
func TestThreadNumberIsUniqueInAProject(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "threads.db"))
	require.NoError(t, err)
	defer store.Close()
	p := seqTestProject(t, store)
	other := seqTestProject(t, store)

	require.NoError(t, store.CreateThread(&Thread{ProjectID: p.ID, Agent: AgentClaudeCode, Status: ThreadIdle, Seq: 7}))
	assert.Error(t, store.CreateThread(&Thread{ProjectID: p.ID, Agent: AgentClaudeCode, Status: ThreadIdle, Seq: 7}))
	assert.NoError(t, store.CreateThread(&Thread{ProjectID: other.ID, Agent: AgentClaudeCode, Status: ThreadIdle, Seq: 7}))
}
