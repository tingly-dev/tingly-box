package db

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The sidebar and the IM /project list read this order; a project's activity
// must not move it. Starred still pins above the rest.
func TestListProjectsOrdersByStarredThenCreation(t *testing.T) {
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
	assert.Equal(t, []string{made[0].ID, made[1].ID, made[2].ID}, ids(list), "creation order, not updated_at")

	// A star still pins above the rest; within each group creation order holds.
	made[2].Starred = true
	require.NoError(t, store.SaveProject(made[2]))
	list, err = store.ListProjects("", false)
	require.NoError(t, err)
	assert.Equal(t, []string{made[2].ID, made[0].ID, made[1].ID}, ids(list), "starred first, then creation order")
}

func ids(projects []Project) []string {
	out := make([]string, len(projects))
	for i, p := range projects {
		out[i] = p.ID
	}
	return out
}
