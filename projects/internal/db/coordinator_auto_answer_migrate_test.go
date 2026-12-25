package db

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/sqlite"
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

// A project that had auto-answer on before the enable time was stored counts
// from the upgrade: its waiting cards stay for the user. Off projects get no
// stamp, and a stamp already there is kept.
func TestCoordinatorAutoAnswerSinceBackfilledForProjectsAlreadyOn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.db")
	store, err := Open(path)
	require.NoError(t, err)
	on := &Project{Name: "On", Type: ProjectProject, CoordinatorAutoAnswer: "delay"}
	off := &Project{Name: "Off", Type: ProjectProject}
	stamped := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	kept := &Project{Name: "Kept", Type: ProjectProject, CoordinatorAutoAnswer: "now", CoordinatorAutoAnswerSince: &stamped}
	for _, p := range []*Project{on, off, kept} {
		require.NoError(t, store.CreateProject(p))
	}
	require.NoError(t, store.Close())

	g, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, g.Exec("ALTER TABLE projects DROP COLUMN coordinator_auto_answer_since").Error)
	require.NoError(t, g.Exec("ALTER TABLE projects ADD COLUMN coordinator_auto_answer_since datetime").Error)
	require.NoError(t, g.Exec("UPDATE projects SET coordinator_auto_answer_since = ? WHERE id = ?", stamped, kept.ID).Error)
	sqlDB, err := g.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())

	before := time.Now()
	store, err = Open(path)
	require.NoError(t, err)
	defer store.Close()
	got, err := store.GetProject(on.ID)
	require.NoError(t, err)
	require.NotNil(t, got.CoordinatorAutoAnswerSince, "an on project is stamped at the upgrade")
	assert.False(t, got.CoordinatorAutoAnswerSince.Before(before.Add(-time.Second)))
	got, err = store.GetProject(off.ID)
	require.NoError(t, err)
	assert.Nil(t, got.CoordinatorAutoAnswerSince)
	got, err = store.GetProject(kept.ID)
	require.NoError(t, err)
	require.NotNil(t, got.CoordinatorAutoAnswerSince)
	assert.True(t, got.CoordinatorAutoAnswerSince.Equal(stamped), "an existing stamp is kept")
}
