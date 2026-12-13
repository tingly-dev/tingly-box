package project

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// git_status is the coordinator's read of git and PR state (git-status.md):
// what a branch has that its base lacks, whether it landed, whether it
// conflicts, what its worktree holds, and its PRs as last read from GitHub.
// It runs a fixed set of read-only git commands; the only thing it changes is
// origin's remote-tracking refs, through a rate-limited fetch.

// gitStatusInput is git_status's arguments: exactly one of ThreadID, PR,
// Branch and Commit names what to read.
type gitStatusInput struct {
	ThreadID string `json:"thread_id"`
	PR       int    `json:"pr"`
	Branch   string
	Commit   string
	// Repo picks the project directory for Branch and Commit.
	Repo string
	// Base overrides the branch compared against.
	Base string
	// Refresh reads the PR records from GitHub first (throttled like the
	// card's refresh button).
	Refresh bool
}

// Bounds of the answer: each list is cut, and the whole text is capped.
const (
	gitStatusCommits   = 20
	gitStatusFiles     = 30
	gitStatusDirty     = 10
	gitStatusConflicts = 10
	gitStatusContains  = 10
	gitStatusMaxChars  = 8000
)

// gitTarget is one branch to read: where git runs, the branch and its base,
// and the thread that owns the branch when one does.
type gitTarget struct {
	dir    string
	branch string
	base   string
	thread *db.Thread
	// pr is the PR the caller asked about (0: the thread's PRs).
	pr int
}

var (
	hexCommit = regexp.MustCompile(`^[0-9a-fA-F]{4,64}$`)
	// prSubject is the "(#123)" GitHub ends a squash commit's subject with.
	prSubject = regexp.MustCompile(`\(#(\d+)\)\s*$`)
)

func (c *Coordinator) gitStatus(ctx context.Context, p *db.Project, in gitStatusInput) (string, error) {
	n := 0
	for _, set := range []bool{in.ThreadID != "", in.PR != 0, in.Branch != "", in.Commit != ""} {
		if set {
			n++
		}
	}
	if n != 1 {
		return "", errors.New("pass exactly one of thread_id, pr, branch or commit")
	}
	if in.Base != "" {
		in.Base = strings.TrimPrefix(in.Base, "origin/")
		if err := checkRefName(ctx, in.Base); err != nil {
			return "", fmt.Errorf("base: %w", err)
		}
	}
	threads, err := c.store.ListThreads(p.ID)
	if err != nil {
		return "", err
	}
	if in.Commit != "" {
		return c.commitStatus(ctx, p, threads, in)
	}
	tg, err := c.gitTargetOf(ctx, p, threads, in)
	if err != nil {
		return "", err
	}
	if in.Base != "" {
		tg.base = in.Base
	}
	if in.Refresh && tg.thread != nil && len(tg.thread.Links) > 0 {
		if links := c.linksOrNil(); links != nil {
			var only *LinkRef
			if tg.pr != 0 {
				only = &LinkRef{Kind: db.LinkPR, Number: tg.pr}
				for _, k := range tg.thread.Links {
					if k.Kind == db.LinkPR && k.Number == tg.pr {
						only.Repo = k.Repo
					}
				}
			}
			_, _ = links.RefreshThread(ctx, tg.thread.ID, only)
			if fresh, err := c.store.GetThread(tg.thread.ID); err == nil {
				tg.thread = fresh
			}
		}
	}
	return envelope(trustRelay, clipLines(c.branchStatus(ctx, tg), gitStatusMaxChars), "source", "git", "kind", "git_status"), nil
}

func (c *Coordinator) linksOrNil() *Links {
	if c.threads == nil {
		return nil
	}
	return c.threads.linksOrNil()
}

