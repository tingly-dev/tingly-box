package project

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/gitcli"
	"github.com/tingly-dev/tingly-box/projects/internal/project/links"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// What a thread's PR changing on GitHub tells the coordinator. See
// .design/thread-events.md: only a change counts, the thread records it with the
// facts at that moment, and the coordinator is woken once per project with all
// the changes of one sweep. Nothing here changes a thread's status or sends
// the thread anything.

// ReportGitHub is a report kind for what happened to a thread's PRs on GitHub.
// Like a finished report it is information for the coordinator, whose reply
// is what the chats hear.
const ReportGitHub = "github"

// prFacts is what is true of a thread when its PR changed, read once from what
// the system already knows. It says what is so and never what to do about it.
type prFacts struct {
	Status  string
	Running bool
	// Commits are the commits on the PR's local branch that origin does not
	// have; CommitsKnown is false when that could not be read.
	Commits      int
	CommitsKnown bool
	// Others are the thread's other open PRs.
	Others      []openPR
	Uncommitted bool
}

// openPR is a PR of the thread that is still open, and what it is based on.
type openPR struct {
	// Ref names it: "#12", or "owner/name#12" among several repositories.
	Ref  string
	Base string
}

// factsOf reads the facts of thread t (as stored now) for a change of its PR k.
func factsOf(t *db.Thread, k db.ThreadLink, running bool) prFacts {
	f := prFacts{Status: t.Status, Running: running, Uncommitted: t.Uncommitted}
	for _, o := range t.Links {
		if o.Kind != db.LinkPR || o.State != db.LinkStateOpen || o.Is(k.Repo, k.Kind, k.Number) {
			continue
		}
		f.Others = append(f.Others, openPR{links.Ref(o, t.Links), o.Base})
	}
	// The branch is counted in the thread's checkout only when that is the
	// PR's repository: another one may have a branch of the same name.
	ctx := context.Background()
	if t.RepoPath != "" && k.Head != "" && checkoutOf(ctx, t.RepoPath, k.Repo) {
		if n, err := gitcli.Run(ctx, t.RepoPath, "rev-list", "--count", "refs/remotes/origin/"+k.Head+"..refs/heads/"+k.Head); err == nil {
			_, err = fmt.Sscan(n, &f.Commits)
			f.CommitsKnown = err == nil
		}
	}
	return f
}

// prEvent is one change as the coordinator is told it and as the thread notes
// it. Thread fields say whose PR it is.
type prEvent struct {
	ThreadID string `json:"thread_id"`
	Seq      int    `json:"seq"`
	Title    string `json:"title"`
	Kind     string `json:"kind"`
	// Item is "owner/repo#number".
	Item string `json:"item"`
	// Said is the sentence about the PR with its title (GitHub's words, so
	// relayed text); Note is the line the thread records: no title, with the
	// facts. Facts is the same facts as the envelope says them.
	Said  string `json:"said"`
	Note  string `json:"note"`
	Facts string `json:"facts"`
	// Line is the sentence alone, for the chat's fallback line.
	Line string `json:"line"`
	// NeedsUser is set for conflicts: the user decides, so the coordinator
	// must ask.
	NeedsUser bool `json:"needs_user,omitempty"`
}

