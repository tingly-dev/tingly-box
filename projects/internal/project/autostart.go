package project

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// Auto-start of thread requests: a proposal card the coordinator posts
// because a thread asked for more work (notify_coordinator) starts without
// the user when the project turned the switch on. It only fills free running
// slots; what does not fit waits on the card and starts on its own when a
// slot frees. The server decides, not the model. See
// .design/automation-settings.md.

// OriginAuto is the origin of a thread auto-start started.
const OriginAuto = "auto"

// autoStartNotifyWindow is how recent the asking thread's notify must be for
// its request to count.
const autoStartNotifyWindow = 2 * time.Hour

// What auto-start is doing with a card's proposals it has not started.
const (
	HeldBusy       = "busy"       // waiting for a free running slot; retried on its own
	HeldChained    = "chained"    // the asking thread was itself auto-started: left for the user
	HeldUnverified = "unverified" // the named thread sent no recent notify: left for the user
	HeldOff        = "off"        // auto-start was turned off while it waited: left for the user
	HeldFailed     = "failed"     // starting one failed: the rest are left for the user, not retried
)

// AutoStart is what auto-start did with a card: how many of its proposals it
// started, and, while some are not started, why (busy means it keeps trying).
type AutoStart struct {
	Started int    `json:"started"`
	Held    string `json:"held,omitempty"`
}

// proposeInput is propose_threads' arguments.
type proposeInput struct {
	Threads     []proposedThread
	RequestedBy string `json:"requested_by"`
}

