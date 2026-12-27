package links

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/github"
)

// followUpAfter is how long after a thread's GitHub call or turn its unsettled
// PRs are read: GitHub works a PR's mergeability out a few seconds after a
// push, and answers unknown until then. followUpEvery is how often Run looks
// for readings that are due.
const (
	FollowUpAfter = 15 * time.Second
	followUpEvery = 5 * time.Second
)

// unsettled is an open PR of the thread's own whose card may be out of date
// after a push: GitHub last said it conflicts, or has not said whether it
// merges cleanly.
func unsettled(k *db.ThreadLink) bool {
	return k.Kind == db.LinkPR && k.Role == db.LinkOpened && k.State == db.LinkStateOpen &&
		(k.MergeState == "conflicts" || k.MergeState == "unknown" || k.MergeState == "")
}

// FollowUp asks for one reading of the thread's unsettled PRs, followUpAfter
// from now: after each of its GitHub calls and at the end of each of its
// turns, so a push that cleared a conflict (through create_pr or a plain git
// push) takes the mark off the card without anyone polling. One reading per
// FollowUpsDue is a copy of the pending follow-up readings: when each
// thread's is due.
func (l *Service) FollowUpsDue() map[string]time.Time {
	l.followMu.Lock()
	defer l.followMu.Unlock()
	return maps.Clone(l.followDue)
}

// thread is pending at a time; calls before it is due join it. Run makes it.
func (l *Service) FollowUp(threadID string) {
	l.followMu.Lock()
	defer l.followMu.Unlock()
	if _, ok := l.followDue[threadID]; !ok {
		l.followDue[threadID] = l.Now().Add(FollowUpAfter)
	}
}

// AfterTurn follows a thread's turn with a reading when it has a PR the card
// may show wrong; a thread without one costs nothing.
func (l *Service) AfterTurn(threadID string) {
	links, err := l.store.ThreadLinks(threadID)
	if err != nil {
		return
	}
	for i := range links {
		if unsettled(&links[i]) {
			l.FollowUp(threadID)
			return
		}
	}
}

// FollowUps makes the readings that are due: each thread's unsettled PRs,
// one request each, skipped while GitHub's request budget is low.
func (l *Service) FollowUps(ctx context.Context) {
	now := l.Now()
	var due []string
	l.followMu.Lock()
	for id, at := range l.followDue {
		if !now.Before(at) {
			due = append(due, id)
			delete(l.followDue, id)
		}
	}
	l.followMu.Unlock()
	if len(due) == 0 || !l.PausedUntil().IsZero() {
		return
	}
	var changes []*PRChange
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
