package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/claude/session"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// The import answers the dialog can act on: 409 for a session open in a
// terminal (and import anyway with force), 400 for a worktree directory.
func TestLocalSessionImportOverHTTP(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	folder, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	const id = "7a0f2838-e090-4ef1-a358-ddbdaef7042b"
	historyDir := filepath.Join(home, ".claude", "projects", session.ProjectDirName(folder))
	require.NoError(t, os.MkdirAll(historyDir, 0o755))
	path := filepath.Join(historyDir, id+".jsonl")
	require.NoError(t, os.WriteFile(path, []byte(`{"type":"user","timestamp":"2026-01-01T00:00:00Z","message":{"content":"hello"}}`+"\n"), 0o644))
	old := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(path, old, old))
	sessions := filepath.Join(home, ".claude", "sessions")
	require.NoError(t, os.MkdirAll(sessions, 0o700))
	rec, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "sessionId": id})
	require.NoError(t, os.WriteFile(filepath.Join(sessions, strconv.Itoa(os.Getpid())+".json"), rec, 0o600))

	_, c := newServer(t, quietAgents())
	var f db.Project
	require.Equal(t, 200, c.do("POST", "/projects", map[string]any{"type": "folder", "path": folder}, &f))
	var list struct {
		Dir      string `json:"dir"`
		Sessions []struct {
			SessionID string `json:"session_id"`
			Title     string `json:"title"`
			Live      bool   `json:"live"`
			Pid       int    `json:"pid"`
		} `json:"sessions"`
	}
	require.Equal(t, 200, c.do("GET", "/projects/"+f.ID+"/local-sessions", nil, &list))
	require.Equal(t, folder, list.Dir)
	require.Len(t, list.Sessions, 1)
	require.True(t, list.Sessions[0].Live)
	require.Equal(t, os.Getpid(), list.Sessions[0].Pid)

	var refused struct {
		Error string `json:"error"`
	}
	require.Equal(t, 409, c.do("POST", "/projects/"+f.ID+"/local-sessions", map[string]any{"session_id": id}, &refused))
	require.Contains(t, refused.Error, "still open in Claude Code")
	var th db.Thread
	require.Equal(t, 200, c.do("POST", "/projects/"+f.ID+"/local-sessions", map[string]any{"session_id": id, "force": true}, &th))
	require.Equal(t, id, th.ImportedFrom)
	require.NotEqual(t, id, th.SessionID, "the thread goes on with a copy")
	require.Equal(t, "hello", th.Title)

	var p db.Project
	repo := gitRepo(t)
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "P", "repos": []string{repo}}, &p))
	require.Equal(t, 400, c.do("GET", "/projects/"+p.ID+"/local-sessions", nil, &refused))
	require.Contains(t, refused.Error, "shared")
}
