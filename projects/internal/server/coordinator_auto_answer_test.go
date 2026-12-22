package server

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// Turning the coordinator's auto-answer on over the settings API stamps when,
// so only cards asked from then on are answered; changing the delay while on
// keeps the stamp, and turning it off and on again moves it.
func TestCoordinatorAutoAnswerPatchStampsTurningOn(t *testing.T) {
	store, c := newServer(t, nil)
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Auto"}, &p))
	since := func() *time.Time {
		got, err := store.GetProject(p.ID)
		require.NoError(t, err)
		return got.CoordinatorAutoAnswerSince
	}
	assert.Nil(t, since(), "off by default, no stamp")

	var view db.Project
	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"coordinator_auto_answer": "delay"}, &view))
	first := since()
	require.NotNil(t, first)
	require.NotNil(t, view.CoordinatorAutoAnswerSince, "the project view carries the stamp")

	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"coordinator_auto_answer": "now"}, nil))
	assert.True(t, since().Equal(*first), "delay to now is not a new turn-on")

	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"coordinator_auto_answer": "off"}, nil))
	time.Sleep(2 * time.Millisecond)
	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"coordinator_auto_answer": "delay:10"}, nil))
	require.NotNil(t, since())
	assert.True(t, since().After(*first), "on again counts from the latest turn-on")
}
