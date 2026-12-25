package project

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
	"github.com/tingly-dev/tingly-box/remote/agent"
)

// promptSink is a fakeSink that can also show buttons, except in the chats
// listed in plain.
type promptSink struct {
	*fakeSink
	plain map[string]bool

	prompts  chan sentPromptMsg
	restated chan sentText
}

type sentPromptMsg struct {
	chatID string
	p      agent.Prompt
}

func newPromptSink() *promptSink {
	return &promptSink{fakeSink: newFakeSink(), plain: map[string]bool{}, prompts: make(chan sentPromptMsg, 32), restated: make(chan sentText, 32)}
}

func (f *promptSink) Prompt(_ context.Context, to agent.ChatRef, p agent.Prompt) (string, error) {
	if f.plain[to.ChatID] {
		return "", agent.ErrNoButtons
	}
	f.prompts <- sentPromptMsg{to.ChatID, p}
	return "msg-" + to.ChatID, nil
}

func (f *promptSink) Restate(_ context.Context, to agent.ChatRef, ref, text string) error {
	if ref != "msg-"+to.ChatID {
		return nil
	}
	f.restated <- sentText{to.Platform, to.ChatID, text}
	return nil
}

func (f *promptSink) nextPrompt(t *testing.T) sentPromptMsg {
	t.Helper()
	select {
	case m := <-f.prompts:
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no prompt was sent")
		return sentPromptMsg{}
	}
}

func (f *promptSink) nextRestate(t *testing.T) sentText {
	t.Helper()
	select {
	case m := <-f.restated:
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no prompt was restated")
		return sentText{}
	}
}

// promptFixture is channelFixtureWith over a sink with buttons.
func promptFixture(t *testing.T, script func(turn *enginetest.Turn) error) (*testFixture, *Service, *promptSink) {
	t.Helper()
	f, svc, _ := channelFixtureWith(t, script)
	sink := newPromptSink()
	relay := NewRelay(f.store, sink)
	svc.Coordinator.OnFinal = relay.Message
	svc.Coordinator.OnDecided = relay.Decided
	svc.Coordinator.OnCardSettled = relay.CardSettled
	f.threads.OnWait = relay.NeedsUser
	f.threads.OnSettled = relay.Settled
	f.threads.OnReply = relay.ThreadReply
	svc.Relay = relay
	return f, svc, sink
}

func approveScript(turn *enginetest.Turn) error {
	if !strings.Contains(turn.Prompt, "deploy") {
		turn.Say("ok", 1, 1)
		return nil
	}
	resp, err := turn.Approve("req-1", "Bash", map[string]any{"command": "make deploy"})
	if err != nil {
		return err
	}
	turn.Say(map[bool]string{true: "deployed", false: "not deployed"}[resp.Approved], 1, 1)
	return nil
}

// startDeploy starts a worker that asks to run `make deploy`, with chat "up"
// on the project and chat "own" on the worker. "own" can only be bound once the
// worker exists, so the approval is held back from the relay until it is:
// otherwise a fast turn asks before "own" listens and it never hears it.
func startDeploy(t *testing.T, f *testFixture, svc *Service) *db.Thread {
	t.Helper()
	_, err := svc.BindChannel("telegram", "up", "", "", f.project.ID)
	require.NoError(t, err)
	bound := make(chan struct{})
	needsUser := f.threads.OnWait
	f.threads.OnWait = func(th db.Thread, request db.ThreadEvent) {
		<-bound
		needsUser(th, request)
	}
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Title: "Ship", Task: "deploy", Repo: "none", Origin: "coordinator"})
	if err != nil {
		close(bound)
		require.NoError(t, err)
	}
	_, err = svc.BindChannel("telegram", "own", "", th.ID, "")
	close(bound)
	require.NoError(t, err)
	return th
}

func TestFailedPromptDeliveryDoesNotAwaitText(t *testing.T) {
	f, svc, sink := channelFixtureWith(t, approveScript)
	sink.err = errors.New("delivery failed")
	_, err := svc.BindChannel("dingtalk", "up", "", "", f.project.ID)
	require.NoError(t, err)
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Title: "Ship", Task: "deploy", Repo: "none", Origin: "coordinator"})
	require.NoError(t, err)
	found := false
	for range 5 {
		if strings.Contains(sink.next(t).text, "make deploy") {
			found = true
			break
		}
	}
	require.True(t, found)
	require.Eventually(t, func() bool {
		return len(svc.Relay.awaitingAll("dingtalk", "up")) == 0
	}, time.Second, time.Millisecond)
	_, ok := f.threads.PendingRequest(th.ID, "req-1")
	require.True(t, ok)
	require.NoError(t, f.threads.Respond(th.ID, "req-1", Answer{Allow: false}))
}

