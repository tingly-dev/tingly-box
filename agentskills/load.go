package agentskills

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Dir is one directory to read. Flat selects the legacy command layout: each
// <dir>/*.md file is a skill named by its stem. Otherwise each subdirectory
// that contains a SKILL.md is a skill, named by its frontmatter (or the
// directory when the frontmatter has no name).
type Dir struct {
	Path   string
	Source Source
	Flat   bool
}

// Loader reads a set of directories, deduplicates by name (the first directory
// wins) and reuses the parse of a file whose size and modification time have
// not changed. Calling List again therefore picks up edits made on disk — the
// watch — without rereading unchanged files.
type Loader struct {
	mu    sync.Mutex
	dirs  []Dir
	cache map[string]fileState
}

type fileState struct {
	mod   time.Time
	size  int64
	skill Skill
	err   error
}

// NewLoader reads dirs in precedence order (the first to define a name wins).
func NewLoader(dirs ...Dir) *Loader {
	return &Loader{dirs: dirs, cache: make(map[string]fileState)}
}

// SetDirs replaces the directories and forgets the cache.
func (l *Loader) SetDirs(dirs ...Dir) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.dirs = dirs
	l.cache = make(map[string]fileState)
}

// List returns every skill, sorted by name. A file that cannot be parsed is
// left out and its problem returned; one bad file never hides the others.
func (l *Loader) List() ([]Skill, []error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	seen := make(map[string]bool)
	var out []Skill
	var problems []error
	for _, d := range l.dirs {
		found, errs := l.scan(d)
		problems = append(problems, errs...)
		for _, s := range found {
			if seen[s.Name] {
				problems = append(problems, fmt.Errorf("skill %q in %s: a higher-precedence source already uses the name", s.Name, d.Source))
				continue
			}
			seen[s.Name] = true
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, problems
}

// Get returns the skill with this name.
func (l *Loader) Get(name string) (Skill, bool) {
	list, _ := l.List()
	for _, s := range list {
		if s.Name == name {
			return s, true
		}
	}
	return Skill{}, false
}

// scan reads one directory and returns its skills, sorted by path so the
// result is stable when two entries somehow carry the same name.
func (l *Loader) scan(d Dir) ([]Skill, []error) {
	entries, err := os.ReadDir(d.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, []error{fmt.Errorf("read %s: %w", d.Path, err)}
	}
	paths := make([]string, 0, len(entries))
	names := make(map[string]string, len(entries)) // file path -> fallback name
	if d.Flat {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
				continue
			}
			name := strings.TrimSuffix(e.Name(), ".md")
			if CheckName(name) != nil {
				continue
			}
			path := filepath.Join(d.Path, e.Name())
			paths = append(paths, path)
			names[path] = name
		}
	} else {
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			dir := filepath.Join(d.Path, e.Name())
			info, statErr := os.Stat(dir)
			if statErr != nil || !info.IsDir() {
				continue
			}
			file := filepath.Join(dir, SkillFile)
			if _, statErr := os.Stat(file); statErr != nil {
				continue
			}
			paths = append(paths, file)
			names[file] = e.Name()
		}
	}
	sort.Strings(paths)

	out := make([]Skill, 0, len(paths))
	var problems []error
	for _, path := range paths {
		s, err := l.parse(path, d, names[path])
		if err != nil {
			problems = append(problems, err)
			continue
		}
		out = append(out, s)
	}
	return out, problems
}

// parse reads a file, reusing the cached result when the file is unchanged.
func (l *Loader) parse(path string, d Dir, fallback string) (Skill, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Skill{}, fmt.Errorf("stat %s: %w", path, err)
	}
	if cached, ok := l.cache[path]; ok && cached.mod.Equal(info.ModTime()) && cached.size == info.Size() {
		return cached.skill, cached.err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Skill{}, fmt.Errorf("read %s: %w", path, err)
	}
	var s Skill
	if d.Flat {
		s, err = ParseCommandFile(string(data), fallback)
	} else if d.Source == SourceClaudeSkill {
		s, err = parseSkill(string(data), fallback, true)
	} else {
		s, err = ParseSkill(string(data), fallback)
	}
	if err == nil {
		s.Source = d.Source
		s.Path = path
	}
	l.cache[path] = fileState{mod: info.ModTime(), size: info.Size(), skill: s, err: err}
	return s, err
}

// StandardDirs returns the places a skill is read from, highest precedence
// first. Within a scope, the neutral .agents/skills beats Claude Code's
// .claude/skills, which beats its legacy .claude/commands; the project beats
// the user's home, so the nearest definition of a name wins and the others are
// reported as shadowed by List. (Claude Code ranks a personal skill over a
// project one; a project that sets its own version should win here.)
// An empty home or project skips that scope.
func StandardDirs(home, project string) []Dir {
	var dirs []Dir
	for _, root := range []string{project, home} {
		if root == "" {
			continue
		}
		dirs = append(dirs,
			Dir{Path: filepath.Join(root, ".agents", "skills"), Source: SourceSkill},
			Dir{Path: filepath.Join(root, ".claude", "skills"), Source: SourceClaudeSkill},
			Dir{Path: filepath.Join(root, ".claude", "commands"), Source: SourceClaudeCommand, Flat: true},
		)
	}
	return dirs
}