// gitTargetOf resolves a thread, a PR number or a branch name to the branch
// it reads. A PR is looked up in the threads' records only: the coordinator
// has no GitHub read of its own.
func (c *Coordinator) gitTargetOf(ctx context.Context, p *db.Project, threads []db.Thread, in gitStatusInput) (gitTarget, error) {
	switch {
	case in.ThreadID != "":
		t, err := pickThread(threads, in.ThreadID)
		if err != nil {
			return gitTarget{}, err
		}
		if t.Branch == "" || t.RepoPath == "" {
			return gitTarget{}, fmt.Errorf("thread %s has no branch of its own (it works in a shared directory or scratch)", threadName(t))
		}
		return gitTarget{dir: t.RepoPath, branch: t.Branch, base: t.BaseBranch, thread: t}, nil
	case in.PR != 0:
		for i := range threads {
			t := &threads[i]
			for _, k := range t.Links {
				if k.Kind != db.LinkPR || k.Number != in.PR || t.RepoPath == "" {
					continue
				}
				tg := gitTarget{dir: t.RepoPath, branch: k.Head, base: k.Base, thread: t, pr: in.PR}
				if tg.branch == "" {
					tg.branch = t.Branch
				}
				if tg.base == "" {
					tg.base = t.BaseBranch
				}
				return tg, nil
			}
		}
		return gitTarget{}, fmt.Errorf("PR #%d is in no thread's record (only PRs a thread opened or touched with its tools are known); pass its branch instead", in.PR)
	}
	repo, err := pickRepo(p, in.Repo)
	if err != nil {
		return gitTarget{}, err
	}
	if repo == nil || repo.Kind == db.RepoDirectory {
		return gitTarget{}, errors.New("that directory is not a git repository")
	}
	name := strings.TrimPrefix(in.Branch, "origin/")
	if err := checkRefName(ctx, name); err != nil {
		return gitTarget{}, err
	}
	tg := gitTarget{dir: repo.Path, branch: name, base: repo.BaseBranch}
	for i := range threads {
		if threads[i].Branch == name && filepath.Clean(threads[i].RepoPath) == filepath.Clean(repo.Path) {
			tg.thread = &threads[i]
			if threads[i].BaseBranch != "" {
				tg.base = threads[i].BaseBranch
			}
		}
	}
	return tg, nil
}

// checkRefName refuses what is not a branch name; nothing the model passes
// can then be read by git as an option.
func checkRefName(ctx context.Context, name string) error {
	if name == "" || strings.HasPrefix(name, "-") {
		return fmt.Errorf("%q is not a branch name", name)
	}
	if _, err := git(ctx, os.TempDir(), "check-ref-format", "refs/heads/"+name); err != nil {
		return fmt.Errorf("%q is not a branch name", name)
	}
	return nil
}

// branchRef is origin's copy of a branch when there is one (what GitHub has),
// else the local branch, with the name to show for it.
func branchRef(ctx context.Context, dir, name string, localFirst bool) (ref, label string) {
	order := []string{"refs/remotes/origin/" + name, "refs/heads/" + name}
	if localFirst {
		order[0], order[1] = order[1], order[0]
	}
	for _, r := range order {
		if refExists(ctx, dir, r) {
			if strings.HasPrefix(r, "refs/remotes/") {
				return r, "origin/" + name
			}
			return r, name
		}
	}
	return "", ""
}

func (c *Coordinator) branchStatus(ctx context.Context, tg gitTarget) string {
	var b strings.Builder
	var head string
	if tg.thread != nil {
		head = fmt.Sprintf("thread %s %q branch=%s", threadName(tg.thread), tg.thread.Title, tg.branch)
	} else {
		head = "branch=" + tg.branch
	}
	fmt.Fprintf(&b, "%s base=%s repo=%s\n", head, orNone(tg.base), tg.dir)
	fmt.Fprintf(&b, "origin: %s\n", fetchOrigin(ctx, tg.dir))

	headRef, headLabel := branchRef(ctx, tg.dir, tg.branch, true)
	baseRef, baseLabel := branchRef(ctx, tg.dir, tg.base, false)
	switch {
	case headRef == "":
		fmt.Fprintf(&b, "the branch %s is neither local nor on origin (deleted after a merge, or never pushed from here)\n", tg.branch)
	case baseRef == "":
		fmt.Fprintf(&b, "the base %s is neither local nor on origin\n", orNone(tg.base))
	default:
		compare(ctx, &b, tg.dir, headRef, headLabel, baseRef, baseLabel)
	}
	if headRef != "" {
		pushState(ctx, &b, tg.dir, tg.branch)
	}
	if tg.thread != nil {
		worktreeState(ctx, &b, tg.thread)
		prRecords(&b, tg.thread.Links, tg.pr, time.Now())
	}
	return b.String()
}

