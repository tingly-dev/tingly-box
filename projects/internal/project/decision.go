package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/github"
	"github.com/tingly-dev/tingly-box/projects/internal/project/links"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

// ErrDecided is returned when a decision card was already answered.
var ErrDecided = errors.New("the decision was already made")

// Decision is the payload of a decision event: a question the user answers
// by picking one option on a card.
type Decision struct {
	Question    string           `json:"question"`
	Context     string           `json:"context,omitempty"`
	Options     []DecisionOption `json:"options"`
	Recommended int              `json:"recommended"`
	Reason      string           `json:"reason,omitempty"`
	// ThreadID and Number say what the card is about: a thread of the
	// project and a PR or issue number. Both are optional; the system checks
	// the thread, fills in the other where the thread's links tell it, and
	// writes ThreadTitle and LinkKind itself.
	ThreadID string `json:"thread_id,omitempty"`
	Number   int    `json:"number,omitempty"`
	// Repo is the owner/name the number is in: given, or the repository of
	// the thread's link with that number. One thread can hold PRs of several
	// repositories, so a number alone does not say which.
	Repo        string `json:"repo,omitempty"`
	ThreadSeq   int    `json:"thread_seq,omitempty"`
	ThreadTitle string `json:"thread_title,omitempty"`
	// Ref is how the card names its PR or issue when the number alone could
	// mean another one ("owner/name#13"), written by the system; empty when
	// "#13" is enough.
	Ref string `json:"ref,omitempty"`
	// LinkKind is db.LinkPR or db.LinkIssue when a thread's links know the
	// number, empty when not.
	LinkKind string `json:"link_kind,omitempty"`
	// Chosen is the picked option's index, nil until the user answers.
	Chosen *int `json:"chosen,omitempty"`
	// Custom is the user's own answer when none of the options fit; set
	// instead of Chosen.
	Custom string `json:"custom,omitempty"`
	// Auto says the recommended option was applied by the coordinator's
	// auto-answer setting, not picked by the user.
	Auto bool `json:"auto,omitempty"`
	// Closed is why a card stopped waiting without an answer (a Decision*
	// reason), empty while it waits or once answered. ClosedNote says it in
	// words for the card ("PR #12 merged", the coordinator's reason), and
	// SupersededBy names the newer card that replaced it. A closed card stays
	// in the conversation, with its options and this state; nothing deletes it.
	Closed       string     `json:"closed,omitempty"`
	ClosedNote   string     `json:"closed_note,omitempty"`
	ClosedAt     *time.Time `json:"closed_at,omitempty"`
	SupersededBy string     `json:"superseded_by,omitempty"`
	// ResolvedBy is the PR event (EventPRMerged, EventPRClosed,
	// EventPRConflictsGone) that resolved the card, for a resolved one.
	ResolvedBy string `json:"resolved_by,omitempty"`
	// Conflicts says the card's PR had merge conflicts when it was asked, as
	// the thread's links knew it: the card closes once they are gone.
	Conflicts bool `json:"pr_conflicts,omitempty"`
}

// Why a decision card closed without an answer. The system closes a card when
// what it asked about settled itself (resolved: its PR was merged or closed,
// or its conflicts went away), when a newer card about the same thread and PR
// replaced it (superseded) or when it waited longer than the project allows
// (expired); the coordinator withdraws a card it asked (withdrawn); the user
// marks one handled (answered in chat or done elsewhere) or dismisses it.
const (
	DecisionResolved   = "resolved"
	DecisionSuperseded = "superseded"
	DecisionExpired    = "expired"
	DecisionWithdrawn  = "withdrawn"
	DecisionHandled    = "handled"
	DecisionDismissed  = "dismissed"
)

// ErrDecisionClosed is returned when a card closed before it was answered.
var ErrDecisionClosed = errors.New("the decision card is closed")

// MaxCustomAnswer caps a custom answer, in bytes.
const MaxCustomAnswer = 2000

// answered reports whether the user has answered the card, by an option or
// in their own words.
func (d Decision) answered() bool { return d.Chosen != nil || d.Custom != "" }

// waiting reports whether the card still waits for the user: neither
// answered nor closed.
func (d Decision) waiting() bool { return !d.answered() && d.Closed == "" }

