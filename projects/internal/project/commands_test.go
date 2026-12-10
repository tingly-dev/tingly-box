package project

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

func TestParseCommand(t *testing.T) {
	for text, want := range map[string]command{
		"/compact":                    {cmdCompact, "compact", ""},
		"/clear":                      {cmdClear, "clear", ""},
		"/clear extra":                {cmdClear, "clear", "extra"},
		"/compact keep the API notes": {cmdCompact, "compact", "keep the API notes"},
		"  /compact  \n":              {cmdCompact, "compact", ""},
		"/compact\nline two":          {cmdCompact, "compact", "line two"},
		"/new":                        {cmdUnsupported, "new", ""},
		"/model sonnet":               {cmdUnsupported, "model", ""},
		"/usage":                      {cmdUnsupported, "usage", ""},
		"/btw why is the sky blue?":   {cmdBtw, "btw", "why is the sky blue?"},
		"/BTW why?":                   {cmdBtw, "btw", "why?"},
		"/Btw":                        {cmdBtw, "btw", ""},
		"  /btw  spaced  ":            {cmdBtw, "btw", "spaced"},
		"/Compact":                    {cmdCompact, "compact", ""},
		"/etc/hosts is broken":        {},
		"/usage-report failed":        {},
		"/btwx not a command":         {},
		"please /btw this":            {},
		"/ look":                      {},
		"//compact":                   {},
		"please /compact":             {},
		"compact":                     {},
		"":                            {},
	} {
		assert.Equal(t, want, parseCommand(text), "%q", text)
	}
}

func TestLiteralPromptKeepsAgentFromRunningACommand(t *testing.T) {
	assert.Equal(t, " /etc/hosts is broken", literalPrompt("/etc/hosts is broken"))
	assert.Equal(t, "fix /etc/hosts", literalPrompt("fix /etc/hosts"))
	assert.Equal(t, " /usage-report failed", literalPrompt("/usage-report failed"))
}

// commandAgent answers a compaction like the CLI does and records every
// prompt the agent was sent.
type commandAgent struct {
	mu      sync.Mutex
	prompts []string
	resumed []bool
	refuse  string
	gate    chan struct{} // when set, a "work" turn waits for it
}

func (c *commandAgent) script(turn *enginetest.Turn) error {
	c.mu.Lock()
	c.prompts = append(c.prompts, turn.Prompt)
	c.resumed = append(c.resumed, turn.Opts.Resume)
	refuse, gate := c.refuse, c.gate
	c.mu.Unlock()
	switch {
	case strings.HasPrefix(turn.Prompt, "/compact"):
		if refuse != "" {
			turn.CompactRefused(refuse)
			return nil
		}
		turn.Compacted(agentboot.CompactResult{Trigger: agentboot.CompactManual, TokensBefore: 120000, TokensAfter: 18000, DurationMS: 4200, Summary: "the summary",
			Reported: agentboot.CompactReported{Tokens: true, Summary: true}})
	case turn.Prompt == "work" && gate != nil:
		<-gate
		turn.Say("worked", 1, 1)
	default:
		turn.Say("ok", 1, 1)
	}
	return nil
}

func (c *commandAgent) sent() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.prompts...)
}

func commandFixture(t *testing.T, ca *commandAgent) (*testFixture, *Service, *fakeSink, *db.Thread) {
	t.Helper()
	f, svc, sink := channelFixtureWith(t, ca.script)
	th := folderChat(t, f, svc, FolderThreadSpec{})
	return f, svc, sink, th
}

