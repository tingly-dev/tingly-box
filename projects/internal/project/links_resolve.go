package project

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// Resolving a PR's conflicts from the thread's card (thread-events.md §11):
// the user's click is sent to the thread as the user's own message, and the
// record of the PR (ThreadLink.Resolve) follows how it goes, for the card.

// ErrNoConflict is a Resolve on a PR that has no conflict to resolve now: not
// the thread's own open PR in conflict, or a Resolve of it already running.
var ErrNoConflict = errors.New("this PR has no merge conflict to resolve now")

// resolveCheckGrace is how long after the thread's turn ended a reading that
// still says conflicts is taken as GitHub not having caught up with the push.
const resolveCheckGrace = time.Minute

// resolveLead opens the message a Resolve sends, and finds it again.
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
		" (no rebase), resolve the conflicts, re-run the local checks, commit and push with a plain push (no force-push)." +
		" If a conflict needs a judgement call, ask me before choosing.\n(Sent from the Resolve button on the thread card.)"
}

// ResolveConflicts sends thread threadID the user's request to resolve the
// conflicts of its PR repo#number, and marks the PR as resolving. Only the
// thread's own open PR that GitHub last said conflicts, and not one already
// being resolved, is ErrNoConflict otherwise.
func (s *Service) ResolveConflicts(ctx context.Context, threadID, repo string, number int) (*db.Thread, error) {
	k, err := s.Store.FindThreadLink(threadID, repo, number)
	if err != nil {
		return nil, err
	}
	if k.Kind != db.LinkPR || k.Role != db.LinkOpened || !conflicting(k) || (k.Resolve != nil && k.Resolve.State == db.ResolveRunning) {
		return nil, ErrNoConflict
	}
	t, err := s.Store.GetThread(threadID)
	if err != nil {
		return nil, err
	}
	if t.Status == db.ThreadResolved || t.ResolvedAt != nil {
		return nil, ErrResolved
	}
	before := k.Resolve
	set := func(r *db.LinkResolve) error {
		_, err := s.Store.UpdateThreadLink(threadID, k.Repo, k.Kind, k.Number, func(l *db.ThreadLink) { l.Resolve = r })
		return err
	}
	// Marked first, so the turn the message starts cannot end before it.
	if err := set(&db.LinkResolve{State: db.ResolveRunning, At: s.Links.now()}); err != nil {
		return nil, err
	}
	// The web is the source: the thread reads it as the user's own words,
	// which is what the click is.
	out, err := s.Threads.SendWith(ctx, threadID, resolveMessage(*k), nil, Source{}, SendInsert)
	if err != nil {
		_ = set(before)
		return nil, err
	}
	s.Links.publish(threadID)
	return out, nil
}

// turnEnded moves a Resolve on when the thread's turn that had its message
// ends: a normal end is checked against GitHub at once, a failure or a
// question for the user needs the user. A turn that ended before the message
// was taken (it waits for the next turn) changes nothing.
func (l *Links) turnEnded(r Report) {
	links, err := l.store.ThreadLinks(r.Thread.ID)
	if err != nil {
		return
	}
	for _, k := range links {
		if k.Resolve == nil || k.Resolve.State != db.ResolveRunning || l.resolveHeld(r.Thread.ID, k.Number) {
			continue
		}
		next := db.LinkResolve{At: l.now()}
		switch r.Kind {
		case ReportFinished:
			next.State = db.ResolveChecking
		case ReportNeedsInput:
			next.State, next.Note = db.ResolveNeedsHelp, "The thread asks you something before it can go on."
		case ReportFailed:
			next.State, next.Note = db.ResolveNeedsHelp, "The thread's turn failed."
		default:
			continue
		}
		stored, err := l.store.UpdateThreadLink(r.Thread.ID, k.Repo, k.Kind, k.Number, func(o *db.ThreadLink) { o.Resolve = &next })
		if err != nil {
			continue
		}
		l.publish(r.Thread.ID)
		if next.State == db.ResolveChecking {
			// Whether the push cleared it: GitHub may still be working it out,
			// and then the sweep's next reading says.
			go func(id string, k db.ThreadLink) {
				ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
				defer cancel()
				ch, err := l.refresh(ctx, id, &k)
				if err != nil {
					logrus.WithError(err).Debug("projects: reading a PR after resolving its conflicts")
				}
				l.deliver(ch)
			}(r.Thread.ID, stored)
		}
	}
}

// resolveHeld reports whether the Resolve message of PR number still waits in
// the thread's queue for a later turn.
func (l *Links) resolveHeld(threadID string, number int) bool {
	recent, err := l.store.ListRecentThreadEvents(threadID, 100)
	if err != nil {
		return false
	}
	for _, e := range recent {
		if e.Kind == db.EvQueued && strings.HasPrefix(e.Content, resolveLead(number)) && strings.Contains(e.Payload, `"state":"held"`) {
			return true
		}
	}
	return false
}

// settleResolve follows a reading of a PR with a Resolve: the conflict gone,
// or the PR merged or closed, ends it; a conflict entered anew drops an old
// result; still conflicts well after the turn ended needs the user. raw is
// the merge state GitHub said, before keepMergeState. The caller holds
// l.transitions and has saved the reading.
func (l *Links) settleResolve(threadID string, before db.ThreadLink, after *db.ThreadLink, raw string, ch *prChange) {
	r := before.Resolve
	if r == nil {
		return
	}
	var next *db.LinkResolve
	switch {
	case !conflicting(after), ch != nil && ch.Kind == EventPRConflicts:
	case r.State == db.ResolveChecking && raw == "conflicts" && l.now().Sub(r.At) >= resolveCheckGrace:
		next = &db.LinkResolve{State: db.ResolveNeedsHelp, At: l.now(), Note: "GitHub still reports conflicts after the thread's turn."}
	default:
		return
	}
	if _, err := l.store.UpdateThreadLink(threadID, after.Repo, after.Kind, after.Number, func(o *db.ThreadLink) { o.Resolve = next }); err != nil {
		logrus.WithError(err).Warn("projects: cannot update a PR's resolve")
		return
	}
	after.Resolve = next
	l.publish(threadID)
}
