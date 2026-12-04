package db

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The sidebar and the IM /project list read this order; neither a project's
// activity nor a star may move it. The newest project comes first.
func TestListProjectsOrdersByCreation(t *testing.T) {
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
	assert.Equal(t, []string{made[2].ID, made[1].ID, made[0].ID}, ids(list), "creation order, newest first")

	// A star does not reorder either: the list stays in creation order.
	made[0].Starred = true
	require.NoError(t, store.SaveProject(made[0]))
	list, err = store.ListProjects("", false)
	require.NoError(t, err)
	assert.Equal(t, []string{made[2].ID, made[1].ID, made[0].ID}, ids(list), "a star does not move a project")
}

// Projects created in the same instant (the same stored timestamp) still have
// one stable order: the later row first.
func TestListProjectsBreaksCreatedAtTiesByInsertion(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "projects.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })

	at := time.Unix(100, 0)
	first := &Project{Name: "First", Type: ProjectProject, CreatedAt: at}
	second := &Project{Name: "Second", Type: ProjectProject, CreatedAt: at}
	require.NoError(t, store.CreateProject(first))
	require.NoError(t, store.CreateProject(second))

	list, err := store.ListProjects("", false)
	require.NoError(t, err)
	assert.Equal(t, []string{second.ID, first.ID}, ids(list), "the later row is the newer project")
}

func ids(projects []Project) []string {
	out := make([]string, len(projects))
	for i, p := range projects {
		out[i] = p.ID
	}
	return out
}