// decisionAnswer is what a user message that answers a card carries in its
// payload: the card's source, copied by the system when the user chose, so
// the coordinator reads which card, thread and PR the pick is for.
type decisionAnswer struct {
	Card        string `json:"card"`
	Question    string `json:"question"`
	ThreadID    string `json:"thread_id,omitempty"`
	ThreadSeq   int    `json:"thread_seq,omitempty"`
	ThreadTitle string `json:"thread_title,omitempty"`
	Number      int    `json:"number,omitempty"`
	Repo        string `json:"repo,omitempty"`
	Ref         string `json:"ref,omitempty"`
	LinkKind    string `json:"link_kind,omitempty"`
	// Option is the picked option's number, from 1 as the card shows it.
	Option int `json:"option,omitempty"`
	// Custom marks an answer in the user's own words, none of the options.
	Custom bool `json:"custom,omitempty"`
	// Auto marks an answer the coordinator applied itself, the recommended
	// option, because the user turned auto-answer on and did not answer.
	Auto bool `json:"auto,omitempty"`
}

// answerOf reads the card a user message answers from its payload.
func answerOf(payload string) *decisionAnswer {
	if payload == "" {
		return nil
	}
	var pl struct {
		Answer *decisionAnswer `json:"answer"`
	}
	if json.Unmarshal([]byte(payload), &pl) != nil || pl.Answer == nil || pl.Answer.Card == "" {
		return nil
	}
	return pl.Answer
}

// attrs are the envelope attributes that name the card an answer is for.
func (a *decisionAnswer) attrs() []string {
	if a == nil {
		return nil
	}
	out := []string{"kind", "answer", "card", utils.Short(a.Card), "question", a.Question}
	if a.ThreadID != "" {
		out = append(out, "thread", threadTag(a.ThreadSeq, a.ThreadTitle), "id", utils.Short(a.ThreadID))
	}
	if a.Number > 0 {
		key := a.LinkKind
		if key == "" {
			key = "number"
		}
		out = append(out, key, strconv.Itoa(a.Number))
		if a.Ref != "" {
			out = append(out, "repo", a.Repo)
		}
	}
	if a.Auto {
		out = append(out, "auto", "true")
	}
	return out
}

// lead is the line the system puts ahead of the user's pick in the
// coordinator's input, so the card the pick answers is the first thing read,
// not only an attribute. The pick itself follows on its own line, as the
// user's words.
func (a *decisionAnswer) lead() string {
	if a == nil {
		return ""
	}
	where := ""
	if s := about(a.ThreadSeq, a.ThreadTitle, a.Number, a.Ref, a.LinkKind); s != "" {
		where = ", about " + s
	}
	pick := "The user picked:"
	if a.Custom {
		pick = "The user answered in their own words (none of the options):"
	} else if a.Option > 0 {
		pick = fmt.Sprintf("The user picked option %d:", a.Option)
	}
	if a.Auto {
		// Not the user's words: the recommended option, applied by the
		// setting they turned on. The label follows on its own line.
		return escapeEnvelope(fmt.Sprintf("(System: auto-answer to your decision card %s%s, %q. The user did not answer, so the recommended option was applied automatically:)", utils.Short(a.Card), where, oneLine(a.Question)))
	}
	return escapeEnvelope(fmt.Sprintf("(System: answer to your decision card %s%s, %q. %s)", utils.Short(a.Card), where, oneLine(a.Question), pick))
}

// about names a's card's thread and PR in words.
func (a *decisionAnswer) about() string {
	return about(a.ThreadSeq, a.ThreadTitle, a.Number, a.Ref, a.LinkKind)
}

// about says in words what a card is about: its thread, by the project's
// number for it as chats name threads ("#12 Fix login"), and PR or issue.
func about(threadSeq int, threadTitle string, number int, ref, kind string) string {
	var parts []string
	if threadSeq > 0 || threadTitle != "" {
		// A title is one line wherever a card's source is written.
		parts = append(parts, threadTag(threadSeq, strings.Join(strings.Fields(threadTitle), " ")))
	}
	if number > 0 {
		r := refOr(ref, number)
		switch kind {
		case db.LinkPR:
			parts = append(parts, msgcat.Text(msgcat.KeyRelayAboutPR, r))
		case db.LinkIssue:
			parts = append(parts, msgcat.Text(msgcat.KeyRelayAboutIssue, r))
		default:
			parts = append(parts, msgcat.Text(msgcat.KeyRelayAboutNumber, r))
		}
	}
	return strings.Join(parts, " · ")
}

