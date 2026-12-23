package project

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// Turning auto-answer on applies to what is asked from then on: the cards and
// questions already waiting stay for the user, after a restart too.

// turnOnCoordinatorAutoAnswer saves the setting the way the settings PATCH
// does, and re-times the waiting cards as SaveProject does.
func turnOnCoordinatorAutoAnswer(t *testing.T, c *Coordinator, p *db.Project, setting string) {
	t.Helper()
	cur, err := c.store.GetProject(p.ID)
	require.NoError(t, err)
	SetCoordinatorAutoAnswer(cur, setting, time.Now())
	require.NoError(t, c.store.SaveProject(cur))
	*p = *cur
	c.RetimeAutoAnswers(p.ID)
}

func autoTimerCount(c *Coordinator) int {
	c.autoMu.Lock()
	defer c.autoMu.Unlock()
	return len(c.autoTimers)
}

// The bug: cards asked while auto-answer was off were answered the moment it
// was turned on.
func TestCoordinatorAutoAnswerLeavesTheBacklog(t *testing.T) {
	c, p := citeFixture(t)
	first := askAbout(t, c, p, `{"question":"Merge?",`+autoAnswerOptions+`}`)
	second := askAbout(t, c, p, `{"question":"Ship?",`+autoAnswerOptions+`}`)

	turnOnCoordinatorAutoAnswer(t, c, p, AutoAnswerNow)
	require.NotNil(t, p.CoordinatorAutoAnswerSince, "turning it on stamps the time")
	time.Sleep(100 * time.Millisecond)
	assert.False(t, decisionNow(t, c, first.ID).answered(), "a card from before stays for the user")
	assert.False(t, decisionNow(t, c, second.ID).answered(), "a card from before stays for the user")
	assert.Zero(t, autoTimerCount(c), "no timer is armed for the backlog")

	// A card asked after it was turned on is answered.
	next := askAbout(t, c, p, `{"question":"Tag?",`+autoAnswerOptions+`}`)
	require.Eventually(t, func() bool { return decisionNow(t, c, next.ID).answered() }, 2*time.Second, 5*time.Millisecond)
	assert.True(t, decisionNow(t, c, next.ID).Auto)
	assert.False(t, decisionNow(t, c, first.ID).answered(), "answering a new card leaves the old ones alone")
}

// Off, then on again: only cards asked after the latest turn-on are answered,
// not those from the earlier on period nor those from while it was off.
func TestCoordinatorAutoAnswerCountsFromTheLatestTurnOn(t *testing.T) {
	old := AutoAnswerAfter
	AutoAnswerAfter = time.Hour
	t.Cleanup(func() { AutoAnswerAfter = old })

	c, p := citeFixture(t)
	turnOnCoordinatorAutoAnswer(t, c, p, AutoAnswerDelay)
	firstOn := *p.CoordinatorAutoAnswerSince
	duringOn := askAbout(t, c, p, `{"question":"Merge?",`+autoAnswerOptions+`}`)
	require.Equal(t, 1, autoTimerCount(c), "a card asked while on is timed")

	turnOnCoordinatorAutoAnswer(t, c, p, AutoAnswerOff)
	assert.Zero(t, autoTimerCount(c))
	duringOff := askAbout(t, c, p, `{"question":"Ship?",`+autoAnswerOptions+`}`)

	time.Sleep(5 * time.Millisecond)
	turnOnCoordinatorAutoAnswer(t, c, p, AutoAnswerNow)
	require.True(t, p.CoordinatorAutoAnswerSince.After(firstOn), "turning it on again moves the stamp")
	time.Sleep(100 * time.Millisecond)
	assert.False(t, decisionNow(t, c, duringOn.ID).answered(), "a card from the earlier on period waits")
	assert.False(t, decisionNow(t, c, duringOff.ID).answered(), "a card from while it was off waits")

	after := askAbout(t, c, p, `{"question":"Tag?",`+autoAnswerOptions+`}`)
	require.Eventually(t, func() bool { return decisionNow(t, c, after.ID).answered() }, 2*time.Second, 5*time.Millisecond)
}

// Changing the delay while on is not a new turn-on: the stamp stays, and a
// card it already covered is re-timed under the new value.
func TestCoordinatorAutoAnswerDelayChangeKeepsCoveredCards(t *testing.T) {
	old := AutoAnswerAfter
	AutoAnswerAfter = time.Hour
	t.Cleanup(func() { AutoAnswerAfter = old })

	c, p := citeFixture(t)
	turnOnCoordinatorAutoAnswer(t, c, p, AutoAnswerDelay)
	since := *p.CoordinatorAutoAnswerSince
	card := askAbout(t, c, p, `{"question":"Merge?",`+autoAnswerOptions+`}`)

	turnOnCoordinatorAutoAnswer(t, c, p, AutoAnswerNow)
	assert.True(t, p.CoordinatorAutoAnswerSince.Equal(since), "delay to now is not a new turn-on")
	require.Eventually(t, func() bool { return decisionNow(t, c, card.ID).answered() }, 2*time.Second, 5*time.Millisecond)
}

