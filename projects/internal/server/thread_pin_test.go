package server

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// A thread's pin lives on the backend: POST pin/unpin store it, the thread
// reads it back, and pinning is a metadata edit (updated_at stays put).
func TestThreadPinIsStoredAndReadBack(t *testing.T) {
	_, c := newServer(t, quietAgents())
	var f db.Project
	require.Equal(t, http.StatusOK, c.do("POST", "/projects", map[string]any{"type": "folder", "path": t.TempDir()}, &f))
	var th db.Thread
	require.Equal(t, http.StatusCreated, c.do("POST", "/projects/"+f.ID+"/threads", map[string]any{"content": "look around"}, &th))
	updatedAt := th.UpdatedAt

	var pinned db.Thread
	require.Equal(t, http.StatusOK, c.do("POST", "/projects/threads/"+th.ID+"/pin", nil, &pinned))
	require.NotNil(t, pinned.PinnedAt)

	var detail struct {
		Thread db.Thread `json:"thread"`
	}
	require.Equal(t, http.StatusOK, c.do("GET", "/projects/threads/"+th.ID, nil, &detail))
	require.NotNil(t, detail.Thread.PinnedAt, "the pin is stored")
	assert.Equal(t, updatedAt.Unix(), detail.Thread.UpdatedAt.Unix(), "a pin is metadata: updated_at does not move")

	// Fresh structs for the unpin response and the read: `pinned_at` is
	// omitted when nil, so decoding into a struct that holds it would keep it.
	var unpinned db.Thread
	require.Equal(t, http.StatusOK, c.do("POST", "/projects/threads/"+th.ID+"/unpin", nil, &unpinned))
	assert.Nil(t, unpinned.PinnedAt)
	var after struct {
		Thread db.Thread `json:"thread"`
	}
	require.Equal(t, http.StatusOK, c.do("GET", "/projects/threads/"+th.ID, nil, &after))
	assert.Nil(t, after.Thread.PinnedAt, "unpinning is stored too")
}

// A project's main thread is its conversation, not a row of the Overview, so
// it cannot be pinned. Project workers are not created by the API, which is
// why the pin itself is exercised on a folder's thread above.
func TestMainThreadCannotBePinned(t *testing.T) {
	_, c := newServer(t, quietAgents())
	var p db.Project
	require.Equal(t, http.StatusCreated, c.do("POST", "/projects", map[string]any{"name": "Demo"}, &p))
	require.NotEmpty(t, p.MainThreadID)
	var e map[string]any
	assert.Equal(t, http.StatusBadRequest, c.do("POST", "/projects/threads/"+p.MainThreadID+"/pin", nil, &e))
	assert.Equal(t, http.StatusBadRequest, c.do("POST", "/projects/threads/"+p.MainThreadID+"/unpin", nil, &e))
}