func eventsOf(t *testing.T, f *testFixture, threadID, kind string) []db.ThreadEvent {
	t.Helper()
	all, err := f.store.ListThreadEvents(threadID)
	require.NoError(t, err)
	var out []db.ThreadEvent
	for _, e := range all {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

func commandCard(t *testing.T, f *testFixture, threadID string) commandPayload {
	t.Helper()
	var pl commandPayload
	require.Eventually(t, func() bool {
		cards := eventsOf(t, f, threadID, db.EvCommand)
		if len(cards) != 1 {
			return false
		}
		pl = commandPayload{}
		_ = json.Unmarshal([]byte(cards[0].Payload), &pl)
		return pl.State == "ok" || pl.State == "failed" || pl.State == "stopped"
	}, 5*time.Second, 10*time.Millisecond)
	return pl
}

func TestCompactRunsAsTheThreadsTurnAndLeavesOneCard(t *testing.T) {
	ca := &commandAgent{}
	f, svc, sink, th := commandFixture(t, ca)
	before, err := f.store.GetThread(th.ID)
	require.NoError(t, err)

	_, err = svc.SendWith(context.Background(), th.ID, "/compact keep the API notes", nil, Source{}, SendInsert)
	require.NoError(t, err)
	waitQuiet(t, f, svc, th.ID)

	pl := commandCard(t, f, th.ID)
	assert.Equal(t, commandPayload{Name: "compact", State: "ok", Trigger: "manual", TokensBefore: 120000, TokensAfter: 18000, TokensReported: true, DurationMS: 4200, Summary: "the summary"}, pl)
	assert.Equal(t, []string{"go", "/compact keep the API notes"}, ca.sent(), "the agent was asked to compact, with the instructions")
	assert.True(t, ca.resumed[1], "compaction continues the thread's session")

	users := eventsOf(t, f, th.ID, db.EvUser)
	require.Len(t, users, 2)
	assert.Equal(t, "/compact keep the API notes", users[1].Content, "the user's line stays in the transcript")
	assert.Len(t, eventsOf(t, f, th.ID, db.EvAssistant), 1, "the compaction left no reply of its own (only the first turn's)")
	assert.Empty(t, eventsOf(t, f, th.ID, db.EvError))

	got, err := f.store.GetThread(th.ID)
	require.NoError(t, err)
	assert.Equal(t, db.ThreadIdle, got.Status)
	assert.Equal(t, int64(18000), got.ContextTokens, "no live process to ask: the compaction's own figure")
	assert.Equal(t, 1, got.Turns, "a compaction is not a conversation turn")
	assert.Equal(t, before.ReportedModel, got.ReportedModel, "the model that answered is not blanked")
	assert.Equal(t, before.InputTokens, got.InputTokens, "and no tokens are added")

	assert.Contains(t, sink.next(t).text, "Compacted: 120k → 18k tokens.", "the chat bound to the thread hears the outcome")
}

func TestCompactIsNotReportedToTheCoordinator(t *testing.T) {
	ca := &commandAgent{}
	f, svc, _, th := commandFixture(t, ca)
	reports := make(chan Report, 10)
	f.threads.OnReport = func(r Report) { reports <- r }
	// A project worker thread, whose turns report to the coordinator.
	w, err := f.threads.Start(context.Background(), f.project, StartSpec{Title: "Work", Task: "do it", Origin: "coordinator"})
	require.NoError(t, err)
	select {
	case r := <-reports:
		require.Equal(t, ReportFinished, r.Kind)
	case <-time.After(5 * time.Second):
		t.Fatal("the worker's own turn did not report")
	}
	waitQuiet(t, f, svc, w.ID)

	_, err = svc.SendWith(context.Background(), w.ID, "/compact", nil, Source{}, SendInsert)
	require.NoError(t, err)
	waitQuiet(t, f, svc, w.ID)
	commandCard(t, f, w.ID)
	select {
	case r := <-reports:
		t.Fatalf("the compaction was reported to the coordinator: %q %q", r.Kind, r.Text)
	case <-time.After(200 * time.Millisecond):
	}
	assert.Len(t, eventsOf(t, f, w.ID, db.EvReport), 1, "no report event for the compaction, only for the worker's own turn")
	_ = th
}

func TestCompactRefusedIsACardNotAFailure(t *testing.T) {
	ca := &commandAgent{refuse: "Not enough messages to compact."}
	f, svc, sink, th := commandFixture(t, ca)

	_, err := svc.Send(context.Background(), th.ID, "/compact", nil, Source{})
	require.NoError(t, err)
	waitQuiet(t, f, svc, th.ID)

	pl := commandCard(t, f, th.ID)
	assert.Equal(t, "failed", pl.State)
	assert.Equal(t, "Not enough messages to compact.", pl.Reason)
	got, err := f.store.GetThread(th.ID)
	require.NoError(t, err)
	assert.Equal(t, db.ThreadIdle, got.Status, "a refused compaction is not a failed thread")
	assert.Contains(t, sink.next(t).text, "Could not compact: Not enough messages to compact.")
}

func TestNewReplacesFolderSessionWithoutDeletingHistory(t *testing.T) {
	ca := &commandAgent{}
	f, svc, _, th := commandFixture(t, ca)
	before, err := f.store.GetThread(th.ID)
	require.NoError(t, err)
	_, err = svc.Send(context.Background(), th.ID, "/clear", nil, Source{})
	require.NoError(t, err)
	after, err := f.store.GetThread(th.ID)
	require.NoError(t, err)
	require.NotEqual(t, before.SessionID, after.SessionID)
	require.Equal(t, before.Cwd, after.Cwd)
	require.Equal(t, before.InputTokens, after.InputTokens)
	require.Zero(t, after.ContextTokens)
	require.Len(t, eventsOf(t, f, th.ID, db.EvAssistant), 1)
	require.Equal(t, []string{"go"}, ca.sent())
	_, err = svc.Send(context.Background(), th.ID, "next", nil, Source{})
	require.NoError(t, err)
	waitQuiet(t, f, svc, th.ID)
	require.Equal(t, []string{"go", "next"}, ca.sent())
	require.False(t, ca.resumed[1])
}

func TestNewPreservesWorkerConfigurationAndWorkspace(t *testing.T) {
	ca := &commandAgent{}
	f, svc, _, _ := commandFixture(t, ca)
	worker, err := f.threads.Start(context.Background(), f.project, StartSpec{Title: "Work", Task: "do it", Origin: "coordinator"})
	require.NoError(t, err)
	waitQuiet(t, f, svc, worker.ID)
	before, err := f.store.GetThread(worker.ID)
	require.NoError(t, err)
	_, err = svc.Send(context.Background(), worker.ID, "/clear", nil, Source{})
	require.NoError(t, err)
	after, err := f.store.GetThread(worker.ID)
	require.NoError(t, err)
	require.NotEqual(t, before.SessionID, after.SessionID)
	require.Equal(t, before.Cwd, after.Cwd)
	require.Equal(t, before.Branch, after.Branch)
	require.Equal(t, before.InputTokens, after.InputTokens)
	require.Equal(t, before.PermissionMode, after.PermissionMode)
	require.NotEmpty(t, eventsOf(t, f, worker.ID, db.EvAssistant))
	_, err = svc.Send(context.Background(), worker.ID, "follow up", nil, Source{})
	require.NoError(t, err)
	waitQuiet(t, f, svc, worker.ID)
	require.False(t, ca.resumed[len(ca.resumed)-1])
}

func TestNewClearsStaleFailureStatus(t *testing.T) {
	ca := &commandAgent{}
	f, svc, _, th := commandFixture(t, ca)
	_, err := f.threads.update(th.ID, func(t *db.Thread) { t.Status, t.WaitReason = db.ThreadFailed, "old failure" })
	require.NoError(t, err)
	got, err := svc.Send(context.Background(), th.ID, "/clear", nil, Source{})
	require.NoError(t, err)
	require.Equal(t, db.ThreadIdle, got.Status)
	require.Empty(t, got.WaitReason)
}

func TestNewDoesNotInterpretNonPersonOrAttachmentMessages(t *testing.T) {
	for _, tc := range []struct {
		src  Source
		atts int
	}{{Source{Kind: db.SourceSystem}, 0}, {fromThread("other"), 0}, {Source{}, 1}} {
		_, ok := personCommand("/clear", tc.src, tc.atts)
		require.False(t, ok)
	}
}

func TestNewRefusesPendingBackgroundReport(t *testing.T) {
	ca := &commandAgent{}
	f, svc, _, th := commandFixture(t, ca)
	f.threads.hold(Report{Thread: *th, Kind: ReportFinished, Text: "pending"})
	_, err := svc.Send(context.Background(), th.ID, "/clear", nil, Source{})
	require.Error(t, err)
	f.threads.dropHeldReport(th.ID)
}

func TestNewRefusesRunningAndArguments(t *testing.T) {
	ca := &commandAgent{gate: make(chan struct{})}
	f, svc, _, th := commandFixture(t, ca)
	before, err := f.store.GetThread(th.ID)
	require.NoError(t, err)
	_, err = svc.Send(context.Background(), th.ID, "/clear extra", nil, Source{})
	require.Error(t, err)
	_, err = svc.Send(context.Background(), th.ID, "work", nil, Source{})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(ca.sent()) == 2 }, 5*time.Second, 5*time.Millisecond)
	_, err = svc.Send(context.Background(), th.ID, "/clear", nil, Source{})
	require.Error(t, err)
	after, err := f.store.GetThread(th.ID)
	require.NoError(t, err)
	require.Equal(t, before.SessionID, after.SessionID)
	close(ca.gate)
	waitQuiet(t, f, svc, th.ID)
}

