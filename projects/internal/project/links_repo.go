package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// Which repository a GitHub tool's call acts on (.design/github-tools.md,
// "Which repository"). Every tool takes an optional repo:
//
//   - empty: the thread's own checkout, as before; when that is not a git
//     checkout (a thread started without a directory in a project with
//     several), the project's git directories that have the branch, and only
//     when exactly one has it;
//   - an absolute path: the git checkout at that path, which has to be inside
//     the thread's working directory or one of the project's directories;
//     no git runs anywhere else;
//   - owner/name: that repository on GitHub, through the project's checkout of
//     it when there is one (the calls that push need one); a repository that
//     is none of the project's is always put to the user before a write.

// linkTarget is what a call names: its repo input, and the branch it pushes
// (create_pr and merge), used to find the checkout when the thread's own
// directory is not one.
type linkTarget struct {
	repo string
	head string
}

// projectRoot is a directory a path may point into, and the project
// directory it stands for (Thread.RepoPath of the threads in it).
type projectRoot struct {
	dir      string
	repoPath string
}

// resolve finds the GitHub repository and checkout a call lands in.
func (l *Links) resolve(ctx context.Context, t *db.Thread, in linkTarget) (*linkContext, error) {
	target := strings.TrimSpace(in.repo)
	var (
		lc  *linkContext
		err error
	)
	switch {
	case target == "":
		lc, err = l.resolveOwn(ctx, t, in.head)
	case filepath.IsAbs(target):
		lc, err = l.resolvePath(ctx, t, target)
	default:
		repo, ok := repoOfPath(target)
		if !ok || strings.HasSuffix(target, ".git") || strings.Count(target, "/") != 1 {
			return nil, fmt.Errorf("repo %q is neither an absolute path to a checkout nor a GitHub repository as owner/name", target)
		}
		lc, err = l.resolveSlug(ctx, t, repo)
	}
	if err != nil {
		return nil, err
	}
	if lc.dir != "" && lc.head == "" {
		lc.head = HeadBranch(ctx, lc.dir)
	}
	return lc, nil
}

// resolveOwn is the thread's own repository: its checkout's origin.
func (l *Links) resolveOwn(ctx context.Context, t *db.Thread, head string) (*linkContext, error) {
	if t.Cwd == "" {
		return nil, errors.New("this thread has no working directory, so there is no repository to use: pass repo")
	}
	repo, err := originRepo(ctx, t.Cwd)
	if err == nil {
		lc := &linkContext{t: t, repo: repo, dir: t.Cwd, ownRepo: true, repoPath: t.RepoPath, head: t.Branch}
		if p := l.project(t); p != nil && len(gitDirs(p)) > 1 {
			lc.named = describeRepo(lc)
		}
		return lc, nil
	}
	if !errors.Is(err, errNoOrigin) || isCheckout(ctx, t.Cwd) {
		return nil, err
	}
	// The thread's directory is not a checkout: the project's directory
	// that has the branch, when exactly one has it.
	p := l.project(t)
	if p == nil || len(gitDirs(p)) == 0 {
		return nil, err
	}
	if head = strings.TrimSpace(head); head == "" {
		head = t.Branch
	}
	if head == "" {
		return nil, fmt.Errorf("this thread's directory is not a git checkout: pass repo, a path or owner/name of one of the project's repositories (%s)", strings.Join(gitDirs(p), ", "))
	}
	var found []string
	for _, dir := range gitDirs(p) {
		if BranchExists(ctx, dir, head) {
			found = append(found, dir)
		}
	}
	switch len(found) {
	case 0:
		return nil, fmt.Errorf("none of the project's repositories (%s) has a local branch %s: pass repo", strings.Join(gitDirs(p), ", "), head)
	case 1:
	default:
		return nil, fmt.Errorf("branch %s is in more than one of the project's repositories (%s): pass repo to say which", head, strings.Join(found, ", "))
	}
	repo, err = originRepo(ctx, found[0])
	if err != nil {
		return nil, fmt.Errorf("%s: %w", found[0], err)
	}
	lc := &linkContext{t: t, repo: repo, dir: found[0], repoPath: found[0]}
	lc.named = describeRepo(lc)
	return lc, nil
}

// resolvePath is the checkout at path, inside the thread's or the project's
// directories. Containment is checked before any git runs there, and again
// on the checkout's top level, which git finds upwards from path.
func (l *Links) resolvePath(ctx context.Context, t *db.Thread, path string) (*linkContext, error) {
	p := l.project(t)
	roots := allowedRoots(t, p)
	real, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("repo %s cannot be used: %w", path, unwrapPathErr(err))
	}
	root, ok := within(real, roots)
	if !ok {
		return nil, fmt.Errorf("repo %s is outside this thread's working directory and the project's directories (%s): only a checkout inside them can be used; add the directory to the project, or pass the repository as owner/name", path, strings.Join(rootDirs(roots), ", "))
	}
	top, err := git(ctx, real, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("repo %s is not a git checkout", path)
	}
	if top, err = filepath.EvalSymlinks(top); err != nil {
		return nil, fmt.Errorf("repo %s cannot be used: %w", path, unwrapPathErr(err))
	}
	if !inside(top, root.dir) {
		return nil, fmt.Errorf("repo %s is not a git checkout inside %s (git found the repository at %s)", path, root.dir, top)
	}
	repo, err := originRepo(ctx, top)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", top, err)
	}
	lc := &linkContext{t: t, repo: repo, dir: top, repoPath: root.repoPath}
	if l.isThreadRepo(ctx, t, top, root) {
		lc.ownRepo, lc.head = true, t.Branch
	}
	lc.named = describeRepo(lc)
	return lc, nil
}

