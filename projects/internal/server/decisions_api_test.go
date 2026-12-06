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

// The list leads with the newest card, and the user can close cards without
// answering them: a closed card is no longer pending but stays in the list.
func TestDecisionsNewestFirstAndDismiss(t *testing.T) {
	store, c := newServer(t, quietAgents())
	p := &db.Project{Name: "Cards"}
	require.NoError(t, store.CreateProjectWithMain(p, &db.Thread{}, ""))
	var ids []string
	for _, q := range []string{"First?", "Second?", "Third?"} {
		e := db.ThreadEvent{ThreadID: p.MainThreadID, Kind: db.EvDecision, Content: q,
			Payload: `{"question":"` + q + `","options":[{"label":"A"},{"label":"B"}],"recommended":0}`}
		require.NoError(t, store.AddThreadEvent(&e))
		ids = append(ids, e.ID)
	}
	type list struct {
		Decisions []db.ThreadEvent `json:"decisions"`
	}
	var pending list
	require.Equal(t, 200, c.do("GET", "/threads/"+p.MainThreadID+"/decisions?pending=true", nil, &pending))
	require.Len(t, pending.Decisions, 3)
	assert.Equal(t, []string{ids[2], ids[1], ids[0]}, []string{pending.Decisions[0].ID, pending.Decisions[1].ID, pending.Decisions[2].ID}, "newest first")

	var closed list
	require.Equal(t, 200, c.do("POST", "/threads/"+p.MainThreadID+"/decisions/dismiss", map[string]any{"ids": []string{ids[0], ids[1]}, "reason": "handled"}, &closed))
	require.Len(t, closed.Decisions, 2)
	assert.Contains(t, closed.Decisions[0].Payload, `"closed":"handled"`)

	require.Equal(t, 200, c.do("GET", "/threads/"+p.MainThreadID+"/decisions?pending=true", nil, &pending))
	require.Len(t, pending.Decisions, 1)
	assert.Equal(t, ids[2], pending.Decisions[0].ID)
	var all list
	require.Equal(t, 200, c.do("GET", "/threads/"+p.MainThreadID+"/decisions", nil, &all))
	assert.Len(t, all.Decisions, 3, "closed cards are kept")

	// A closed card takes no answer.
	assert.Equal(t, 409, c.do("POST", "/threads/"+p.MainThreadID+"/events/"+ids[0]+"/choose", map[string]any{"index": 0}, nil))
	assert.Equal(t, 400, c.do("POST", "/threads/"+p.MainThreadID+"/decisions/dismiss", map[string]any{"ids": []string{ids[2]}, "reason": "nope"}, nil))
}