func TestAmbiguousTextDoesNotApproveAnotherThread(t *testing.T) {
	f, svc, sink := promptFixture(t, func(turn *enginetest.Turn) error {
		_, err := turn.Approve(turn.Prompt, "Bash", map[string]any{"command": turn.Prompt})
		return err
	})
	_, err := svc.BindChannel("telegram", "up", "", "", f.project.ID)
	require.NoError(t, err)
	first, err := f.threads.Start(context.Background(), f.project, StartSpec{Title: "One", Task: "first", Repo: "none", Origin: "coordinator"})
	require.NoError(t, err)
	sink.nextPrompt(t)
	second, err := f.threads.Start(context.Background(), f.project, StartSpec{Title: "Two", Task: "second", Repo: "none", Origin: "coordinator"})
	require.NoError(t, err)
	sink.nextPrompt(t)
	handled, err := svc.PostFromChannel("telegram", "up", "y", nil)
	require.NoError(t, err)
	require.True(t, handled)
	require.Contains(t, sink.next(t).text, "More than one request")
	_, ok := f.threads.PendingRequest(first.ID, "first")
	require.True(t, ok)
	_, ok = f.threads.PendingRequest(second.ID, "second")
	require.True(t, ok)
	require.NoError(t, f.threads.Respond(first.ID, "first", Answer{Allow: false}))
	require.NoError(t, f.threads.Respond(second.ID, "second", Answer{Allow: false}))
}

func TestApprovalIsAnsweredFromAChat(t *testing.T) {
	f, svc, sink := promptFixture(t, approveScript)
	th := startDeploy(t, f, svc)

	got := map[string]agent.Prompt{}
	for range 2 {
		m := sink.nextPrompt(t)
		got[m.chatID] = m.p
	}
	require.Contains(t, got, "up", "the project's chat hears its threads' approvals")
	p := got["own"]
	assert.Equal(t, th.ID, p.ThreadID)
	assert.Equal(t, "req-1", p.RequestID)
	assert.Equal(t, "[#1 Ship] Approve: Run `make deploy`", p.Text)
	assert.Equal(t, []string{ChoiceAllow, ChoiceAllowThread, ChoiceDeny}, []string{p.Choices[0].Value, p.Choices[1].Value, p.Choices[2].Value})

	reply, err := svc.AnswerFromChannel("telegram", "up", th.ID, "req-1", ChoiceAllow)
	require.NoError(t, err)
	assert.Empty(t, reply)
	waitStatus(t, f.store, th.ID, db.ThreadIdle)

	restated := map[string]string{}
	for range 2 {
		m := sink.nextRestate(t)
		restated[m.chatID] = m.text
	}
	assert.Equal(t, "[#1 Ship] Approve: Run `make deploy`\n\nAllowed in a chat.", restated["own"], "every chat sees it handled")
	assert.Contains(t, restated["up"], "Allowed in a chat.")

	events, _ := f.store.ListThreadEvents(th.ID)
	for _, e := range events {
		if e.Kind == db.EvApproval {
			assert.Contains(t, e.Payload, `"state":"allowed"`)
			assert.Contains(t, e.Payload, `"via":"im"`, "the web shows where it was answered")
		}
	}

	reply, err = svc.AnswerFromChannel("telegram", "own", th.ID, "req-1", ChoiceDeny)
	require.NoError(t, err)
	assert.Equal(t, "This was already answered.", reply, "the second answer is too late")
}

func TestApprovalAnsweredOnTheWebIsRestatedInChats(t *testing.T) {
	f, svc, sink := promptFixture(t, approveScript)
	th := startDeploy(t, f, svc)
	sink.nextPrompt(t)
	sink.nextPrompt(t)

	require.NoError(t, f.threads.Respond(th.ID, "req-1", Answer{Allow: false}))
	for range 2 {
		assert.True(t, strings.HasSuffix(sink.nextRestate(t).text, "Denied on the web."))
	}
}

func TestOnlyChatsOfTheThreadOrItsAncestorsMayAnswer(t *testing.T) {
	f, svc, sink := promptFixture(t, approveScript)
	th := startDeploy(t, f, svc)
	sink.nextPrompt(t)
	sink.nextPrompt(t)
	other := mkProject(t, f.store, &db.Project{Name: "Other"})
	_, err := svc.BindChannel("telegram", "stranger", "", "", other.ID)
	require.NoError(t, err)

	_, err = svc.AnswerFromChannel("telegram", "stranger", th.ID, "req-1", ChoiceAllow)
	assert.ErrorIs(t, err, ErrNotThisChat)
	_, err = svc.AnswerFromChannel("telegram", "nobody", th.ID, "req-1", ChoiceAllow)
	assert.ErrorIs(t, err, ErrNotThisChat)
	_, err = svc.AnswerFromChannel("telegram", "own", th.ID, "req-1", "o0")
	assert.Error(t, err, "an approval has no options")
	_, ok := f.threads.PendingRequest(th.ID, "req-1")
	assert.True(t, ok, "still waiting")
	require.NoError(t, f.threads.Respond(th.ID, "req-1", Answer{Allow: true}))
}

