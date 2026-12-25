package session

import (
	"os"
	"path/filepath"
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

// ReadLocalSession reads a session only from the given working folder's history.
func (s *Store) ReadLocalSession(folder, id string) ([]byte, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(s.resolveProjectPath(folder), id+".jsonl"))
}
