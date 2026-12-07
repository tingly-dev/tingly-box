package project

// The cleanup report of a project: what of it is still on disk, with the
// command that removes each item, for the user to run or not. Projects
// itself removes nothing here — deleting a project is a soft delete
// (Service.DeleteProject), and these are only read: git worktree list,
// git status, rev-parse, stat and sizes. See .design/project-deletion.md.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot/claude/session"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// Cleanup item kinds, in the order their commands must run.
const (
	CleanupWorktree   = "worktree"    // a thread's worktree, registered with its repository
	CleanupPrune      = "prune"       // registrations whose directory is already gone
	CleanupBranch     = "branch"      // a thread's local branch
	CleanupTranscript = "transcript"  // a Claude Code session transcript (file, or its subagent folder)
	CleanupProjectDir = "project_dir" // the project's own directory: memory, library, skills, settings
)

// Codes of ProjectCleanupNote: why an item needs care, or why it has no command.
const (
	NoteUncommitted   = "uncommitted"           // a worktree has uncommitted changes; the command discards them
	NoteSubmodules    = "submodules"            // a worktree has submodules, which git removes only with --force
	NoteUnmerged      = "unmerged"              // a branch has no merged PR on record
	NoteUnpushed      = "unpushed"              // a branch has commits that are not on its remote: the only copy
	NoteOpenPR        = "open_pr"               // a branch's PR is still open on GitHub (Detail: the number)
	NoteCheckedOut    = "checked_out_elsewhere" // a branch is checked out in a worktree Projects does not remove (Detail: where)
	NoteNotRegistered = "not_registered"        // a thread's directory is not a worktree of its repository (Detail: repository)
	NoteOutside       = "outside_worktree_dirs" // a registered worktree lies outside the folders Projects creates worktrees in
	NoteUnquotable    = "unquotable_path"       // a path holds a newline or NUL; no safe command
	NoteSizeCapped    = "size_capped"           // measuring stopped early; the size is a lower bound
)

// ProjectCleanupNote is one warning on an item, or the reason it has no command.
// The web UI words it from Code; Detail is the value it names.
type ProjectCleanupNote struct {
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
}

// ProjectCleanupItem is one thing of the project's still on disk (or already gone,
// Exists false), with the command that removes it. An empty Command means
// Projects offers none; Note says why.
type ProjectCleanupItem struct {
	Kind        string `json:"kind" enum:"worktree,prune,branch,transcript,project_dir"`
	Path        string `json:"path,omitempty"`
	Repo        string `json:"repo,omitempty"`
	Branch      string `json:"branch,omitempty"`
	ThreadID    string `json:"thread_id,omitempty"`
	ThreadTitle string `json:"thread_title,omitempty"`
	ThreadSeq   int    `json:"thread_seq,omitempty"`
	Exists      bool   `json:"exists"`
	Bytes       int64  `json:"bytes"`
	// BytesCapped: measuring ran out of time, Bytes is at least this.
	BytesCapped bool   `json:"bytes_capped,omitempty"`
	Command     string `json:"command,omitempty"`
	// Risky commands lose work that exists nowhere else (uncommitted changes,
	// unpushed commits); the script carries them commented out.
	Risky    bool                 `json:"risky,omitempty"`
	Warnings []ProjectCleanupNote `json:"warnings"`
	Note     *ProjectCleanupNote  `json:"note,omitempty"`
}

// ProjectCleanup is what is left of a project on disk and how to remove it.
type ProjectCleanup struct {
	ProjectID   string               `json:"project_id"`
	ProjectName string               `json:"project_name"`
	Deleted     bool                 `json:"deleted"`
	Items       []ProjectCleanupItem `json:"items"`
	// Remaining counts the items that still exist; BytesTotal is their size.
	Remaining  int   `json:"remaining"`
	BytesTotal int64 `json:"bytes_total"`
	// Script is every command of an item that still exists, in order, risky
	// ones commented out under their warning.
	Script string `json:"script"`
}

