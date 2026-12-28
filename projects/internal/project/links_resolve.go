package project

import (
	"context"
	"errors"
	"fmt"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/links"
)

// Resolving a PR's conflicts from the thread's card (thread-events.md §11):
// the user's click is sent to the thread as the user's own message. Nothing
// about it is kept: the card shows the conflict exactly while GitHub says it,
// and the readings that follow the thread's GitHub calls and turns
// (followUp) take it away once the push cleared it.

// ErrNoConflict is a Resolve on a PR that has no conflict to resolve now: not
// the thread's own open PR that GitHub last said conflicts.
var ErrNoConflict = errors.New("this PR has no merge conflict to resolve now")

// resolveLead opens the message a Resolve sends.
func resolveLead(ref string) string {
	return "Resolve the merge conflicts on PR " + ref + " "
}

// resolveMessage is what the thread is told when the user presses Resolve on
// PR k: merge the base in (a thread cannot force-push, so no rebase), check,
// and push plainly; a judgement call goes back to the user. all is the
// thread's links, which say whether the PR needs its repository named.
func resolveMessage(k db.ThreadLink, all []db.ThreadLink) string {
	base, head := k.Base, k.Head
	if base == "" {
		base = "the base branch"
	}
	branches, merge := "", "merge origin/"+base+" into the PR's branch"
	if k.Base != "" && k.Head != "" {
		branches = fmt.Sprintf("(%s → %s)", head, base)
		merge = fmt.Sprintf("merge origin/%s into %s", base, head)
	}
	return resolveLead(links.Ref(k, all)) + branches + ": " + merge +
		" (no rebase), resolve the conflicts, re-run the local checks, commit and push with a plain push (no force-push)," +
		" then read the PR with view to see that GitHub no longer reports conflicts." +
		" If a conflict needs a judgement call, ask me before choosing.\n(Sent from the Resolve button on the thread card.)"
}

// ResolveConflicts sends thread threadID the user's request to resolve the
// conflicts of its PR repo#number: only the thread's own open PR that GitHub
// last said conflicts, ErrNoConflict otherwise.
func (s *Service) ResolveConflicts(ctx context.Context, threadID, repo string, number int) (*db.Thread, error) {
	k, err := s.Store.FindThreadLink(threadID, repo, number)
	if err != nil {
		return nil, err
	}
	if k.Kind != db.LinkPR || k.Role != db.LinkOpened || !links.Conflicting(k) {
		return nil, ErrNoConflict
	}
	t, err := s.Store.GetThread(threadID)
	if err != nil {
		return nil, err
	}
	if t.Status == db.ThreadResolved || t.ResolvedAt != nil {
		return nil, ErrResolved
	}
	// The web is the source: the thread reads it as the user's own words,
	// which is what the click is.
	return s.Threads.SendWith(ctx, threadID, resolveMessage(*k, t.Links), nil, Source{}, SendInsert)
}
