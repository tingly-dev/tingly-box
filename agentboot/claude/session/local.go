package session

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// LocalSessionDirs are the directories folder's history may be in: today's
// (first, whether or not it exists), then the existing ones older Claude Code
// versions named differently (only path separators replaced; the whole name
// before long names were cut at 200 characters).
func (s *Store) LocalSessionDirs(folder string) []string {
	current := s.resolveProjectPath(folder)
	out := []string{current}
	abs, err := filepath.Abs(folder)
	if err != nil {
		return out
	}
	for _, name := range []string{
		strings.NewReplacer("/", "-", `\`, "-", ":", "-").Replace(abs),
		notAlnum.ReplaceAllString(abs, "-"),
	} {
		dir := filepath.Join(s.projectsDir, name)
		if slices.Contains(out, dir) {
			continue
		}
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			out = append(out, dir)
		}
	}
	return out
}

// FindLocalSession is the file of session id of folder's history, in today's
// directory or an older Claude Code's.
func (s *Store) FindLocalSession(folder, id string) (string, error) {
	if _, err := uuid.Parse(id); err != nil {
		return "", err
	}
	var first error
	for _, dir := range s.LocalSessionDirs(folder) {
		path := filepath.Join(dir, id+".jsonl")
		_, err := os.Stat(path)
		if err == nil {
			return path, nil
		}
		if first == nil {
			first = err
		}
	}
	return "", first
}

// ReadLocalSession reads a session only from the given working folder's history.
func (s *Store) ReadLocalSession(folder, id string) ([]byte, error) {
	path, err := s.FindLocalSession(folder, id)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// CopyLocalSession copies session id of folder's history to newID in today's
// directory of folder (where `claude --resume newID` in folder looks, even for
// a session an older Claude Code kept elsewhere), the way claude
// --fork-session does: the same conversation under an id of its own, while the
// original is left untouched. Every line's sessionId (or session_id) becomes
// newID (nothing else in a line changes), a last line still being written is
// left out, and the session's own directory (its subagents' transcripts) is
// copied too. It never overwrites: newID must not exist yet.
func (s *Store) CopyLocalSession(folder, id, newID string) error {
	if uuid.Validate(id) != nil || uuid.Validate(newID) != nil {
		return fmt.Errorf("copy session: %q or %q is not a session id", id, newID)
	}
	from, err := s.FindLocalSession(folder, id)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	dir := s.resolveProjectPath(folder)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if i := bytes.LastIndexByte(data, '\n'); i < len(data)-1 {
		data = data[:i+1]
	}
	idKey := regexp.MustCompile(`"(sessionId|session_id)"\s*:\s*"` + regexp.QuoteMeta(id) + `"`)
	rename := func(b []byte) []byte {
		return idKey.ReplaceAll(b, []byte(`"${1}":"`+newID+`"`))
	}
	if err := writeNew(filepath.Join(dir, newID+".jsonl"), rename(data)); err != nil {
		return err
	}
	src := filepath.Join(filepath.Dir(from), id)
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
