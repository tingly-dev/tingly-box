package session

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

// ReadLocalSession reads a session only from the given working folder's history.
func (s *Store) ReadLocalSession(folder, id string) ([]byte, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(s.resolveProjectPath(folder), id+".jsonl"))
}

// CopyLocalSession copies session id of folder's history to newID, next to it,
// the way claude --fork-session does: the same conversation under an id of its
// own, which `claude --resume newID` in folder goes on with while the original
// is left untouched. Every line's sessionId becomes newID (nothing else in a
// line changes), a last line still being written is left out, and the
// session's own directory (its subagents' transcripts) is copied too. It never
// overwrites: newID must not exist yet.
func (s *Store) CopyLocalSession(folder, id, newID string) error {
	if uuid.Validate(id) != nil || uuid.Validate(newID) != nil {
		return fmt.Errorf("copy session: %q or %q is not a session id", id, newID)
	}
	dir := s.resolveProjectPath(folder)
	data, err := os.ReadFile(filepath.Join(dir, id+".jsonl"))
	if err != nil {
		return err
	}
	if i := bytes.LastIndexByte(data, '\n'); i < len(data)-1 {
		data = data[:i+1]
	}
	rename := func(b []byte) []byte {
		return bytes.ReplaceAll(b, []byte(`"sessionId":"`+id+`"`), []byte(`"sessionId":"`+newID+`"`))
	}
	if err := writeNew(filepath.Join(dir, newID+".jsonl"), rename(data)); err != nil {
		return err
	}
	src := filepath.Join(dir, id)
	if info, err := os.Stat(src); err != nil || !info.IsDir() {
		return nil
	}
	dst := filepath.Join(dir, newID)
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(to, 0o700)
		case !d.Type().IsRegular():
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.HasSuffix(path, ".jsonl") {
			b = rename(b)
		}
		return writeNew(to, b)
	})
	if err != nil {
		// Half a copy is no copy.
		s.RemoveLocalSession(folder, newID)
	}
	return err
}

// RemoveLocalSession removes a copy CopyLocalSession made (an import that
// failed after it), with its directory.
func (s *Store) RemoveLocalSession(folder, id string) {
	if uuid.Validate(id) != nil {
		return
	}
	dir := s.resolveProjectPath(folder)
	_ = os.Remove(filepath.Join(dir, id+".jsonl"))
	_ = os.RemoveAll(filepath.Join(dir, id))
}

// writeNew writes data to path, which must not exist, readable by its owner
// only, as Claude Code keeps its transcripts.
func writeNew(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	return f.Close()
}
