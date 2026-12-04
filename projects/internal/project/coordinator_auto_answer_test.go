package project

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

const autoAnswerOptions = `"options":[{"label":"Merge base and push"},{"label":"I'll handle it"},{"label":"Drop the PR"}],"recommended":0`

func setCoordinatorAutoAnswer(t *testing.T, c *Coordinator, p *db.Project, setting string) {
	t.Helper()
	p.CoordinatorAutoAnswer = setting
	require.NoError(t, c.store.SaveProject(p))
}

func decisionNow(t *testing.T, c *Coordinator, eventID string) Decision {
	t.Helper()
	m, err := c.store.GetThreadEvent(eventID)
	require.NoError(t, err)
	var d Decision
	require.NoError(t, json.Unmarshal([]byte(m.Payload), &d))
	return d
}

func lastAnswerEvent(t *testing.T, c *Coordinator, p *db.Project) *db.ThreadEvent {
	t.Helper()
	events, err := c.store.ListThreadEvents(p.MainThreadID)
	require.NoError(t, err)
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Kind == db.EvUser && answerOf(events[i].Payload) != nil {
			return &events[i]
		}
	}
	return nil
}

// Off is the default and the default the user keeps until they turn it on: an
// unanswered decision card just waits.
func TestCoordinatorAutoAnswerOffByDefault(t *testing.T) {
	c, p := citeFixture(t)
	card := askAbout(t, c, p, `{"question":"Merge?",`+autoAnswerOptions+`}`)

	time.Sleep(50 * time.Millisecond)
	assert.False(t, decisionNow(t, c, card.ID).answered(), "an off project never answers for the user")
	c.autoMu.Lock()
	timers := len(c.autoTimers)
	c.autoMu.Unlock()
	assert.Zero(t, timers, "no timer is armed when the setting is off")
}

// now applies the recommended option at once, through the same path a click
// takes, and the answer is the system's, not the user's words.
func TestCoordinatorAutoAnswerNowAppliesRecommended(t *testing.T) {
	c, p := citeFixture(t)
	setCoordinatorAutoAnswer(t, c, p, AutoAnswerNow)
	card := askAbout(t, c, p, `{"question":"Merge?",`+autoAnswerOptions+`}`)

	require.Eventually(t, func() bool { return decisionNow(t, c, card.ID).answered() }, 2*time.Second, 5*time.Millisecond)
	d := decisionNow(t, c, card.ID)
	require.NotNil(t, d.Chosen)
	assert.Equal(t, 0, *d.Chosen, "the recommended option is applied")
	assert.True(t, d.Auto, "the card records that it answered itself")

	ans := lastAnswerEvent(t, c, p)
	require.NotNil(t, ans)
	assert.Equal(t, "Merge base and push", ans.Content)
	assert.Equal(t, db.SourceSystem, ans.Source, "the answer comes from the system, not the user")

	a := answerOf(ans.Payload)
	require.NotNil(t, a)
	assert.True(t, a.Auto)
	assert.Equal(t, 1, a.Option)
	assert.Equal(t, card.ID, a.Card)
	assert.Equal(t, "Merge?", a.Question)

	// The coordinator reads it as system, with the card and the auto marker.
	out := renderHistory([]db.ThreadEvent{*ans}, "")
	require.Len(t, out, 1)
	head := strings.SplitN(out[0].Content, "\n", 2)[0]
	assert.Contains(t, head, `trust="system"`)
	assert.Contains(t, head, `source="system"`)
	assert.Contains(t, head, `kind="answer"`)
	assert.Contains(t, head, `auto="true"`)
	assert.Contains(t, head, `card="`+short(card.ID)+`"`)
	assert.Contains(t, head, `question="Merge?"`)
	assert.Contains(t, out[0].Content, "auto-answer", "the lead line says it was the system")

	// It is not the user's message: a thread cannot be told the user approved
	// by citing it.
	_, err := c.quoteUser(p, []string{ans.ID[:8]})
	assert.Error(t, err, "an auto answer is never quoted as the user's")
}

// delay waits the configured time, then answers; an unanswered question does
// not disappear before its timer.
func TestCoordinatorAutoAnswerDelayWaits(t *testing.T) {
	old := AutoAnswerAfter
	AutoAnswerAfter = 40 * time.Millisecond
	t.Cleanup(func() { AutoAnswerAfter = old })

	c, p := citeFixture(t)
	setCoordinatorAutoAnswer(t, c, p, AutoAnswerDelay)
	card := askAbout(t, c, p, `{"question":"Merge?",`+autoAnswerOptions+`}`)
	assert.False(t, decisionNow(t, c, card.ID).answered(), "the card waits before its delay")

	require.Eventually(t, func() bool { return decisionNow(t, c, card.ID).answered() }, 2*time.Second, 5*time.Millisecond)
	d := decisionNow(t, c, card.ID)
	require.NotNil(t, d.Chosen)
	assert.Equal(t, 0, *d.Chosen)
	assert.True(t, d.Auto)
}