// compare writes what head has that base lacks: counts, whether it landed or
// conflicts, its commits and its files.
func compare(ctx context.Context, b *strings.Builder, dir, headRef, headLabel, baseRef, baseLabel string) {
	counts, err := git(ctx, dir, "rev-list", "--left-right", "--count", baseRef+"..."+headRef)
	if err != nil {
		fmt.Fprintf(b, "compare with %s failed: %s\n", baseLabel, clip(err.Error(), 200))
		return
	}
	var behind, ahead int
	if f := strings.Fields(counts); len(f) == 2 {
		behind, _ = strconv.Atoi(f[0])
		ahead, _ = strconv.Atoi(f[1])
	}
	m := mergeCheck(ctx, dir, baseRef, headRef)
	landed := "no"
	switch {
	case ahead == 0:
		landed = "nothing to land (no commits beyond " + baseLabel + ")"
	case m.err == nil && !m.conflicts && m.sameTree:
		landed = "yes, its changes are already in " + baseLabel + " (squash-merged or cherry-picked)"
	}
	conflicts := "no"
	switch {
	case m.err != nil:
		conflicts = "unknown (" + clip(m.err.Error(), 120) + ")"
	case m.conflicts:
		conflicts = fmt.Sprintf("yes, %d %s", len(m.files), plural(len(m.files), "file"))
		if len(m.files) > 0 {
			conflicts += ": " + listCut(m.files, gitStatusConflicts)
		}
	}
	fmt.Fprintf(b, "%s vs %s: ahead=%d behind=%d landed=%s conflicts=%s\n", headLabel, baseLabel, ahead, behind, landed, conflicts)
	if ahead == 0 {
		return
	}
	if log, err := git(ctx, dir, "log", "--no-color", "--format=%h %s", fmt.Sprintf("--max-count=%d", gitStatusCommits), baseRef+".."+headRef); err == nil && log != "" {
		fmt.Fprintf(b, "commits not in %s (%d, newest first):\n", baseLabel, ahead)
		for _, l := range strings.Split(log, "\n") {
			b.WriteString("  " + clip(l, 120) + "\n")
		}
		if ahead > gitStatusCommits {
			fmt.Fprintf(b, "  … %d more\n", ahead-gitStatusCommits)
		}
	}
	if stat, err := git(ctx, dir, "diff", "--no-color", "--no-ext-diff", "--numstat", "-M", baseRef+"..."+headRef); err == nil && stat != "" {
		lines := strings.Split(stat, "\n")
		add, del := 0, 0
		for _, l := range lines {
			f := strings.SplitN(l, "\t", 3)
			if len(f) == 3 {
				a, _ := strconv.Atoi(f[0])
				d, _ := strconv.Atoi(f[1])
				add, del = add+a, del+d
			}
		}
		fmt.Fprintf(b, "files changed vs %s: %d, +%d -%d\n", baseLabel, len(lines), add, del)
		for i, l := range lines {
			if i == gitStatusFiles {
				fmt.Fprintf(b, "  … %d more\n", len(lines)-gitStatusFiles)
				break
			}
			if f := strings.SplitN(l, "\t", 3); len(f) == 3 {
				fmt.Fprintf(b, "  +%s -%s %s\n", f[0], f[1], clip(f[2], 160))
			}
		}
	}
}

// mergeResult is what merging head into base would do.
type mergeResult struct {
	conflicts bool
	files     []string
	// sameTree: the merge result is base's own tree, so head adds nothing.
	sameTree bool
	err      error
}

