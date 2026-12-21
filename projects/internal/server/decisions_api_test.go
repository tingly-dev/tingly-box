package server

import (
	"strings"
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
	require.Equal(t, 200, c.do("GET", "/projects/threads/"+p.MainThreadID+"/decisions?pending=true", nil, &pending))
	require.Len(t, pending.Decisions, 1)
	assert.Equal(t, open.ID, pending.Decisions[0].ID, "only the card still waiting")

	require.Equal(t, 200, c.do("GET", "/projects/threads/"+p.MainThreadID+"/decisions", nil, &all))
	assert.Len(t, all.Decisions, 2, "without pending, every card is read")

	// A thread with no cards answers with an empty list, not null.
	th := &db.Thread{ProjectID: p.ID, Agent: db.AgentClaudeCode, Status: db.ThreadIdle}
	require.NoError(t, store.CreateThread(th))
	var none struct {
		Decisions []db.ThreadEvent `json:"decisions"`
	}
	require.Equal(t, 200, c.do("GET", "/projects/threads/"+th.ID+"/decisions?pending=1", nil, &none))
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
	require.Equal(t, 200, c.do("GET", "/projects/threads/"+p.MainThreadID+"/decisions?pending=true", nil, &pending))
	require.Len(t, pending.Decisions, 3)
	assert.Equal(t, []string{ids[2], ids[1], ids[0]}, []string{pending.Decisions[0].ID, pending.Decisions[1].ID, pending.Decisions[2].ID}, "newest first")

	var closed list
	require.Equal(t, 200, c.do("POST", "/projects/threads/"+p.MainThreadID+"/decisions/dismiss", map[string]any{"ids": []string{ids[0], ids[1]}, "reason": "handled"}, &closed))
	require.Len(t, closed.Decisions, 2)
	assert.Contains(t, closed.Decisions[0].Payload, `"closed":"handled"`)

	require.Equal(t, 200, c.do("GET", "/projects/threads/"+p.MainThreadID+"/decisions?pending=true", nil, &pending))
	require.Len(t, pending.Decisions, 1)
	assert.Equal(t, ids[2], pending.Decisions[0].ID)
	var all list
	require.Equal(t, 200, c.do("GET", "/projects/threads/"+p.MainThreadID+"/decisions", nil, &all))
	assert.Len(t, all.Decisions, 3, "closed cards are kept")

	// A closed card takes no answer.
	assert.Equal(t, 409, c.do("POST", "/projects/threads/"+p.MainThreadID+"/events/"+ids[0]+"/choose", map[string]any{"index": 0}, nil))
	assert.Equal(t, 400, c.do("POST", "/projects/threads/"+p.MainThreadID+"/decisions/dismiss", map[string]any{"ids": []string{ids[2]}, "reason": "nope"}, nil))
}

// A card about a thread is read from that thread too, so its view can show
// and answer it: only the cards about it, from its project's coordinator.
// Answering goes to the coordinator, never to the thread, and the card does
// not make the thread itself wait on the user (counted once, as a decision).
func TestAThreadReadsTheCardsAboutIt(t *testing.T) {
	store, c := newServer(t, quietAgents())
	p := &db.Project{Name: "Cards"}
	require.NoError(t, store.CreateProjectWithMain(p, &db.Thread{}, ""))
	th := &db.Thread{ProjectID: p.ID, Agent: db.AgentClaudeCode, Status: db.ThreadIdle, Title: "Fix login"}
	other := &db.Thread{ProjectID: p.ID, Agent: db.AgentClaudeCode, Status: db.ThreadIdle, Title: "Docs"}
	require.NoError(t, store.CreateThread(th))
	require.NoError(t, store.CreateThread(other))
	card := func(q, about string) string {
		src := ""
		if about != "" {
			src = `,"thread_id":"` + about + `"`
		}
		e := db.ThreadEvent{ThreadID: p.MainThreadID, Kind: db.EvDecision, Content: q,
			Payload: `{"question":"` + q + `","options":[{"label":"A"},{"label":"B"}],"recommended":0` + src + `}`}
		require.NoError(t, store.AddThreadEvent(&e))
		return e.ID
	}
	older := card("Older?", th.ID)
	card("Theirs?", other.ID)
	card("Project?", "")
	mine := card("Mine?", th.ID)
	before, err := store.ListRecentThreadEvents(th.ID, 0)
	require.NoError(t, err)

	type list struct {
		Decisions []db.ThreadEvent `json:"decisions"`
	}
	var got list
	require.Equal(t, 200, c.do("GET", "/projects/threads/"+th.ID+"/decisions", nil, &got))
	require.Len(t, got.Decisions, 2, "only the cards about this thread")
	assert.Equal(t, []string{mine, older}, []string{got.Decisions[0].ID, got.Decisions[1].ID}, "newest first")
	assert.Equal(t, p.MainThreadID, got.Decisions[0].ThreadID, "the coordinator's own card, not a copy")

	// Answered from the thread's view: the same endpoint on the coordinator.
	var chosen db.ThreadEvent
	require.Equal(t, 200, c.do("POST", "/projects/threads/"+p.MainThreadID+"/events/"+mine+"/choose", map[string]any{"index": 1}, &chosen))
	assert.Equal(t, mine, chosen.ID, "the card itself, answered")
	main, err := store.ListRecentThreadEvents(p.MainThreadID, 0)
	require.NoError(t, err)
	answers := 0
	for _, e := range main {
		if e.Kind == db.EvUser && strings.Contains(e.Payload, `"answer"`) {
			answers++
			assert.Contains(t, e.Payload, `"card":"`+mine+`"`, "the coordinator's answer event names the card")
			assert.Contains(t, e.Payload, th.ID)
			assert.Equal(t, "B", e.Content, "the user's pick, as text only to the coordinator")
		}
	}
	assert.Equal(t, 1, answers, "one answer, to the coordinator")
	after, err := store.ListRecentThreadEvents(th.ID, 0)
	require.NoError(t, err)
	assert.Len(t, after, len(before), "nothing is sent to the thread")
	assert.Equal(t, 409, c.do("POST", "/projects/threads/"+p.MainThreadID+"/events/"+mine+"/choose", map[string]any{"index": 0}, nil), "one answer only")

	var pending list
	require.Equal(t, 200, c.do("GET", "/projects/threads/"+th.ID+"/decisions?pending=true", nil, &pending))
	require.Len(t, pending.Decisions, 1)
	assert.Equal(t, older, pending.Decisions[0].ID, "the answered card no longer waits, in either place")
	require.Equal(t, 200, c.do("GET", "/projects/threads/"+th.ID+"/decisions", nil, &got))
	assert.Contains(t, got.Decisions[0].Payload, `"chosen":1`, "and reads answered after a reload")

	cur, err := store.GetThread(th.ID)
	require.NoError(t, err)
	assert.Equal(t, db.ThreadIdle, cur.Status, "a card does not make its thread wait on the user")
}
