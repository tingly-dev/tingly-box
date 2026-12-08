package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// ConfigDir is the directory Claude Code keeps its state in: CLAUDE_CONFIG_DIR,
// else ~/.claude.
func ConfigDir() string {
	if dir := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".claude"
	}
	return filepath.Join(home, ".claude")
}

// Running returns the sessions Claude Code processes on this machine have
// open, session id to pid. An interactive Claude Code (2.1 and later) records
// itself in <config>/sessions/<pid>.json ({"pid", "sessionId", "procStart",
// ...}) and removes the file when it exits; a file whose process is gone (one
// killed hard), or whose pid now names another process, is skipped. A Claude
// Code run with -p, or one older than the registry, is not listed.
func Running(configDir string) map[string]int {
	out := map[string]int{}
	entries, err := os.ReadDir(filepath.Join(configDir, "sessions"))
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(configDir, "sessions", e.Name()))
		if err != nil {
			continue
		}
		var rec struct {
			Pid       int    `json:"pid"`
			SessionID string `json:"sessionId"`
			ProcStart string `json:"procStart"`
		}
		if json.Unmarshal(b, &rec) != nil || rec.Pid <= 0 || rec.SessionID == "" {
			continue
		}
		if processAlive(rec.Pid, rec.ProcStart) {
			out[rec.SessionID] = rec.Pid
		}
	}
	return out
}