// The user answering first wins: an auto-answer arriving after the click (or a
// fired timer) does not overwrite their pick.
func TestCoordinatorAutoAnswerUserPickWins(t *testing.T) {
	old := AutoAnswerAfter
	AutoAnswerAfter = time.Hour
	t.Cleanup(func() { AutoAnswerAfter = old })

	c, p := citeFixture(t)
	setCoordinatorAutoAnswer(t, c, p, AutoAnswerDelay)
	card := askAbout(t, c, p, `{"question":"Merge?",`+autoAnswerOptions+`}`)

	_, err := c.Choose(t.Context(), p.MainThreadID, card.ID, 1, Source{})
	require.NoError(t, err)
	// A timer firing after the pick leaves it alone.
	c.fireAutoAnswer(p.ID, card.ID)

	d := decisionNow(t, c, card.ID)
	require.NotNil(t, d.Chosen)
	assert.Equal(t, 1, *d.Chosen, "the user's pick stands")
	assert.False(t, d.Auto)

	ans := lastAnswerEvent(t, c, p)
	require.NotNil(t, ans)
	assert.Empty(t, ans.Source, "the answer is the user's, not the system's")
	assert.Equal(t, "I'll handle it", ans.Content)
	assert.False(t, answerOf(ans.Payload).Auto)
}

// Turning the setting off cancels a pending wait, including a timer that was
// already armed; a fired timer then does nothing.
func TestCoordinatorAutoAnswerTurnedOffBeforeDeadline(t *testing.T) {
	old := AutoAnswerAfter
	AutoAnswerAfter = time.Hour
	t.Cleanup(func() { AutoAnswerAfter = old })

	c, p := citeFixture(t)
	setCoordinatorAutoAnswer(t, c, p, AutoAnswerDelay)
	card := askAbout(t, c, p, `{"question":"Merge?",`+autoAnswerOptions+`}`)
	c.autoMu.Lock()
	require.NotNil(t, c.autoTimers[card.ID])
	c.autoMu.Unlock()

	setCoordinatorAutoAnswer(t, c, p, AutoAnswerOff)
	c.RetimeAutoAnswers(p.ID)
	c.fireAutoAnswer(p.ID, card.ID)

	assert.False(t, decisionNow(t, c, card.ID).answered(), "off cancels the wait")
	c.autoMu.Lock()
	assert.Nil(t, c.autoTimers[card.ID])
	c.autoMu.Unlock()
}

// A card with no recommendation, and a setting that does not parse, both fail
// closed: the card waits for the user.
func TestCoordinatorAutoAnswerFailsClosed(t *testing.T) {
	c, p := citeFixture(t)

	// A decision row with no options (validate never makes one, but a stored
	// row could): nothing to apply, so nothing is answered.
	e := c.addEvent(p.ID, &db.ThreadEvent{Kind: db.EvDecision, Content: "broken", Payload: `{"question":"x","options":[]}`})
	c.scheduleAutoAnswer(p.ID, e.ID, e.CreatedAt)
	c.fireAutoAnswer(p.ID, e.ID)
	assert.Nil(t, lastAnswerEvent(t, c, p))

	// An unknown setting is as good as off.
	setCoordinatorAutoAnswer(t, c, p, "sometimes")
	card := askAbout(t, c, p, `{"question":"Merge?",`+autoAnswerOptions+`}`)
	c.fireAutoAnswer(p.ID, card.ID)
	assert.False(t, decisionNow(t, c, card.ID).answered())
}

// The coordinator setting and a worker thread's setting are independent: the
// project's auto-answer never changes what a thread does, and a thread's never
// changes the coordinator.
func TestCoordinatorAutoAnswerDoesNotCrossThreads(t *testing.T) {
	c, p := citeFixture(t)
	setCoordinatorAutoAnswer(t, c, p, AutoAnswerNow)

	th := &db.Thread{ProjectID: p.ID, Title: "worker", Status: db.ThreadIdle}
	t.Run("thread keeps its own default", func(t *testing.T) {
		mode, _ := autoAnswerMode(th, false)
		assert.Equal(t, AutoAnswerDelay, mode, "a project thread still defaults to delay, not the coordinator's now")
	})
	t.Run("thread off does not turn the coordinator off", func(t *testing.T) {
		th.AutoAnswer = AutoAnswerOff
		card := askAbout(t, c, p, `{"question":"Merge?",`+autoAnswerOptions+`}`)
		require.Eventually(t, func() bool { return decisionNow(t, c, card.ID).answered() }, 2*time.Second, 5*time.Millisecond)
	})
}

// autoAnswerDeadline reuses the thread policy: empty and off wait, now fires
// at once, delay and delay:<minutes> wait their time, anything else refuses.
func TestCoordinatorAutoAnswerDeadlineFollowsThreadPolicy(t *testing.T) {
	asked := time.Unix(1_700_000_000, 0)
	for _, tc := range []struct {
		setting string
		ok      bool
		at      time.Time
	}{
		{"", false, time.Time{}},
		{AutoAnswerOff, false, time.Time{}},
		{"sometimes", false, time.Time{}},
		{AutoAnswerDelay, true, asked.Add(AutoAnswerAfter)},
		{"delay:17", true, asked.Add(17 * time.Minute)},
	} {
		_, at, ok := autoAnswerDeadline(&db.Project{CoordinatorAutoAnswer: tc.setting}, asked)
		assert.Equal(t, tc.ok, ok, tc.setting)
		if tc.ok && !tc.at.IsZero() {
			assert.WithinDuration(t, tc.at, at, time.Second, tc.setting)
		}
	}
	_, at, ok := autoAnswerDeadline(&db.Project{CoordinatorAutoAnswer: AutoAnswerNow}, asked)
	require.True(t, ok)
	assert.WithinDuration(t, time.Now(), at, time.Second)
}