// cleanupSizeBudget bounds how long one report spends measuring sizes; past
// it, sizes read "at least".
const cleanupSizeBudget = 5 * time.Second

// ClaudeConfigDir is where Claude Code keeps its transcripts:
// CLAUDE_CONFIG_DIR, else ~/.claude.
func ClaudeConfigDir() string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude")
}

// CleanupPlan builds the cleanup report of a project, deleted or not. It
// changes nothing.
func (s *Service) CleanupPlan(ctx context.Context, projectID string) (*ProjectCleanup, error) {
	p, err := s.Store.GetProjectAny(projectID)
	if err != nil {
		return nil, err
	}
	if p.Type == db.ProjectFolder {
		return nil, ErrDeleteFolder
	}
	threads, err := s.Store.ListThreads(p.ID)
	if err != nil {
		return nil, err
	}
	// Oldest first, so the list reads like the project's history.
	sort.SliceStable(threads, func(i, j int) bool { return threads[i].CreatedAt.Before(threads[j].CreatedAt) })
	var all []db.Thread
	if main, err := s.Store.GetMainThread(p.ID); err == nil {
		all = append(all, *main)
	} else if !errors.Is(err, db.ErrNotFound) {
		return nil, err
	}
	all = append(all, threads...)

	c := &cleanupBuilder{ctx: ctx, store: s.Store, layout: s.Layout, project: p, deadline: time.Now().Add(cleanupSizeBudget), worktrees: map[string][]string{}}
	var worktrees, prunes, branches, transcripts []ProjectCleanupItem
	pruned := map[string]bool{}
	branchSeen := map[string]bool{}
	for i := range threads {
		t := &threads[i]
		wt, prune := c.worktree(t)
		if wt != nil {
			worktrees = append(worktrees, *wt)
		}
		if prune != "" && !pruned[prune] {
			pruned[prune] = true
			prunes = append(prunes, ProjectCleanupItem{Kind: CleanupPrune, Repo: prune, Exists: true, Warnings: []ProjectCleanupNote{},
				Command: "git -C " + shellQuote(prune) + " worktree prune"})
		}
		key := t.RepoPath + "\x00" + t.Branch
		if t.Branch != "" && t.RepoPath != "" && !branchSeen[key] {
			branchSeen[key] = true
			if b := c.branch(t, wt); b != nil {
				branches = append(branches, *b)
			}
		}
	}
	config := ClaudeConfigDir()
	for i := range all {
		items, err := c.transcripts(&all[i], config)
		if err != nil {
			return nil, err
		}
		transcripts = append(transcripts, items...)
	}
	r := &ProjectCleanup{ProjectID: p.ID, ProjectName: p.Name, Deleted: p.DeletedAt != nil, Items: []ProjectCleanupItem{}}
	r.Items = append(r.Items, worktrees...)
	r.Items = append(r.Items, prunes...)
	r.Items = append(r.Items, branches...)
	r.Items = append(r.Items, transcripts...)
	r.Items = append(r.Items, c.projectDir())
	for _, it := range r.Items {
		if it.Exists {
			r.Remaining++
			r.BytesTotal += it.Bytes
		}
	}
	r.Script = cleanupScript(p, r.Items)
	return r, nil
}

type cleanupBuilder struct {
	ctx      context.Context
	store    *db.Store
	layout   Layout
	project  *db.Project
	deadline time.Time
	// worktrees caches each repository's registered worktrees (path → branch).
	worktrees map[string][]string
}

func (c *cleanupBuilder) thread(t *db.Thread, it *ProjectCleanupItem) {
	it.ThreadID, it.ThreadTitle, it.ThreadSeq = t.ID, t.Title, t.Seq
}

// registered lists the worktree directories git registers for repo.
func (c *cleanupBuilder) registered(repo string) []string {
	if dirs, ok := c.worktrees[repo]; ok {
		return dirs
	}
	dirs := []string{}
	if out, err := git(c.ctx, repo, "worktree", "list", "--porcelain"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, "worktree ") {
				dirs = append(dirs, strings.TrimPrefix(line, "worktree "))
			}
		}
	}
	c.worktrees[repo] = dirs
	return dirs
}

