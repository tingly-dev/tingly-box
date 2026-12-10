package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

func TestFolderSessionPinAndPermanentDeletionHTTP(t *testing.T) {
	store, c := newServer(t, nil)
	p, err := store.OpenFolder(t.TempDir(), "")
	require.NoError(t, err)
	th := &db.Thread{ProjectID: p.ID, Agent: db.AgentClaudeCode, Cwd: p.Path, Status: db.ThreadIdle, Title: "keep"}
	require.NoError(t, store.CreateThread(th))
	var failure map[string]any
	var folder db.Project
	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"starred": true}, &folder))
	assert.Equal(t, p.UpdatedAt.UTC(), folder.UpdatedAt.UTC(), "a workdir pin must not count as activity")
	require.Equal(t, 409, c.do("DELETE", "/projects/"+p.ID+"/workdir", map[string]any{"session_ids": []string{th.ID}}, &failure))
	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"starred": false}, &folder))
	require.Equal(t, 400, c.do("PUT", "/threads/"+th.ID+"/pin", map[string]any{}, &failure))
	var pinned db.Thread
	require.Equal(t, 200, c.do("PUT", "/threads/"+th.ID+"/pin", map[string]any{"pinned": true}, &pinned))
	assert.True(t, pinned.Pinned)
	assert.Equal(t, th.UpdatedAt.UTC(), pinned.UpdatedAt.UTC())
	require.Equal(t, 409, c.do("DELETE", "/threads/"+th.ID, nil, &failure))
	assert.Contains(t, failure["error"], "unpin")
	require.Equal(t, 409, c.do("DELETE", "/projects/"+p.ID+"/workdir", map[string]any{"session_ids": []string{th.ID}}, &failure))
	require.Equal(t, 200, c.do("PUT", "/threads/"+th.ID+"/pin", map[string]any{"pinned": false}, &pinned))
	var ok map[string]any
	require.Equal(t, 200, c.do("DELETE", "/threads/"+th.ID, nil, &ok))
	require.Equal(t, 404, c.do("GET", "/threads/"+th.ID, nil, &failure))
	keep := filepath.Join(p.Path, "keep")
	require.NoError(t, os.WriteFile(keep, []byte("original"), 0o600))
	require.Equal(t, 400, c.do("DELETE", "/projects/"+p.ID+"/workdir", nil, &failure), "confirmation is mandatory")
	require.Equal(t, 409, c.do("DELETE", "/projects/"+p.ID+"/workdir", map[string]any{"session_ids": []string{th.ID}}, &failure), "stale confirmation is refused")
	require.Equal(t, 200, c.do("DELETE", "/projects/"+p.ID+"/workdir", map[string]any{"session_ids": []string{}}, &ok))
	assert.FileExists(t, keep)
	_, err = store.GetProject(p.ID)
	require.ErrorIs(t, err, db.ErrNotFound)
}