func TestUnsupportedCommandsAreRefusedNotSent(t *testing.T) {
	ca := &commandAgent{}
	f, svc, _, th := commandFixture(t, ca)

	for _, text := range []string{"/new", "/model opus", "/usage"} {
		_, err := svc.SendWith(context.Background(), th.ID, text, nil, Source{}, SendInsert)
		var unsupported *ErrCommandUnsupported
		require.ErrorAs(t, err, &unsupported, text)
		_, err = svc.Send(context.Background(), th.ID, text, nil, Source{Kind: db.SourceIM, Platform: "telegram", ChatID: "fold"})
		require.ErrorAs(t, err, &unsupported, text)
	}
	assert.Equal(t, []string{"go"}, ca.sent(), "nothing reached the agent")
	assert.Len(t, eventsOf(t, f, th.ID, db.EvUser), 1, "and nothing was recorded")
}

func TestTextThatOnlyStartsWithASlashIsSentAsText(t *testing.T) {
	ca := &commandAgent{}
	f, svc, _, th := commandFixture(t, ca)

	_, err := svc.SendWith(context.Background(), th.ID, "/etc/hosts is broken", nil, Source{}, SendInsert)
	require.NoError(t, err)
	waitQuiet(t, f, svc, th.ID)
	assert.Equal(t, []string{"go", " /etc/hosts is broken"}, ca.sent(), "a leading space keeps the agent from reading a command")
	users := eventsOf(t, f, th.ID, db.EvUser)
	assert.Equal(t, "/etc/hosts is broken", users[1].Content, "the transcript keeps what was typed")
}

