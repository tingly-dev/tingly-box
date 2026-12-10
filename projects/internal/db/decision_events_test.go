package db

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Re-arming auto answers reads decision rows only, not the whole transcript.
func TestListDecisionEventsReadsOnlyDecisions(t *testing.T) {
	s, id := clipStore(t)
	addEvents(t, s, id,
		ThreadEvent{Kind: EvUser, Content: "go"},
		ThreadEvent{Kind: EvDecision, Content: "first", Payload: `{"question":"Merge?"}`},
		ThreadEvent{Kind: EvAssistant, Content: "working", Payload: `{"huge":"transcript"}`},
		ThreadEvent{Kind: EvDecision, Content: "second", Payload: `{"question":"Ship?"}`},
		ThreadEvent{Kind: EvSystem, Content: "note"},
	)
	events, err := s.ListDecisionEvents(id)
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.Equal(t, "first", events[0].Content, "chronological order, newest last")
	assert.Equal(t, "second", events[1].Content)
	for _, e := range events {
		assert.Equal(t, EvDecision, e.Kind)
	}
}

// The project list says, per project, how many of its conversation's decision
// cards still wait on the user and what the newest of them asks; answered
// (by an option or in the user's words) and closed cards do not count.
func TestOpenDecisionsCountsWaitingCardsPerProject(t *testing.T) {
	s := newStore(t)
	a, aMain := newProject(t, s, "A")
	b, bMain := newProject(t, s, "B")
	c, _ := newProject(t, s, "C")
	addEvents(t, s, aMain.ID,
		ThreadEvent{Kind: EvDecision, Payload: `{"question":"Merge #12?"}`},
		ThreadEvent{Kind: EvDecision, Payload: `{"question":"Picked","chosen":0}`},
		ThreadEvent{Kind: EvDecision, Payload: `{"question":"Own words","custom":"later"}`},
		ThreadEvent{Kind: EvDecision, Payload: `{"question":"Gone","closed":"superseded"}`},
		ThreadEvent{Kind: EvAssistant, Payload: `{"question":"not a card"}`},
		ThreadEvent{Kind: EvDecision, Payload: `{"question":"Ship 2.4?"}`},
	)
	addEvents(t, s, bMain.ID, ThreadEvent{Kind: EvDecision, Payload: `{"question":"Done","chosen":1}`})

	open, err := s.OpenDecisions()
	require.NoError(t, err)
	assert.Equal(t, 2, open[a.ID].Open)
	assert.Equal(t, "Ship 2.4?", open[a.ID].Question, "the newest waiting card")
	require.NotNil(t, open[a.ID].At)
	assert.Zero(t, open[b.ID].Open)
	assert.Zero(t, open[c.ID].Open)
}
