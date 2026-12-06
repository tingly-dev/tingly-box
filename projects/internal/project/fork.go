package project

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// ForkNameSuffix is appended to the source's name when the fork is not given
// an explicit one.
const ForkNameSuffix = " (fork)"

// ForkOptions are what the person chose to copy besides the basics. The
// basics — the settings (goal, instructions, models, permissions, GitHub
// actions, directories) and the composer skills — always come along.
type ForkOptions struct {
	// Name is the fork's name; empty is "<source name> (fork)".
	Name string
	// Library copies the library files (uploads and outputs; never the .tmp
	// scratch or the .cache). The copy runs in the background after Fork
	// returns: LibraryCopyStatus follows it.
	Library bool
	// Memory copies the memory files, index included; without it the fork
	// starts with an empty index.
	Memory bool
	// Schedules copies the schedules, each with its enabled state; the
	// copies run in the fork as well as in the source.
	Schedules bool
}

// ForkPreview is what a fork could copy, sized so the person can choose.
type ForkPreview struct {
	LibraryFiles int   `json:"library_files"`
	LibraryBytes int64 `json:"library_bytes"`
	MemoryFiles  int   `json:"memory_files"`
	Schedules    int   `json:"schedules"`
}

// ForkPreview counts what Fork would copy from a project: the library files
// it would copy (the same walk the copy makes), the memory files besides the
// index, and the schedules.
func (s *Service) ForkPreview(sourceID string) (ForkPreview, error) {
	src, err := s.Store.GetProject(sourceID)
	if err != nil {
		return ForkPreview{}, err
	}
	if src.Type == db.ProjectFolder {
		return ForkPreview{}, errors.New("a working folder cannot be forked")
	}
	var out ForkPreview
	if err := walkAssets(s.Layout.LibraryDir(src.ID), func(_ string, info fs.FileInfo) error {
		out.LibraryFiles++
		out.LibraryBytes += info.Size()
		return nil
	}); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return ForkPreview{}, err
	}
	mem, err := s.Layout.ListMemory(src.ID)
	if err != nil {
		return ForkPreview{}, err
	}
	for _, m := range mem {
		if m.Name != MemoryIndex {
			out.MemoryFiles++
		}
	}
	n, err := s.Store.CountSchedules(src.ID)
	if err != nil {
		return ForkPreview{}, err
	}
	out.Schedules = int(n)
	return out, nil
}

// Fork copies a project into a new one and returns it: the basics always,
// and the library, memory and schedules as opt says. The fork starts like a
// new project: it has no threads and an empty conversation (a fresh main
// thread whose session the coordinator opens on the first message), and it
// is active even when the source was paused or archived. The source is left
// untouched. Text the fork carries (goal, instructions, memory, schedule
// prompts) that names a path in the source's directory is pointed at the
// fork's own. A working folder cannot be forked: its assets are the folder's
// own files, shared with everything else that works in them.
//
// Everything but the library is copied before Fork returns. The library may
// be large, so its copy runs in the background (LibraryCopyStatus).
func (s *Service) Fork(sourceID string, opt ForkOptions) (*db.Project, error) {
	src, err := s.Store.GetProject(sourceID)
	if err != nil {
		return nil, err
	}
	if src.Type == db.ProjectFolder {
		return nil, errors.New("a working folder cannot be forked")
	}
	name := strings.TrimSpace(opt.Name)
	if name == "" {
		name = strings.TrimSpace(src.Name) + ForkNameSuffix
	}
	fork := &db.Project{
		Name:                  name,
		Goal:                  src.Goal,
		Instructions:          src.Instructions,
		Repos:                 src.Repos,
		PrimaryRepoPath:       src.PrimaryRepoPath,
		CoordinatorProfile:    src.CoordinatorProfile,
		ThreadProfile:         src.ThreadProfile,
		CoordinatorModel:      src.CoordinatorModel,
		ThreadModel:           src.ThreadModel,
		CoordinatorEffort:     src.CoordinatorEffort,
		ThreadEffort:          src.ThreadEffort,
		CoordinatorAutoAnswer: src.CoordinatorAutoAnswer,
		DecisionExpiryHours:   src.DecisionExpiryHours,
		ThreadPermissionMode:  src.ThreadPermissionMode,
		ThreadSandbox:         src.ThreadSandbox,
		ThreadMemoryBytes:     src.ThreadMemoryBytes,
		ThreadTasks:           src.ThreadTasks,
		ThreadCPU:             src.ThreadCPU,
		GitHubAuto:            src.GitHubAuto,
		NotifyPRConflicts:     src.NotifyPRConflicts,
		DisableWorktree:       src.DisableWorktree,
		MaxRunningThreads:     src.MaxRunningThreads,
	}
	// A row from before the default existed forks like a new project starts;
	// max_running_threads needs no such fill (migrate backfills rows to >= 1
	// at every open, and Create stamps new ones).
	// A fork starts with a new conversation: its auto-answer, if on, counts
	// from now, as if turned on at creation.
	if mode, _, _ := parseAutoAnswer(fork.CoordinatorAutoAnswer); autoAnswerOn(mode) {
		now := time.Now()
		fork.CoordinatorAutoAnswerSince = &now
	}
	if fork.ThreadPermissionMode == "" {
		fork.ThreadPermissionMode = DefaultPermissionMode
	}
	if err := s.validateDirectoryOverlap(fork); err != nil {
		return nil, err
	}
	if err := s.Store.CreateProjectWithMain(fork, &db.Thread{Origin: "user"}, s.Layout.Root); err != nil {
		return nil, err
	}
	// The project's id is known only now: point the text at the fork's own
	// directory and save it again.
	repoint := s.Layout.repointer(src.ID, fork.ID)
	if g, in := repoint(fork.Goal), repoint(fork.Instructions); g != fork.Goal || in != fork.Instructions {
		fork.Goal, fork.Instructions = g, in
		if err := s.Store.SaveProject(fork); err != nil {
			s.rollbackFork(fork)
			return nil, err
		}
	}
	if err := s.Layout.Ensure(fork.ID); err != nil {
		s.rollbackFork(fork)
		return nil, err
	}
	if err := s.Layout.copyForkFiles(src.ID, fork.ID, opt.Memory); err != nil {
		s.rollbackFork(fork)
		return nil, fmt.Errorf("copying the project's files: %w", err)
	}
	if opt.Schedules {
		if err := s.copySchedules(src.ID, fork.ID, repoint); err != nil {
			s.rollbackFork(fork)
			return nil, fmt.Errorf("copying the project's schedules: %w", err)
		}
	}
	if opt.Library {
		if err := s.libraryCopies.start(s.Layout, src.ID, fork.ID); err != nil {
			s.rollbackFork(fork)
			return nil, fmt.Errorf("copying the project's library: %w", err)
		}
	}
	return fork, nil
}

