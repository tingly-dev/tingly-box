package project

import (
	"context"
	"errors"
	"fmt"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// The user's stack merge from the panel (.design/stacked-prs.md): what
// merging a stacked PR takes with it, and the merge itself through GitHub's
// async endpoint, the only one that merges a stack. Rebasing and retargeting
// the PRs above stay GitHub's.

// ErrNotStacked is a PR that is in no stack and on no chain of open PRs: the
// thread's plain Merge is the way for it.
var ErrNotStacked = errors.New("this PR is not in a stack: no other open PR is below or above it")

// ErrBadStackMethod is a stack merge asked for with another method.
var ErrBadStackMethod = errors.New(`method must be "squash" or "merge"`)

// StackEntry is one PR of a stack, as the confirm lists it.
type StackEntry struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	// State is open, merged or closed.
	State string `json:"state" enum:"open,merged,closed"`
	Draft bool   `json:"draft,omitempty"`
	Head  string `json:"head"`
	Base  string `json:"base"`
	// CI and MergeState are what the PR's record last said; empty when no
	// thread records it.
	CI         string `json:"ci,omitempty"`
	MergeState string `json:"merge_state,omitempty"`
	// Lands is whether merging up to the asked PR merges this one.
	Lands bool `json:"lands"`
}

// StackPreview is what merging a stack up to one PR would do.
type StackPreview struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	// StackNumber is the stack on GitHub; 0 when the PRs only chain and are
	// not linked yet: the merge links them first.
	StackNumber int `json:"stack_number"`
	// Base is the branch the stack merges into.
	Base string `json:"base"`
	// PRs are bottom first.
	PRs []StackEntry `json:"prs"`
}

// StackMergeResult is what GitHub did with a stack merge.
type StackMergeResult struct {
	// Status is merged, enqueued (handed to the merge queue), pending (GitHub
	// is still on it; the PRs' next reading shows the outcome) or failed.
	Status  string `json:"status" enum:"merged,enqueued,pending,failed"`
	Message string `json:"message,omitempty"`
	// Lands are the PRs the merge takes, bottom first; Merged are those
	// GitHub now says are merged.
	Lands []int `json:"lands"`
	// Base is the branch the stack merges into.
	Base   string `json:"base"`
	Merged []int  `json:"merged"`
	// Linked is set when the merge first linked the chain into a stack.
	Linked bool `json:"linked,omitempty"`
}

// projectPR is a PR some thread of the project records.
type projectPR struct {
	threadID string
	link     db.ThreadLink
}

// projectPRs are the PRs of repo the threads of t's project record, the
// newest record of each number.
func (l *Links) projectPRs(t *db.Thread, repo string) (map[int]projectPR, error) {
	threads, err := l.store.ListThreads(t.ProjectID)
	if err != nil {
		return nil, err
	}
	out := map[int]projectPR{}
	for _, th := range threads {
		for _, k := range th.Links {
			if k.Kind != db.LinkPR || k.Repo != repo {
				continue
			}
			if cur, ok := out[k.Number]; ok && !k.RefreshedAt.After(cur.link.RefreshedAt) {
				continue
			}
			out[k.Number] = projectPR{th.ID, k}
		}
	}
	return out, nil
}

// chainOf is the open PRs around pr that chain by branch, bottom first:
// each one's base is the head of the one before. GitHub has not linked them.
func chainOf(prs map[int]projectPR, pr db.ThreadLink) []db.ThreadLink {
	byHead := map[string]db.ThreadLink{}
	byBase := map[string][]db.ThreadLink{}
	for _, p := range prs {
		if p.link.State != db.LinkStateOpen || p.link.Head == "" {
			continue
		}
		byHead[p.link.Head] = p.link
		byBase[p.link.Base] = append(byBase[p.link.Base], p.link)
	}
	chain := []db.ThreadLink{pr}
	seen := map[int]bool{pr.Number: true}
	for cur := pr; ; {
		below, ok := byHead[cur.Base]
		if !ok || seen[below.Number] {
			break
		}
		seen[below.Number] = true
		chain = append([]db.ThreadLink{below}, chain...)
		cur = below
	}
	for cur := pr; ; {
		above := byBase[cur.Head]
		// A fork in the chain (two PRs on one branch) is no stack to guess at.
		if len(above) != 1 || seen[above[0].Number] {
			break
		}
		seen[above[0].Number] = true
		chain = append(chain, above[0])
		cur = above[0]
	}
	return chain
}