// worktree is the item of a thread's worktree, nil when the thread has none
// to remove (no repository, a shared checkout, or a directory inside the
// project directory that the project directory's removal covers). prune
// names a repository whose registration of it outlived the directory.
func (c *cleanupBuilder) worktree(t *db.Thread) (item *ProjectCleanupItem, prune string) {
	if t.RepoPath == "" || t.Cwd == "" {
		return nil, ""
	}
	repo, cwd := filepath.Clean(t.RepoPath), filepath.Clean(t.Cwd)
	if cwd == repo {
		return nil, "" // a shared checkout: the user's own
	}
	registered := false
	for _, d := range c.registered(repo) {
		if filepath.Clean(d) == cwd {
			registered = true
			break
		}
	}
	exists := dirExists(cwd)
	if registered && !exists {
		return nil, repo
	}
	if !exists {
		return nil, ""
	}
	it := &ProjectCleanupItem{Kind: CleanupWorktree, Path: cwd, Repo: repo, Branch: t.Branch, Exists: true, Warnings: []ProjectCleanupNote{}}
	c.thread(t, it)
	it.Bytes, it.BytesCapped = c.size(cwd)
	if it.BytesCapped {
		it.Warnings = append(it.Warnings, ProjectCleanupNote{Code: NoteSizeCapped})
	}
	if !registered {
		if within(cwd, c.layout.Dir(c.project.ID)) {
			return nil, "" // an old thread directory: the project directory's removal covers it
		}
		it.Note = &ProjectCleanupNote{Code: NoteNotRegistered, Detail: repo}
		return it, ""
	}
	if !within(cwd, filepath.Join(repo, ".claude", "worktrees")) && !within(cwd, filepath.Join(c.layout.Dir(c.project.ID), "threads")) {
		it.Note = &ProjectCleanupNote{Code: NoteOutside}
		return it, ""
	}
	force := false
	if st, err := git(c.ctx, cwd, "status", "--porcelain"); err == nil && st != "" {
		it.Warnings = append(it.Warnings, ProjectCleanupNote{Code: NoteUncommitted})
		it.Risky, force = true, true
	}
	if hasSubmodules(c.ctx, cwd) {
		it.Warnings = append(it.Warnings, ProjectCleanupNote{Code: NoteSubmodules})
		force = true
	}
	if !quotable(repo, cwd) {
		it.Note = &ProjectCleanupNote{Code: NoteUnquotable}
		return it, ""
	}
	it.Command = "git -C " + shellQuote(repo) + " worktree remove "
	if force {
		it.Command += "--force "
	}
	it.Command += shellQuote(cwd)
	return it, ""
}

// branch is the item of a thread's branch, nil when it no longer exists.
// wt is the thread's worktree item, which removes a checkout of it first.
func (c *cleanupBuilder) branch(t *db.Thread, wt *ProjectCleanupItem) *ProjectCleanupItem {
	repo := filepath.Clean(t.RepoPath)
	if !BranchExists(c.ctx, repo, t.Branch) {
		return nil
	}
	it := &ProjectCleanupItem{Kind: CleanupBranch, Repo: repo, Branch: t.Branch, Exists: true, Warnings: []ProjectCleanupNote{}}
	c.thread(t, it)
	for _, k := range t.Links {
		if k.Kind == db.LinkPR && k.State == db.LinkStateOpen && k.Head == t.Branch {
			it.Warnings = append(it.Warnings, ProjectCleanupNote{Code: NoteOpenPR, Detail: fmt.Sprint(k.Number)})
		}
	}
	merged := t.MergedAt != nil || hasMergedPR(t)
	if !merged {
		it.Warnings = append(it.Warnings, ProjectCleanupNote{Code: NoteUnmerged})
		it.Risky = true
	}
	if !branchPushed(repo, t.Branch) {
		it.Warnings = append(it.Warnings, ProjectCleanupNote{Code: NoteUnpushed})
		it.Risky = true
	}
	if where := branchCheckedOut(repo, t.Branch); where != "" {
		// Checked out in the thread's own worktree is fine when its item
		// removes it first; anywhere else git refuses, and it is not ours.
		if wt == nil || wt.Command == "" || filepath.Clean(where) != wt.Path {
			it.Note = &ProjectCleanupNote{Code: NoteCheckedOut, Detail: where}
			return it
		}
	}
	if !quotable(repo, t.Branch) {
		it.Note = &ProjectCleanupNote{Code: NoteUnquotable}
		return it
	}
	r, b := shellQuote(repo), shellQuote(t.Branch)
	it.Command = "git -C " + r + " branch -D " + b
	if it.Risky {
		// Keep the commits reachable, as deleting a thread does.
		it.Command = "git -C " + r + " update-ref " + shellQuote("refs/tingly/trash/"+t.Branch) + " " + shellQuote("refs/heads/"+t.Branch) + " && " + it.Command
	}
	return it
}