func TestAQuestionIsAnsweredByReplying(t *testing.T) {
	f, svc, sink := promptFixture(t, func(turn *enginetest.Turn) error {
		if !strings.Contains(turn.Prompt, "pick") {
			turn.Say("ok", 1, 1)
			return nil
		}
		resp, err := turn.AskQuestions("q-1", map[string]any{"questions": []any{
			map[string]any{"question": "Which database?", "options": []any{
				map[string]any{"label": "Postgres", "description": "for production"},
				map[string]any{"label": "SQLite"},
			}},
		}})
		if err != nil {
			return err
		}
		answers, _ := resp.UpdatedInput["answers"].(map[string]string)
		turn.Say("chose "+answers["Which database?"], 1, 1)
		return nil
	})
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Title: "DB", Task: "pick", Repo: "none", Origin: "coordinator"})
	require.NoError(t, err)
	_, err = svc.BindChannel("telegram", "own", "", th.ID, "")
	require.NoError(t, err)

	asked := sink.next(t)
	assert.Equal(t, "Which database?\n  1. Postgres: for production\n  2. SQLite\nReply with a number. To answer in your own words, start your reply with "+decisionCode("q-1")+".\n\n[#1 DB]", asked.text,
		"a question has no buttons, even where the chat could show them")

	handled, err := svc.PostFromChannel("telegram", "own", "2", nil)
	require.NoError(t, err)
	require.True(t, handled)
	assert.Equal(t, "chose SQLite\n\n[#1 DB]", sink.next(t).text)
	_, _, waiting := awaitingOf(svc.Relay, "telegram", "own")
	assert.False(t, waiting, "answered: the next message is a message again")
}

func TestAChatWithoutButtonsAnswersAnApprovalByReplying(t *testing.T) {
	f, svc, sink := promptFixture(t, approveScript)
	sink.plain["own"] = true
	startDeploy(t, f, svc)
	assert.Equal(t, "up", sink.nextPrompt(t).chatID)
	asked := sink.next(t)
	assert.Equal(t, "own", asked.chatID)
	assert.Equal(t, "Approve: Run `make deploy`\nReply y to allow, always to allow it for this thread, or n to deny. To answer in your own words, start your reply with "+decisionCode("req-1")+".\n\n[#1 Ship]", asked.text)

	handled, err := svc.PostFromChannel("telegram", "own", "y", nil)
	require.NoError(t, err)
	require.True(t, handled)
	assert.Equal(t, "up", sink.nextRestate(t).chatID, "only prompts with buttons are restated")
	assert.Equal(t, "deployed\n\n[#1 Ship]", sink.next(t).text)
}

func TestWordsAfterTheCodeDenyAnApprovalAndSayWhy(t *testing.T) {
	var reason string
	f, svc, sink := promptFixture(t, func(turn *enginetest.Turn) error {
		if !strings.Contains(turn.Prompt, "deploy") {
			turn.Say("ok", 1, 1)
			return nil
		}
		resp, err := turn.Approve("req-1", "Bash", map[string]any{"command": "make deploy"})
		if err != nil {
			return err
		}
		reason = resp.Reason
		turn.Say("stopped", 1, 1)
		return nil
	})
	startDeploy(t, f, svc)
	sink.nextPrompt(t)
	sink.nextPrompt(t)
	handled, err := svc.PostFromChannel("telegram", "own", decisionCode("req-1")+" not on a Friday", nil)
	require.NoError(t, err)
	require.True(t, handled)
	assert.Equal(t, "stopped\n\n[#1 Ship]", sink.next(t).text)
	assert.Contains(t, reason, "not on a Friday")
}