func (d Decision) about() string {
	return about(d.ThreadSeq, d.ThreadTitle, d.Number, d.Ref, d.LinkKind)
}

// refOr is ref, or "#number" when there is none.
func refOr(ref string, number int) string {
	if ref != "" {
		return ref
	}
	return "#" + strconv.Itoa(number)
}

// DecisionOption is one choice of a decision.
type DecisionOption struct {
	Label       string `json:"label"`
	Consequence string `json:"consequence,omitempty"`
}

// validate checks a decision the coordinator wants to ask.
func (d *Decision) validate() error {
	// The state is the system's: a card is asked waiting.
	d.Chosen, d.Custom, d.Auto = nil, "", false
	d.Closed, d.ClosedNote, d.ClosedAt, d.SupersededBy, d.ResolvedBy, d.Conflicts = "", "", nil, "", "", false
	d.Question = strings.TrimSpace(d.Question)
	if d.Question == "" {
		return errors.New("question is required")
	}
	if n := len(d.Options); n < 2 || n > 4 {
		return fmt.Errorf("give two to four options, not %d", n)
	}
	for i := range d.Options {
		d.Options[i].Label = strings.TrimSpace(d.Options[i].Label)
		if d.Options[i].Label == "" {
			return errors.New("every option needs a label")
		}
	}
	if d.Recommended < 0 || d.Recommended >= len(d.Options) {
		return fmt.Errorf("recommended must be an option index from 0 to %d", len(d.Options)-1)
	}
	if d.Number < 0 {
		return errors.New("number must be a PR or issue number")
	}
	return nil
}

// resolveSource checks what the card says it is about against the project's
// threads: a thread must be one of the project's own, and the system fills
// in what their links tell it. A thread named with no number is about its
// one open PR, if it has exactly one; a number named with no thread is about
// the one thread that has it. Nothing is guessed beyond that.
func (c *Coordinator) resolveSource(p *db.Project, d *Decision) error {
	d.ThreadSeq, d.ThreadTitle, d.LinkKind, d.Ref = 0, "", "", ""
	d.ThreadID = strings.TrimSpace(d.ThreadID)
	d.Repo = strings.TrimSpace(d.Repo)
	if d.Repo != "" {
		if _, ok := github.RepoOfPath("/" + d.Repo); !ok || strings.Count(d.Repo, "/") != 1 {
			return fmt.Errorf("repo %q is not owner/name", d.Repo)
		}
	}
	var th *db.Thread
	switch {
	case d.ThreadID != "":
		// By its number (#3) or id, as every thread tool takes it; the
		// conversation itself is not a thread a card can be about.
		var err error
		if th, err = c.findThread(p.ID, d.ThreadID); err != nil {
			return err
		}
		if th.ID == p.MainThreadID {
			return fmt.Errorf("no thread %q in this project", d.ThreadID)
		}
		// The card states it as the system's fact: a number the thread
		// never touched would pair it with someone else's PR.
		if d.Number > 0 && len(links.WithNumber(th.Links, d.Repo, d.Number)) == 0 {
			return fmt.Errorf("thread %s has no PR or issue %s; leave number out or name the thread (and repo) that has it", threadName(th), d.wanted())
		}
	case d.Number > 0:
		threads, err := c.store.ListThreads(p.ID)
		if err != nil {
			return err
		}
		for i := range threads {
			if threads[i].ID == p.MainThreadID || len(links.WithNumber(threads[i].Links, d.Repo, d.Number)) == 0 {
				continue
			}
			if th != nil {
				return nil // two threads have it: not ours to pick
			}
			th = &threads[i]
		}
		if th == nil {
			if d.Repo != "" {
				d.Ref = d.wanted()
			}
			return nil
		}
	default:
		return nil
	}
	d.ThreadID, d.ThreadSeq, d.ThreadTitle = th.ID, th.Seq, th.Title
	if d.Number == 0 {
		var open []db.ThreadLink
		for _, l := range th.Links {
			if l.Kind == db.LinkPR && l.State == db.LinkStateOpen && (d.Repo == "" || links.SameRepo(l.Repo, d.Repo)) {
				open = append(open, l)
			}
		}
		if len(open) == 1 {
			d.Number = open[0].Number
		}
	}
	if d.Number == 0 {
		return nil
	}
	k, err := pickLink(links.WithNumber(th.Links, d.Repo, d.Number))
	if err != nil {
		return fmt.Errorf("thread %s: %w", threadName(th), err)
	}
	d.Repo, d.LinkKind = k.Repo, k.Kind
	d.Conflicts = k.Kind == db.LinkPR && links.Conflicting(&k)
	home := GitHubRepos(p)[th.RepoPath]
	if (home != "" && !links.SameRepo(home, k.Repo)) || (home == "" && links.SeveralRepos(th.Links)) {
		d.Ref = k.Repo + "#" + strconv.Itoa(k.Number)
	}
	return nil
}

