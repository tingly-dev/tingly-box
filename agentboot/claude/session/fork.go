package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

// ForkFile copies the session transcript at src to dir/<newID>.jsonl under a
// new id, as Claude Code's --fork-session does: every line's "sessionId" is
// rewritten to newID and everything else is kept. The source is only read.
// A last line without its newline (a write in progress) is left out, so the
// copy ends on a whole entry. The copy is never written over an existing
// file. It returns the path written.
func ForkFile(src, dir, newID string) (string, error) {
	if _, err := uuid.Parse(newID); err != nil {
		return "", fmt.Errorf("session id %q: %w", newID, err)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	if i := bytes.LastIndexByte(data, '\n'); i >= 0 {
		data = data[:i+1]
	} else {
		data = nil
	}
	var out bytes.Buffer
	out.Grow(len(data))
	for len(data) > 0 {
		i := bytes.IndexByte(data, '\n')
		line := data[:i]
		data = data[i+1:]
		out.Write(renameLine(line, newID))
		out.WriteByte('\n')
	}
	if out.Len() == 0 {
		return "", errors.New("the session has no entries yet")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	dst := filepath.Join(dir, newID+".jsonl")
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	if _, err := f.Write(out.Bytes()); err != nil {
		f.Close()
		os.Remove(dst)
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(dst)
		return "", err
	}
	return dst, nil
}

// renameLine sets one JSONL entry's sessionId to id. A line that is not a
// JSON object, or has no sessionId, is kept as it is.
func renameLine(line []byte, id string) []byte {
	var row map[string]json.RawMessage
	if json.Unmarshal(line, &row) != nil {
		return line
	}
	if _, ok := row["sessionId"]; !ok {
		return line
	}
	row["sessionId"], _ = json.Marshal(id)
	b, err := json.Marshal(row)
	if err != nil {
		return line
	}
	return b
}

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
