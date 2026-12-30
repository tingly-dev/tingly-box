package links

import (
	"fmt"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// Kinds of a GitHub event, as the envelope's kind attribute says them.
// EventPRConflicts is the one that needs the user (needs_user="true");
// EventPRConflictsGone is only ever recorded in the thread, never sent.
const (
	EventPRMerged        = "pr_merged"
	EventPRClosed        = "pr_closed"
	EventPRConflicts     = "pr_conflicts"
	EventPRConflictsGone = "pr_conflicts_gone"
)

// ConflictWakeGap is how soon after telling the coordinator about a PR's
// conflicts it may be told about the same PR again, when it left them and came
// back. The time is kept on the PR's record (ConflictsToldAt), so a restart
// does not forget it. A conflict that stays is one event whatever this says:
// the record keeps its merge state through unknown readings (keepMergeState).
const ConflictWakeGap = 30 * time.Minute

// PRChange is one change of a PR the thread opened: Link is the record as it
// is now. Quiet is set for a change that is only recorded in the thread.
type PRChange struct {
	ThreadID string
	Kind     string
	Link     db.ThreadLink
	Quiet    bool
	// Ref is how the PR is named, "owner/name#12" when the thread's links are
	// in several repositories (see Ref); empty for "#12".
	Ref string
}

// Sentence is what happened to the PR; withTitle adds its title.
func (c PRChange) Sentence(withTitle bool) string {
	ref := c.Ref
	if ref == "" {
		ref = fmt.Sprintf("#%d", c.Link.Number)
	}
	name := "PR " + ref
	if withTitle && strings.TrimSpace(c.Link.Title) != "" {
		name += fmt.Sprintf(" %q", utils.Clip(c.Link.Title, 120))
	}
	switch c.Kind {
	case EventPRMerged:
		if c.Link.Base != "" {
			return name + " was merged into " + c.Link.Base + "."
		}
		return name + " was merged."
	case EventPRConflicts:
		if c.Link.Base != "" {
			return name + " has merge conflicts with " + c.Link.Base + "."
		}
		return name + " has merge conflicts."
	case EventPRConflictsGone:
		return "Conflicts on PR " + ref + " are resolved."
	}
	return name + " was closed without merging."
}

// Conflicting is a merge state of an open PR that cannot be merged as it is.
func Conflicting(k *db.ThreadLink) bool {
	return k.State == db.LinkStateOpen && k.MergeState == "conflicts"
}

// prTransition is the kind of event a record's move from before to after is,
// or "" when it is none. Only an open PR the thread opened counts (a new
// record starts open, so its first reading counts too), and only a move out
// of open, into conflicts from any other merge state, or out of them to a
// state GitHub has settled on: a finished record read again, or a conflict
// that is still there, is no change.
func prTransition(before db.ThreadLink, after *db.ThreadLink) string {
	if after.Kind != db.LinkPR || after.Role != db.LinkOpened || before.State != db.LinkStateOpen {
		return ""
	}
	switch after.State {
	case db.LinkStateMerged:
		return EventPRMerged
	case db.LinkStateClosed:
		return EventPRClosed
	}
	switch {
	case Conflicting(after) && !Conflicting(&before):
		return EventPRConflicts
	case Conflicting(&before) && after.State == db.LinkStateOpen && after.MergeState != "" && after.MergeState != "unknown" && after.MergeState != "conflicts":
		return EventPRConflictsGone
	}
	return ""
}

// changeOf is the change a record's move from before to the state it now has
// is, or nil. A change of conflicts is recorded only (Quiet) when it is the
// leaving of them.
func changeOf(threadID string, before db.ThreadLink, after *db.ThreadLink) *PRChange {
	kind := prTransition(before, after)
	if kind == "" {
		return nil
	}
	return &PRChange{ThreadID: threadID, Kind: kind, Link: *after, Quiet: kind == EventPRConflictsGone}
}

// capConflicts makes a change of entering conflicts quiet (recorded in the
// thread only) unless the coordinator is to hear it: the project turned
// NotifyPRConflicts on and was not told about the same PR within
// conflictWakeGap. Otherwise the conflict is the card's (thread-events.md §11).
// A told change stamps the record. The caller holds l.transitions.
func (l *Service) capConflicts(ch *PRChange) {
	if ch == nil || ch.Kind != EventPRConflicts {
		return
	}
	if !l.notifiesConflicts(ch.ThreadID) {
		ch.Quiet = true
		return
	}
	now := l.Now()
	if last := ch.Link.ConflictsToldAt; last != nil && now.Sub(*last) < ConflictWakeGap {
		ch.Quiet = true
		return
	}
	stamped, err := l.store.UpdateThreadLink(ch.ThreadID, ch.Link.Repo, ch.Link.Kind, ch.Link.Number, func(k *db.ThreadLink) { k.ConflictsToldAt = &now })
	if err != nil {
		logrus.WithError(err).Warn("projects: cannot stamp a PR's conflict event")
		return
	}
	ch.Link = stamped
}

// notifiesConflicts reports whether the project of a thread wakes its
// coordinator about conflicts.
func (l *Service) notifiesConflicts(threadID string) bool {
	t, err := l.store.GetThread(threadID)
	if err != nil {
		return false
	}
	p, err := l.store.GetProject(t.ProjectID)
	return err == nil && p.NotifyPRConflicts
}

// deliver hands changes to whoever tells the coordinator; nils are skipped.
func (l *Service) deliver(changes ...*PRChange) {
	var out []PRChange
	for _, c := range changes {
		if c != nil {
			out = append(out, *c)
		}
	}
	if len(out) > 0 && l.Events != nil {
		l.Events(out)
	}
}