// wanted names the card's number as it was asked: "owner/name#13" or "#13".
func (d *Decision) wanted() string {
	if d.Repo != "" {
		return d.Repo + "#" + strconv.Itoa(d.Number)
	}
	return "#" + strconv.Itoa(d.Number)
}

// pickLink is the one item a card's number names among a thread's links of
// that number: the only one, else the only PR (an issue and a PR of the same
// number are in two repositories, and a card is about a PR far more often).
// Several PRs, in several repositories, need the card's repo.
func pickLink(ls []db.ThreadLink) (db.ThreadLink, error) {
	if len(ls) == 0 {
		return db.ThreadLink{}, errors.New("no such PR or issue")
	}
	var prs []db.ThreadLink
	for _, k := range ls {
		if k.Kind == db.LinkPR {
			prs = append(prs, k)
		}
	}
	switch {
	case len(prs) == 1:
		return prs[0], nil
	case len(prs) == 0 && len(links.Repos(ls)) == 1:
		return ls[0], nil
	}
	return db.ThreadLink{}, fmt.Errorf("#%d is in several repositories (%s): pass repo as owner/name", ls[0].Number, strings.Join(links.Repos(ls), ", "))
}

// sameOrUnknownRepo says whether two repositories may be the same: equal, or
// one not known (a card asked before cards named their repository).
func sameOrUnknownRepo(a, b string) bool {
	return a == "" || b == "" || links.SameRepo(a, b)
}

// ask posts a decision card to the conversation. A card still waiting about
// the same thread (and the same PR, when this one names one) is closed as
// superseded by it: the newer question is the one to answer.
func (c *Coordinator) ask(projectID string, d Decision) string {
	// The content is the card in words, for chats that cannot show a card.
	m := c.addEvent(projectID, &db.ThreadEvent{Kind: db.EvDecision, Content: d.text(), Payload: utils.JSONString(d)})
	c.final(m)
	// With auto-answer on, the card answers itself with the recommended option
	// if the user does not; off (the default) leaves it waiting for them.
	c.scheduleAutoAnswer(projectID, m.ID, m.CreatedAt)
	c.scheduleExpiry(projectID, m.ID, m.CreatedAt)
	out := fmt.Sprintf("asked the user (card %s). Keep working on %q as long as it can be undone; stop before any step that cannot be. The answer arrives as the user's next message.",
		utils.Short(m.ID), d.Options[d.Recommended].Label)
	if replaced := c.supersede(m, d); len(replaced) > 0 {
		out += fmt.Sprintf(" It replaces your earlier card %s about the same thread and PR, now closed as superseded.", strings.Join(replaced, ", "))
	}
	return out
}

// supersede closes the cards still waiting that card replaces: about the
// same thread, and the same PR or issue when card names one. A card about no
// thread replaces the waiting ones about its number alone. A card about
// neither replaces none: nothing says it asks the same thing.
func (c *Coordinator) supersede(card *db.ThreadEvent, d Decision) []string {
	if d.ThreadID == "" && d.Number == 0 {
		return nil
	}
	events, err := c.store.ListDecisionEvents(card.ThreadID)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range events {
		if e.ID == card.ID {
			continue
		}
		var old Decision
		if json.Unmarshal([]byte(e.Payload), &old) != nil || !old.waiting() {
			continue
		}
		if old.ThreadID != d.ThreadID || (d.Number > 0 && old.Number != d.Number) || !sameOrUnknownRepo(old.Repo, d.Repo) {
			continue
		}
		if _, err := c.closeDecision(card.ThreadID, e.ID, decisionClose{Reason: DecisionSuperseded, By: card.ID}); err == nil {
			out = append(out, utils.Short(e.ID))
		}
	}
	return out
}

