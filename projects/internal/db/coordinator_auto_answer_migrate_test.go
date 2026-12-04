package db

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// A database from before the coordinator auto-answer column opens cleanly:
// the column is added, old rows read as empty, and empty is off — nothing is
// turned on for them.
func TestCoordinatorAutoAnswerColumnMigratesToOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.db")
	store, err := Open(path)
	require.NoError(t, err)
	p := &Project{Name: "P", Type: ProjectProject}
	require.NoError(t, store.CreateProject(p))
	require.NoError(t, store.Close())

	g, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, g.Exec("ALTER TABLE projects DROP COLUMN coordinator_auto_answer").Error)
	sqlDB, err := g.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())

	store, err = Open(path)
	require.NoError(t, err)
	defer store.Close()
	got, err := store.GetProject(p.ID)
	require.NoError(t, err, "an old row reads without the new column")
	assert.Empty(t, got.CoordinatorAutoAnswer, "empty is off, so an old project never auto-answers")
}