// transcripts are the items of a thread's Claude Code transcripts: for each
// session id it is known to have had, the .jsonl and its subagent folder,
// then the cwd's transcript folder when nothing else is in it. Never a
// folder by name alone: the cwd encoding is lossy, so two cwds can share it.
func (c *cleanupBuilder) transcripts(t *db.Thread, config string) ([]ProjectCleanupItem, error) {
	out := []ProjectCleanupItem{}
	if config == "" || t.Cwd == "" {
		return out, nil
	}
	ids, err := c.store.ThreadSessionIDs(t.ID)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(config, "projects", session.ProjectDirName(filepath.Clean(t.Cwd)))
	known := map[string]bool{}
	for _, id := range ids {
		if !sessionIDPattern.MatchString(id) {
			continue
		}
		for _, name := range []string{id + ".jsonl", id} {
			known[name] = true
			path := filepath.Join(dir, name)
			fi, err := os.Lstat(path)
			if err != nil {
				continue
			}
			it := ProjectCleanupItem{Kind: CleanupTranscript, Path: path, Exists: true, Warnings: []ProjectCleanupNote{}}
			c.thread(t, &it)
			if fi.IsDir() {
				it.Bytes, it.BytesCapped = c.size(path)
				it.Command = "rm -rf " + shellQuote(path)
			} else {
				it.Bytes = fi.Size()
				it.Command = "rm -f " + shellQuote(path)
			}
			if !quotable(path) {
				it.Command, it.Note = "", &ProjectCleanupNote{Code: NoteUnquotable}
			}
			out = append(out, it)
		}
	}
	if len(out) == 0 {
		return out, nil
	}
	// The folder goes too when it holds only these sessions: rmdir removes an
	// empty folder and nothing else, so a session that appears meanwhile
	// keeps it.
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out, nil
	}
	for _, e := range entries {
		if !known[e.Name()] {
			return out, nil
		}
	}
	if quotable(dir) {
		it := ProjectCleanupItem{Kind: CleanupTranscript, Path: dir + string(filepath.Separator), Exists: true, Warnings: []ProjectCleanupNote{}, Command: "rmdir " + shellQuote(dir)}
		c.thread(t, &it)
		out = append(out, it)
	}
	return out, nil
}

// sessionIDPattern is what a Claude Code session id looks like; anything
// else is not used to build a path.
var sessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

