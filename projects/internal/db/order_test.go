package db

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The UI lists threads in creation order so a thread's activity never moves
// it; "recent activity" is a client-side sort of the same rows. See
// .design/list-order-and-numbering.md.
func TestThreadsListInCreationOrderAcrossUpdates(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "projects.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })

	p := &Project{Name: "P", Type: ProjectProject, CreatedAt: time.Unix(100, 0)}
	require.NoError(t, store.CreateProjectWithMain(p, &Thread{Origin: "user"}, ""))

	at := func(n int) time.Time { return time.Unix(int64(n), 0) }
	var made []*Thread
	for i := 1; i <= 3; i++ {
		th := &Thread{ProjectID: p.ID, Agent: AgentClaudeCode, Status: ThreadIdle, Title: "t", CreatedAt: at(i)}
		require.NoError(t, store.CreateThread(th))
		made = append(made, th)
	}
	require.Equal(t, []int{1, 2, 3}, []int{made[0].Seq, made[1].Seq, made[2].Seq}, "seq is creation order")

	// Make "recent activity" the reverse of creation order.
	for i, th := range made {
		th.UpdatedAt = at(10 - i)
		require.NoError(t, store.SaveThread(th))
	}

	byCreation, err := store.ListThreadsByCreation(p.ID)
	require.NoError(t, err)
	require.Equal(t, []string{made[0].ID, made[1].ID, made[2].ID}, ids(byCreation), "creation order ignores updated_at")

	// An update to the first thread (status and a newer UpdatedAt) must not
	// move it in the creation-order list.
	made[0].Status = ThreadWorking
	made[0].UpdatedAt = at(99)
	require.NoError(t, store.SaveThread(made[0]))
	byCreation, err = store.ListThreadsByCreation(p.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{made[0].ID, made[1].ID, made[2].ID}, ids(byCreation), "a state change does not reorder the list")

	// The coordinator's own order (most recently updated first) still works.
	recent, err := store.ListThreads(p.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{made[0].ID, made[1].ID, made[2].ID}[0], recent[0].ID, "the updated thread leads the recent order")
}

// Projects list by starred then creation, so activity never moves them.
func TestProjectsListByCreationAcrossUpdates(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "projects.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })

	at := func(n int) time.Time { return time.Unix(int64(n), 0) }
	var made []*Project
	for i := 1; i <= 3; i++ {
		p := &Project{Name: string(rune('A' + i)), Type: ProjectProject, CreatedAt: at(i)}
		require.NoError(t, store.CreateProject(p))
		made = append(made, p)
	}
	// The newest-activity project is the oldest created one.
	made[0].UpdatedAt = at(50)
	require.NoError(t, store.SaveProject(made[0]))

	list, err := store.ListProjects("", false)
	require.NoError(t, err)
	assert.Equal(t, []string{made[0].ID, made[1].ID, made[2].ID}, projectIDs(list), "creation order, not updated_at")

	// A star still pins above the rest; within each group creation order holds.
	made[2].Starred = true
	require.NoError(t, store.SaveProject(made[2]))
	list, err = store.ListProjects("", false)
	require.NoError(t, err)
	assert.Equal(t, []string{made[2].ID, made[0].ID, made[1].ID}, projectIDs(list), "starred first, then creation order")
}

func ids(threads []Thread) []string {
	out := make([]string, len(threads))
	for i, t := range threads {
		out[i] = t.ID
	}
	return out
}

func projectIDs(projects []Project) []string {
	out := make([]string, len(projects))
	for i, p := range projects {
		out[i] = p.ID
	}
	return out
}