// mergeCheck merges head into base in memory (`git merge-tree --write-tree`).
// The trees it writes go to a temporary object directory that is removed
// after, with the repository's objects as an alternate: the repository itself
// gains nothing.
func mergeCheck(ctx context.Context, dir, baseRef, headRef string) mergeResult {
	objects, err := git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-path", "objects")
	if err != nil {
		return mergeResult{err: err}
	}
	tmp, err := os.MkdirTemp("", "git-status-objects-")
	if err != nil {
		return mergeResult{err: err}
	}
	defer os.RemoveAll(tmp)
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-c", "core.fsmonitor=false", "-C", dir, "merge-tree", "--write-tree", "--name-only", "--no-messages", baseRef, headRef)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANGUAGE=C", "GIT_OPTIONAL_LOCKS=0",
		"GIT_OBJECT_DIRECTORY="+tmp, "GIT_ALTERNATE_OBJECT_DIRECTORIES="+objects)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	runErr := cmd.Run()
	var exit *exec.ExitError
	switch {
	case runErr == nil:
	case errors.As(runErr, &exit) && exit.ExitCode() == 1:
	default:
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = runErr.Error()
		}
		return mergeResult{err: errors.New(msg)}
	}
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	r := mergeResult{conflicts: runErr != nil}
	if r.conflicts {
		for _, l := range lines[1:] {
			if l != "" {
				r.files = append(r.files, l)
			}
		}
		return r
	}
	if baseTree, err := git(ctx, dir, "rev-parse", baseRef+"^{tree}"); err == nil {
		r.sameTree = strings.TrimSpace(lines[0]) == baseTree
	}
	return r
}

// pushState compares the local branch with origin's copy.
func pushState(ctx context.Context, b *strings.Builder, dir, branch string) {
	local, remote := "refs/heads/"+branch, "refs/remotes/origin/"+branch
	hasLocal, hasRemote := refExists(ctx, dir, local), refExists(ctx, dir, remote)
	switch {
	case !hasLocal:
		b.WriteString("push: no local branch; only origin's copy\n")
	case !hasRemote:
		b.WriteString("push: not on origin (never pushed, or deleted there after a merge)\n")
	default:
		counts, err := git(ctx, dir, "rev-list", "--left-right", "--count", remote+"..."+local)
		if f := strings.Fields(counts); err == nil && len(f) == 2 {
			fmt.Fprintf(b, "push: unpushed=%s behind_origin=%s\n", f[1], f[0])
		}
	}
}

// worktreeState lists the thread's uncommitted changes.
func worktreeState(ctx context.Context, b *strings.Builder, t *db.Thread) {
	if t.Cwd == "" {
		return
	}
	if _, err := os.Stat(t.Cwd); err != nil {
		b.WriteString("worktree: gone (removed when the thread was resolved, or never made)\n")
		return
	}
	st, err := git(ctx, t.Cwd, "status", "--porcelain=v1", "--untracked-files=normal")
	if err != nil {
		fmt.Fprintf(b, "worktree: unreadable: %s\n", clip(err.Error(), 200))
		return
	}
	if st == "" {
		b.WriteString("worktree: clean\n")
		return
	}
	lines := strings.Split(st, "\n")
	fmt.Fprintf(b, "worktree: %d uncommitted %s: %s\n", len(lines), plural(len(lines), "change"), listCut(lines, gitStatusDirty))
}

