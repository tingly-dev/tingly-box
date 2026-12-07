package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

const (
	// historyLimit is how many recent conversation entries a new coordinator
	// session is given, once, as its earlier context.
	historyLimit = 40
	// noUpdate is the text an older model answers with to stay quiet; the
	// no_update tool is the way to say it now, and both end the turn silently.
	noUpdate = "NO_UPDATE"
	// toolNoUpdate ends a turn without posting anything.
	toolNoUpdate = "no_update"
)

// errNoSessions is a coordinator built without NewService, which gives it no
// session to run turns in.
var errNoSessions = errors.New("coordinator sessions are unavailable")

// Coordinator runs the project conversation: the project's main thread, a
// Worker of the shared loop (Threads) in the coordinator's role, each turn a
// turn of the project's coordinator Claude Code session.
type Coordinator struct {
	store    *db.Store
	layout   Layout
	hub      *Hub
	threads  *Threads
	sessions *coordinatorSessions
	// OnFinal is called with each finished coordinator reply, thread report
	// and error, once, in order. It must not block.
	OnFinal func(db.ThreadEvent)
	// OnDecided is called once a decision card is answered, with the card and
	// where the answer came from, so chats that were shown it can restate it.
	// It must not block.
	OnDecided func(db.ThreadEvent, Source)
	// OnCardSettled is called after a proposal card changes state (threads
	// started, proposals dismissed or superseded), with the card and where the
	// change came from, so chats that were shown it can restate it. It must
	// not block.
	OnCardSettled func(db.ThreadEvent, Source)

	mu sync.Mutex
	// statusMu serialises writes of the main threads' status (writeStatus).
	statusMu sync.Mutex
	// mains caches each project's main thread id (it never changes): the
	// coordinator's inputs are keyed by it.
	mains sync.Map
	// choosing serialises Choose, so one card is answered once.
	choosing sync.Mutex
	// cards serialises changes to a proposal card's proposals: starting,
	// dismissing and superseding them.
	cards sync.Mutex
	// actions is what runs a service-registered card action (see
	// RegisterCardAction), keyed by the action id the card names.
	actionsMu sync.Mutex
	actions   map[string]CardActionHandler
	// notifies are the times of each thread's recent notify_coordinator calls.
	notifies map[string][]time.Time
	// startingAuto serialises auto-start (autostart.go): it counts free
	// running slots and fills them, so two passes never fill the same slot.
	startingAuto sync.Mutex
	// autoMu guards autoTimers, the pending auto-answer timers keyed by
	// decision event id, and autoProjects, the project each belongs to. Each
	// fires the recommended option of a card when the project's setting says
	// to, unless the user answers first.
	autoMu       sync.Mutex
	autoTimers   map[string]*time.Timer
	autoProjects map[string]string
}

// NewCoordinator wires the coordinator to the thread manager's reports.
// NewService gives it the sessions its turns run in.
func NewCoordinator(store *db.Store, layout Layout, hub *Hub, threads *Threads) *Coordinator {
	c := &Coordinator{store: store, layout: layout, hub: hub, threads: threads, autoTimers: map[string]*time.Timer{}, autoProjects: map[string]string{}}
	threads.OnReport = c.onReport
	threads.OnSlotFree = c.slotFreed
	return c
}

func (c *Coordinator) publishEvent(projectID string, e *db.ThreadEvent) {
	c.hub.Publish(Event{Type: EventThreadEvent, ProjectID: projectID, Data: e})
}