// decisionClose is how a card closes: the reason, its words, and for a
// superseded card the card that replaced it.
type decisionClose struct {
	Reason, Note, By, Event string
}

// closeDecision closes a card of a main thread that still waits: its state
// is kept on the card, which stays in the conversation, and the chats that
// were shown it stop offering it. A card already answered or closed returns
// ErrDecided or ErrDecisionClosed and is left as it is.
func (c *Coordinator) closeDecision(mainThreadID, eventID string, cl decisionClose) (*db.ThreadEvent, error) {
	c.choosing.Lock()
	defer c.choosing.Unlock()
	m, err := c.store.GetThreadEvent(eventID)
	if err != nil {
		return nil, err
	}
	if m.ThreadID != mainThreadID || m.Kind != db.EvDecision {
		return nil, db.ErrNotFound
	}
	var d Decision
	if err := json.Unmarshal([]byte(m.Payload), &d); err != nil {
		return nil, err
	}
	if d.answered() {
		return m, ErrDecided
	}
	if d.Closed != "" {
		return m, ErrDecisionClosed
	}
	c.cancelAutoAnswer(eventID)
	c.cancelAutoAnswer(expiryKey(eventID))
	now := time.Now().UTC()
	d.Closed, d.ClosedNote, d.SupersededBy, d.ResolvedBy, d.ClosedAt = cl.Reason, oneLine(cl.Note), cl.By, cl.Event, &now
	m.Payload = utils.JSONString(d)
	if err := c.store.UpdateThreadEvent(m); err != nil {
		return nil, err
	}
	if t, err := c.store.GetThread(mainThreadID); err == nil {
		c.publishEvent(t.ProjectID, m)
	}
	if c.OnDecided != nil {
		c.OnDecided(*m, Source{Kind: db.SourceSystem})
	}
	return m, nil
}

// DismissDecisions closes cards of a main thread for the user: handled (they
// answered in the chat or did it elsewhere) or dismissed (no longer needed).
// Cards already answered or closed are skipped; the cards it closed are
// returned.
func (c *Coordinator) DismissDecisions(mainThreadID string, ids []string, reason string) ([]db.ThreadEvent, error) {
	if reason == "" {
		reason = DecisionDismissed
	}
	if reason != DecisionHandled && reason != DecisionDismissed {
		return nil, fmt.Errorf("reason must be %q or %q", DecisionHandled, DecisionDismissed)
	}
	if len(ids) == 0 {
		return nil, errors.New("name the cards to dismiss")
	}
	out := make([]db.ThreadEvent, 0, len(ids))
	for _, id := range ids {
		m, err := c.closeDecision(mainThreadID, id, decisionClose{Reason: reason})
		switch {
		case errors.Is(err, ErrDecided), errors.Is(err, ErrDecisionClosed):
			continue
		case err != nil:
			return out, err
		}
		out = append(out, *m)
	}
	return out, nil
}

// closeCardsForPR closes the waiting cards of a project about a PR that
// settled: merged or closed closes every card about it, conflicts gone the
// cards asked while it had them. A card about the PR names its thread or no
// thread at all; one about another thread's PR of the same number (another
// repository) is left alone.
func (c *Coordinator) closeCardsForPR(t *db.Thread, ch links.PRChange) {
	var note string
	ref := links.Ref(ch.Link, t.Links)
	switch ch.Kind {
	case links.EventPRMerged:
		note = fmt.Sprintf("PR %s merged", ref)
	case links.EventPRClosed:
		note = fmt.Sprintf("PR %s closed", ref)
	case links.EventPRConflictsGone:
		note = fmt.Sprintf("conflicts on PR %s resolved", ref)
	default:
		return
	}
	p, err := c.store.GetProject(t.ProjectID)
	if err != nil || p.MainThreadID == "" {
		return
	}
	events, err := c.store.ListDecisionEvents(p.MainThreadID)
	if err != nil {
		return
	}
	for _, e := range events {
		var d Decision
		if json.Unmarshal([]byte(e.Payload), &d) != nil || !d.waiting() || d.Number != ch.Link.Number || !sameOrUnknownRepo(d.Repo, ch.Link.Repo) {
			continue
		}
		if d.ThreadID != "" && d.ThreadID != t.ID {
			continue
		}
		if ch.Kind == links.EventPRConflictsGone && !d.Conflicts {
			continue
		}
		_, _ = c.closeDecision(p.MainThreadID, e.ID, decisionClose{Reason: DecisionResolved, Note: note, Event: ch.Kind})
	}
}

