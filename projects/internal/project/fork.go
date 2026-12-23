package project

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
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
// basics — the settings and content fields of projectFields (goal,
// instructions, models, permissions, directories) and the composer skills —
// always come along; grants (GitHub approvals, auto-start) never do.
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
	// The settings and the project's own content come along (projectFields);
	// what lets work happen without the user (auto-start, GitHub approvals)
	// is granted per project and does not.
	fork := &db.Project{Name: name}
	copyFields(fork, src, FieldSetting, FieldContent)
	// Reading the directories from the web is granted per project, like the
	// grants above: the fork starts without it.
	fork.ConfigJSON = db.ConfigWithoutGrants(fork.ConfigJSON)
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
	now, by := time.Now(), "fork:"+srcID
	for _, sc := range list {
		cp := &db.Schedule{
			ProjectID: dstID, Prompt: repoint(sc.Prompt), Cron: sc.Cron, Timezone: sc.Timezone, Enabled: sc.Enabled,
			CreatedBy: by, UpdatedBy: by,
		}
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
// MEMORY.md overwrites the fresh index Ensure laid down (a source with no
// memory directory leaves it). Paths in memory files are pointed at the fork
// (repointer).
func (l Layout) copyForkFiles(srcProjectID, dstProjectID string, memory bool) error {
	pairs := [][2]string{
		{l.SkillsDir(srcProjectID), l.SkillsDir(dstProjectID)},
		{l.ClaudeSkillsDir(srcProjectID), l.ClaudeSkillsDir(dstProjectID)},
		{l.CommandsDir(srcProjectID), l.CommandsDir(dstProjectID)},
	}
	if memory {
		pairs = append(pairs, [2]string{l.MemoryDir(srcProjectID), l.MemoryDir(dstProjectID)})
	}
	for _, pair := range pairs {
		if err := copyTree(pair[0], pair[1]); err != nil {
			return err
		}
	}
	if !memory {
		return nil
	}
	repoint := l.repointer(srcProjectID, dstProjectID)
	dir := l.MemoryDir(dstProjectID)
	return walkAssets(dir, func(rel string, _ fs.FileInfo) error {
		p := filepath.Join(dir, filepath.FromSlash(rel))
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

// walkAssets calls fn with the root-relative, slash-separated path of each
// regular file under root that a fork copies. Hidden directories (the .tmp
// scratch, the .cache, a copy's staging) are skipped whole, and anything that
// is not a plain file (a symlink, a device) is left out: assets are files.
func walkAssets(root string, fn func(rel string, info fs.FileInfo) error) error {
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
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		return fn(filepath.ToSlash(rel), info)
	})
}

// copyTree copies srcRoot's regular files into dstRoot, keeping their
// relative paths (the files walkAssets yields), each through copyRootFile.
// Every copied file becomes a regular 0644 one, like WriteLibraryFile writes
// them, and a file already in dstRoot is overwritten (the fresh MEMORY.md
// Ensure laid down). A missing srcRoot has nothing to copy, like ForkPreview
// counts it.
func copyTree(srcRoot, dstRoot string) error {
	if _, err := os.Stat(srcRoot); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if err := os.MkdirAll(dstRoot, 0o755); err != nil {
		return err
	}
	src, err := os.OpenRoot(srcRoot)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenRoot(dstRoot)
	if err != nil {
		return err
	}
	defer dst.Close()
	return walkAssets(srcRoot, func(rel string, _ fs.FileInfo) error {
		if _, err := copyRootFile(context.Background(), src, rel, dst, rel, ""); errors.Is(err, ErrInvalidLibraryPath) {
			return nil // a link now: links are not copied
		}
		return err
	})
}

// copyRootFile copies the file rel of src to dstRel in dst and returns the
// bytes copied. Both sides go through an os.Root, so nothing outside the two
// directories is read or written, and under the library's policy: the source
// is opened by openRootFile (a regular file, reached without a symlink, still
// the one its name says), and no component of the destination's path may be a
// symlink, so a thread that plants a link while a copy runs cannot send the
// copy (which the server, not the sandbox, writes) somewhere else.
//
// With tmpRel the data is written there first and renamed to dstRel, so a
// reader never sees a half-written file; without it dstRel is written
// directly. io.Copy between two files uses copy_file_range on Linux, so a
// filesystem that can share extents (btrfs, XFS) clones the data instead of
// writing it again. The copy goes in copyChunk pieces and stops between them
// when ctx is done, so a server shutting down does not wait for a large file.
// Hard links are never used: a thread edits library files
// in place, and the copy must not change with the source.
func copyRootFile(ctx context.Context, src *os.Root, rel string, dst *os.Root, dstRel, tmpRel string) (int64, error) {
	in, _, err := openRootFile(src, rel)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	if dir := path.Dir(dstRel); dir != "." {
		if err := noLibrarySymlinks(dst, dir, true); err != nil {
			return 0, err
		}
		if err := dst.MkdirAll(filepath.FromSlash(dir), 0o755); err != nil {
			return 0, err
		}
		if err := noLibrarySymlinks(dst, dir, false); err != nil {
			return 0, err
		}
	}
	write := dstRel
	if tmpRel != "" {
		write = tmpRel
	}
	// No component of the path written, the file included, may be a link:
	// O_TRUNC would follow one.
	if err := noLibrarySymlinks(dst, write, true); err != nil {
		return 0, err
	}
	out, err := dst.OpenFile(filepath.FromSlash(write), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, err
	}
	n, err := copyChunks(ctx, out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && tmpRel != "" {
		err = dst.Rename(filepath.FromSlash(tmpRel), filepath.FromSlash(dstRel))
	}
	if err != nil && tmpRel != "" {
		_ = dst.Remove(filepath.FromSlash(tmpRel))
	}
	return n, err
}

// copyChunk is how much copyChunks copies between two looks at its context
// (a variable so a test can make it small).
var copyChunk int64 = 64 << 20

// copyChunks copies in to out until EOF, copyChunk bytes at a time, and stops
// with ctx's error between chunks. io.CopyN from a file to a file still uses
// copy_file_range (os.File.ReadFrom takes the limited reader).
func copyChunks(ctx context.Context, out *os.File, in *os.File) (int64, error) {
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, err := io.CopyN(out, in, copyChunk)
		total += n
		if errors.Is(err, io.EOF) {
			return total, nil
		}
		if err != nil {
			return total, err
		}
	}
}
