package project

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/github"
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
func resolveLead(number int) string {
	return fmt.Sprintf("Resolve the merge conflicts on PR #%d ", number)
}

// resolveMessage is what the thread is told when the user presses Resolve on
// PR k: merge the base in (a thread cannot force-push, so no rebase), check,
// and push plainly; a judgement call goes back to the user.
func resolveMessage(k db.ThreadLink) string {
	base, head := k.Base, k.Head
	if base == "" {
		base = "the base branch"
	}
	branches, merge := "", "merge origin/"+base+" into the PR's branch"
	if k.Base != "" && k.Head != "" {
		branches = fmt.Sprintf("(%s → %s)", head, base)
		merge = fmt.Sprintf("merge origin/%s into %s", base, head)
	}
	return resolveLead(k.Number) + branches + ": " + merge +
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
	if k.Kind != db.LinkPR || k.Role != db.LinkOpened || !conflicting(k) {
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
	return s.Threads.SendWith(ctx, threadID, resolveMessage(*k), nil, Source{}, SendInsert)
}

// followUpAfter is how long after a thread's GitHub call or turn its unsettled
// PRs are read: GitHub works a PR's mergeability out a few seconds after a
// push, and answers unknown until then. followUpEvery is how often Run looks
// for readings that are due.
const (
	followUpAfter = 15 * time.Second
	followUpEvery = 5 * time.Second
)

// unsettled is an open PR of the thread's own whose card may be out of date
// after a push: GitHub last said it conflicts, or has not said whether it
// merges cleanly.
func unsettled(k *db.ThreadLink) bool {
	return k.Kind == db.LinkPR && k.Role == db.LinkOpened && k.State == db.LinkStateOpen &&
		(k.MergeState == "conflicts" || k.MergeState == "unknown" || k.MergeState == "")
}

// followUp asks for one reading of the thread's unsettled PRs, followUpAfter
// from now: after each of its GitHub calls and at the end of each of its
// turns, so a push that cleared a conflict (through create_pr or a plain git
// push) takes the mark off the card without anyone polling. One reading per
// thread is pending at a time; calls before it is due join it. Run makes it.
func (l *Links) followUp(threadID string) {
	l.followMu.Lock()
	defer l.followMu.Unlock()
	if _, ok := l.followDue[threadID]; !ok {
		l.followDue[threadID] = l.now().Add(followUpAfter)
	}
}

// afterTurn follows a thread's turn with a reading when it has a PR the card
// may show wrong; a thread without one costs nothing.
func (l *Links) afterTurn(r Report) {
	links, err := l.store.ThreadLinks(r.Thread.ID)
	if err != nil {
		return
	}
	for i := range links {
		if unsettled(&links[i]) {
			l.followUp(r.Thread.ID)
			return
		}
	}
}

// followUps makes the readings that are due: each thread's unsettled PRs,
// one request each, skipped while GitHub's request budget is low.
func (l *Links) followUps(ctx context.Context) {
	now := l.now()
	var due []string
	l.followMu.Lock()
	for id, at := range l.followDue {
		if !now.Before(at) {
			due = append(due, id)
			delete(l.followDue, id)
		}
	}
	l.followMu.Unlock()
	if len(due) == 0 || !l.pausedUntil().IsZero() {
		return
	}
	var changes []*prChange
	defer func() { l.deliver(changes...) }()
	for _, id := range due {
		links, err := l.store.ThreadLinks(id)
		if err != nil {
			continue
		}
		for i := range links {
			if ctx.Err() != nil {
				return
			}
			if !unsettled(&links[i]) {
				continue
			}
			ch, err := l.refresh(ctx, id, &links[i])
			changes = append(changes, ch)
			if err != nil {
				logrus.WithField("link", fmt.Sprintf("%s#%d", links[i].Repo, links[i].Number)).Debug("projects: reading a PR after the thread's work failed: ", github.Redact(err.Error()))
			}
		}
	}
}
