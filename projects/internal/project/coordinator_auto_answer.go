package project

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// Coordinator auto-answer: the coordinator's decision card answered with its
// recommended option when the user does not, once the project's
// coordinator_auto_answer setting says to. It is the same policy a thread's
// questions follow (parseAutoAnswer, AutoAnswerOff/Delay/Now,
// MaxAutoAnswerMinutes) but off by default: unlike a worker thread, the
// coordinator never answers for the user until they turn it on.
//
// A card is a question, not a tool approval. Turning a card into an answer
// never grants a tool: the coordinator's prompter still allows only the
// Projects tools and denies everything else, and an answer is recorded as the
// system's (source=system, auto=true), so it cannot be cited later as the
// user's own approval. Anything irreversible still passes the thread's own
// approval card.

// autoAnswerDeadline is when a decision card asked at asked is answered with
// its recommendation under the project's setting; ok is false when the
// setting is off, empty or not one parseAutoAnswer accepts (fail closed).
func autoAnswerDeadline(p *db.Project, asked time.Time) (mode string, at time.Time, ok bool) {
	mode, after, valid := parseAutoAnswer(p.CoordinatorAutoAnswer)
	if !valid {
		return "", time.Time{}, false
	}
	switch mode {
	case AutoAnswerNow:
		return mode, time.Now(), true
	case AutoAnswerDelay:
		return mode, asked.Add(after), true
	default:
		// Empty is the default, and off: wait for the user.
		return "", time.Time{}, false
	}
}

// scheduleAutoAnswer (re)arms the timer for one decision card. It cancels any
// timer already set for the card first, so a setting change re-times instead
// of stacking.
func (c *Coordinator) scheduleAutoAnswer(projectID, eventID string, asked time.Time) {
	c.autoMu.Lock()
	if old := c.autoTimers[eventID]; old != nil {
		old.Stop()
		delete(c.autoTimers, eventID)
	}
	c.autoMu.Unlock()
	p, err := c.store.GetProject(projectID)
	if err != nil || p.Paused || p.ArchivedAt != nil {
		return
	}
	_, at, ok := autoAnswerDeadline(p, asked)
	if !ok {
		return
	}
	delay := time.Until(at)
	if delay < 0 {
		delay = 0
	}
	timer := time.AfterFunc(delay, func() { c.fireAutoAnswer(projectID, eventID) })
	c.autoMu.Lock()
	c.autoTimers[eventID] = timer
	c.autoProjects[eventID] = projectID
	c.autoMu.Unlock()
}

// cancelAutoAnswer stops the timer for a card, if one is set.
func (c *Coordinator) cancelAutoAnswer(eventID string) {
	c.autoMu.Lock()
	defer c.autoMu.Unlock()
	if t := c.autoTimers[eventID]; t != nil {
		t.Stop()
		delete(c.autoTimers, eventID)
	}
	delete(c.autoProjects, eventID)
}

// cancelProjectAutoAnswers stops the timers of one project, leaving the other
// projects' pending cards alone.
func (c *Coordinator) cancelProjectAutoAnswers(projectID string) {
	c.autoMu.Lock()
	defer c.autoMu.Unlock()
	for id, t := range c.autoTimers {
		if c.autoProjects[id] != projectID {
			continue
		}
		t.Stop()
		delete(c.autoTimers, id)
		delete(c.autoProjects, id)
	}
}

// cancelAllAutoAnswers stops every timer, for shutdown.
func (c *Coordinator) cancelAllAutoAnswers() {
	c.autoMu.Lock()
	defer c.autoMu.Unlock()
	for id, t := range c.autoTimers {
		t.Stop()
		delete(c.autoTimers, id)
	}
	for id := range c.autoProjects {
		delete(c.autoProjects, id)
	}
}

// fireAutoAnswer applies the recommended option of a card when its timer
// fires. It reads everything again at fire time: the setting may have been
// turned off, the user may have answered or replied, or the project may have
// been paused or archived. Any of those leaves the card as it is (fail closed).
func (c *Coordinator) fireAutoAnswer(projectID, eventID string) {
	c.autoMu.Lock()
	delete(c.autoTimers, eventID)
	delete(c.autoProjects, eventID)
	c.autoMu.Unlock()
	p, err := c.store.GetProject(projectID)
	if err != nil || p.Paused || p.ArchivedAt != nil {
		return
	}
	if _, _, ok := autoAnswerDeadline(p, time.Now()); !ok {
		return
	}
	m, err := c.store.GetThreadEvent(eventID)
	if err != nil || m.ThreadID != p.MainThreadID || m.Kind != db.EvDecision {
		return
	}
	var d Decision
	if err := json.Unmarshal([]byte(m.Payload), &d); err != nil || d.answered() {
		return
	}
	if d.Recommended < 0 || d.Recommended >= len(d.Options) {
		// No recommendation to apply: leave it for the user.
		return
	}
	if _, err := c.answerDecisionAuto(context.Background(), p.MainThreadID, eventID, d.Recommended); err != nil && !errors.Is(err, ErrDecided) {
		logrus.WithError(err).Warn("coordinator auto-answer")
	}
}

// RetimeAutoAnswers re-arms every pending decision card of a project under its
// current setting: after the setting changed, after a pause, archive or
// unarchive, and once at start. A card that is already answered or whose
// project is not active has its timer stopped. Only decision rows are read;
// saving an unrelated setting must not page in the whole transcript.
func (c *Coordinator) RetimeAutoAnswers(projectID string) {
	p, err := c.store.GetProject(projectID)
	if err != nil || p.MainThreadID == "" {
		return
	}
	events, err := c.store.ListDecisionEvents(p.MainThreadID)
	if err != nil {
		return
	}
	active := !p.Paused && p.ArchivedAt == nil
	for i := range events {
		e := &events[i]
		if e.Kind != db.EvDecision {
			continue
		}
		var d Decision
		if json.Unmarshal([]byte(e.Payload), &d) != nil {
			continue
		}
		if d.answered() || !active {
			c.cancelAutoAnswer(e.ID)
			continue
		}
		c.scheduleAutoAnswer(p.ID, e.ID, e.CreatedAt)
	}
}

// ReconcileAutoAnswers re-arms the pending cards of every active project; the
// timers live in memory, so a restart starts them again from each card's age.
func (c *Coordinator) ReconcileAutoAnswers() {
	projects, err := c.store.ListProjects("", false)
	if err != nil {
		logrus.WithError(err).Warn("list projects for coordinator auto-answer")
		return
	}
	for i := range projects {
		c.RetimeAutoAnswers(projects[i].ID)
	}
}