// StackPreview is what merging the stack of thread's PR number up to it
// would merge: GitHub's stack when there is one, else the chain of open PRs
// the project's threads record.
func (l *Links) StackPreview(ctx context.Context, threadID, repo string, number int) (StackPreview, error) {
	t, k, gr, err := l.stackPR(threadID, repo, number)
	if err != nil {
		return StackPreview{}, err
	}
	prs, err := l.projectPRs(t, k.Repo)
	if err != nil {
		return StackPreview{}, err
	}
	out := StackPreview{Repo: k.Repo, Number: number, PRs: []StackEntry{}}
	st, err := l.gh.StackOf(ctx, gr, number)
	if err != nil {
		return StackPreview{}, err
	}
	if st != nil {
		out.StackNumber, out.Base = st.Number, st.Base
		lands := true
		for _, p := range st.PRs {
			e := StackEntry{Number: p.Number, Title: p.Title, URL: p.URL, State: p.State, Draft: p.Draft, Head: p.Head, Base: p.Base, Lands: lands && p.State == db.LinkStateOpen}
			if rec, ok := prs[p.Number]; ok {
				e.CI, e.MergeState = rec.link.CI, rec.link.MergeState
				if e.Title == "" {
					e.Title, e.URL = rec.link.Title, rec.link.URL
				}
			}
			if p.Number == number {
				lands = false
			}
			out.PRs = append(out.PRs, e)
		}
		return out, nil
	}
	if k.State != db.LinkStateOpen {
		return StackPreview{}, fmt.Errorf("PR #%d is not open", number)
	}
	chain := chainOf(prs, *k)
	if len(chain) < 2 {
		return StackPreview{}, ErrNotStacked
	}
	out.Base = chain[0].Base
	lands := true
	for _, c := range chain {
		out.PRs = append(out.PRs, StackEntry{Number: c.Number, Title: c.Title, URL: c.URL, State: c.State, Draft: c.Draft, Head: c.Head, Base: c.Base, CI: c.CI, MergeState: c.MergeState, Lands: lands})
		if c.Number == number {
			lands = false
		}
	}
	return out, nil
}

// stackPR is the thread's record of PR number in repo.
func (l *Links) stackPR(threadID, repo string, number int) (*db.Thread, *db.ThreadLink, GitHubRepo, error) {
	t, err := l.store.GetThread(threadID)
	if err != nil {
		return nil, nil, GitHubRepo{}, err
	}
	k, err := l.store.FindThreadLink(threadID, repo, number)
	if err != nil {
		return nil, nil, GitHubRepo{}, err
	}
	if k.Kind != db.LinkPR {
		return nil, nil, GitHubRepo{}, db.ErrNotFound
	}
	gr, err := repoOfLink(k)
	if err != nil {
		return nil, nil, GitHubRepo{}, err
	}
	return t, k, gr, nil
}

// MergeStack merges the stack of thread's PR number up to it, at the user's
// click: every open PR below it goes too, all or none. A chain GitHub has not
// linked is linked first (the user does the same on github.com before a
// stack merge). The result is read once after a bounded wait, never polled;
// then the PRs that went in are read again, so every thread that records one
// shows it merged and the coordinator hears of it as of any merge on GitHub.
func (l *Links) MergeStack(ctx context.Context, threadID, repo string, number int, method string) (StackMergeResult, error) {
	if method != MergeSquash && method != MergeCommit {
		return StackMergeResult{}, ErrBadStackMethod
	}
	pre, err := l.StackPreview(ctx, threadID, repo, number)
	if err != nil {
		return StackMergeResult{}, err
	}
	t, k, gr, err := l.stackPR(threadID, repo, number)
	if err != nil {
		return StackMergeResult{}, err
	}
	out := StackMergeResult{Merged: []int{}, Lands: pre.landing(), Base: pre.Base}
	if pre.StackNumber == 0 {
		nums := make([]int, 0, len(pre.PRs))
		for _, p := range pre.PRs {
			nums = append(nums, p.Number)
		}
		if _, err := l.gh.CreateStack(ctx, gr, nums); err != nil {
			return out, fmt.Errorf("could not link the PRs into a stack on GitHub, so nothing was merged: %w", err)
		}
		out.Linked = true
	}
	res, err := MergeAsyncOnce(ctx, l.gh, gr, number, AsyncMergeRequest{Method: method}, l.stackMergeWait)
	if err != nil {
		return out, fmt.Errorf("GitHub did not take the merge of PR #%d: %w", number, err)
	}
	out.Status, out.Message = res.Status, res.Message
	if res.Status != AsyncMerged {
		return out, nil
	}
	prs, err := l.projectPRs(t, k.Repo)
	if err != nil {
		return out, nil
	}
	for _, p := range pre.PRs {
		if !p.Lands {
			continue
		}
		rec, ok := prs[p.Number]
		if !ok {
			out.Merged = append(out.Merged, p.Number)
			continue
		}
		// Every thread that records it, not only the one the click came from.
		merged := false
		for _, holder := range l.holders(t, k.Repo, p.Number) {
			link := holder.link
			ch, err := l.refresh(ctx, holder.threadID, &link)
			if err != nil {
				logrus.WithError(err).Warn("projects: cannot read a PR after its stack merge")
				continue
			}
			l.deliver(ch)
			merged = merged || link.State == db.LinkStateMerged
		}
		if merged || rec.link.State == db.LinkStateMerged {
			out.Merged = append(out.Merged, p.Number)
		}
	}
	return out, nil
}

// holders are the threads of t's project that record PR number of repo.
func (l *Links) holders(t *db.Thread, repo string, number int) []projectPR {
	threads, err := l.store.ListThreads(t.ProjectID)
	if err != nil {
		return nil
	}
	var out []projectPR
	for _, th := range threads {
		for _, k := range th.Links {
			if k.Kind == db.LinkPR && k.Repo == repo && k.Number == number {
				out = append(out, projectPR{th.ID, k})
			}
		}
	}
	return out
}