// findCard finds a card of a project's conversation by its id or prefix, as
// the coordinator's history names it ("card ef56ab78").
func (c *Coordinator) findCard(p *db.Project, id string) (*db.ThreadEvent, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("card is required")
	}
	events, err := c.store.ListDecisionEvents(p.MainThreadID)
	if err != nil {
		return nil, err
	}
	var found *db.ThreadEvent
	for i := range events {
		if !strings.HasPrefix(events[i].ID, id) {
			continue
		}
		if found != nil {
			return nil, fmt.Errorf("card %q is ambiguous; give more of its id", id)
		}
		found = &events[i]
	}
	if found == nil {
		return nil, fmt.Errorf("no decision card %q in this conversation", id)
	}
	return found, nil
}

// Choose records the user's pick on a decision card of a main thread and
// tells the coordinator, as the user's own message: the label alone, so
// the coordinator's wording of the question is never quoted as the user's.
// The message's payload names the card and what it is about, which the
// coordinator reads ahead of the label in the system's words.
func (c *Coordinator) Choose(ctx context.Context, mainThreadID, eventID string, index int, src Source) (*db.ThreadEvent, error) {
	return c.answerDecision(ctx, mainThreadID, eventID, index, "", src, false)
}

// ChooseCustom records the user's own words as the answer of a decision card,
// for when none of its options fit. The coordinator reads them as the user's
// message, led by the card they answer.
func (c *Coordinator) ChooseCustom(ctx context.Context, mainThreadID, eventID, text string, src Source) (*db.ThreadEvent, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("write an answer")
	}
	if len(text) > MaxCustomAnswer {
		return nil, fmt.Errorf("keep the answer under %d bytes", MaxCustomAnswer)
	}
	return c.answerDecision(ctx, mainThreadID, eventID, -1, text, src, false)
}

// answerDecisionAuto applies the recommended option of a card the user's
// auto-answer setting gave the coordinator, from the system rather than the
// user. It goes through the same path a pick does, so the card closes and the
// coordinator is told in one place; auto marks the answer as the
// coordinator's own so it is never read as the user's words.
func (c *Coordinator) answerDecisionAuto(ctx context.Context, mainThreadID, eventID string, index int) (*db.ThreadEvent, error) {
	return c.answerDecision(ctx, mainThreadID, eventID, index, "", Source{Kind: db.SourceSystem}, true)
}

func (c *Coordinator) answerDecision(ctx context.Context, mainThreadID, eventID string, index int, custom string, src Source, auto bool) (*db.ThreadEvent, error) {
	c.choosing.Lock()
	defer c.choosing.Unlock()
	// The user's pick (or this timer) settles the card once: whatever answers
	// first cancels the other.
	c.cancelAutoAnswer(eventID)
	main, err := c.store.GetThread(mainThreadID)
	if err != nil {
		return nil, err
	}
	m, err := c.store.GetThreadEvent(eventID)
	if err != nil {
		return nil, err
	}
	if m.ThreadID != main.ID || m.Kind != db.EvDecision {
		return nil, db.ErrNotFound
	}
	var d Decision
	if err := json.Unmarshal([]byte(m.Payload), &d); err != nil {
		return nil, err
	}
	if d.answered() {
		return m, ErrDecided
	}
	if d.Closed != "" {
		return m, ErrDecisionClosed
	}
	answer := decisionAnswer{Card: m.ID, Question: d.Question, ThreadID: d.ThreadID, ThreadSeq: d.ThreadSeq, ThreadTitle: d.ThreadTitle, Number: d.Number, Repo: d.Repo, Ref: d.Ref, LinkKind: d.LinkKind, Auto: auto}
	text := custom
	if custom != "" {
		answer.Custom = true
		d.Custom = custom
	} else {
		if index < 0 || index >= len(d.Options) {
			return nil, fmt.Errorf("choose an option from 0 to %d", len(d.Options)-1)
		}
		answer.Option = index + 1
		text = d.Options[index].Label
		d.Chosen = &index
		d.Auto = auto
	}
	if _, err := c.post(main.ProjectID, text, utils.JSONString(map[string]any{"answer": answer}), src); err != nil {
		return nil, err
	}
	m.Payload = utils.JSONString(d)
	if err := c.store.UpdateThreadEvent(m); err != nil {
		return nil, err
	}
	c.cancelAutoAnswer(expiryKey(eventID))
	c.publishEvent(main.ProjectID, m)
	if c.OnDecided != nil {
		c.OnDecided(*m, src)
	}
	return m, nil
}