func TestOnlyAPersonsMessageIsACommand(t *testing.T) {
	ca := &commandAgent{}
	f, svc, _, th := commandFixture(t, ca)

	for _, src := range []Source{fromThread("other"), {Kind: db.SourceSystem}} {
		_, err := svc.Send(context.Background(), th.ID, "/compact", nil, src)
		require.NoError(t, err)
		waitQuiet(t, f, svc, th.ID)
	}
	sent := ca.sent()
	require.Len(t, sent, 3)
	assert.True(t, strings.HasPrefix(sent[1], coordinatorNote) && strings.HasSuffix(sent[1], "\n\n/compact"), "a relayed message keeps its coordinator note: %q", sent[1])
	assert.Equal(t, " /compact", sent[2], "system text is sent as text")
	assert.Empty(t, eventsOf(t, f, th.ID, db.EvCommand))
}

func TestCompactWaitsForTheRunningTurn(t *testing.T) {
	ca := &commandAgent{gate: make(chan struct{})}
	f, svc, _, th := commandFixture(t, ca)

	_, err := svc.SendWith(context.Background(), th.ID, "work", nil, Source{}, SendInsert)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(ca.sent()) == 2 }, 5*time.Second, 5*time.Millisecond)

	_, err = svc.SendWith(context.Background(), th.ID, "/compact", nil, Source{}, SendInsert)
	require.NoError(t, err)
	chips := eventsOf(t, f, th.ID, db.EvQueued)
	require.Len(t, chips, 1, "while a turn runs the command waits as a chip, it is never injected into the turn")
	assert.Equal(t, "/compact", chips[0].Content)
	assert.Equal(t, []string{"go", "work"}, ca.sent())

	close(ca.gate)
	waitQuiet(t, f, svc, th.ID)
	commandCard(t, f, th.ID)
	assert.Equal(t, []string{"go", "work", "/compact"}, ca.sent())
}