// prRecords writes the thread's PRs as last read from GitHub, the failing
// checks by name. only limits them to one PR.
func prRecords(b *strings.Builder, links []db.ThreadLink, only int, now time.Time) {
	var lines []string
	for _, k := range links {
		if k.Kind != db.LinkPR || (only != 0 && k.Number != only) {
			continue
		}
		s := fmt.Sprintf("  #%d %q state=%s", k.Number, clip(k.Title, 100), k.State)
		if k.Head != "" {
			s += fmt.Sprintf(" branch=%s→%s", k.Head, k.Base)
		}
		if k.State == db.LinkStateOpen {
			s += fmt.Sprintf(" draft=%t checks=%s merge=%s", k.Draft, orUnread(k.CI), orUnread(k.MergeState))
			if c := k.Checks; c != nil {
				s += fmt.Sprintf(" (passing=%d failing=%d pending=%d", c.Passing, c.Failing, c.Pending)
				if len(c.Failed) > 0 {
					names := make([]string, len(c.Failed))
					for i, f := range c.Failed {
						names[i] = f.Name
					}
					s += " failed: " + strings.Join(names, ", ")
					if c.More > 0 {
						s += fmt.Sprintf(" and %d more", c.More)
					}
				}
				s += ")"
			}
		}
		s += " " + k.URL
		if k.RefreshedAt.IsZero() {
			s += " never read"
		} else {
			s += fmt.Sprintf(" read %s ago", now.Sub(k.RefreshedAt).Round(time.Second))
		}
		if k.LastError != "" {
			s += " (last refresh failed: " + clip(k.LastError, 120) + ")"
		}
		lines = append(lines, s)
	}
	if len(lines) == 0 {
		b.WriteString("PRs: none recorded for this thread\n")
		return
	}
	b.WriteString("PRs (as last read from GitHub; refresh=true reads them again):\n")
	b.WriteString(strings.Join(lines, "\n") + "\n")
}

// commitStatus says where a commit is: whether the base has it, which
// branches hold it, and which PR it belongs to.
func (c *Coordinator) commitStatus(ctx context.Context, p *db.Project, threads []db.Thread, in gitStatusInput) (string, error) {
	if !hexCommit.MatchString(in.Commit) {
		return "", fmt.Errorf("%q is not a commit id (4 to 64 hex digits)", in.Commit)
	}
	repo, err := pickRepo(p, in.Repo)
	if err != nil {
		return "", err
	}
	if repo == nil || repo.Kind == db.RepoDirectory {
		return "", errors.New("that directory is not a git repository")
	}
	base := repo.BaseBranch
	if in.Base != "" {
		base = in.Base
	}
	var b strings.Builder
	fmt.Fprintf(&b, "commit %s repo=%s\norigin: %s\n", in.Commit, repo.Path, fetchOrigin(ctx, repo.Path))
	full, err := git(ctx, repo.Path, "rev-parse", "--verify", "--quiet", in.Commit+"^{commit}")
	if err != nil || full == "" {
		return "", fmt.Errorf("no commit %s in %s", in.Commit, repo.Path)
	}
	info, _ := git(ctx, repo.Path, "log", "-1", "--no-color", "--format=%h%x00%s%x00%an%x00%cI", full)
	f := strings.SplitN(info, "\x00", 4)
	if len(f) == 4 {
		fmt.Fprintf(&b, "%s %q by %s, %s\n", f[0], clip(f[1], 160), f[2], f[3])
	}
	inBase := false
	if baseRef, baseLabel := branchRef(ctx, repo.Path, base, false); baseRef != "" {
		_, err := git(ctx, repo.Path, "merge-base", "--is-ancestor", full, baseRef)
		inBase = err == nil
		fmt.Fprintf(&b, "in %s: %s\n", baseLabel, yesNo(inBase))
	}
	if len(f) == 4 {
		if m := prSubject.FindStringSubmatch(f[1]); m != nil {
			fmt.Fprintf(&b, "its subject names PR #%s (GitHub's squash or merge commit of that PR)\n", m[1])
		}
	}
	refs, _ := git(ctx, repo.Path, "for-each-ref", "--contains", full, fmt.Sprintf("--count=%d", gitStatusContains+1), "--format=%(refname:short)", "refs/heads", "refs/remotes/origin")
	var names []string
	if refs != "" {
		names = strings.Split(refs, "\n")
	}
	switch {
	case len(names) == 0:
		b.WriteString("on branches: none (not reachable from any local or origin branch)\n")
	case len(names) > gitStatusContains:
		fmt.Fprintf(&b, "on branches (first %d; more exist): %s\n", gitStatusContains, strings.Join(names[:gitStatusContains], ", "))
	default:
		fmt.Fprintf(&b, "on branches: %s\n", strings.Join(names, ", "))
	}
	// Name the threads and PRs only for a commit the base lacks: a commit on
	// main is on every branch made since.
	if !inBase {
		on := map[string]bool{}
		for _, n := range names {
			on[strings.TrimPrefix(n, "origin/")] = true
		}
		for i := range threads {
			t := &threads[i]
			if t.Branch == "" || !on[t.Branch] {
				continue
			}
			fmt.Fprintf(&b, "thread %s %q has it on its branch %s\n", threadName(t), t.Title, t.Branch)
			for _, k := range t.Links {
				if k.Kind == db.LinkPR && (k.Head == "" || on[k.Head]) {
					fmt.Fprintf(&b, "  PR #%d state=%s %s\n", k.Number, k.State, k.URL)
				}
			}
		}
	}
	return envelope(trustRelay, clipLines(b.String(), gitStatusMaxChars), "source", "git", "kind", "git_status"), nil
}