// SideQuestion asks the project conversation a /btw question: one model call
// on its live coordinator session, with the conversation's context, not
// appended to the transcript and not interrupting a running turn.
func (c *Coordinator) SideQuestion(ctx context.Context, projectID, question string) (SideAnswer, error) {
	question, err := checkBtwQuestion(question)
	if err != nil {
		return SideAnswer{}, err
	}
	if !c.live() {
		return SideAnswer{}, errNoSessions
	}
	p, err := c.store.GetProject(projectID)
	if err != nil {
		return SideAnswer{}, err
	}
	if p.ArchivedAt != nil {
		return SideAnswer{}, ErrArchived
	}
	if p.Paused {
		return SideAnswer{}, ErrPaused
	}
	main, err := c.store.GetThread(p.MainThreadID)
	if err != nil {
		return SideAnswer{}, err
	}
	if main.SessionID == "" {
		return SideAnswer{}, ErrBtwNoSession
	}
	config, err := c.sessions.tools.config(main.ID)
	if err != nil {
		return SideAnswer{}, fmt.Errorf("coordinator tools: %w", err)
	}
	opts, err := c.sessions.launchOptions(ctx, p, config)
	if err != nil {
		return SideAnswer{}, err
	}
	launch := func(context.Context) agentboot.ExecutionOptions { return opts }
	ans, err := c.sessions.engine.SideQuestion(ctx, main.SessionID, main.Cwd, question, main.Turns > 0, launch)
	switch {
	case errors.Is(err, agentboot.ErrNoProcess):
		return SideAnswer{}, ErrBtwNoSession
	case errors.Is(err, agentboot.ErrSideQuestionUnsupported), errors.Is(err, agentboot.ErrControlUnsupported):
		return SideAnswer{}, ErrBtwUnsupported
	case err != nil:
		return SideAnswer{}, err
	}
	return SideAnswer{Answer: ans.Response, Synthetic: ans.Synthetic}, nil
}

// addEvent appends to the project's conversation, which is its main thread's
// events.
func (c *Coordinator) addEvent(projectID string, e *db.ThreadEvent) *db.ThreadEvent {
	p, err := c.store.GetProject(projectID)
	if err != nil || p.MainThreadID == "" {
		logrus.WithError(err).Warn("project has no main thread")
		return e
	}
	e.ThreadID = p.MainThreadID
	if err := c.store.AddThreadEvent(e); err != nil {
		logrus.WithError(err).Warn("save conversation event")
		return e
	}
	c.publishEvent(projectID, e)
	return e
}

// Post adds a user message to the project's conversation (its main thread)
// and runs a coordinator turn. src says where the message came from.
//
// A reply from the user also cancels this project's pending auto-answer
// timers: their recommendation was written before the user's words, which may
// change what to do, so it is no longer trusted to stand in for them. A pick
// (Choose) is not a reply; it settles its own card and leaves the others'
// timers alone. Messages from a schedule, a thread or the system do not count
// as the user replying.
func (c *Coordinator) Post(projectID, text string, atts []Attachment, src Source) (*db.ThreadEvent, error) {
	if src.Kind == "" || src.Kind == db.SourceIM {
		c.cancelProjectAutoAnswers(projectID)
	}
	return c.post(projectID, text, AttachmentsPayload(atts), src)
}

func (c *Coordinator) post(projectID, text, payload string, src Source) (*db.ThreadEvent, error) {
	p, err := c.store.GetProject(projectID)
	if err != nil {
		return nil, err
	}
	if p.ArchivedAt != nil {
		return nil, ErrArchived
	}
	if p.Paused {
		return nil, ErrPaused
	}
	// A new instruction makes the plan the older cards offered stale: keep
	// their proposals visible but mark them expired.
	c.SupersedeSuggestions(p.MainThreadID, "", src)
	c.skipInterrupted(p, src)
	m := &db.ThreadEvent{Kind: db.EvUser, Content: text, Payload: payload}
	src.stamp(m)
	m.ThreadID = p.MainThreadID
	if err := c.store.AddWorkerInput(m); err != nil {
		return nil, err
	}
	c.publishEvent(projectID, m)
	_ = c.store.TouchProject(projectID)
	c.wake(projectID)
	// A message that could not join the running turn is a queued input now;
	// tell open pages so its chip appears without a reload.
	c.publishState(projectID)
	return m, nil
}

// mainOf is the id of the project's main thread, the coordinator's Worker.
func (c *Coordinator) mainOf(projectID string) (string, error) {
	if id, ok := c.mains.Load(projectID); ok {
		return id.(string), nil
	}
	p, err := c.store.GetProject(projectID)
	if err != nil {
		return "", err
	}
	if p.MainThreadID != "" {
		c.mains.Store(projectID, p.MainThreadID)
	}
	return p.MainThreadID, nil
}

// main is mainOf for a lookup whose failure reads as "no main thread": its
// inputs are then none.
func (c *Coordinator) main(projectID string) string {
	id, _ := c.mainOf(projectID)
	return id
}