// projectDir is the item of the project's own directory under the projects
// root: memory, library (uploads, outputs, scratch, caches), skills, thread
// settings.
func (c *cleanupBuilder) projectDir() ProjectCleanupItem {
	dir := filepath.Clean(c.layout.Dir(c.project.ID))
	it := ProjectCleanupItem{Kind: CleanupProjectDir, Path: dir, Warnings: []ProjectCleanupNote{}}
	if !dirExists(dir) {
		return it
	}
	it.Exists = true
	it.Bytes, it.BytesCapped = c.size(dir)
	if it.BytesCapped {
		it.Warnings = append(it.Warnings, ProjectCleanupNote{Code: NoteSizeCapped})
	}
	// Only <root>/<id>, never the root or anything else.
	if c.layout.Root == "" || filepath.Dir(dir) != filepath.Clean(c.layout.Root) || filepath.Base(dir) != c.project.ID || c.project.ID == "" {
		it.Note = &ProjectCleanupNote{Code: NoteOutside}
		return it
	}
	if !quotable(dir) {
		it.Note = &ProjectCleanupNote{Code: NoteUnquotable}
		return it
	}
	// chmod first: Go's module cache is read-only, and rm -rf cannot empty
	// a read-only folder.
	q := shellQuote(dir)
	it.Command = "chmod -R u+w " + q + " && rm -rf " + q
	return it
}

// size measures dir within the report's time budget.
func (c *cleanupBuilder) size(dir string) (int64, bool) {
	var total int64
	capped := false
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if time.Now().After(c.deadline) {
			capped = true
			return filepath.SkipAll
		}
		if err != nil {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total, capped
}

// hasSubmodules reports whether a worktree has an initialized submodule,
// which git worktree remove refuses without --force.
func hasSubmodules(ctx context.Context, dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, ".gitmodules")); err != nil {
		return false
	}
	out, err := git(ctx, dir, "submodule", "status")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(out, "\n") {
		if line != "" && !strings.HasPrefix(line, "-") {
			return true
		}
	}
	return false
}

// within reports whether path lies strictly inside dir.
func within(path, dir string) bool {
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(path))
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

// quotable reports whether every value can go into a shell command: a
// newline or NUL cannot, safely.
func quotable(values ...string) bool {
	for _, v := range values {
		if strings.ContainsAny(v, "\n\r\x00") {
			return false
		}
	}
	return true
}

var shellSafe = regexp.MustCompile(`^[A-Za-z0-9_./:@%+=,-]+$`)

// shellQuote quotes s for a POSIX shell: as is when it holds only safe
// characters, else in single quotes ('\” for a quote inside).
func shellQuote(s string) string {
	if s != "" && shellSafe.MatchString(s) && !strings.HasPrefix(s, "-") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// cleanupScript is the commands of every item still on disk, in order.
// Risky ones are commented out under their warning, so running the script as
// pasted never loses work that exists nowhere else.
func cleanupScript(p *db.Project, items []ProjectCleanupItem) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	fmt.Fprintf(&b, "# Remove what is left on disk of the project %q (%s).\n", scriptLine(p.Name), p.ID)
	b.WriteString("# Generated by Tingly Box; nothing here has been run. Review before running.\n")
	b.WriteString("# Lines that lose work existing nowhere else are commented out: uncomment them on purpose.\n")
	b.WriteString("set -e\n")
	for _, it := range items {
		if !it.Exists || it.Command == "" {
			continue
		}
		b.WriteString("\n")
		if it.Risky {
			for _, w := range it.Warnings {
				fmt.Fprintf(&b, "# WARNING: %s\n", noteText(it, w))
			}
			b.WriteString("# " + it.Command + "\n")
			continue
		}
		b.WriteString(it.Command + "\n")
	}
	return b.String()
}

// noteText is a note in words, for the script.
func noteText(it ProjectCleanupItem, n ProjectCleanupNote) string {
	switch n.Code {
	case NoteUncommitted:
		return scriptLine(it.Path) + " has uncommitted changes; --force discards them"
	case NoteSubmodules:
		return scriptLine(it.Path) + " has submodules; git removes it only with --force"
	case NoteUnmerged:
		return "branch " + scriptLine(it.Branch) + " has no merged PR; its commits stay under refs/tingly/trash/" + scriptLine(it.Branch)
	case NoteUnpushed:
		return "branch " + scriptLine(it.Branch) + " has commits that are not pushed; this is the only copy"
	case NoteOpenPR:
		return "PR #" + n.Detail + " is still open on GitHub"
	}
	return n.Code
}

func scriptLine(s string) string {
	return strings.NewReplacer("\n", " ", "\r", " ", "\x00", "").Replace(s)
}
