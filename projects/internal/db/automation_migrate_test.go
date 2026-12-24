package db

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/sqlite"
	"gorm.io/gorm"
)

// A database from before the automation columns opens cleanly, with
// auto-start off and the thread auto-answer default empty (what threads did
// before).
func TestAutomationColumnsMigrateToOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.db")
	store, err := Open(path)
	require.NoError(t, err)
	p := &Project{Name: "P", Type: ProjectProject}
	require.NoError(t, store.CreateProject(p))
	require.NoError(t, store.Close())

	g, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, g.Exec("ALTER TABLE projects DROP COLUMN auto_start_requests").Error)
	require.NoError(t, g.Exec("ALTER TABLE projects DROP COLUMN thread_auto_answer").Error)
	sqlDB, err := g.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())

	store, err = Open(path)
	require.NoError(t, err)
	defer store.Close()
	got, err := store.GetProject(p.ID)
	require.NoError(t, err, "an old row reads without the new columns")
	assert.False(t, got.AutoStartRequests)
	assert.Empty(t, got.ThreadAutoAnswer)
}
