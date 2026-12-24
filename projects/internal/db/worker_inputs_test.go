package db

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/sqlite"
	"gorm.io/gorm"
)

func TestWorkerInputOrderingAndCrashRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.db")
	s, err := Open(path)
	require.NoError(t, err)
	p := &Project{Name: "Project"}
	require.NoError(t, s.CreateProjectWithMain(p, &Thread{}, ""))
	e1 := &ThreadEvent{ThreadID: p.MainThreadID, Kind: EvUser, Content: "first"}
	e2 := &ThreadEvent{ThreadID: p.MainThreadID, Kind: EvUser, Content: "second"}
	require.NoError(t, s.AddWorkerInput(e1))
	require.NoError(t, s.AddWorkerInput(e2))
	first, err := s.ClaimWorkerInput(p.MainThreadID)
	require.NoError(t, err)
	require.Equal(t, e1.ID, first.EventID)
	_, err = s.ClaimWorkerInput(p.MainThreadID)
	require.Error(t, err)
	require.NoError(t, s.Close())
	s, err = Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	require.NoError(t, s.RecoverWorkerInputs())
	var saved WorkerInput
	require.NoError(t, s.db.First(&saved, "id = ?", first.ID).Error)
	require.Equal(t, InputUncertain, saved.State, "an ambiguous turn is never silently retried")
	// It does not hold the inputs behind it back (worker-loop.md Q4).
	second, err := s.ClaimWorkerInput(p.MainThreadID)
	require.NoError(t, err)
	require.Equal(t, e2.ID, second.EventID)
	_, err = s.ClaimWorkerInput(p.MainThreadID)
	require.Error(t, err, "a running input is not overtaken")
	require.NoError(t, s.FinishWorkerInput(second.ID, true))
	_, err = s.ClaimWorkerInput(p.MainThreadID)
	require.ErrorIs(t, err, ErrNotFound, "the uncertain input waits for a decision")
	require.Error(t, s.ResolveWorkerInput("wrong-thread", first.ID, true))
	require.NoError(t, s.ResolveWorkerInput(p.MainThreadID, first.ID, true))
	again, err := s.ClaimWorkerInput(p.MainThreadID)
	require.NoError(t, err)
	require.Equal(t, e1.ID, again.EventID, "a retry runs it again")
}

// A new message skips the uncertain inputs: they are handled, and the next
// turn sends the settings again.
func TestSkipUncertainWorkerInputs(t *testing.T) {
	s, err := Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	p := &Project{Name: "Project"}
	require.NoError(t, s.CreateProjectWithMain(p, &Thread{}, ""))
	main, err := s.GetThread(p.MainThreadID)
	require.NoError(t, err)
	main.SessionID = "s"
	require.NoError(t, s.SaveThread(main))
	_, err = s.BeginCoordinatorSettings(main.ID, "s")
	require.NoError(t, err)
	require.NoError(t, s.AddWorkerInput(&ThreadEvent{ThreadID: main.ID, Kind: EvUser, Content: "lost"}))
	in, err := s.ClaimWorkerInput(main.ID)
	require.NoError(t, err)
	require.NoError(t, s.FinishWorkerInput(in.ID, false))
	n, err := s.SkipUncertainWorkerInputs(main.ID)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	id, err := s.UncertainWorkerInput(main.ID)
	require.NoError(t, err)
	require.Empty(t, id)
	var deliveries int64
	require.NoError(t, s.db.Model(&CoordinatorSettingsDelivery{}).Where("thread_id = ?", main.ID).Count(&deliveries).Error)
	require.Zero(t, deliveries, "the settings are sent again")
	n, err = s.SkipUncertainWorkerInputs(main.ID)
	require.NoError(t, err)
	require.Zero(t, n)
}

func TestCoordinatorSettingsDeliveryTransactionsAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.db")
	s, err := Open(path)
	require.NoError(t, err)
	p := &Project{Name: "Project"}
	require.NoError(t, s.CreateProjectWithMain(p, &Thread{}, ""))
	main, err := s.GetThread(p.MainThreadID)
	require.NoError(t, err)
	main.SessionID = "session-one"
	require.NoError(t, s.SaveThread(main))
	add := func() *WorkerInput {
		t.Helper()
		require.NoError(t, s.AddWorkerInput(&ThreadEvent{ThreadID: main.ID, Kind: EvUser, Content: "input"}))
		input, err := s.ClaimWorkerInput(p.MainThreadID)
		require.NoError(t, err)
		return input
	}
	first := add()
	old, err := s.BeginCoordinatorSettings(main.ID, main.SessionID)
	require.NoError(t, err)
	require.Empty(t, old)
	require.Error(t, s.FinishCoordinatorTurn("wrong-input", main.ID, main.SessionID, "digest-a", 1))
	old, err = s.BeginCoordinatorSettings(main.ID, main.SessionID)
	require.NoError(t, err)
	require.Empty(t, old, "failed transaction must not confirm the digest")
	require.NoError(t, s.FinishCoordinatorTurn(first.ID, main.ID, main.SessionID, "digest-a", 1))
	second := add()
	old, err = s.BeginCoordinatorSettings(main.ID, main.SessionID)
	require.NoError(t, err)
	require.Equal(t, "digest-a", old)
	require.NoError(t, s.Close())
	s, err = Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	require.NoError(t, s.RecoverWorkerInputs())
	require.NoError(t, s.ResolveWorkerInput(p.MainThreadID, second.ID, false))
	old, err = s.BeginCoordinatorSettings(main.ID, main.SessionID)
	require.NoError(t, err)
	require.Empty(t, old, "a skipped interrupted delivery remains unknown")
	main.SessionID = "session-two"
	require.NoError(t, s.SaveThread(main))
	old, err = s.BeginCoordinatorSettings(main.ID, main.SessionID)
	require.NoError(t, err)
	require.Empty(t, old, "a new session cannot inherit the old session's digest")
}