// pendingDecision returns a decision card of a main thread that is still
// waiting for its answer.
func (c *Coordinator) pendingDecision(threadID, eventID string) (db.ThreadEvent, Decision, bool) {
	m, err := c.store.GetThreadEvent(eventID)
	if err != nil || m.ThreadID != threadID || m.Kind != db.EvDecision {
		return db.ThreadEvent{}, Decision{}, false
	}
	var d Decision
	if json.Unmarshal([]byte(m.Payload), &d) != nil || !d.waiting() {
		return db.ThreadEvent{}, Decision{}, false
	}
	return *m, d, true
}

// PendingDecision says a stored event is a decision card still waiting for an
// answer: neither answered nor closed. The answered state lives in the card's JSON payload, so a caller
// that reads decision rows filters them with this rather than by SQL.
func PendingDecision(e db.ThreadEvent) bool {
	if e.Kind != db.EvDecision {
		return false
	}
	var d Decision
	return json.Unmarshal([]byte(e.Payload), &d) == nil && d.waiting()
}

// DecisionThread is the thread a decision card is about, "" when it is about
// none (or the event is not a card).
func DecisionThread(e db.ThreadEvent) string {
	if e.Kind != db.EvDecision {
		return ""
	}
	var d struct {
		ThreadID string `json:"thread_id"`
	}
	if json.Unmarshal([]byte(e.Payload), &d) != nil {
		return ""
	}
	return d.ThreadID
}

// choiceValue is the value of the button of option i of a decision.
func choiceValue(i int) string { return "o" + strconv.Itoa(i) }

// optionOfChoice reads a button value made by choiceValue.
func optionOfChoice(value string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimPrefix(value, "o"))
	return n, err == nil && strings.HasPrefix(value, "o") && n >= 0
}

// optionOfReply reads a chat's reply as one of the options: its label, in
// any case, else its number ("2", "2."). Anything else is not an answer.
func (d Decision) optionOfReply(text string) (int, bool) {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return 0, false
	}
	trimmed := strings.TrimRight(text, ".。!！ ")
	for i, o := range d.Options {
		if l := strings.ToLower(o.Label); l == text || l == trimmed {
			return i, true
		}
	}
	if n, err := strconv.Atoi(strings.TrimRight(text, ".。)） ")); err == nil && n >= 1 && n <= len(d.Options) {
		return n - 1, true
	}
	return 0, false
}

// chatText is the card as a chat reads it: the question and what is known,
// each option with what it costs, and the recommendation.
func (d Decision) chatText() string {
	var b strings.Builder
	b.WriteString(d.Question)
	if a := d.about(); a != "" {
		b.WriteString(msgcat.Text(msgcat.KeyRelayDecisionAbout, a))
	}
	if ctx := strings.TrimSpace(d.Context); ctx != "" {
		b.WriteString("\n" + ctx)
	}
	d.writeOptions(&b)
	if reason := strings.TrimSpace(d.Reason); reason != "" {
		b.WriteString(msgcat.Text(msgcat.KeyRelayDecisionWhy, strconv.Itoa(d.Recommended+1), reason))
	}
	return b.String()
}

