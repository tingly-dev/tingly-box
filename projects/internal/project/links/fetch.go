package links

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/gitcli"
	"github.com/tingly-dev/tingly-box/projects/internal/project/github"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// defaultFetchTimeout bounds one fetch (Service.FetchTimeout): a first fetch of
// a large base can take a while, and it never waits for a person.
const defaultFetchTimeout = 3 * time.Minute

// Fetch brings GitHub's copies of the thread's base branch, its own branch and
// branch (when named) into the checkout the tools' way (github.Remote: https,
// the tools' credential, none of the checkout's git setup). Only origin's
// remote-tracking branches move (refs/remotes/origin/<b>); one whose branch is
// gone from GitHub is dropped, as --prune would. No local branch, no work tree
// and no other worktree is touched, so it asks no one. The answer says where
// the thread's branch stands against them and whether there is uncommitted
// work, and how to bring the base in.
func (l *Service) Fetch(ctx context.Context, t *db.Thread, branch string) (string, error) {
	lc, err := l.resolve(ctx, t)
	if err != nil {
		return "", err
	}
	dir := t.Cwd
	branch = strings.TrimSpace(branch)
	if branch != "" {
		if err := gitcli.CheckBranchName(ctx, dir, branch); err != nil {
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
	var lines []string
	err = gr.Scratch(ctx, dir, l.FetchTimeout, true, func(g github.ScratchGit) error {
		old := originRefs(ctx, dir)
		args := []string{"ls-remote", "--heads", gr.URL}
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
		// What the checkout already has are the haves, so only what is new
		// comes over: the scratch repository has no refs of its own.
		fetch := []string{"fetch", "--quiet", "--no-tags"}
		for _, sha := range haves(ctx, dir, old) {
			fetch = append(fetch, "--negotiation-tip="+sha)
		}
		fetch = append(fetch, gr.URL)
		for _, b := range want {
			if on[b] != "" {
				fetch = append(fetch, "+refs/heads/"+b+":refs/fetched/"+b)
			}
		}
		if out, err := g(fetch...); err != nil {
			return fetchError(gr, out, err)
		}
		out, err = g("for-each-ref", "--format=%(objecttype) %(objectname) %(refname:strip=2)", "refs/fetched/")
		if err != nil {
			return fmt.Errorf("reading what the fetch brought failed: %s", utils.Clip(out, 300))
		}
		got := map[string]string{}
		for _, line := range strings.Split(out, "\n") {
			if f := strings.Fields(line); len(f) == 3 && f[0] == "commit" {
				got[f[2]] = f[1]
			}
		}
		// Every move in one transaction: all of them or none.
		var tx strings.Builder
		for _, b := range want {
			ref, was := "refs/remotes/origin/"+b, old[b]
			switch sha := got[b]; {
			case on[b] != "" && sha == "":
				return fmt.Errorf("fetching %s brought no commit", b)
			case sha != "":
				fmt.Fprintf(&tx, "update %s %s\n", ref, sha)
				switch was {
				case "":
					lines = append(lines, fmt.Sprintf("origin/%s: new, at %s", b, shortSHA(sha)))
				case sha:
					lines = append(lines, fmt.Sprintf("origin/%s: unchanged at %s", b, shortSHA(sha)))
				default:
					lines = append(lines, fmt.Sprintf("origin/%s: %s → %s", b, shortSHA(was), shortSHA(sha)))
				}
			case was != "":
				fmt.Fprintf(&tx, "delete %s %s\n", ref, was)
				lines = append(lines, fmt.Sprintf("origin/%s: %s is no longer on GitHub (deleted, maybe after its PR merged); dropped this checkout's copy", b, b))
			}
		}
		_, err = gitcli.RunInput(ctx, dir, tx.String(), "update-ref", "--stdin")
		return err
	})
	if errors.Is(err, github.ErrGitTimeout) {
		return "", fmt.Errorf("fetching from GitHub did not finish within %s and was stopped; nothing changed in this checkout. Call fetch again later, or report it", l.FetchTimeout)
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
		fmt.Fprintf(&b, "%s is %s ahead of origin/%s and %s behind. To bring them in: `git merge origin/%s` (create_pr then pushes without force), or rebase onto origin/%s (then create_pr with force=true).\n", head, commits(ahead), base, commits(behind), base, base)
	}
	if lc.head != "" && lc.head != base {
		if _, theirs, ok := aheadBehind(ctx, dir, lc.head, "refs/remotes/origin/"+lc.head); ok && theirs > 0 {
			fmt.Fprintf(&b, "origin/%s has %s this branch does not: look at `git log %s..origin/%s` before pushing.\n", lc.head, commits(theirs), lc.head, lc.head)
		}
	}
	if status, err := gitcli.Run(ctx, dir, "status", "--porcelain", "--untracked-files=normal"); err == nil && status != "" {
		fmt.Fprintf(&b, "The work tree has uncommitted changes (%d paths): commit them before merging or rebasing.\n", len(strings.Split(status, "\n")))
	}
	return b.String(), nil
}

// originRefs is origin's remote-tracking branches of the checkout, by name.
func originRefs(ctx context.Context, dir string) map[string]string {
	out, _ := gitcli.Run(ctx, dir, "for-each-ref", "--format=%(objectname) %(refname:strip=3)", "refs/remotes/origin/")
	refs := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if sha, name, ok := strings.Cut(line, " "); ok {
			refs[name] = sha
		}
	}
	return refs
}

// haves are the commits the fetch negotiates from: origin's branches as the
// checkout has them, and its HEAD.
func haves(ctx context.Context, dir string, origin map[string]string) []string {
	var shas []string
	for _, sha := range origin {
		shas = append(shas, sha)
	}
	if h, err := gitcli.Run(ctx, dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err == nil {
		shas = append(shas, h)
	}
	slices.Sort(shas)
	return slices.Compact(shas)
}

// fetchError words a failed ls-remote or fetch.
func fetchError(gr github.Remote, msg string, err error) error {
	if msg == "" {
		msg = err.Error()
	}
	if authRefused(msg) {
		return fmt.Errorf("fetching failed: GitHub did not accept the %s sign-in (the user can run `gh auth login`, or `gh auth refresh -s repo`): %s", orGH(gr.Cred.Source), utils.Clip(msg, 400))
	}
	return fmt.Errorf("fetching from GitHub failed: %s", utils.Clip(msg, 600))
}

// aheadBehind counts the commits a has beyond b and b beyond a.
func aheadBehind(ctx context.Context, dir, a, b string) (ahead, behind int, ok bool) {
	out, err := gitcli.Run(ctx, dir, "rev-list", "--left-right", "--count", a+"..."+b)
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
