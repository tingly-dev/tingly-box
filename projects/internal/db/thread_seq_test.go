package db

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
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