// skipInterrupted is how a person going on with a new message settles an
// input whose turn was interrupted (worker-loop.md Q4): it counts as skipped,
// as a thread's interrupted turn does when its user sends the next message.
// Retrying it stays the one way to run it again. A schedule or a thread's
// report leaves it for the user.
func (c *Coordinator) skipInterrupted(p *db.Project, src Source) {
	if !byPerson(src) {
		return
	}
	if n, err := c.store.SkipUncertainWorkerInputs(p.MainThreadID); err == nil && n > 0 {
		c.publishState(p.ID)
	}
}

// Busy reports whether a coordinator turn is running or queued, including a
// turn Claude Code started by itself: Threads.Running for its main thread.
func (c *Coordinator) Busy(projectID string) bool {
	if !c.live() {
		return false
	}
	main := c.main(projectID)
	return main != "" && c.threads.Running(main)
}

// live reports whether the coordinator has sessions to run turns in (one
// built by NewService); a bare one in a test does not.
func (c *Coordinator) live() bool { return c != nil && c.sessions != nil }

// stop ends the project's running coordinator turn, if any, as a pause or an
// archive would: the input is left for the user to resolve.
func (c *Coordinator) stop(p *db.Project) {
	if !c.live() {
		return
	}
	if main, err := c.store.GetThread(p.MainThreadID); err == nil && main.SessionID != "" {
		c.sessions.engine.Stop(main.SessionID)
	}
}

// StopTurn ends the project's running coordinator turn at the user's request,
// as a thread's Stop does: the message and anything the turn already produced
// stay in the conversation, the input counts as handled, and the queue moves
// on to what is behind it — no recovery is asked for.
func (c *Coordinator) StopTurn(projectID string) error {
	if !c.live() {
		return errNoSessions
	}
	main, err := c.mainOf(projectID)
	if err != nil {
		return err
	}
	if c.threads.Running(main) {
		c.threads.Stop(main, Source{})
	}
	return nil
}

// Restart closes the project's coordinator process, stopping a turn in flight
// the way the stop button does (its message and partial reply stay), and lets
// the next turn resume the same Claude session in a fresh process. It never
// settles an interrupted input: that stays the user's decision.
func (c *Coordinator) Restart(projectID string) error {
	if !c.live() {
		return errNoSessions
	}
	p, err := c.store.GetProject(projectID)
	if err != nil {
		return err
	}
	main, err := c.store.GetThread(p.MainThreadID)
	if err != nil {
		return err
	}
	if main.SessionID != "" {
		if c.threads.Running(main.ID) {
			c.threads.Stop(main.ID, Source{})
		}
		if err := c.sessions.engine.Restart(main.SessionID); err != nil {
			if errors.Is(err, engine.ErrBusy) {
				return ErrBusy
			}
			return fmt.Errorf("could not stop the coordinator process: %w", err)
		}
	}
	c.publishState(projectID)
	c.wake(projectID)
	return nil
}

