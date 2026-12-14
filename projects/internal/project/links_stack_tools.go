package project

import (
	"context"
	"fmt"
	"strings"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// The thread tools' side of GitHub stacks (.design/github-tools.md, Stacked
// work): create_pr links a PR whose base is another open PR's branch into a
// native stack, merge merges a stacked PR through the async endpoint (with
// every open PR below it), and view says where a PR sits in its stack.

// stackChainMax bounds the walk down a chain of PRs that nobody linked.
const stackChainMax = 20

// linkIntoStack links PR pr, whose base may be another open PR's branch, into
// a GitHub stack: on top of the lower PR's stack when the lower PR is its top,
// or as a new stack of the chain below it. It returns what the tool's answer
// adds: nothing when the base is no open PR's branch. The PR is kept whatever
// happens; a link GitHub refuses is said, with why.
func (l *Links) linkIntoStack(ctx context.Context, repo GitHubRepo, pr GitHubItem) string {
	if pr.Base == "" {
		return ""
	}
	kept := func(why string) string {
		return fmt.Sprintf("\nPR #%d is kept but was not linked as a stack on GitHub: %s. Until it is, merging it alone would land it in %s, not in the stack's base.", pr.Number, why, pr.Base)
	}
	if st, err := l.gh.StackOf(ctx, repo, pr.Number); err != nil {
		return kept("could not read its stack: " + redact(err.Error()))
	} else if st != nil {
		return "\n" + describeStack(st, pr.Number, "is already in")
	}
	lower, err := l.gh.OpenPR(ctx, repo, pr.Base)
	if err != nil {
		return kept("could not read the PR of its base " + pr.Base + ": " + redact(err.Error()))
	}
	if lower == nil {
		return ""
	}
	st, err := l.gh.StackOf(ctx, repo, lower.Number)
	if err != nil {
		return kept("could not read the stack of PR #" + fmt.Sprint(lower.Number) + ": " + redact(err.Error()))
	}
	var linked *GitHubStack
	if st != nil {
		if len(st.PRs) == 0 || st.PRs[len(st.PRs)-1].Number != lower.Number {
			return kept(fmt.Sprintf("PR #%d below it is in stack #%d but not its top PR, and a stack does not fork", lower.Number, st.Number))
		}
		linked, err = l.gh.AddToStack(ctx, repo, st.Number, []int{pr.Number})
	} else {
		nums := []int{lower.Number, pr.Number}
		seen := map[int]bool{lower.Number: true, pr.Number: true}
		for cur, i := *lower, 0; i < stackChainMax; i++ {
			below, err := l.gh.OpenPR(ctx, repo, cur.Base)
			if err != nil || below == nil || seen[below.Number] {
				break
			}
			seen[below.Number] = true
			nums = append([]int{below.Number}, nums...)
			cur = *below
		}
		linked, err = l.gh.CreateStack(ctx, repo, nums)
	}
	if err != nil {
		return kept(redact(err.Error()))
	}
	return "\n" + describeStack(linked, pr.Number, "linked into")
}

// describeStack says where PR n sits in stack st, for a tool's answer.
func describeStack(st *GitHubStack, n int, verb string) string {
	var chain []string
	pos := 0
	for i, p := range st.PRs {
		w := fmt.Sprintf("#%d", p.Number)
		if p.State != "" && p.State != db.LinkStateOpen {
			w += " (" + p.State + ")"
		}
		chain = append(chain, w)
		if p.Number == n {
			pos = i + 1
		}
	}
	base := orBranch(st.Base)
	return fmt.Sprintf("PR #%d %s GitHub stack #%d into %s, position %d of %d (bottom first: %s). Merging a PR of the stack merges it and every open PR below it, all or none; GitHub then retargets and rebases the PRs above.",
		n, verb, st.Number, base, pos, len(st.PRs), strings.Join(chain, " → "))
}

// stackLine is view's word on a PR's stack: nothing when it is in none.
func stackLine(it GitHubItem) string {
	if it.Stack == nil {
		return ""
	}
	st := &GitHubStack{Number: it.Stack.Number, Base: it.Stack.Base, PRs: it.StackPRs}
	if len(st.PRs) == 0 {
		return fmt.Sprintf("\nstack: GitHub stack #%d into %s, position %d of %d", it.Stack.Number, orBranch(it.Stack.Base), it.Stack.Position, it.Stack.Size)
	}
	return "\nstack: " + describeStack(st, it.Number, "is in")
}

// stackOfHead is the stack merge that merging the thread's open PR of branch
// head would be: nil when that PR is in no stack and on no chain, is the
// bottom of a chain nobody linked, or there is no open PR of it yet.
func (l *Links) stackOfHead(ctx context.Context, t *db.Thread, head string) *StackPreview {
	if head == "" {
		head = t.Branch
	}
	links, err := l.store.ThreadLinks(t.ID)
	if err != nil {
		return nil
	}
	for _, k := range links {
		if k.Kind != db.LinkPR || k.State != db.LinkStateOpen || k.Head != head {
			continue
		}
		pre, err := l.StackPreview(ctx, t.ID, k.Repo, k.Number)
		// The bottom PR of a chain nobody linked merges alone, the plain way;
		// a PR of a linked stack only merges through the async endpoint.
		if err != nil || len(pre.PRs) < 2 || (pre.StackNumber == 0 && len(pre.landing()) < 2) {
			return nil
		}
		return &pre
	}
	return nil
}

// landing are the numbers of a stack merge's PRs that go in, bottom first.
func (p *StackPreview) landing() []int {
	out := []int{}
	for _, e := range p.PRs {
		if e.Lands {
			out = append(out, e.Number)
		}
	}
	return out
}

func numberList(nums []int) string {
	w := make([]string, len(nums))
	for i, n := range nums {
		w[i] = fmt.Sprintf("#%d", n)
	}
	return strings.Join(w, ", ")
}
