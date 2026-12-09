package session

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	oldID = "7a0f2838-e090-4ef1-a358-ddbdaef7042b"
	newID = "11111111-2222-4333-8444-555555555555"
)

func TestCopyLocalSessionGivesTheCopyItsOwnID(t *testing.T) {
	projects := t.TempDir()
	s, err := NewStore(projects)
	require.NoError(t, err)
	dir := s.GetProjectSessionsDir("/work")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, oldID, "subagents"), 0o755))
	original := `{"type":"user","sessionId":"` + oldID + `","cwd":"/work","message":{"content":"mentions ` + oldID + `"}}
{"type":"assistant","sessionId":"` + oldID + `","message":{"content":[{"type":"text","text":"ok"}]}}
{"type":"assistant","sessionId":"` + oldID + `","message":{"content":[{"type":"te`
	require.NoError(t, os.WriteFile(filepath.Join(dir, oldID+".jsonl"), []byte(original), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, oldID, "subagents", "agent-a.jsonl"), []byte(`{"sessionId":"`+oldID+`"}`+"\n"), 0o600))

	require.NoError(t, s.CopyLocalSession("/work", oldID, newID))

	got, err := os.ReadFile(filepath.Join(dir, newID+".jsonl"))
	require.NoError(t, err)
	// The session id of every line is the copy's; what the conversation says
	// is left alone, and a line still being written is not copied.
	require.Equal(t, `{"type":"user","sessionId":"`+newID+`","cwd":"/work","message":{"content":"mentions `+oldID+`"}}
{"type":"assistant","sessionId":"`+newID+`","message":{"content":[{"type":"text","text":"ok"}]}}
`, string(got))
	sub, err := os.ReadFile(filepath.Join(dir, newID, "subagents", "agent-a.jsonl"))
	require.NoError(t, err)
	require.Equal(t, `{"sessionId":"`+newID+`"}`+"\n", string(sub))
	kept, err := os.ReadFile(filepath.Join(dir, oldID+".jsonl"))
	require.NoError(t, err)
	require.Equal(t, original, string(kept), "the original is not touched")
	info, err := os.Stat(filepath.Join(dir, newID+".jsonl"))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

func TestCopyLocalSessionNeverOverwrites(t *testing.T) {
	s, err := NewStore(t.TempDir())
	require.NoError(t, err)
	dir := s.GetProjectSessionsDir("/work")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, oldID+".jsonl"), []byte(`{"sessionId":"`+oldID+`"}`+"\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, newID+".jsonl"), []byte("taken\n"), 0o600))
	require.Error(t, s.CopyLocalSession("/work", oldID, newID))
	got, _ := os.ReadFile(filepath.Join(dir, newID+".jsonl"))
	require.Equal(t, "taken\n", string(got))
	require.Error(t, s.CopyLocalSession("/work", "not-a-uuid", newID))
	require.Error(t, s.CopyLocalSession("/work", newID, "../x"))
}

// Older Claude Code versions named a directory's history differently (only the
// separators replaced) and may space the JSON: such a session is found, and
// its copy goes where today's `claude --resume` looks.
func TestCopyLocalSessionFromALegacyDirectory(t *testing.T) {
	projects := t.TempDir()
	s, err := NewStore(projects)
	require.NoError(t, err)
	folder := "/work/my.app_v2"
	legacy := filepath.Join(projects, "-work-my.app_v2")
	require.NotEqual(t, legacy, s.GetProjectSessionsDir(folder))
	require.NoError(t, os.MkdirAll(legacy, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(legacy, oldID+".jsonl"), []byte(`{"type": "user", "sessionId": "`+oldID+`", "message": {"content": "hi"}}
{"type":"assistant","session_id":"`+oldID+`","message":{"content":"yo"}}
`), 0o600))

	require.Equal(t, []string{s.GetProjectSessionsDir(folder), legacy}, s.LocalSessionDirs(folder))
	data, err := s.ReadLocalSession(folder, oldID)
	require.NoError(t, err)
	require.Contains(t, string(data), "hi")

	require.NoError(t, s.CopyLocalSession(folder, oldID, newID))
	got, err := os.ReadFile(filepath.Join(s.GetProjectSessionsDir(folder), newID+".jsonl"))
	require.NoError(t, err)
	require.Equal(t, `{"type": "user", "sessionId":"`+newID+`", "message": {"content": "hi"}}
{"type":"assistant","session_id":"`+newID+`","message":{"content":"yo"}}
`, string(got))
}

func TestLocalSessionDirsListsOnlyWhatExists(t *testing.T) {
	s, err := NewStore(t.TempDir())
	require.NoError(t, err)
	// Today's directory is always first, whether or not it exists yet.
	require.Equal(t, []string{s.GetProjectSessionsDir("/work/app")}, s.LocalSessionDirs("/work/app"))
}
