package server

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// The reopen card is acted on over HTTP: the same service call the web uses,
// so the thread card and the coordinator see one behaviour.
func TestCardActionReopensAResolvedThread(t *testing.T) {
	store, c := newServer(t, quietAgents())
	p := &db.Project{Name: "Reopen"}
	require.NoError(t, store.CreateProjectWithMain(p, &db.Thread{}, ""))
	now := time.Now()
	th := &db.Thread{ProjectID: p.ID, ParentID: p.MainThreadID, Agent: db.AgentClaudeCode, Title: "Old", Status: db.ThreadResolved, ResolvedAt: &now}
	require.NoError(t, store.CreateThread(th))

	card := db.ThreadEvent{ThreadID: p.MainThreadID, Kind: db.EvSuggestions, Payload: fmt.Sprintf(
		`{"suggestions":[],"reopen":{"thread_id":%q,"title":"Old"},"actions":[{"id":"reopen","scope":"card"}]}`, th.ID)}
	require.NoError(t, store.AddThreadEvent(&card))

	var out db.ThreadEvent
	require.Equal(t, 200, c.do("POST", "/threads/"+p.MainThreadID+"/events/"+card.ID+"/action", map[string]any{"action": "reopen"}, &out))
	got, err := store.GetThread(th.ID)
	require.NoError(t, err)
	assert.NotEqual(t, db.ThreadResolved, got.Status, "the thread is open again")
	assert.Nil(t, got.ResolvedAt)
	var pl struct {
		Reopen struct {
			Done bool `json:"done"`
		} `json:"reopen"`
	}
	require.NoError(t, json.Unmarshal([]byte(out.Payload), &pl))
	assert.True(t, pl.Reopen.Done)

	// A second click is a no-op, not an error.
	require.Equal(t, 200, c.do("POST", "/threads/"+p.MainThreadID+"/events/"+card.ID+"/action", map[string]any{"action": "reopen"}, nil))
}