func TestCompactFromAChat(t *testing.T) {
	ca := &commandAgent{}
	f, svc, sink, th := commandFixture(t, ca)

	handled, reply, err := svc.ChannelCommand("telegram", "fold", ChatCompact, "keep the API notes")
	require.NoError(t, err)
	require.True(t, handled)
	assert.Contains(t, reply, "Compacting [")
	waitQuiet(t, f, svc, th.ID)
	assert.Equal(t, "ok", commandCard(t, f, th.ID).State)
	assert.Equal(t, []string{"go", "/compact keep the API notes"}, ca.sent())
	assert.Contains(t, sink.next(t).text, "Compacted: 120k → 18k tokens.")
	users := eventsOf(t, f, th.ID, db.EvUser)
	assert.Equal(t, db.SourceIM, users[1].Source)

	// A chat waiting to start a new session has nothing to compact.
	_, reply, err = svc.ChannelCommand("telegram", "fold", ChatNew, "")
	require.NoError(t, err)
	_, reply, err = svc.ChannelCommand("telegram", "fold", ChatCompact, "")
	require.NoError(t, err)
	assert.Contains(t, reply, "Nothing to compact")
}

// An automatic compaction inside an ordinary turn gets the same card, marked
// automatic, and leaves the turn's reply alone.
func TestAutomaticCompactionGetsACard(t *testing.T) {
	var turns int
	var mu sync.Mutex
	f, svc, _ := channelFixtureWith(t, func(turn *enginetest.Turn) error {
		mu.Lock()
		turns++
		n := turns
		mu.Unlock()
		if n == 2 {
			turn.Compacted(agentboot.CompactResult{Trigger: agentboot.CompactAuto, TokensBefore: 940000, TokensAfter: 31000, DurationMS: 12000,
				Reported: agentboot.CompactReported{Tokens: true}})
		}
		turn.Say("ok", 1, 1)
		return nil
	})
	th := folderChat(t, f, svc, FolderThreadSpec{})
	_, err := svc.Send(context.Background(), th.ID, "keep going", nil, Source{})
	require.NoError(t, err)
	waitQuiet(t, f, svc, th.ID)

	pl := commandCard(t, f, th.ID)
	assert.Equal(t, commandPayload{Name: "compact", State: "ok", Trigger: "auto", TokensBefore: 940000, TokensAfter: 31000, TokensReported: true, DurationMS: 12000}, pl)
	assert.Len(t, eventsOf(t, f, th.ID, db.EvAssistant), 2, "both turns' replies are there")
}

