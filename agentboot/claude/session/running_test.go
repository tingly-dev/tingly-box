package session

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

// writeRegistry writes Claude Code's record of a running session the way
// 2.1.259 does: <config>/sessions/<pid>.json.
func writeRegistry(t *testing.T, config string, pid int, sessionID, procStart string) {
	t.Helper()
	dir := filepath.Join(config, "sessions")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	b, err := json.Marshal(map[string]any{"pid": pid, "sessionId": sessionID, "cwd": "/work", "procStart": procStart, "kind": "interactive"})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, strconv.Itoa(pid)+".json"), b, 0o600))
}

func TestRunningFindsALiveProcessByItsSession(t *testing.T) {
	config := t.TempDir()
	writeRegistry(t, config, os.Getpid(), "live-session", processStart(os.Getpid()))
	require.Equal(t, map[string]int{"live-session": os.Getpid()}, Running(config))
}

func TestRunningSkipsAProcessThatExited(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	require.NoError(t, cmd.Run())
	config := t.TempDir()
	// A process killed hard leaves its file behind.
	writeRegistry(t, config, cmd.Process.Pid, "gone", "")
	require.Empty(t, Running(config))
}

func TestRunningSkipsAReusedPid(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("process start times are read from /proc")
	}
	config := t.TempDir()
	writeRegistry(t, config, os.Getpid(), "old-owner", "1")
	require.Empty(t, Running(config))
}

func TestRunningWithoutARegistry(t *testing.T) {
	require.Empty(t, Running(filepath.Join(t.TempDir(), "missing")))
}

func TestConfigDirFollowsClaudeConfigDir(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "/elsewhere")
	require.Equal(t, "/elsewhere", ConfigDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	require.Equal(t, filepath.Join(home, ".claude"), ConfigDir())
}
