package project

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// Two settings edits of one project, each from its own page, change different
// fields. Each reads the row under the project's settings lock, so neither
// writes its older copy over the other's field.
func TestConcurrentUpdatesOfOneProjectBothLand(t *testing.T) {
	svc, store := newSaveFixture(t)
	p := newSavedProject(t, svc, store)
	ctx := context.Background()
	for i := 1; i <= 20; i++ {
		goal, limit := fmt.Sprintf("goal %d", i), 1+i%8
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, err := svc.UpdateProject(ctx, p.ID, UpdateProjectRequest{Goal: &goal})
			assert.NoError(t, err)
		}()
		go func() {
			defer wg.Done()
			_, err := svc.UpdateProject(ctx, p.ID, UpdateProjectRequest{MaxRunningThreads: &limit})
			assert.NoError(t, err)
		}()
		wg.Wait()
		got, err := store.GetProject(p.ID)
		require.NoError(t, err)
		require.Equal(t, goal, got.Goal, "round %d", i)
		require.Equal(t, limit, got.MaxRunningThreads, "round %d", i)
	}
}

// The handler answers by the kind of error: a store failure (a missing project
// among them) as the store says, a moved primary directory as a conflict, and
// a refused value as the caller's mistake, in words.
func TestUpdateProjectErrorKinds(t *testing.T) {
	svc, store := newSaveFixture(t)
	p := newSavedProject(t, svc, store)
	ctx := context.Background()

	name := "x"
	_, err := svc.UpdateProject(ctx, "missing", UpdateProjectRequest{Name: &name})
	var se *StoreError
	require.ErrorAs(t, err, &se)
	assert.ErrorIs(t, err, db.ErrNotFound)

	_, err = svc.UpdateProject(ctx, p.ID, UpdateProjectRequest{PrimaryDirectoryMode: &DirectorySpec{Path: "/not/the/primary", WorkspaceMode: db.WorkspaceShared}})
	assert.ErrorIs(t, err, ErrDirectoriesChanged)

	empty, effort := " ", "extreme"
	_, err = svc.UpdateProject(ctx, p.ID, UpdateProjectRequest{Name: &empty})
	assert.EqualError(t, err, "name cannot be empty")
	_, err = svc.UpdateProject(ctx, p.ID, UpdateProjectRequest{ThreadEffort: &effort})
	assert.EqualError(t, err, "unknown effort level")
	assert.False(t, errors.As(err, &se), "a refused value is not a store failure")

	got, err := store.GetProject(p.ID)
	require.NoError(t, err)
	assert.Equal(t, "Demo", got.Name, "a refused request saves nothing")
}

func TestUpdateDefaultsRefusesWhatIsPerProject(t *testing.T) {
	svc, _ := newSaveFixture(t)
	name := "x"
	_, err := svc.UpdateDefaults(context.Background(), UpdateProjectRequest{Name: &name})
	assert.EqualError(t, err, "only settings that carry over to new projects can be defaults")

	limit := 3
	d, err := svc.UpdateDefaults(context.Background(), UpdateProjectRequest{MaxRunningThreads: &limit})
	require.NoError(t, err)
	assert.Equal(t, 3, d.MaxRunningThreads)
	saved, err := svc.Defaults()
	require.NoError(t, err)
	assert.Equal(t, 3, saved.MaxRunningThreads)
}

func TestResetThreadModelsOnlyOnAnActiveProject(t *testing.T) {
	svc, store := newSaveFixture(t)
	p := newSavedProject(t, svc, store)
	ctx := context.Background()

	_, err := svc.ResetProjectThreadModels(ctx, p.ID, nil)
	require.NoError(t, err, "a preview of an active project")

	archived := true
	_, err = svc.UpdateProject(ctx, p.ID, UpdateProjectRequest{Archived: &archived})
	require.NoError(t, err)
	_, err = svc.ResetProjectThreadModels(ctx, p.ID, nil)
	assert.ErrorIs(t, err, ErrResetNotActive)
}