// listCut joins the first n items and counts the rest.
func listCut(items []string, n int) string {
	if len(items) <= n {
		return strings.Join(items, ", ")
	}
	return strings.Join(items[:n], ", ") + fmt.Sprintf(" and %d more", len(items)-n)
}

// clipLines caps s at max bytes on a line boundary and says so.
func clipLines(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := strings.LastIndex(s[:max], "\n")
	if cut < 0 {
		cut = max
	}
	return s[:cut] + "\n… (cut at " + strconv.Itoa(max) + " characters)\n"
}

// originFetches rate-limits git_status's fetch: one per repository per
// fetchOriginGap, and one at a time.
var originFetches = &fetchGate{last: map[string]fetchRecord{}, running: map[string]*sync.Mutex{}}

const (
	fetchOriginGap     = time.Minute
	fetchOriginTimeout = 20 * time.Second
)

type fetchRecord struct {
	at  time.Time
	err error
}

type fetchGate struct {
	mu      sync.Mutex
	last    map[string]fetchRecord
	running map[string]*sync.Mutex
}

// fetchOrigin brings origin's branches up to date and says how fresh they
// are. It is best effort: a failure leaves the refs as they were and says so.
// No hook runs (core.hooksPath is emptied) and no prompt can wait.
func fetchOrigin(ctx context.Context, dir string) string {
	if _, err := git(ctx, dir, "remote", "get-url", "origin"); err != nil {
		return "no origin remote; local branches only"
	}
	g := originFetches
	key := filepath.Clean(dir)
	g.mu.Lock()
	run := g.running[key]
	if run == nil {
		run = &sync.Mutex{}
		g.running[key] = run
	}
	g.mu.Unlock()
	run.Lock()
	defer run.Unlock()
	g.mu.Lock()
	rec, seen := g.last[key]
	g.mu.Unlock()
	if !seen || time.Since(rec.at) >= fetchOriginGap {
		fctx, cancel := context.WithTimeout(ctx, fetchOriginTimeout)
		cmd := exec.CommandContext(fctx, "git", "-c", "core.fsmonitor=false", "-c", "core.hooksPath="+os.DevNull,
			"-C", dir, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "origin")
		cmd.Env = nonInteractiveEnv(fctx, dir)
		var errb bytes.Buffer
		cmd.Stderr = &errb
		err := cmd.Run()
		cancel()
		if err != nil {
			msg := strings.TrimSpace(errb.String())
			if msg == "" {
				msg = err.Error()
			}
			err = errors.New(clip(msg, 200))
		}
		rec = fetchRecord{at: time.Now(), err: err}
		g.mu.Lock()
		g.last[key] = rec
		g.mu.Unlock()
		if err != nil {
			return "fetch failed, refs may be stale: " + err.Error()
		}
		return "fetched just now"
	}
	if rec.err != nil {
		return fmt.Sprintf("last fetch %s ago failed, refs may be stale: %s", time.Since(rec.at).Round(time.Second), rec.err)
	}
	return fmt.Sprintf("fetched %s ago", time.Since(rec.at).Round(time.Second))
}