// An input for a thread that does not exist is refused, and its event with it.
func TestWorkerInputNeedsItsThread(t *testing.T) {
	s, err := Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	e := &ThreadEvent{ThreadID: "no-such-thread", Kind: EvUser, Content: "lost"}
	require.Error(t, s.AddWorkerInput(e))
	events, err := s.ListThreadEvents("no-such-thread")
	require.NoError(t, err)
	require.Empty(t, events)
}

// Inputs from before they were keyed by thread belong to the coordinator: the
// migration gives them their project's main thread.
func TestWorkerInputsFromBeforeThreadKeysMigrateToTheMainThread(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.db")
	s, err := Open(path)
	require.NoError(t, err)
	p := &Project{Name: "P"}
	require.NoError(t, s.CreateProjectWithMain(p, &Thread{}, ""))
	require.NoError(t, s.AddWorkerInput(&ThreadEvent{ThreadID: p.MainThreadID, Kind: EvUser, Content: "old"}))
	require.NoError(t, s.Close())

	g, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, g.Exec("DROP INDEX IF EXISTS idx_coordinator_inputs_thread_id").Error)
	require.NoError(t, g.Exec("ALTER TABLE coordinator_inputs DROP COLUMN thread_id").Error)
	sqlDB, err := g.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())

	s, err = Open(path)
	require.NoError(t, err)
	defer s.Close()
	n, err := s.PendingWorkerInputs(p.MainThreadID)
	require.NoError(t, err)
	require.Equal(t, 1, n, "the old input is the main thread's")
	ids, err := s.WorkersWithInputs()
	require.NoError(t, err)
	require.Equal(t, []string{p.MainThreadID}, ids)
}

// A thread's queue is saved whole: in its order, and what left it is done.
func TestSaveWorkerQueue(t *testing.T) {
	s, err := Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	p := &Project{Name: "Project"}
	require.NoError(t, s.CreateProjectWithMain(p, &Thread{}, ""))
	th := &Thread{ProjectID: p.ID, Title: "Worker"}
	require.NoError(t, s.CreateThread(th))
	var ids []string
	for _, text := range []string{"a", "b", "c"} {
		e := &ThreadEvent{ThreadID: th.ID, Kind: EvUser, Content: text}
		require.NoError(t, s.AddThreadEvent(e))
		ids = append(ids, e.ID)
	}
	require.NoError(t, s.SaveWorkerQueue(th.ID, ids))
	got, err := s.PendingWorkerInputEventIDs(th.ID)
	require.NoError(t, err)
	require.Equal(t, ids, got)
	// "c" goes first, "a" started a turn.
	require.NoError(t, s.SaveWorkerQueue(th.ID, []string{ids[2], ids[1]}))
	got, err = s.PendingWorkerInputEventIDs(th.ID)
	require.NoError(t, err)
	require.Equal(t, []string{ids[2], ids[1]}, got)
	workers, err := s.WorkersWithInputs()
	require.NoError(t, err)
	require.Equal(t, []string{th.ID}, workers)
	// "a" came back (its turn was not sent): it is pending again, not added twice.
	require.NoError(t, s.SaveWorkerQueue(th.ID, []string{ids[0], ids[2], ids[1]}))
	got, err = s.PendingWorkerInputEventIDs(th.ID)
	require.NoError(t, err)
	require.Equal(t, []string{ids[0], ids[2], ids[1]}, got)
	require.NoError(t, s.SaveWorkerQueue(th.ID, nil))
	got, err = s.PendingWorkerInputEventIDs(th.ID)
	require.NoError(t, err)
	require.Empty(t, got)
	var rows int64
	require.NoError(t, s.db.Model(&WorkerInput{}).Where("thread_id = ?", th.ID).Count(&rows).Error)
	require.EqualValues(t, 3, rows)
}

// BenchmarkSaveWorkerQueue is the write a thread pays when its queue changes
// (worker-loop.md §6: one per change, on a file database).
func BenchmarkSaveWorkerQueue(b *testing.B) {
	s, err := Open(filepath.Join(b.TempDir(), "projects.db"))
	require.NoError(b, err)
	b.Cleanup(func() { _ = s.Close() })
	p := &Project{Name: "Project"}
	require.NoError(b, s.CreateProjectWithMain(p, &Thread{}, ""))
	th := &Thread{ProjectID: p.ID, Title: "Worker"}
	require.NoError(b, s.CreateThread(th))
	var ids []string
	for range 3 {
		e := &ThreadEvent{ThreadID: th.ID, Kind: EvUser, Content: "m"}
		require.NoError(b, s.AddThreadEvent(e))
		ids = append(ids, e.ID)
	}
	b.ResetTimer()
	for i := range b.N {
		require.NoError(b, s.SaveWorkerQueue(th.ID, ids[i%3:]))
	}
}
