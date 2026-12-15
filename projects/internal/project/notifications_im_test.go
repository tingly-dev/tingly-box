package project

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// The project's IM notification switches gate the relay: a kind turned off
// sends nothing to a bound chat, and one turned on sends as before. The check
// runs before the job is queued, so a suppressed notification is never sent
// later either.
func TestRelayHonoursTheProjectsIMSwitches(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error { return nil })
	main := mainThread(t, f.store, f.project.ID)
	require.NoError(t, f.store.UpsertChannelBinding(&db.ChannelBinding{Platform: "telegram", ChatID: "up", ChatTitle: "up", ThreadID: main, TargetProjectID: f.project.ID}))
	sink := newFakeSink()
	relay := NewRelay(f.store, sink)
	thread, err := f.store.GetThread(main)
	require.NoError(t, err)

	// Everything on (no config): the coordinator's reply reaches the chat.
	relay.Message(db.ThreadEvent{ID: "e1", ThreadID: main, Kind: db.EvAssistant, Content: "All done."})
	assert.Contains(t, sink.next(t).text, "All done.")

	setConfig := func(raw string) {
		p, err := f.store.GetProject(f.project.ID)
		require.NoError(t, err)
		p.ConfigJSON = raw
		require.NoError(t, f.store.SaveProject(p))
	}

	// The coordinator's replies off on IM: nothing is sent; the other kinds
	// still are.
	setConfig(`{"v":1,"notifications":{"coordinator":{"im":false}}}`)
	relay.Message(db.ThreadEvent{ID: "e2", ThreadID: main, Kind: db.EvAssistant, Content: "Still quiet here."})
	sink.none(t)
	relay.Message(db.ThreadEvent{ID: "e3", ThreadID: main, Kind: db.EvError, Content: "the turn failed"})
	assert.Contains(t, sink.next(t).text, "the turn failed")

	// A thread's failed report is a failure, not a thread result.
	setConfig(`{"v":1,"notifications":{"failures":{"im":false}}}`)
	relay.ThreadReply(Report{Thread: *thread, Kind: ReportFailed, Text: "boom"})
	sink.none(t)

	// An approval is a permission request; a question is "needs you".
	setConfig(`{"v":1,"notifications":{"permissions":{"im":false}}}`)
	approval := db.ThreadEvent{ID: "a1", ThreadID: main, Kind: db.EvApproval, Content: "Run `make deploy`?",
		Payload: `{"request_id":"r1","tool":"Bash","input":{"command":"make deploy"},"state":"pending"}`}
	relay.NeedsUser(*thread, approval)
	sink.none(t)
	ask := db.ThreadEvent{ID: "q1", ThreadID: main, Kind: db.EvAsk, Content: "Which database?",
		Payload: `{"request_id":"r2","state":"pending"}`}
	relay.NeedsUser(*thread, ask)
	assert.Contains(t, sink.next(t).text, "Which database?")

	// A decision card is "needs you" too.
	setConfig(`{"v":1,"notifications":{"needs_you":{"im":false}}}`)
	payload, err := json.Marshal(shipDecision)
	require.NoError(t, err)
	relay.Message(db.ThreadEvent{ID: "d1", ThreadID: main, Kind: db.EvDecision, Payload: string(payload)})
	sink.none(t)
}

// A project that cannot be read (deleted while a job was queued) sends
// nothing; its chats are gone with it.
func TestRelaySendsNothingForAMissingProject(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error { return nil })
	sink := newFakeSink()
	relay := NewRelay(f.store, sink)
	require.False(t, relay.notifyAllowed("", db.NotifyThreads))
	require.False(t, relay.notifyAllowed("no-such-project", db.NotifyThreads))
	sink.none(t)
}

// WaitKind tells the browser an approval from a question, from the pending
// requests themselves.
func TestWaitKindReadsThePendingRequest(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error { return nil })
	thread, err := f.store.GetThread(f.project.MainThreadID)
	require.NoError(t, err)
	thread.Status = db.ThreadWaiting
	assert.Empty(t, f.threads.waitKind(thread), "nothing is pending yet")

	approval := db.ThreadEvent{ID: "a1", ThreadID: thread.ID, Kind: db.EvApproval, Content: "Run it?",
		Payload: `{"request_id":"r1","tool":"Bash","input":{"command":"make"},"state":"pending"}`}
	require.NoError(t, f.store.AddThreadEvent(&approval))
	f.threads.prompter(thread.ID).asks = map[string]*askState{
		"r1": {kind: db.EvApproval, thread: *thread, event: &approval},
	}
	assert.Equal(t, db.WaitApproval, f.threads.waitKind(thread))

	thread.Status = db.ThreadWorking
	assert.Empty(t, f.threads.waitKind(thread), "a working thread waits for nothing")
}
