package db

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/sqlite"
	"gorm.io/gorm"
)

// A project from before the setting does not notify the coordinator about
// PR conflicts, and neither does a new one; one turned on stays on.
func TestNotifyPRConflictsOfOldAndNewProjects(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.db")
	store, err := Open(path)
	require.NoError(t, err)
	fresh := &Project{Name: "New"}
	require.NoError(t, store.CreateProjectWithMain(fresh, &Thread{Origin: "user"}, ""))
	old := &Project{Name: "Old"}
	require.NoError(t, store.CreateProjectWithMain(old, &Thread{Origin: "user"}, ""))
	on := &Project{Name: "On", NotifyPRConflicts: true}
	require.NoError(t, store.CreateProjectWithMain(on, &Thread{Origin: "user"}, ""))
	require.NoError(t, store.Close())

	g, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, g.Exec("UPDATE projects SET notify_pr_conflicts = NULL WHERE id = ?", old.ID).Error)
	sqlDB, err := g.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())

	store, err = Open(path)
	require.NoError(t, err)
	defer store.Close()
	get := func(id string) bool {
		p, err := store.GetProject(id)
		require.NoError(t, err)
		return p.NotifyPRConflicts
	}
	assert.False(t, get(fresh.ID))
	assert.False(t, get(old.ID))
	assert.True(t, get(on.ID))
	var nulls int64
	require.NoError(t, store.db.Raw("SELECT COUNT(*) FROM projects WHERE notify_pr_conflicts IS NULL").Scan(&nulls).Error)
	assert.Zero(t, nulls)
}
