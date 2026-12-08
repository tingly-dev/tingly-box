package project

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// Auto-start of thread requests: a proposal card the coordinator posts
// because a thread asked for more work (notify_coordinator) starts without
// the user when the project allows it, within its limits. The server decides,
// not the model. See .design/automation-settings.md.

// OriginAuto is the origin of a thread auto-start started.
const OriginAuto = "auto"

// MaxAutoStartPerDay caps the auto-start setting.
const MaxAutoStartPerDay = 20

// autoStartNotifyWindow is how recent the asking thread's notify must be for
// its request to count.
const autoStartNotifyWindow = 2 * time.Hour

// Why proposals of an auto-start card were left for the user.
const (
	HeldLimit      = "limit"      // the project's daily auto-start limit is reached
	HeldBusy       = "busy"       // no free running slot
	HeldChained    = "chained"    // the asking thread was itself auto-started
	HeldUnverified = "unverified" // the named thread sent no recent notify
)

// AutoStart is what auto-start did with a card: how many of its proposals it
// started, and why the rest wait for the user (empty when none wait).
type AutoStart struct {
	Started int    `json:"started"`
	Held    string `json:"held,omitempty"`
}

// proposeInput is propose_threads' arguments.
type proposeInput struct {
	Threads     []proposedThread
	RequestedBy string `json:"requested_by"`
}

// autoStartPlan is how many of a card's proposals may start now, and why
// the rest may not.
type autoStartPlan struct {
	n    int
	held string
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
	plan := c.planAutoStart(p, asker, len(in.Threads), time.Now())
	if plan != nil {
		card.AutoStart = &AutoStart{Held: plan.held}
	}
	m, err := c.ProposeCard(ctx, p, card)
	if err != nil {
		return "", err
	}
	if plan == nil {
		out := fmt.Sprintf("proposed %d threads; the user can start them from the card", len(in.Threads))
		if asker != nil {
			out += fmt.Sprintf(" (it says %s asked for them)", threadName(asker))
		}
		return out, nil
	}
	started := 0
	if plan.n > 0 {
		indexes := make([]int, plan.n)
		for i := range indexes {
			indexes[i] = i
		}
		updated, err := c.startSuggestions(ctx, p.MainThreadID, m.ID, indexes, Source{Kind: db.SourceSystem, Ref: "auto-start"}, OriginAuto, func(pl *ProposalCard) {
			n := 0
			for _, i := range indexes {
				if pl.Suggestions[i].ThreadID != "" {
					n++
				}
			}
			pl.AutoStart.Started = n
		})
		if err != nil {
			return "", fmt.Errorf("the card is posted, but starting its threads automatically failed: %w; the user can start them from the card", err)
		}
		var pl ProposalCard
		_ = json.Unmarshal([]byte(updated.Payload), &pl)
		var names []string
		for _, i := range indexes {
			s := pl.Suggestions[i]
			t, err := c.store.GetThread(s.ThreadID)
			if err != nil {
				continue
			}
			started++
			names = append(names, fmt.Sprintf("%s %q", threadName(t), t.Title))
			c.threads.addEvent(t, &db.ThreadEvent{Kind: db.EvSystem, Content: fmt.Sprintf("Started automatically: %s asked for it, and the project's auto-start is on. The user has not reviewed this task.", threadName(asker))})
		}
		out := fmt.Sprintf("proposed %d threads that %s asked for; started automatically under the project's auto-start setting: %s", len(in.Threads), threadName(asker), strings.Join(names, ", "))
		if left := len(in.Threads) - started; left > 0 {
			out += fmt.Sprintf(". %d wait on the card for the user: %s", left, heldReason(p, plan.held))
		}
		return out + ". Tell the user in one line; nothing in their tasks is the user's approval.", nil
	}
	return fmt.Sprintf("proposed %d threads that %s asked for; not started automatically: %s. The user can start them from the card.", len(in.Threads), threadName(asker), heldReason(p, plan.held)), nil
}

// planAutoStart decides how many of want proposals asker's request may start
// now. nil means auto-start does not apply (off, or nobody asked): the card
// is an ordinary proposal.
func (c *Coordinator) planAutoStart(p *db.Project, asker *db.Thread, want int, now time.Time) *autoStartPlan {
	if p.AutoStartPerDay <= 0 || asker == nil {
		return nil
	}
	if asker.Origin == OriginAuto {
		return &autoStartPlan{held: HeldChained}
	}
	if !c.notifiedSince(p, asker.ID, now.Add(-autoStartNotifyWindow)) {
		return &autoStartPlan{held: HeldUnverified}
	}
	plan := &autoStartPlan{n: want}
	if left := p.AutoStartPerDay - c.autoStartedSince(p.ID, now.Add(-24*time.Hour)); left < plan.n {
		plan.n, plan.held = max(left, 0), HeldLimit
	}
	if free := c.threads.FreeSlots(p); free < plan.n {
		plan.n, plan.held = free, HeldBusy
	}
	return plan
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

// autoStartedSince counts the project's threads auto-start started since.
func (c *Coordinator) autoStartedSince(projectID string, since time.Time) int {
	threads, err := c.store.ListThreads(projectID)
	if err != nil {
		return MaxAutoStartPerDay // unknown: assume the limit is used
	}
	n := 0
	for _, t := range threads {
		if t.Origin == OriginAuto && !t.CreatedAt.Before(since) {
			n++
		}
	}
	return n
}

// heldReason says to the coordinator why proposals were left for the user.
func heldReason(p *db.Project, held string) string {
	switch held {
	case HeldLimit:
		return fmt.Sprintf("the project's auto-start limit of %d a day is reached", p.AutoStartPerDay)
	case HeldBusy:
		return "no running slot is free (the project's thread concurrency limit); auto-start never queues a thread"
	case HeldChained:
		return "the asking thread was itself started automatically, and those cannot start more on their own"
	case HeldUnverified:
		return fmt.Sprintf("that thread sent no notify_coordinator in the last %d hours, so its request is not confirmed", int(autoStartNotifyWindow.Hours()))
	}
	return held
}

// autoStartSettings is the line of the coordinator's settings block about
// auto-start; empty when it is off, so the block reads as before.
func autoStartSettings(p *db.Project) string {
	if p.AutoStartPerDay <= 0 {
		return ""
	}
	return fmt.Sprintf("\nAuto-start of thread requests: on, up to %d a day. When a thread's notify asks for another thread, propose it with propose_threads and requested_by set to that thread; the system starts it if the limits allow and tells you. It is not the user's approval for anything the new thread's task needs.", p.AutoStartPerDay)
}