// resolveSlug is owner/name on GitHub, with the checkout of it among the
// thread's and the project's directories when there is one.
func (l *Links) resolveSlug(ctx context.Context, t *db.Thread, repo GitHubRepo) (*linkContext, error) {
	lc := &linkContext{t: t, repo: repo}
	if t.Cwd != "" {
		if own, err := originRepo(ctx, t.Cwd); err == nil && sameRepo(own, repo) {
			lc.repo, lc.dir, lc.ownRepo, lc.repoPath, lc.head = own, t.Cwd, true, t.RepoPath, t.Branch
			lc.named = describeRepo(lc)
			return lc, nil
		}
	}
	p := l.project(t)
	if p != nil {
		for _, dir := range gitDirs(p) {
			if got, err := originRepo(ctx, dir); err == nil && sameRepo(got, repo) {
				lc.repo, lc.dir, lc.repoPath = got, dir, dir
				lc.named = describeRepo(lc)
				return lc, nil
			}
		}
	}
	lc.foreign = true
	lc.named = describeRepo(lc)
	return lc, nil
}

// needCheckout refuses a call that pushes when the repository was named
// without a checkout of it.
func needCheckout(lc *linkContext) error {
	if lc.dir != "" {
		return nil
	}
	return fmt.Errorf("%s has no checkout in this thread's or the project's directories, and a PR is pushed from a local branch: pass repo as the absolute path of a checkout inside them (or add the repository to the project)", lc.repo.Slug())
}

// project is the thread's project, nil when it cannot be read.
func (l *Links) project(t *db.Thread) *db.Project {
	if t.ProjectID == "" {
		return nil
	}
	p, err := l.store.GetProject(t.ProjectID)
	if err != nil {
		return nil
	}
	return p
}

// gitDirs are the project's git directories, as configured.
func gitDirs(p *db.Project) []string {
	var out []string
	for _, r := range p.Repos {
		if r.Path != "" && p.EffectiveRepo(r).Kind == db.RepoGit {
			out = append(out, r.Path)
		}
	}
	return out
}

// allowedRoots are where a path may point: the thread's working directory,
// each of the project's directories, and a folder's own path. Each is
// resolved through its symlinks; one that cannot be is left out.
func allowedRoots(t *db.Thread, p *db.Project) []projectRoot {
	var out []projectRoot
	add := func(dir, repoPath string) {
		if dir == "" || !filepath.IsAbs(dir) {
			return
		}
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			out = append(out, projectRoot{dir: real, repoPath: repoPath})
		}
	}
	add(t.Cwd, t.RepoPath)
	if p != nil {
		for _, r := range p.Repos {
			add(r.Path, r.Path)
		}
		add(p.Path, "")
	}
	return out
}

func rootDirs(roots []projectRoot) []string {
	out := make([]string, 0, len(roots))
	for _, r := range roots {
		out = append(out, r.dir)
	}
	return out
}

// within is the first root path is inside of.
func within(path string, roots []projectRoot) (projectRoot, bool) {
	for _, r := range roots {
		if inside(path, r.dir) {
			return r, true
		}
	}
	return projectRoot{}, false
}

// inside is whether path is dir or below it; both are clean absolute paths.
func inside(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// isThreadRepo is whether top is the thread's own checkout or a checkout of
// the thread's project directory, whose branches (shared by its worktrees)
// include the thread's own.
func (l *Links) isThreadRepo(ctx context.Context, t *db.Thread, top string, root projectRoot) bool {
	if t.Cwd != "" {
		if own, err := git(ctx, t.Cwd, "rev-parse", "--show-toplevel"); err == nil {
			if real, err := filepath.EvalSymlinks(own); err == nil && real == top {
				return true
			}
		}
	}
	return t.RepoPath != "" && root.repoPath == t.RepoPath
}

// isCheckout is whether dir is inside a git work tree.
func isCheckout(ctx context.Context, dir string) bool {
	out, err := git(ctx, dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

func sameRepo(a, b GitHubRepo) bool { return strings.EqualFold(a.Slug(), b.Slug()) }

// describeRepo says which repository a call used, for its answer.
func describeRepo(lc *linkContext) string {
	if lc.dir == "" {
		return lc.repo.Slug() + " (no checkout of it in this project)"
	}
	return fmt.Sprintf("%s (checkout %s)", lc.repo.Slug(), lc.dir)
}

// foreignGate puts a write to a repository that is none of the project's to
// the user, whatever the project auto-approves; "allow for this thread"
// remembers the tool and the repository.
func foreignGate(lc *linkContext, tool string, gc gateCall, a Approval) (gateCall, Approval) {
	if !lc.foreign {
		return gc, a
	}
	gc.never = append(gc.never, fmt.Sprintf("repository %s is not one of this project's", lc.repo.Slug()))
	if a.Key == "" {
		a.Key = fmt.Sprintf("%s\x00%s", tool, lc.repo.Slug())
	}
	return gc, a
}

// gitDir is where a git command that needs no repository runs (a branch name
// check) when the call has no checkout: never the server's own directory.
func (lc *linkContext) gitDir() string {
	if lc.dir != "" {
		return lc.dir
	}
	return os.TempDir()
}

// unwrapPathErr drops the path from a *PathError: the caller names it.
func unwrapPathErr(err error) error {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

// withRepo adds which repository was used to a tool's answer, when that is
// not plain from the thread.
func withRepo(out string, lc *linkContext) string {
	if lc == nil || lc.named == "" {
		return out
	}
	return out + "\nrepository: " + lc.named
}