// rollbackFork removes a fork that failed midway — its rows and its fresh
// directory — so no half-made project is left behind. It is best effort: the
// failure that caused the rollback is what the caller sees.
func (s *Service) rollbackFork(p *db.Project) {
	if err := s.Store.DeleteProjectCascade(p.ID); err != nil {
		logrus.WithError(err).WithField("project", p.ID).Error("roll back fork: remove rows")
	}
	if err := os.RemoveAll(s.Layout.Dir(p.ID)); err != nil {
		logrus.WithError(err).WithField("project", p.ID).Error("roll back fork: remove directory")
	}
}

// copySchedules gives the fork a copy of each of the source's schedules: the
// same prompt, cron, zone and enabled state, with the next run worked out
// afresh (a copy does not inherit the source's last run or a missed one).
func (s *Service) copySchedules(srcID, dstID string, repoint func(string) string) error {
	list, err := s.Store.ListSchedules(srcID)
	if err != nil {
		return err
	}
	now := time.Now()
	for _, sc := range list {
		cp := &db.Schedule{ProjectID: dstID, Prompt: repoint(sc.Prompt), Cron: sc.Cron, Timezone: sc.Timezone, Enabled: sc.Enabled}
		if next, err := NextScheduleRun(sc.Cron, sc.Timezone, now); err == nil {
			cp.NextRunAt = &next
		}
		if err := s.Store.CreateSchedule(cp, 0); err != nil {
			return err
		}
	}
	return nil
}

// repointer returns a function that rewrites the source project's directory
// to the fork's in a text, so a path the instructions or memory give (a file
// in the library, the memory folder) names the fork's own copy, never the
// source's. Project ids are UUIDs, so the directory cannot match by chance.
func (l Layout) repointer(srcProjectID, dstProjectID string) func(string) string {
	from, to := l.Dir(srcProjectID), l.Dir(dstProjectID)
	return func(s string) string { return strings.ReplaceAll(s, from, to) }
}

// copyForkFiles copies the files every fork takes — the composer skills
// (.agents/skills, and Claude Code's .claude/skills and .claude/commands read
// for compatibility) — and, with memory, the memory files. The source's
// MEMORY.md overwrites the fresh index Ensure laid down. Paths in memory
// files are pointed at the fork (repointer).
func (l Layout) copyForkFiles(srcProjectID, dstProjectID string, memory bool) error {
	pairs := [][2]string{
		{l.SkillsDir(srcProjectID), l.SkillsDir(dstProjectID)},
		{l.ClaudeSkillsDir(srcProjectID), l.ClaudeSkillsDir(dstProjectID)},
		{l.CommandsDir(srcProjectID), l.CommandsDir(dstProjectID)},
	}
	for _, pair := range pairs {
		if err := copyTree(pair[0], pair[1]); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if !memory {
		return nil
	}
	if err := copyTree(l.MemoryDir(srcProjectID), l.MemoryDir(dstProjectID)); err != nil {
		return err
	}
	repoint := l.repointer(srcProjectID, dstProjectID)
	return walkAssets(l.MemoryDir(dstProjectID), func(p string, _ fs.FileInfo) error {
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if s := repoint(string(b)); s != string(b) {
			return os.WriteFile(p, []byte(s), 0o644)
		}
		return nil
	})
}

// walkAssets calls fn for each regular file under root that a fork copies.
// Hidden directories (the .tmp scratch, the .cache, a copy's staging) are
// skipped whole, and anything that is not a plain file (a symlink, a device)
// is left out: assets are files.
func walkAssets(root string, fn func(path string, info fs.FileInfo) error) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != root && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return fn(p, info)
	})
}

// copyTree copies srcRoot's regular files into dstRoot, keeping their
// relative paths (the files walkAssets yields). Every copied file becomes a
// regular 0644 one, like WriteLibraryFile writes them.
func copyTree(srcRoot, dstRoot string) error {
	return walkAssets(srcRoot, func(p string, _ fs.FileInfo) error {
		rel, err := filepath.Rel(srcRoot, p)
		if err != nil {
			return err
		}
		dst := filepath.Join(dstRoot, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		_, err = copyFile(p, dst)
		return err
	})
}

// copyFile copies src to dst and returns the bytes copied. io.Copy between
// two files uses copy_file_range on Linux, so a filesystem that can share
// extents (btrfs, XFS) clones the data instead of writing it again; hard
// links are never used, because a thread edits library files in place and
// the copy must not change with the source.
func copyFile(src, dst string) (int64, error) {
	in, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return n, err
}
