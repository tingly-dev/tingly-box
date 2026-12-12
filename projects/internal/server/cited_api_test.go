package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// A coordinator's call cites the user's messages by id; the page reads their
// text through any thread of the project, and only the user's own messages.
func TestCitedReadsTheUsersOwnMessages(t *testing.T) {
	store, c := newServer(t, quietAgents())
	p := &db.Project{Name: "Cites"}
	require.NoError(t, store.CreateProjectWithMain(p, &db.Thread{}, ""))
	add := func(e db.ThreadEvent) db.ThreadEvent {
		e.ThreadID = p.MainThreadID
		require.NoError(t, store.AddThreadEvent(&e))
		return e
	}
	web := add(db.ThreadEvent{Kind: db.EvUser, Content: "yes, merge it"})
	im := add(db.ThreadEvent{Kind: db.EvUser, Content: "go", Source: db.SourceIM, SourcePlatform: "weixin", SourceChatID: "c1"})
	report := add(db.ThreadEvent{Kind: db.EvUser, Content: "done", Source: db.SourceThread})
	reply := add(db.ThreadEvent{Kind: db.EvAssistant, Content: "ok"})
	th := &db.Thread{ProjectID: p.ID, Agent: db.AgentClaudeCode, Status: db.ThreadIdle}
	require.NoError(t, store.CreateThread(th))

	for _, thread := range []string{p.MainThreadID, th.ID} {
		var got struct {
			Messages []db.ThreadEvent `json:"messages"`
		}
		ids := "m:" + im.ID[:8] + "," + web.ID + "," + report.ID[:8] + "," + reply.ID[:8] + ",zzzz," + web.ID[:8]
		require.Equal(t, 200, c.do("GET", "/threads/"+thread+"/cited?ids="+ids, nil, &got))
		require.Len(t, got.Messages, 2, "the report, the reply, an unknown id and a repeat are left out")
		assert.Equal(t, im.ID, got.Messages[0].ID, "in the order cited")
		assert.Equal(t, "weixin", got.Messages[0].SourcePlatform)
		assert.Equal(t, "yes, merge it", got.Messages[1].Content)
	}
}