func (c *Coordinator) shutdown(ctx context.Context) {
	// Nothing answers a card after the service is down.
	c.cancelAllAutoAnswers()
	if c.sessions == nil {
		return
	}
	c.threads.mu.Lock()
	c.threads.closing = true
	c.threads.mu.Unlock()
	c.sessions.engine.Shutdown(ctx)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for !c.threads.coordinatorsIdle() {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// final hands a message the coordinator is done with (a finished reply, a
// thread's report, an error) to OnFinal, where the host's IM chats hear it.
func (c *Coordinator) final(m *db.ThreadEvent) {
	if c.OnFinal != nil && m != nil {
		c.OnFinal(*m)
	}
}

func (c *Coordinator) onReport(r Report) {
	if c.queueReport(r) != nil {
		c.wake(r.Thread.ProjectID)
	}
}

// queueReport saves r as it is said in the project's conversation and returns
// that event when it is also a coordinator input that waits for a wake, or nil
// when the coordinator is down and r was only said.
func (c *Coordinator) queueReport(r Report) *db.ThreadEvent {
	p, err := c.store.GetProject(r.Thread.ProjectID)
	payload := map[string]any{"thread_id": r.Thread.ID, "seq": r.Thread.Seq, "title": r.Thread.Title, "kind": r.Kind, "status": r.Thread.Status}
	if r.Events != nil {
		payload["events"] = r.Events
	}
	if len(r.Cites) > 0 {
		payload["cites"] = r.Cites
	}
	ev := &db.ThreadEvent{Kind: db.EvThreadUpdate, Content: r.Text, Payload: jsonString(payload)}
	if err == nil && !p.Paused && p.ArchivedAt == nil {
		ev.ThreadID = p.MainThreadID
		if err := c.store.AddWorkerInput(ev); err != nil {
			logrus.WithError(err).Error("save coordinator report")
			return nil
		}
		c.publishEvent(p.ID, ev)
	} else {
		ev = c.addEvent(r.Thread.ProjectID, ev)
	}
	down := err != nil || p.Paused || p.ArchivedAt != nil
	// A quiet spell is for the coordinator and the page. So is a finished
	// report while the coordinator is up: the chat hears its reply, one
	// message instead of a folded line and then a comment. A failure or a
	// question for the user is always said, and so is everything while the
	// coordinator cannot answer. GitHub events are like a quiet spell: the
	// chat hears the coordinator's reply, or nothing.
	if r.Kind != ReportStalled && r.Kind != ReportNotify && r.Kind != ReportGitHub && !(r.Kind == ReportFinished && !down) {
		c.final(ev)
	}
	if down {
		// Nobody is there to ask the user about what is theirs to decide.
		if r.Kind == ReportGitHub {
			c.foldNeedsUser(r.Thread.ProjectID, r.Events)
		}
		return nil
	}
	return ev
}

// wake makes the project's coordinator take up its waiting inputs: the
// loop's queue is brought in line with the ledger its producers wrote, and
// the next input starts if nothing runs.
func (c *Coordinator) wake(projectID string) {
	if !c.live() {
		return
	}
	if main := c.main(projectID); main != "" {
		c.threads.syncInputs(main)
	}
}

// RecoverInput resumes the project queue after an explicit decision about an
// interrupted input. Retrying may repeat tools that already ran.
func (c *Coordinator) RecoverInput(projectID, inputID string, retry bool) error {
	if c.sessions == nil {
		return errNoSessions
	}
	if err := c.store.ResolveWorkerInput(c.main(projectID), inputID, retry); err != nil {
		return err
	}
	c.wake(projectID)
	return nil
}

// historyMessage is one turn of the conversation as the coordinator session
// is shown it.
type historyMessage struct {
	Role    string // "user" or "assistant"
	Content string
}

// renderHistory turns the stored conversation into alternating turns, each
// event in its trust envelope.
func renderHistory(history []db.ThreadEvent, libraryDir string) []historyMessage {
	var out []historyMessage
	add := func(role, text string) {
		text = strings.TrimSpace(text)
		if text == "" {
			return
		}
		if n := len(out); n > 0 && out[n-1].Role == role {
			out[n-1].Content += "\n\n" + text
			return
		}
		out = append(out, historyMessage{Role: role, Content: text})
	}
	for _, m := range history {
		switch m.Kind {
		case db.EvSystem:
			add("user", envelope(trustSystem, m.Content, "source", "system", "kind", "update", "at", stamp(m.CreatedAt)))
		case db.EvUser:
			answer := answerOf(m.Payload)
			trust, source := trustPrincipal, userSource(m)
			if m.Source == db.SourceSystem {
				// The coordinator answered its own card (auto-answer) or the
				// harness spoke: system, never the principal's words.
				trust, source = trustSystem, "system"
			}
			attrs := append([]string{"source", source, "msg", short(m.ID), "at", stamp(m.CreatedAt)}, answer.attrs()...)
			body := withAttachments(m.Content, libraryDir, ParseAttachments(m.Payload))
			if lead := answer.lead(); lead != "" {
				body = lead + "\n" + body
			}
			add("user", envelope(trust, body, attrs...))
		case db.EvAssistant:
			add("assistant", m.Content)
		case db.EvThreadStarted:
			var pl struct {
				ThreadIDs []string `json:"thread_ids"`
			}
			_ = json.Unmarshal([]byte(m.Payload), &pl)
			add("assistant", fmt.Sprintf("(I started %d thread(s): %s)", len(pl.ThreadIDs), shortIDs(pl.ThreadIDs)))
		case db.EvSuggestions:
			var pl suggestionsPayload
			_ = json.Unmarshal([]byte(m.Payload), &pl)
			var parts []string
			for i, s := range pl.Suggestions {
				state := "not started"
				if s.ThreadID != "" {
					state = "started as " + short(s.ThreadID)
				} else if s.Dismissed {
					state = "dismissed"
				} else if s.Superseded {
					state = "expired"
				}
				parts = append(parts, fmt.Sprintf("%d. %s (%s)", i+1, s.Title, state))
			}
			add("assistant", "(I proposed threads: "+strings.Join(parts, "; ")+")")
		case db.EvDecision:
			var d Decision
			_ = json.Unmarshal([]byte(m.Payload), &d)
			asked := "(I asked the user, card " + short(m.ID)
			if a := d.about(); a != "" {
				asked += " about " + a
			}
			add("assistant", asked+": "+d.Question+" "+d.describe()+")")
		case db.EvThreadUpdate:
			var pl struct {
				ThreadID string    `json:"thread_id"`
				Title    string    `json:"title"`
				Kind     string    `json:"kind"`
				Status   string    `json:"status"`
				Events   []prEvent `json:"events"`
				Cites    []Cite    `json:"cites"`
			}
			_ = json.Unmarshal([]byte(m.Payload), &pl)
			if pl.Kind == ReportGitHub {
				for _, e := range renderGitHub(pl.Events, stamp(m.CreatedAt)) {
					add("user", e)
				}
				break
			}
			if pl.Kind == ReportNotify {
				add("user", envelope(trustRelay, clip(m.Content, notifyMax), "source", "thread", "kind", "notify", "thread", pl.Title, "id", short(pl.ThreadID), "status", pl.Status, "at", stamp(m.CreatedAt)))
				break
			}
			rep := envelope(trustRelay, clip(m.Content, 2000), "source", "thread", "kind", "report", "thread", pl.Title, "id", short(pl.ThreadID), "outcome", pl.Kind, "status", pl.Status, "at", stamp(m.CreatedAt))
			if rep != "" && len(pl.Cites) > 0 {
				rep = strings.TrimSuffix(rep, "\n</event>") + renderCites(pl.Cites) + "\n</event>"
			}
			add("user", rep)
		}
	}
	for len(out) > 0 && out[0].Role != "user" {
		out = out[1:]
	}
	return out
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func shortIDs(ids []string) string {
	var s []string
	for _, id := range ids {
		s = append(s, short(id))
	}
	return strings.Join(s, ", ")
}

func clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}

// coordinatorContext is the part of the coordinator's instructions that
// changes: the date, the memory index and the threads. It goes in the input of
// a turn that needs it (coordinatorSessions.prompt); the rules are the
// session's system prompt (coordinatorSessionPrompt).
func coordinatorContext(l Layout, p *db.Project, threads []db.Thread, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Current date: %s\n", now.Format("2006-01-02 15:04 MST"))
	if mem := l.memoryIndexText(p.ID); mem != "" {
		fmt.Fprintf(&b, "\n<project_memory_index>\n%s\n</project_memory_index>\n", mem)
	}
	b.WriteString("\n<threads>\n")
	for _, t := range threads {
		if t.RunningTasks > 0 {
			b.WriteString("(background_tasks=N: N background commands or subagents are still running in that thread, which is why it reads as working; its report comes when they end, so do not ask it for one.)\n")
			break
		}
	}
	for _, t := range threads {
		if t.Queued && t.Status == db.ThreadWorking {
			b.WriteString("(status=queued: the thread has not started because the project's thread concurrency limit is reached; it starts on its own when a running thread finishes. It has not failed: do not restart it.)\n")
			break
		}
	}
	if len(threads) == 0 {
		b.WriteString("(none yet)\n")
	}
	for i, t := range threads {
		if i >= 30 {
			fmt.Fprintf(&b, "(%d older threads omitted; list_threads finds them)\n", len(threads)-i)
			break
		}
		fmt.Fprintf(&b, "- %s %q status=%s", threadName(&t), t.Title, coordinatorStatus(&t))
		b.WriteString(tasksNote(t.RunningTasks))
		if t.Branch != "" {
			fmt.Fprintf(&b, " branch=%s commits=%d", t.Branch, t.CommitsAhead)
		}
		b.WriteString(linksNote(t.Links))
		if t.WaitReason != "" {
			fmt.Fprintf(&b, " waiting_on_user=%q", clip(t.WaitReason, 200))
		}
		if t.LastReport != "" {
			fmt.Fprintf(&b, "\n  last report: %s", clip(strings.ReplaceAll(t.LastReport, "\n", " "), 300))
		}
		b.WriteString("\n")
	}
	b.WriteString("</threads>\n")
	return b.String()
}

// ProposalCard is the payload of a suggestions message: a card the user acts
// on. Suggestions are its proposals; Title and Intent say how the card reads
// (both optional, the frontend's words for the default card otherwise), and
// Actions is the service-supplied action set (nil keeps the default actions).
type ProposalCard struct {
	Suggestions []Suggestion `json:"suggestions"`
	Title       string       `json:"title,omitempty"`
	Intent      string       `json:"intent,omitempty"`
	Actions     []CardAction `json:"actions,omitempty"`
	// RequestedBy and RequestedBySeq name the thread whose notify asked for
	// these proposals (propose_threads' requested_by); empty for the
	// coordinator's own plan.
	RequestedBy    string `json:"requested_by,omitempty"`
	RequestedBySeq int    `json:"requested_by_seq,omitempty"`
	// AutoStart is set when the project's auto-start applied to the card:
	// what it started and why the rest wait.
	AutoStart *AutoStart `json:"auto_start,omitempty"`
}

// suggestionsPayload is the historical name of ProposalCard, kept for the
// code and tests that read the payload by it.
type suggestionsPayload = ProposalCard

// Suggestion is a proposed thread. ThreadID is set once started; Dismissed
// and Superseded record why a proposal is no longer part of the plan (a
// dismissed one is hidden and never started; a superseded one stays
// startable, shown as expired).
type Suggestion struct {
	Title  string `json:"title"`
	Task   string `json:"task"`
	Repo   string `json:"repo,omitempty"`
	Base   string `json:"base,omitempty"`
	Branch string `json:"branch,omitempty"`
	// Quote is the user's cited messages, as the system quoted them when the
	// coordinator proposed the thread; it follows the task in the thread's
	// first message.
	Quote    string `json:"quote,omitempty"`
	ThreadID string `json:"thread_id,omitempty"`
	// Seq is the started thread's number in the project, set with ThreadID when
	// StartSuggestions creates it, so a card can name it (#N) without a reload.
	Seq int `json:"seq,omitempty"`
	// Dismissed is the user declining this proposal.
	Dismissed bool `json:"dismissed,omitempty"`
	// Superseded is a new instruction making this proposal stale; it can
	// still be started or dismissed, but the card shows it as expired.
	Superseded bool `json:"superseded,omitempty"`
}

// threadName is how the coordinator's prompt and tool results name a thread:
// its number in the project and its id prefix ("#3 a1b2c3d4"); the prefix
// alone for one without a number.
func threadName(t *db.Thread) string {
	if t.Seq > 0 {
		return fmt.Sprintf("#%d %s", t.Seq, short(t.ID))
	}
	return short(t.ID)
}

// findThread finds a project's thread by its number ("#3", or "#3 a1b2c3d4"
// and "#3 Title" as the prompt and a copied reference write it) or by its id
// or an id prefix.
func (c *Coordinator) findThread(projectID, ref string) (*db.Thread, error) {
	threads, err := c.store.ListThreads(projectID)
	if err != nil {
		return nil, err
	}
	return pickThread(threads, ref)
}

// minThreadIDPrefix is the shortest id prefix findThread takes. A shorter one
// is shared by many threads, and one or two digits are a thread number the
// model forgot the "#" on.
const minThreadIDPrefix = 4

// pickThread reads ref the way findThread documents. Only its first field
// counts. A number, with or without "#", is the thread with that number: "6"
// is #6, never a thread whose id starts with 6. Digits that are no thread's
// number but are long enough to be an id prefix ("12345678", the short id
// threadName writes) fall through to the id. An id prefix must name exactly
// one thread; several are listed back rather than one picked.
func pickThread(threads []db.Thread, ref string) (*db.Thread, error) {
	f := strings.Fields(ref)
	if len(f) == 0 {
		return nil, errors.New("thread_id is required: name the thread by its number (#3) or id")
	}
	head := f[0]
	if num, hashed := strings.CutPrefix(head, "#"); hashed || isDigits(head) {
		n, err := strconv.Atoi(num)
		if err != nil || n <= 0 || !isDigits(num) {
			return nil, fmt.Errorf("no thread %q in this project: name it by its number (#3) or id", ref)
		}
		for i := range threads {
			if threads[i].Seq == n {
				return &threads[i], nil
			}
		}
		if hashed || len(head) < minThreadIDPrefix {
			return nil, fmt.Errorf("no thread #%d in this project", n)
		}
	}
	var found []*db.Thread
	for i := range threads {
		if threads[i].ID == head {
			return &threads[i], nil
		}
		if strings.HasPrefix(threads[i].ID, head) {
			found = append(found, &threads[i])
		}
	}
	switch {
	case len(found) == 0:
		return nil, fmt.Errorf("no thread %q in this project", ref)
	case len(head) < minThreadIDPrefix:
		return nil, fmt.Errorf("thread id prefix %q is too short: name the thread by its number (#3) or at least %d characters of its id", head, minThreadIDPrefix)
	case len(found) > 1:
		names := make([]string, len(found))
		for i, t := range found {
			names[i] = fmt.Sprintf("%s %q", threadName(t), t.Title)
		}
		return nil, fmt.Errorf("thread id prefix %q matches %d threads: %s; name one by its number", head, len(found), strings.Join(names, ", "))
	}
	return found[0], nil
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

// StartSuggestions starts proposed threads from a suggestions event of a main
// thread. indexes selects which; empty starts every one not started yet.
func (c *Coordinator) StartSuggestions(ctx context.Context, mainThreadID, eventID string, indexes []int, src Source) (*db.ThreadEvent, error) {
	return c.startSuggestions(ctx, mainThreadID, eventID, indexes, src, "suggestion", nil)
}

// startSuggestions is StartSuggestions with the origin the threads get, and
// note, which may change the payload before it is saved.
func (c *Coordinator) startSuggestions(ctx context.Context, mainThreadID, eventID string, indexes []int, src Source, origin string, note func(*ProposalCard)) (*db.ThreadEvent, error) {
	c.cards.Lock()
	defer c.cards.Unlock()
	main, err := c.store.GetThread(mainThreadID)
	if err != nil {
		return nil, err
	}
	p, err := c.store.GetProject(main.ProjectID)
	if err != nil {
		return nil, err
	}
	projectID := p.ID
	m, err := c.store.GetThreadEvent(eventID)
	if err != nil {
		return nil, err
	}
	if m.ThreadID != main.ID || m.Kind != db.EvSuggestions {
		return nil, db.ErrNotFound
	}
	var pl suggestionsPayload
	if err := json.Unmarshal([]byte(m.Payload), &pl); err != nil {
		return nil, err
	}
	want := map[int]bool{}
	for _, i := range indexes {
		want[i] = true
	}
	var startErr error
	for i := range pl.Suggestions {
		s := &pl.Suggestions[i]
		if s.ThreadID != "" || s.Dismissed || (len(want) > 0 && !want[i]) {
			continue
		}
		t, err := c.threads.Start(ctx, p, StartSpec{Title: s.Title, Task: s.Task + s.Quote, Repo: s.Repo, Base: s.Base, Branch: s.Branch, Origin: origin})
		if err != nil {
			startErr = err
			break
		}
		s.ThreadID = t.ID
		s.Seq = t.Seq
	}
	if note != nil {
		note(&pl)
	}
	// Record what started even when a later one failed, or the next click
	// starts it again.
	m.Payload = jsonString(pl)
	if err := c.store.UpdateThreadEvent(m); err != nil {
		return nil, err
	}
	c.publishEvent(projectID, m)
	if c.OnCardSettled != nil {
		c.OnCardSettled(*m, src)
	}
	if startErr != nil {
		return nil, startErr
	}
	return m, nil
}

// statusQueued is how the coordinator reads a working thread whose turn has not
// started: it waits for the project's thread concurrency limit.
const statusQueued = "queued"

// coordinatorStatus is t's status as the coordinator reads it: a thread
// waiting for a running slot is queued, with its place in line (t annotated).
func coordinatorStatus(t *db.Thread) string {
	if t.Status != db.ThreadWorking || !t.Queued {
		return t.Status
	}
	if q := t.Queue; q != nil {
		return fmt.Sprintf("%s(position %d of %d in line, %d/%d threads running; starts on its own)", statusQueued, q.Position, q.Waiting, q.Running, q.Limit)
	}
	return statusQueued
}
