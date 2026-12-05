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
