package db

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// Only the user approves merges in a project from before the setting, and in
// a new one; a project that turned it on keeps it.
func TestCoordinatorApprovesMergeOfOldAndNewProjects(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.db")
	store, err := Open(path)
	require.NoError(t, err)
	fresh := &Project{Name: "New"}
	require.NoError(t, store.CreateProjectWithMain(fresh, &Thread{Origin: "user"}, ""))
	old := &Project{Name: "Old"}
	require.NoError(t, store.CreateProjectWithMain(old, &Thread{Origin: "user"}, ""))
	on := &Project{Name: "On", CoordinatorApprovesMerge: true}
	require.NoError(t, store.CreateProjectWithMain(on, &Thread{Origin: "user"}, ""))
	require.NoError(t, store.Close())

	g, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, g.Exec("UPDATE projects SET coordinator_approves_merge = NULL WHERE id = ?", old.ID).Error)
	sqlDB, err := g.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())

	store, err = Open(path)
	require.NoError(t, err)
	defer store.Close()
	get := func(id string) bool {
		p, err := store.GetProject(id)
		require.NoError(t, err)
		return p.CoordinatorApprovesMerge
	}
	assert.False(t, get(fresh.ID))
	assert.False(t, get(old.ID))
	assert.True(t, get(on.ID))
	var nulls int64
	require.NoError(t, store.db.Raw("SELECT COUNT(*) FROM projects WHERE coordinator_approves_merge IS NULL").Scan(&nulls).Error)
	assert.Zero(t, nulls)
}