// now is the facts as the thread's one line says them for a PR that needs the
// user's choice: where the thread stands, not what happened since.
func (f prFacts) now() string {
	parts := []string{f.Status}
	if f.Running {
		parts = append(parts, "a turn is running")
	} else {
		parts = append(parts, "no turn running")
	}
	if f.CommitsKnown {
		parts = append(parts, fmt.Sprintf("%d unpushed %s", f.Commits, plural(f.Commits, "commit")))
	}
	if f.Uncommitted {
		parts = append(parts, "uncommitted changes")
	} else {
		parts = append(parts, "no uncommitted changes")
	}
	return "Thread: " + strings.Join(parts, ", ") + "."
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// since is the facts as the thread's one line says them.
func (f prFacts) since(kind string) string {
	var parts []string
	if f.CommitsKnown {
		switch {
		case kind == links.EventPRMerged && f.Commits == 1:
			parts = append(parts, "1 new commit")
		case kind == links.EventPRMerged:
			parts = append(parts, fmt.Sprintf("%d new commits", f.Commits))
		case f.Commits == 1:
			parts = append(parts, "1 unpushed commit")
		default:
			parts = append(parts, fmt.Sprintf("%d unpushed commits", f.Commits))
		}
	}
	for _, o := range f.Others {
		s := "PR " + o.Ref + " still open"
		if o.Base != "" {
			s += " (base " + o.Base + ")"
		}
		parts = append(parts, s)
	}
	if f.Uncommitted {
		parts = append(parts, "uncommitted changes")
	} else {
		parts = append(parts, "no uncommitted changes")
	}
	if f.Running {
		parts = append(parts, "a turn is running")
	}
	return "Since then: " + strings.Join(parts, " · ") + "."
}

// state is the facts as the coordinator's envelope says them.
func (f prFacts) state(kind string) string {
	s := "status=" + f.Status
	if f.CommitsKnown {
		key := "unpushed_commits"
		if kind == links.EventPRMerged {
			key = "commits_after_merge"
		}
		s += fmt.Sprintf(" %s=%d", key, f.Commits)
	}
	var open []string
	for _, o := range f.Others {
		s := o.Ref
		if o.Base != "" {
			s += "(base=" + o.Base + ")"
		}
		open = append(open, s)
	}
	prs := "none"
	if len(open) > 0 {
		prs = strings.Join(open, ",")
	}
	return s + " open_prs=" + prs + " uncommitted=" + yesNo(f.Uncommitted) + " running=" + yesNo(f.Running)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// onPRChanges records each change in its thread and tells the coordinator: one
// input per project for all of its changes. A thread already resolved or
// archived only records (the user has wrapped it up), and so does a folder's
// thread (a folder has no coordinator); a project that is paused or archived
// has no coordinator to wake, which onReport handles.
func (c *Coordinator) onPRChanges(changes []links.PRChange) {
	type told struct {
		t  *db.Thread
		ev prEvent
		f  prFacts
	}
	byProject := map[string][]told{}
	folder := map[string]bool{}
	var order []string
	for _, ch := range changes {
		t, err := c.store.GetThread(ch.ThreadID)
		if err != nil {
			continue
		}
		// A card about a PR that settled itself (merged, closed, its
		// conflicts gone) no longer waits, whether or not the coordinator
		// hears of the change.
		ch.Ref = links.Ref(ch.Link, t.Links)
		c.closeCardsForPR(t, ch)
		running := c.threads != nil && c.threads.Running(t.ID)
		f := factsOf(t, ch.Link, running)
		ev := prEvent{
			ThreadID: t.ID, Seq: t.Seq, Title: t.Title, Kind: ch.Kind,
			Item:  fmt.Sprintf("%s#%d", ch.Link.Repo, ch.Link.Number),
			Said:  ch.Sentence(true),
			Line:  ch.Sentence(false),
			Facts: f.state(ch.Kind),
			Note:  ch.Sentence(false) + " " + f.since(ch.Kind),

			NeedsUser: ch.Kind == links.EventPRConflicts,
		}
		switch ch.Kind {
		case links.EventPRConflicts:
			ev.Note = ev.Line + " " + f.now()
		case links.EventPRConflictsGone:
			ev.Note = ev.Line
		}
		isFolder, seen := folder[t.ProjectID]
		if !seen {
			p, err := c.store.GetProject(t.ProjectID)
			isFolder = err == nil && p.Type == db.ProjectFolder
			folder[t.ProjectID] = isFolder
		}
		if ch.Quiet || isFolder || t.Status == db.ThreadResolved || t.ResolvedAt != nil || t.ArchivedAt != nil {
			c.noteInThread(t, ev, f, "")
			continue
		}
		if _, ok := byProject[t.ProjectID]; !ok {
			order = append(order, t.ProjectID)
		}
		byProject[t.ProjectID] = append(byProject[t.ProjectID], told{t, ev, f})
	}
	for _, id := range order {
		all := byProject[id]
		var lines []string
		var evs []prEvent
		for _, e := range all {
			lines = append(lines, e.ev.Note)
			evs = append(evs, e.ev)
		}
		// The input first, so each thread's note can point at it; the
		// coordinator is woken once the notes are there for get_thread to see.
		input := c.queueReport(Report{Thread: *all[0].t, Kind: ReportGitHub, Text: strings.Join(lines, "\n"), Events: evs})
		inputID := ""
		if input != nil {
			inputID = input.ID
		}
		for _, e := range all {
			c.noteInThread(e.t, e.ev, e.f, inputID)
		}
		if input != nil {
			c.wake(id)
		}
	}
}

// noteInThread writes the change in the thread's own record as a system event.
// The payload keeps the status it saw, for the invariant that this never moves
// it, and the coordinator's input (coordinator_event) when it was told: the
// page shows that, and leads to the coordinator's answer.
func (c *Coordinator) noteInThread(t *db.Thread, ev prEvent, f prFacts, inputID string) {
	pl := map[string]any{"github": ev.Kind, "item": ev.Item, "status": f.Status, "resolved": t.ResolvedAt != nil}
	if inputID != "" {
		pl["coordinator_event"] = inputID
	}
	e := &db.ThreadEvent{ThreadID: t.ID, Kind: db.EvSystem, Content: ev.Note, Payload: utils.JSONString(pl)}
	if err := c.store.AddThreadEvent(e); err != nil {
		logrus.WithError(err).Warn("save thread event")
		return
	}
	c.publishEvent(t.ProjectID, e)
}

// renderGitHub is a report of GitHub events as the coordinator is shown it:
// one envelope per event, marked relay (the title is GitHub's text).
func renderGitHub(events []prEvent, at string) []string {
	var out []string
	for _, e := range events {
		needs := ""
		if e.NeedsUser {
			needs = "true"
		}
		out = append(out, envelope(trustRelay, e.Said+"\nThread now: "+e.Facts,
			"source", "github", "kind", e.Kind, "needs_user", needs, "thread", e.Title, "id", utils.Short(e.ThreadID), "item", e.Item, "at", at))
	}
	return out
}

// needsUserOf are the events of a github report that the user decides.
func needsUserOf(e *db.ThreadEvent) []prEvent {
	var pl struct {
		Kind   string    `json:"kind"`
		Events []prEvent `json:"events"`
	}
	if json.Unmarshal([]byte(e.Payload), &pl) != nil || pl.Kind != ReportGitHub {
		return nil
	}
	var out []prEvent
	for _, ev := range pl.Events {
		if ev.NeedsUser {
			out = append(out, ev)
		}
	}
	return out
}

// foldNeedsUser tells the chats, as one folded line each, about events that
// need the user when the coordinator cannot be counted on to ask: it is
// offline, or answered with nothing.
func (c *Coordinator) foldNeedsUser(projectID string, events []prEvent) {
	p, err := c.store.GetProject(projectID)
	if err != nil {
		return
	}
	for _, ev := range events {
		if !ev.NeedsUser {
			continue
		}
		c.final(&db.ThreadEvent{
			ThreadID: p.MainThreadID, Kind: db.EvThreadUpdate, Content: ev.Line,
			Payload: utils.JSONString(map[string]any{"thread_id": ev.ThreadID, "seq": ev.Seq, "title": ev.Title, "kind": ReportGitHub, "events": []prEvent{ev}}),
		})
	}
}

// answeredNeedsUser reports whether a coordinator turn on a needs_user input
// said something to the user: a reply (text, when the turn was not ended with
// no_update) or a decision card posted since the input.
func (c *Coordinator) answeredNeedsUser(mainThreadID string, input *db.ThreadEvent, replied bool) bool {
	if replied {
		return true
	}
	recent, err := c.store.ListRecentThreadEvents(mainThreadID, 50)
	if err != nil {
		return true // cannot tell: do not say it twice
	}
	for _, e := range recent {
		if e.Kind == db.EvDecision && !e.CreatedAt.Before(input.CreatedAt) {
			return true
		}
	}
	return false
}
