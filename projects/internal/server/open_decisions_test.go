package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// The project list carries, per project, the decision cards its coordinator
// still waits on: how many and the newest question, so the Workspace home can
// show a project's waiting coordinator without reading its conversation.
func TestProjectListCarriesOpenDecisions(t *testing.T) {
	store, c := newServer(t, quietAgents())
	var p, q db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "P"}, &p))
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Q"}, &q))
	for _, payload := range []string{`{"question":"Merge #12?"}`, `{"question":"Ship 2.4?"}`, `{"question":"Old","chosen":0}`} {
		require.NoError(t, store.AddThreadEvent(&db.ThreadEvent{ThreadID: p.MainThreadID, Kind: db.EvDecision, Payload: payload}))
	}

	var list struct {
		Projects []struct {
			ID        string `json:"id"`
			Decisions struct {
				Open     int    `json:"open"`
				Question string `json:"question"`
			} `json:"decisions"`
		} `json:"projects"`
	}
	require.Equal(t, 200, c.do("GET", "/projects", nil, &list))
	got := map[string]int{}
	for _, row := range list.Projects {
		got[row.ID] = row.Decisions.Open
		if row.ID == p.ID {
			assert.Equal(t, "Ship 2.4?", row.Decisions.Question)
		}
	}
	assert.Equal(t, map[string]int{p.ID: 2, q.ID: 0}, got)
}
