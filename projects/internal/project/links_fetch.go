package project

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// toolFetch is the read that brings what others merged into the thread's
// checkout (.design/github-tools.md, "Fetch").
const toolFetch = "fetch"

// defaultFetchTimeout bounds one fetch (Links.fetchTimeout): a first fetch of
// a large base can take a while, and it never waits for a person.
const defaultFetchTimeout = 3 * time.Minute

// lockRepo holds the fetch lock of one repository, keyed by its common git
// directory: every worktree of a checkout shares its objects and its
// refs/remotes/origin/*, so two threads of one repository fetch one at a time
// (the second then finds most of it there and brings only what is new). It
// waits as long as ctx lets it.
func (l *Links) lockRepo(ctx context.Context, common string) (unlock func(), err error) {
	l.fetchMu.Lock()
	sem := l.fetching[common]
	if sem == nil {
		sem = make(chan struct{}, 1)
		l.fetching[common] = sem
	}
	l.fetchMu.Unlock()
	select {
	case sem <- struct{}{}:
		return func() { <-sem }, nil
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("another fetch of this repository was still running when this call's time ran out: %w", ctx.Err())
		}
		return nil, ctx.Err()
	}
}

// Fetch brings GitHub's copies of the thread's base branch, its own branch and
// branch (when named) into the checkout the tools' way (githubRemote: https,
// the tools' credential, none of the checkout's git setup). Only origin's
// remote-tracking branches move (refs/remotes/origin/<b>); one whose branch is
// gone from GitHub is dropped, as --prune would. No local branch, no work tree
// and no other worktree is touched, so it asks no one. The answer says where
// the thread's branch stands against them and whether there is uncommitted
// work, and how to bring the base in.
func (l *Links) Fetch(ctx context.Context, t *db.Thread, branch string) (string, error) {
	lc, err := l.resolve(ctx, t)
	if err != nil {
		return "", err
	}
	dir := t.Cwd
	branch = strings.TrimSpace(branch)
	if branch != "" {
		if err := checkBranchName(ctx, dir, branch); err != nil {
			return "", err
		}
	}
	gr, err := l.remote(ctx, lc.repo)
	if err != nil {
		return "", err
	}
	base := t.BaseBranch
	if base == "" {
		if base, err = l.gh.DefaultBranch(ctx, lc.repo); err != nil {
			return "", err
		}
	}
	var want []string
	for _, b := range []string{base, lc.head, branch} {
		if b != "" && !slices.Contains(want, b) {
			want = append(want, b)
		}
	}
	common, err := git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", err
	}
	unlock, err := l.lockRepo(ctx, common)
	if err != nil {
		return "", err
	}
	defer unlock()
	// The deadline is the fetch's own, after the wait for the lock.
	fctx, cancel := context.WithTimeout(ctx, l.fetchTimeout)
	defer cancel()
	var lines []string
	err = gr.scratch(fctx, dir, l.fetchTimeout, true, func(g scratchGit) error {
		args := []string{"ls-remote", "--heads", gr.url}
		for _, b := range want {
			args = append(args, "refs/heads/"+b)
		}
		out, err := g(args...)
		if err != nil {
			return fetchError(gr, out, err)
		}
		on := map[string]string{}
		for _, line := range strings.Split(out, "\n") {
			if sha, ref, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok {
				on[strings.TrimPrefix(ref, "refs/heads/")] = sha
			}
		}
		if on[base] == "" {
			return fmt.Errorf("base branch %s is not on GitHub, so there is nothing to fetch for it", base)
		}
		if branch != "" && on[branch] == "" {
			return fmt.Errorf("branch %s is not on GitHub, so there is nothing to fetch for it", branch)
		}
		// What the checkout already has, so only what is new comes over.
		if err := seedHaves(ctx, dir, g); err != nil {
			return err
		}
		fetch := []string{"fetch", "--quiet", "--no-tags", gr.url}
		var got []string
		for _, b := range want {
			if on[b] != "" {
				fetch = append(fetch, "+refs/heads/"+b+":refs/fetched/"+b)
				got = append(got, b)
			}
		}
		if out, err := g(fetch...); err != nil {
			return fetchError(gr, out, err)
		}
		for _, b := range got {
			sha, err := g("rev-parse", "--verify", "refs/fetched/"+b+"^{commit}")
			if err != nil {
				return fmt.Errorf("fetching %s brought no commit: %s", b, clip(sha, 300))
			}
			ref := "refs/remotes/origin/" + b
			old, _ := git(ctx, dir, "rev-parse", "--verify", "--quiet", ref)
			if _, err := git(ctx, dir, "update-ref", ref, sha); err != nil {
				return err
			}
			switch {
			case old == "":
				lines = append(lines, fmt.Sprintf("origin/%s: new, at %s", b, shortSHA(sha)))
			case old != sha:
				lines = append(lines, fmt.Sprintf("origin/%s: %s → %s", b, shortSHA(old), shortSHA(sha)))
			default:
				lines = append(lines, fmt.Sprintf("origin/%s: unchanged at %s", b, shortSHA(sha)))
			}
		}
		for _, b := range want {
			if on[b] != "" {
				continue
			}
			ref := "refs/remotes/origin/" + b
			if old, _ := git(ctx, dir, "rev-parse", "--verify", "--quiet", ref); old != "" {
				if _, err := git(ctx, dir, "update-ref", "-d", ref); err != nil {
					return err
				}
				lines = append(lines, fmt.Sprintf("origin/%s: %s is no longer on GitHub (deleted, maybe after its PR merged); dropped this checkout's copy", b, b))
			}
		}
		return nil
	})
	if errors.Is(fctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
		return "", fmt.Errorf("fetching from GitHub did not finish within %s and was stopped; no local branch or file changed, and origin's remote-tracking branches moved before it stopped: %s. Call fetch again later, or report it", l.fetchTimeout, movedSoFar(lines))
	}
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("Fetched from GitHub (only origin's remote-tracking branches moved; no local branch changed):\n")
	for _, line := range lines {
		b.WriteString("- " + line + "\n")
	}
	head := lc.head
	if head == "" {
		head = "HEAD"
	}
	ahead, behind, ok := aheadBehind(ctx, dir, head, "refs/remotes/origin/"+base)
	switch {
	case !ok:
	case behind == 0:
		fmt.Fprintf(&b, "%s has everything on origin/%s (%s ahead).\n", head, base, commits(ahead))
	default:
		fmt.Fprintf(&b, "%s is %s ahead of origin/%s and %d behind. To bring them in: `git merge origin/%s` (create_pr then pushes without force), or rebase onto origin/%s (then create_pr with force=true).\n", head, commits(ahead), base, behind, base, base)
	}
	if lc.head != "" && lc.head != base {
		if _, theirs, ok := aheadBehind(ctx, dir, lc.head, "refs/remotes/origin/"+lc.head); ok && theirs > 0 {
			fmt.Fprintf(&b, "origin/%s has %s this branch does not: look at `git log %s..origin/%s` before pushing.\n", lc.head, commits(theirs), lc.head, lc.head)
		}
	}
	if status, err := git(ctx, dir, "status", "--porcelain", "--untracked-files=normal"); err == nil && status != "" {
		fmt.Fprintf(&b, "The work tree has uncommitted changes (%d paths): commit them before merging or rebasing.\n", len(strings.Split(status, "\n")))
	}
	return b.String(), nil
}