func (c *Coordinator) proposeThreads(ctx context.Context, p *db.Project, in proposeInput) (string, error) {
	if len(in.Threads) == 0 {
		return "", fmt.Errorf("threads is empty")
	}
	card := ProposalCard{Suggestions: make([]Suggestion, len(in.Threads))}
	for i, s := range in.Threads {
		// Quoted now, while the cited messages are within reach; the quote
		// joins the task when the thread starts.
		quote, err := c.citeQuote(p, s.Task, s.Cite)
		if err != nil {
			return "", fmt.Errorf("thread %d: %w", i+1, err)
		}
		s.Quote = quote
		card.Suggestions[i] = s.Suggestion
	}
	var asker *db.Thread
	if ref := strings.TrimSpace(in.RequestedBy); ref != "" {
		t, err := c.findThread(p.ID, ref)
		if err != nil {
			return "", fmt.Errorf("requested_by: %w", err)
		}
		asker = t
		card.RequestedBy, card.RequestedBySeq = t.ID, t.Seq
	}
	if held, applies := c.autoStartApplies(p, asker, time.Now()); applies {
		card.AutoStart = &AutoStart{Held: held}
	}
	m, err := c.ProposeCard(ctx, p, card)
	if err != nil {
		return "", err
	}
	if card.AutoStart == nil {
		out := fmt.Sprintf("proposed %d threads; the user can start them from the card", len(in.Threads))
		if asker != nil {
			out += fmt.Sprintf(" (it says %s asked for them)", threadName(asker))
		}
		return out, nil
	}
	if card.AutoStart.Held != HeldBusy {
		return fmt.Sprintf("proposed %d threads that %s asked for; not started automatically: %s. The user can start them from the card.", len(in.Threads), threadName(asker), heldReason(card.AutoStart.Held)), nil
	}
	started, waiting, err := c.fillFromCard(ctx, p, m.ID)
	if err != nil {
		return "", fmt.Errorf("the card is posted, but starting its threads automatically failed: %w; the user can start them from the card", err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "proposed %d threads that %s asked for; the project's auto-start is on", len(in.Threads), threadName(asker))
	if len(started) > 0 {
		fmt.Fprintf(&b, "; started automatically: %s", strings.Join(started, ", "))
	}
	if waiting > 0 {
		fmt.Fprintf(&b, "; %d wait for a free running slot (the project's thread concurrency limit) and start on their own when one frees, unless the user starts or dismisses them first", waiting)
	}
	b.WriteString(". Tell the user in one line; nothing in their tasks is the user's approval.")
	return b.String(), nil
}

// autoStartApplies says whether auto-start takes a card asker asked for, and
// what it starts as: busy (it will start what fits) or why it is left for the
// user. applies is false when the switch is off or nobody asked: the card is
// an ordinary proposal.
func (c *Coordinator) autoStartApplies(p *db.Project, asker *db.Thread, now time.Time) (held string, applies bool) {
	if !p.AutoStartRequests || asker == nil {
		return "", false
	}
	if asker.Origin == OriginAuto {
		return HeldChained, true
	}
	if !c.notifiedSince(p, asker.ID, now.Add(-autoStartNotifyWindow)) {
		return HeldUnverified, true
	}
	return HeldBusy, true
}

// fillFromCard starts as many of the card's waiting proposals as there are
// free running slots, oldest first, and records it on the card: busy while
// some still wait, cleared once none do. It answers with the started threads'
// names and how many still wait.
func (c *Coordinator) fillFromCard(ctx context.Context, p *db.Project, eventID string) (started []string, waiting int, err error) {
	c.startingAuto.Lock()
	defer c.startingAuto.Unlock()
	_, m, pl, err := c.cardEvent(p.MainThreadID, eventID)
	if err != nil {
		return nil, 0, err
	}
	if pl.AutoStart == nil || pl.AutoStart.Held != HeldBusy {
		return nil, 0, nil
	}
	pending := waitingProposals(pl)
	if !p.AutoStartRequests {
		return nil, 0, c.settleAuto(p, m.ID, HeldOff)
	}
	if len(pending) == 0 {
		return nil, 0, c.settleAuto(p, m.ID, "")
	}
	n := min(c.threads.FreeSlots(p), len(pending))
	if n == 0 {
		return nil, len(pending), nil
	}
	indexes := pending[:n]
	updated, err := c.startSuggestions(ctx, p.MainThreadID, m.ID, indexes, Source{Kind: db.SourceSystem, Ref: "auto-start"}, OriginAuto, func(pl *ProposalCard) {
		for _, i := range indexes {
			if pl.Suggestions[i].ThreadID != "" {
				pl.AutoStart.Started++
			}
		}
		pl.AutoStart.Held = ""
		if len(waitingProposals(*pl)) > 0 {
			pl.AutoStart.Held = HeldBusy
		}
	})
	if err != nil {
		// A start that fails (a base branch gone, a taken branch name) fails
		// again on every pass: hand the card to the user instead.
		if serr := c.settleAuto(p, m.ID, HeldFailed); serr != nil {
			logrus.WithError(serr).Warn("auto-start: could not record a failed start on its card")
		}
		return nil, 0, err
	}
	var after ProposalCard
	_ = json.Unmarshal([]byte(updated.Payload), &after)
	asker := "a thread"
	if after.RequestedBySeq > 0 {
		asker = fmt.Sprintf("#%d", after.RequestedBySeq)
	}
	for _, i := range indexes {
		t, err := c.store.GetThread(after.Suggestions[i].ThreadID)
		if err != nil {
			continue
		}
		started = append(started, fmt.Sprintf("%s %q", threadName(t), t.Title))
		c.threads.addEvent(t, &db.ThreadEvent{Kind: db.EvSystem, Content: fmt.Sprintf("Started automatically: %s asked for it, and the project's auto-start is on. The user has not reviewed this task.", asker)})
		// Hold the lock until its turn holds a slot (or joined the line), so
		// the next pass does not count that slot as free.
		c.threads.Admission(p, t.ID, admissionWait)
	}
	return started, len(waitingProposals(after)), nil
}

// waitingProposals are the indexes of a card's proposals auto-start may still
// start: not started, not dismissed, and not made stale by a newer
// instruction.
func waitingProposals(pl ProposalCard) []int {
	var out []int
	for i, s := range pl.Suggestions {
		if s.ThreadID == "" && !s.Dismissed && !s.Superseded {
			out = append(out, i)
		}
	}
	return out
}

// settleAuto ends auto-start's wait on a card: held is why the rest are left
// for the user (empty when nothing is left).
func (c *Coordinator) settleAuto(p *db.Project, eventID, held string) error {
	c.cards.Lock()
	defer c.cards.Unlock()
	_, m, pl, err := c.cardEvent(p.MainThreadID, eventID)
	if err != nil || pl.AutoStart == nil {
		return err
	}
	pl.AutoStart.Held = held
	m.Payload = utils.JSONString(pl)
	if err := c.store.UpdateThreadEvent(m); err != nil {
		return err
	}
	c.publishEvent(p.ID, m)
	return nil
}

// RetryAutoStarts gives the cards still waiting for a running slot another
// pass, in every project. It runs when a slot frees and on the service's
// minute tick (which also picks the waits up again after a restart).
func (c *Coordinator) RetryAutoStarts(ctx context.Context) {
	projects, err := c.store.ListProjects("", false)
	if err != nil {
		return
	}
	for i := range projects {
		c.retryAutoStart(ctx, projects[i].ID, true)
	}
}

// slotFreed is the threads' hook when a running slot of a project frees: a
// card waiting for one gets it.
func (c *Coordinator) slotFreed(projectID string) {
	c.retryAutoStart(context.Background(), projectID, false)
}

// retryAutoStart fills free slots of one project from its waiting cards,
// oldest card first. With the switch off it does nothing, unless settle asks
// it to close the waits the switch left (the minute tick does).
func (c *Coordinator) retryAutoStart(ctx context.Context, projectID string, settle bool) {
	p, err := c.store.GetProject(projectID)
	if err != nil || p.Type != db.ProjectProject || p.MainThreadID == "" || p.Paused || p.ArchivedAt != nil {
		return
	}
	if !p.AutoStartRequests && !settle {
		return
	}
	events, err := c.store.ListRecentThreadEvents(p.MainThreadID, 200)
	if err != nil {
		return
	}
	for _, e := range events {
		if e.Kind != db.EvSuggestions {
			continue
		}
		var pl ProposalCard
		if json.Unmarshal([]byte(e.Payload), &pl) != nil || pl.AutoStart == nil || pl.AutoStart.Held != HeldBusy {
			continue
		}
		_, waiting, err := c.fillFromCard(ctx, p, e.ID)
		if err != nil {
			logrus.WithError(err).WithField("project", p.ID).Warn("auto-start: a waiting proposal could not start; left for the user")
			continue
		}
		if waiting > 0 {
			return // no slot left for later cards
		}
	}
}

// notifiedSince reports whether thread id sent its coordinator a
// notify_coordinator since: the notify recorded in the conversation is the
// evidence that the thread, not the coordinator, asked.
func (c *Coordinator) notifiedSince(p *db.Project, id string, since time.Time) bool {
	events, err := c.store.ListRecentThreadEvents(p.MainThreadID, 200)
	if err != nil {
		return false
	}
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.Kind != db.EvThreadUpdate || e.CreatedAt.Before(since) {
			continue
		}
		var pl struct {
			ThreadID string `json:"thread_id"`
			Kind     string `json:"kind"`
		}
		if json.Unmarshal([]byte(e.Payload), &pl) == nil && pl.Kind == ReportNotify && pl.ThreadID == id {
			return true
		}
	}
	return false
}

// heldReason says to the coordinator why proposals were left for the user.
func heldReason(held string) string {
	switch held {
	case HeldChained:
		return "the asking thread was itself started automatically, and those cannot start more on their own"
	case HeldUnverified:
		return fmt.Sprintf("that thread sent no notify_coordinator in the last %d hours, so its request is not confirmed", int(autoStartNotifyWindow.Hours()))
	case HeldOff:
		return "auto-start was turned off"
	case HeldFailed:
		return "starting it failed"
	}
	return held
}

// autoStartSettings is the line of the coordinator's settings block about
// auto-start; empty when it is off, so the block reads as before.
func autoStartSettings(p *db.Project) string {
	var b strings.Builder
	if p.AutoStartRequests {
		b.WriteString("\nAuto-start of thread requests: on. When a thread's notify asks for another thread, propose it with propose_threads and requested_by set to that thread; the system starts it when a running slot is free (later, on its own, if none is) and tells you. It is not the user's approval for anything the new thread's task needs.")
	}
	if p.AutoReopen {
		b.WriteString("\nAuto-reopen of resolved threads: on. reopen_thread reopens the thread and sends its message at once, without the user seeing a card; the thread records that the coordinator reopened it.")
	}
	return b.String()
}