// A compaction that says it started more than once (a backend repeating its
// "compacting" status) is still one card, settled by its end.
func TestRepeatedCompactionStartIsOneCard(t *testing.T) {
	f, svc, _ := channelFixtureWith(t, func(turn *enginetest.Turn) error {
		if turn.Prompt == "long one" {
			turn.CompactStarting()
			turn.CompactStarting()
			turn.Compacted(agentboot.CompactResult{Trigger: agentboot.CompactAuto, TokensBefore: 624200, TokensAfter: 11100, DurationMS: 82000,
				Reported: agentboot.CompactReported{Tokens: true}})
		}
		turn.Say("ok", 1, 1)
		return nil
	})
	th := folderChat(t, f, svc, FolderThreadSpec{})
	_, err := svc.Send(context.Background(), th.ID, "long one", nil, Source{})
	require.NoError(t, err)
	waitQuiet(t, f, svc, th.ID)

	pl := commandCard(t, f, th.ID)
	assert.Equal(t, "ok", pl.State)
	assert.Equal(t, "auto", pl.Trigger)
}

// A compaction the turn ended before it finished (stopped, or the agent cut
// it off) does not spin forever: its card says it stopped, and the next
// compaction gets a card of its own.
func TestCompactionCutOffByTheTurnEndSettlesStopped(t *testing.T) {
	f, svc, _ := channelFixtureWith(t, func(turn *enginetest.Turn) error {
		switch turn.Prompt {
		case "cut off":
			turn.CompactStarting()
		case "again":
			turn.Compacted(agentboot.CompactResult{Trigger: agentboot.CompactAuto})
		}
		turn.Say("ok", 1, 1)
		return nil
	})
	th := folderChat(t, f, svc, FolderThreadSpec{})
	_, err := svc.Send(context.Background(), th.ID, "cut off", nil, Source{})
	require.NoError(t, err)
	waitQuiet(t, f, svc, th.ID)

	pl := commandCard(t, f, th.ID)
	assert.Equal(t, commandPayload{Name: "compact", State: "stopped", Trigger: "auto"}, pl)

	_, err = svc.Send(context.Background(), th.ID, "again", nil, Source{})
	require.NoError(t, err)
	waitQuiet(t, f, svc, th.ID)
	require.Eventually(t, func() bool {
		cards := eventsOf(t, f, th.ID, db.EvCommand)
		if len(cards) != 2 {
			return false
		}
		var a, b commandPayload
		_ = json.Unmarshal([]byte(cards[0].Payload), &a)
		_ = json.Unmarshal([]byte(cards[1].Payload), &b)
		return a.State == "stopped" && b.State == "ok"
	}, 5*time.Second, 10*time.Millisecond)
}

// A compaction card the app was stopped under is settled when it starts
// again: nothing will ever end it, so it must not spin after a reload.
func TestRecoverSettlesARunningCompactionCard(t *testing.T) {
	f, svc, _ := channelFixtureWith(t, func(turn *enginetest.Turn) error {
		turn.Say("ok", 1, 1)
		return nil
	})
	th := folderChat(t, f, svc, FolderThreadSpec{})
	running := &db.ThreadEvent{ThreadID: th.ID, Kind: db.EvCommand, Content: "compact", Payload: `{"name":"compact","state":"running","trigger":"auto"}`}
	require.NoError(t, f.store.AddThreadEvent(running))
	done := &db.ThreadEvent{ThreadID: th.ID, Kind: db.EvCommand, Content: "compact", Payload: `{"name":"compact","state":"ok","trigger":"auto"}`}
	require.NoError(t, f.store.AddThreadEvent(done))

	svc.Threads.Recover()

	cards := eventsOf(t, f, th.ID, db.EvCommand)
	require.Len(t, cards, 2)
	assert.JSONEq(t, `{"name":"compact","state":"stopped","trigger":"auto"}`, cards[0].Payload)
	assert.JSONEq(t, `{"name":"compact","state":"ok","trigger":"auto"}`, cards[1].Payload, "a settled card is left alone")
}