// seedHaves gives the scratch repository refs at the commits the checkout
// already has from GitHub and at its HEAD, so the fetch negotiates from them
// instead of bringing the whole history again.
func seedHaves(ctx context.Context, dir string, g scratchGit) error {
	out, _ := git(ctx, dir, "for-each-ref", "--format=%(objectname)", "refs/remotes/origin/")
	shas := strings.Fields(out)
	if h, err := git(ctx, dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err == nil {
		shas = append(shas, h)
	}
	for i, sha := range shas {
		if out, err := g("update-ref", "refs/haves/"+strconv.Itoa(i), sha); err != nil {
			return fmt.Errorf("preparing the fetch failed: %s", clip(out, 300))
		}
	}
	return nil
}

// fetchError words a failed ls-remote or fetch.
func fetchError(gr githubRemote, msg string, err error) error {
	if msg == "" {
		msg = err.Error()
	}
	if strings.Contains(msg, "Authentication failed") || strings.Contains(msg, "could not read Username") || strings.Contains(msg, "returned error: 403") {
		return fmt.Errorf("fetching failed: GitHub did not accept the %s sign-in (the user can run `gh auth login`, or `gh auth refresh -s repo`): %s", orGH(gr.cred.Source), clip(msg, 400))
	}
	return fmt.Errorf("fetching from GitHub failed: %s", clip(msg, 600))
}

// aheadBehind counts the commits a has beyond b and b beyond a.
func aheadBehind(ctx context.Context, dir, a, b string) (ahead, behind int, ok bool) {
	out, err := git(ctx, dir, "rev-list", "--left-right", "--count", a+"..."+b)
	if err != nil {
		return 0, 0, false
	}
	f := strings.Fields(out)
	if len(f) != 2 {
		return 0, 0, false
	}
	ahead, _ = strconv.Atoi(f[0])
	behind, _ = strconv.Atoi(f[1])
	return ahead, behind, true
}

func commits(n int) string {
	if n == 1 {
		return "1 commit"
	}
	return strconv.Itoa(n) + " commits"
}

func shortSHA(sha string) string { return sha[:min(len(sha), 10)] }

func movedSoFar(lines []string) string {
	if len(lines) == 0 {
		return "none"
	}
	return strings.Join(lines, "; ")
}