// A restart re-arms the waiting cards from the database: the backlog from
// before the turn-on stays unanswered, a card asked after it is answered.
func TestCoordinatorAutoAnswerBacklogSurvivesRestart(t *testing.T) {
	old := AutoAnswerAfter
	AutoAnswerAfter = time.Hour
	t.Cleanup(func() { AutoAnswerAfter = old })

	f := newFixture(t, nil)
	c := NewCoordinator(f.store, f.threads.layout, f.threads.hub, f.threads)
	t.Cleanup(func() { settleCoordinator(c) })
	p := f.project
	backlog := askAbout(t, c, p, `{"question":"Merge?",`+autoAnswerOptions+`}`)
	turnOnCoordinatorAutoAnswer(t, c, p, AutoAnswerDelay)
	covered := askAbout(t, c, p, `{"question":"Ship?",`+autoAnswerOptions+`}`)

	// The process stops before the hour is up; the next one waits less.
	c.cancelAllAutoAnswers()
	AutoAnswerAfter = 20 * time.Millisecond
	restarted := NewCoordinator(f.store, f.threads.layout, f.threads.hub, f.threads)
	restarted.ReconcileAutoAnswers()
	t.Cleanup(restarted.cancelAllAutoAnswers)

	require.Eventually(t, func() bool { return decisionNow(t, restarted, covered.ID).answered() }, 2*time.Second, 5*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	assert.False(t, decisionNow(t, restarted, backlog.ID).answered(), "the backlog stays for the user after a restart")
}

func TestSetCoordinatorAutoAnswerStampsOnlyTurningOn(t *testing.T) {
	t0 := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	p := &db.Project{}
	SetCoordinatorAutoAnswer(p, AutoAnswerOff, t0)
	assert.Nil(t, p.CoordinatorAutoAnswerSince, "off is not turning it on")
	SetCoordinatorAutoAnswer(p, "delay:10", t0)
	require.NotNil(t, p.CoordinatorAutoAnswerSince)
	assert.Equal(t, t0, *p.CoordinatorAutoAnswerSince)
	SetCoordinatorAutoAnswer(p, AutoAnswerNow, t0.Add(time.Minute))
	assert.Equal(t, t0, *p.CoordinatorAutoAnswerSince, "on to on keeps the stamp")
	SetCoordinatorAutoAnswer(p, "", t0.Add(2*time.Minute))
	SetCoordinatorAutoAnswer(p, AutoAnswerDelay, t0.Add(3*time.Minute))
	assert.Equal(t, t0.Add(3*time.Minute), *p.CoordinatorAutoAnswerSince, "on again stamps the latest time")

	// The deadline itself: before the stamp never, at or after it as usual.
	_, _, ok := autoAnswerDeadline(p, t0.Add(3*time.Minute-time.Nanosecond))
	assert.False(t, ok)
	_, at, ok := autoAnswerDeadline(p, t0.Add(3*time.Minute))
	assert.True(t, ok)
	assert.Equal(t, t0.Add(3*time.Minute+AutoAnswerAfter), at)
}

// A thread's question waiting while its auto-answer is off stays for the
// user when it is turned on; the next question is answered by itself.
func TestThreadAutoAnswerTurnedOnLeavesTheWaitingQuestion(t *testing.T) {
	second := make(chan struct{})
	answered := make(chan bool, 2)
	ask := func(turn *enginetest.Turn, id string) error {
		resp, err := turn.AskQuestions(id, map[string]any{"questions": []any{
			map[string]any{"question": "Which " + id + "?", "options": []any{map[string]any{"label": "A (Recommended)"}, map[string]any{"label": "B"}}},
		}})
		if err != nil {
			return err
		}
		answered <- resp.Approved
		return nil
	}
	f := newFixture(t, func(turn *enginetest.Turn) error {
		if err := ask(turn, "q-1"); err != nil {
			return err
		}
		<-second
		return ask(turn, "q-2")
	})
	// A folder session's questions wait by default (off).
	s, err := f.startFolder(f.repo, FolderThreadSpec{Task: "pick"})
	require.NoError(t, err)
	waitStatus(t, f.store, s.ID, db.ThreadWaiting)

	out, err := f.threads.SetAutoAnswer(s.ID, AutoAnswerNow)
	require.NoError(t, err)
	require.NotNil(t, out.AutoAnswerSince, "turning it on from off stamps the time")
	select {
	case <-answered:
		t.Fatal("the question asked before auto-answer was on was answered")
	case <-time.After(200 * time.Millisecond):
	}
	for _, e := range eventsOfKind(t, f.store, s.ID, db.EvAsk) {
		assert.NotContains(t, e.Payload, `"auto_at"`, "the waiting question shows no deadline")
	}

	// The user answers it; the next question is answered by itself.
	require.NoError(t, f.threads.Respond(s.ID, "q-1", Answer{Allow: true, Answers: map[string]string{"Which q-1?": "B"}}))
	require.True(t, <-answered)
	close(second)
	select {
	case ok := <-answered:
		assert.True(t, ok)
	case <-time.After(5 * time.Second):
		t.Fatal("a question asked after auto-answer was on was not answered")
	}
}

func eventsOfKind(t *testing.T, s *db.Store, threadID string, kind string) []db.ThreadEvent {
	t.Helper()
	events, err := s.ListThreadEvents(threadID)
	require.NoError(t, err)
	var out []db.ThreadEvent
	for _, e := range events {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}
