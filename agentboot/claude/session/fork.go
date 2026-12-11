package session

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

// FindFile is where a session's transcript lives under configDir (Claude
// Code's config directory): first the directory of cwd, where Claude Code
// writes it, then any other project directory (a transcript Claude Code put
// under an older directory name). Empty when there is none.
func FindFile(configDir, cwd, id string) string {
	if _, err := uuid.Parse(id); err != nil {
		return ""
	}
	projects := filepath.Join(configDir, "projects")
	if cwd != "" {
		p := filepath.Join(projects, ProjectDirName(cwd), id+".jsonl")
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	matches, _ := filepath.Glob(filepath.Join(projects, "*", id+".jsonl"))
	for _, p := range matches {
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// LastMessageID is the id ("uuid") of the last user or assistant entry of
// the transcript at path, what --resume-session-at takes to cut a resumed
// conversation there. A last line still being written is not read. Empty
// when there is none or the file cannot be read.
func LastMessageID(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	last := ""
	r := bufio.NewReaderSize(f, 64<<10)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			// No newline: the end of the file, or a line still being written.
			return last
		}
		var row struct {
			Type string `json:"type"`
			UUID string `json:"uuid"`
		}
		if json.Unmarshal(line, &row) == nil && row.UUID != "" && (row.Type == "user" || row.Type == "assistant") {
			last = row.UUID
		}
	}
}