// replyHint tells a chat without buttons how to answer.
func (d Decision) replyHint() string {
	nums := make([]string, len(d.Options))
	for i := range d.Options {
		nums[i] = strconv.Itoa(i + 1)
	}
	return msgcat.Text(msgcat.KeyRelayDecisionReplyHint,
		strings.Join(nums[:len(nums)-1], ", "), nums[len(nums)-1])
}

// describe renders a decision for the coordinator's own history.
func (d Decision) describe() string {
	var parts []string
	for i, o := range d.Options {
		mark := ""
		switch {
		case d.Chosen != nil && *d.Chosen == i:
			if d.Auto {
				mark = ", auto-answered"
			} else {
				mark = ", chosen"
			}
		case d.waiting() && d.Recommended == i:
			mark = ", recommended"
		}
		parts = append(parts, fmt.Sprintf("%d. %s%s", i+1, o.Label, mark))
	}
	out := strings.Join(parts, "; ")
	if d.Custom != "" {
		out += "; answered in the user's own words: " + d.Custom
	}
	if s := d.closedText(); s != "" {
		out += "; " + s
	}
	return out
}

// closedReason says to a chat why a card closed unanswered.
func (d Decision) closedReason() string {
	switch d.Closed {
	case DecisionResolved:
		switch d.ResolvedBy {
		case links.EventPRMerged:
			return msgcat.Text(msgcat.KeyRelayDecisionClosedMerged, refOr(d.Ref, d.Number))
		case links.EventPRClosed:
			return msgcat.Text(msgcat.KeyRelayDecisionClosedPRClosed, refOr(d.Ref, d.Number))
		case links.EventPRConflictsGone:
			return msgcat.Text(msgcat.KeyRelayDecisionClosedConflictsGone, refOr(d.Ref, d.Number))
		}
	case DecisionSuperseded:
		return msgcat.Text(msgcat.KeyRelayDecisionClosedSuperseded)
	case DecisionExpired:
		return msgcat.Text(msgcat.KeyRelayDecisionClosedExpired)
	case DecisionWithdrawn:
		return msgcat.Text(msgcat.KeyRelayDecisionClosedWithdrawn, d.ClosedNote)
	case DecisionHandled:
		return msgcat.Text(msgcat.KeyRelayDecisionClosedHandled)
	}
	return msgcat.Text(msgcat.KeyRelayDecisionClosedDismissed)
}

// closedText says in English why a card closed unanswered, for the
// coordinator's history and the chats; "" while it waits or once answered.
func (d Decision) closedText() string {
	if d.Closed == "" {
		return ""
	}
	var s string
	switch d.Closed {
	case DecisionResolved:
		s = "closed, resolved"
	case DecisionSuperseded:
		s = "closed, superseded by a newer card"
		if d.SupersededBy != "" {
			s += " " + utils.Short(d.SupersededBy)
		}
	case DecisionExpired:
		s = "closed, expired unanswered"
	case DecisionWithdrawn:
		s = "closed, withdrawn by you"
	case DecisionHandled:
		s = "closed by the user as handled (answered in the chat or done elsewhere)"
	case DecisionDismissed:
		s = "dismissed by the user without an answer"
	default:
		s = "closed (" + d.Closed + ")"
	}
	if d.ClosedNote != "" {
		s += ": " + d.ClosedNote
	}
	return s
}

// text renders the question and its options as a message.
func (d Decision) text() string {
	var b strings.Builder
	b.WriteString(d.Question)
	if a := d.about(); a != "" {
		b.WriteString(msgcat.Text(msgcat.KeyRelayDecisionAbout, a))
	}
	d.writeOptions(&b)
	return b.String()
}

// writeOptions renders each option, its consequence and the recommendation.
// The chat card and the stored event content share this so they cannot drift.
func (d Decision) writeOptions(b *strings.Builder) {
	for i, o := range d.Options {
		b.WriteString(msgcat.Text(msgcat.KeyRelayDecisionOption, i+1, o.Label))
		if o.Consequence != "" {
			b.WriteString(msgcat.Text(msgcat.KeyRelayDecisionConsequence, o.Consequence))
		}
		if i == d.Recommended {
			b.WriteString(msgcat.Text(msgcat.KeyRelayDecisionRecommended))
		}
	}
}