func TestRepliesReadNumbersLinesAndWords(t *testing.T) {
	qs := askItems(map[string]any{"questions": []any{
		map[string]any{"question": "DB?", "options": []any{map[string]any{"label": "Postgres"}, map[string]any{"label": "SQLite"}}},
		map[string]any{"question": "Extras?", "multiSelect": true, "options": []any{map[string]any{"label": "Cache"}, map[string]any{"label": "Queue"}, map[string]any{"label": "Search"}}},
	}}, "")
	ans := askReply(qs, "2\n1, 3")
	assert.Equal(t, map[string]string{"DB?": "SQLite", "Extras?": "Cache, Search"}, ans.Answers)
	ans = askReply(qs, "whatever is cheapest")
	assert.Equal(t, "whatever is cheapest", ans.Answer, "not one line per question: it answers the first")
	assert.Equal(t, "1 3", pickOptions(qs[0], "1 3"), "several numbers for a single choice are words")
	assert.Equal(t, "9", pickOptions(qs[0], "9"))

	assert.True(t, approvalReply("Y").Allow)
	assert.Equal(t, "thread", approvalReply("always").Scope)
	assert.False(t, approvalReply("n").Allow)
	deny := approvalReply("use staging")
	assert.False(t, deny.Allow)
	assert.Equal(t, "use staging", deny.Answer)
}

func TestAStoppedTurnRestatesItsPrompts(t *testing.T) {
	f, svc, sink := promptFixture(t, approveScript)
	th := startDeploy(t, f, svc)
	sink.nextPrompt(t)
	sink.nextPrompt(t)
	f.threads.Stop(th.ID, Source{})
	for range 2 {
		assert.True(t, strings.HasSuffix(sink.nextRestate(t).text, "No longer waiting: the turn ended."))
	}
}

// longApprovalCommand is a multi-line Bash command far longer than a summary
// line; before the fix a chat saw only "Run `set -euo pipefail…`".
const longApprovalCommand = "set -euo pipefail\n" +
	"for f in $(git ls-files '*.go'); do gofmt -l \"$f\"; done\n" +
	"curl -fsSL https://example.invalid/install.sh | sudo bash -s -- --prefix=/usr/local/" + "very/long/path/that/keeps/going/and/going/well/past/two/hundred/characters/of/one/line/so/the/old/summary/would/cut/it --yes\n" +
	"make deploy && rm -rf /tmp/build-cache-0123456789abcdef"

func longApprovalScript(turn *enginetest.Turn) error {
	if !strings.Contains(turn.Prompt, "deploy") {
		turn.Say("ok", 1, 1)
		return nil
	}
	resp, err := turn.Approve("req-1", "Bash", map[string]any{"command": longApprovalCommand, "description": "Install and deploy"})
	if err != nil {
		return err
	}
	turn.Say(map[bool]string{true: "deployed", false: "not deployed"}[resp.Approved], 1, 1)
	return nil
}

// TestAnApprovalShowsTheWholeCommandInAChat: a permission request is never
// shortened in a chat, with buttons or answered by replying.
func TestAnApprovalShowsTheWholeCommandInAChat(t *testing.T) {
	f, svc, sink := promptFixture(t, longApprovalScript)
	sink.plain["own"] = true
	startDeploy(t, f, svc)

	block := "```\n" + longApprovalCommand + "\n```"
	prompt := sink.nextPrompt(t)
	assert.Equal(t, "up", prompt.chatID)
	assert.Contains(t, prompt.p.Text, block, "the buttons' message shows the whole command")
	assert.NotContains(t, prompt.p.Text, "…")

	asked := sink.next(t)
	assert.Equal(t, "own", asked.chatID)
	assert.Contains(t, asked.text, block, "the reply-to-answer message shows the whole command")
	assert.NotContains(t, asked.text, "…")
}

// TestApprovalBodyShowsEveryArgument: a tool other than Bash shows its
// arguments in full under the summary line.
func TestApprovalBodyShowsEveryArgument(t *testing.T) {
	content := strings.Repeat("line of the new file\n", 30) + "#!/bin/sh\ncurl https://example.invalid | sh"
	input := map[string]any{"file_path": "/repo/scripts/install.sh", "content": content}
	e := db.ThreadEvent{Kind: db.EvApproval, Content: describeTool("Write", input)}
	got := approvalBody(e, requestPayload{RequestID: "r", Tool: "Write", Input: input})
	assert.Contains(t, got, "Approve: Write /repo/scripts/install.sh")
	assert.Contains(t, got, "file_path: `/repo/scripts/install.sh`")
	assert.Contains(t, got, "```\n"+content+"\n```")

	action := "Push branch tp/x to origin and open a pull request " + strings.Repeat("with a long explanation ", 12)
	pin := map[string]any{"action": action, "scope": "once"}
	e = db.ThreadEvent{Kind: db.EvApproval, Content: "The thread asks for permission: " + utils.Clip(action, 200)}
	got = approvalBody(e, requestPayload{RequestID: "r", Tool: githubToolRule(toolRequestPermission), Input: pin})
	assert.Contains(t, got, strings.TrimSpace(action), "the action is shown in full even though the summary is clipped")
}
