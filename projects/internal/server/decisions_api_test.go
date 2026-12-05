package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// The pending decisions of a main thread are readable without its transcript:
// a status bar can list cards that scrolled out of the loaded window.
func TestPendingDecisionsReadWithoutTheTranscript(t *testing.T) {
	store, c := newServer(t, quietAgents())
	p := &db.Project{Name: "Cards"}
	require.NoError(t, store.CreateProjectWithMain(p, &db.Thread{}, ""))
	open := db.ThreadEvent{ThreadID: p.MainThreadID, Kind: db.EvDecision, Content: "Merge?",
		Payload: `{"question":"Merge?","options":[{"label":"Merge"}],"recommended":0}`}
	answered := db.ThreadEvent{ThreadID: p.MainThreadID, Kind: db.EvDecision, Content: "Ship?",
		Payload: `{"question":"Ship?","options":[{"label":"Ship"}],"recommended":0,"chosen":0}`}
	require.NoError(t, store.AddThreadEvent(&open))
	require.NoError(t, store.AddThreadEvent(&answered))

	var pending, all struct {
		Decisions []db.ThreadEvent `json:"decisions"`
	}
	require.Equal(t, 200, c.do("GET", "/threads/"+p.MainThreadID+"/decisions?pending=true", nil, &pending))
	require.Len(t, pending.Decisions, 1)
	assert.Equal(t, open.ID, pending.Decisions[0].ID, "only the card still waiting")

	require.Equal(t, 200, c.do("GET", "/threads/"+p.MainThreadID+"/decisions", nil, &all))
	assert.Len(t, all.Decisions, 2, "without pending, every card is read")

	// A thread with no cards answers with an empty list, not null.
	th := &db.Thread{ProjectID: p.ID, Agent: db.AgentClaudeCode, Status: db.ThreadIdle}
	require.NoError(t, store.CreateThread(th))
	var none struct {
		Decisions []db.ThreadEvent `json:"decisions"`
	}
	require.Equal(t, 200, c.do("GET", "/threads/"+th.ID+"/decisions?pending=1", nil, &none))
	assert.Empty(t, none.Decisions)
}
