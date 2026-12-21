package project

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/coordtest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/remote/agent"
	"github.com/tingly-dev/tingly-box/remote/chat"
)

// sentText is one message the fake sink was asked to deliver.
type sentText struct{ platform, chatID, text string }

type fakeSink struct {
	mu   sync.Mutex
	sent []sentText
	ch   chan sentText
	err  error
	// files are the files it was asked to deliver, kept apart from ch so
	// tests that read the text messages are not disturbed by them.
	files []sentText
	// fileBudget is the time left on the context of the last file delivery.
	fileBudget time.Duration
}

// sentFiles are the files delivered so far, as chat and file name.
func (f *fakeSink) sentFiles() []sentText {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sentText(nil), f.files...)
}

func newFakeSink() *fakeSink { return &fakeSink{ch: make(chan sentText, 32)} }

// fakeSink is a bare outbox: it records text and cannot show buttons.
var _ agent.Outbox = (*fakeSink)(nil)

func (f *fakeSink) Text(_ context.Context, to agent.ChatRef, text string) error {
	m := sentText{to.Platform, to.ChatID, text}
	f.mu.Lock()
	f.sent = append(f.sent, m)
	f.mu.Unlock()
	f.ch <- m
	return f.err
}

func (f *fakeSink) File(ctx context.Context, to agent.ChatRef, file agent.OutFile) error {
	f.mu.Lock()
	if d, ok := ctx.Deadline(); ok {
		f.fileBudget = time.Until(d)
	}
	f.files = append(f.files, sentText{to.Platform, to.ChatID, file.Name})
	f.mu.Unlock()
	return nil
}

func (f *fakeSink) Prompt(context.Context, agent.ChatRef, agent.Prompt) (string, error) {
	return "", agent.ErrNoButtons
}

func (f *fakeSink) Restate(context.Context, agent.ChatRef, string, string) error { return nil }

func (f *fakeSink) next(t *testing.T) sentText {
	t.Helper()
	select {
	case m := <-f.ch:
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("nothing was sent to the chat")
		return sentText{}
	}
}

// nextContaining skips what else reaches the chat (replies whose number and
// order vary) until a message containing want arrives.
func (f *fakeSink) nextContaining(t *testing.T, want string) sentText {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case m := <-f.ch:
			if strings.Contains(m.text, want) {
				return m
			}
		case <-deadline:
			t.Fatalf("no message containing %q was sent to the chat", want)
			return sentText{}
		}
	}
}

func (f *fakeSink) none(t *testing.T) {
	t.Helper()
	select {
	case m := <-f.ch:
		t.Fatalf("unexpected send: %+v", m)
	case <-time.After(150 * time.Millisecond):
	}
}

// channelFixture is a project with a coordinator whose replies go to chats.
func channelFixture(t *testing.T) (*testFixture, *Service, *fakeSink) {
	t.Helper()
	return channelFixtureWith(t, func(turn *enginetest.Turn) error {
		turn.Say("ok", 1, 1)
		return nil
	})
}

// waitQuiet waits until a thread's turn has fully ended and the relay has
// delivered everything queued, so a later binding cannot catch a late reply.
func waitQuiet(t *testing.T, f *testFixture, svc *Service, threadID string) {
	t.Helper()
	require.Eventually(t, func() bool { return !f.threads.Running(threadID) }, 5*time.Second, 5*time.Millisecond)
	require.Eventually(t, func() bool { return !svc.Coordinator.Busy(f.project.ID) }, 5*time.Second, 5*time.Millisecond)
	require.Eventually(t, func() bool {
		svc.Relay.mu.Lock()
		defer svc.Relay.mu.Unlock()
		return !svc.Relay.running && len(svc.Relay.queue) == 0
	}, 5*time.Second, 5*time.Millisecond)
}

func channelFixtureWith(t *testing.T, script func(turn *enginetest.Turn) error) (*testFixture, *Service, *fakeSink) {
	t.Helper()
	return channelFixtureReplying(t, script, func(c *coordtest.Turn) {
		c.Reply("Echo: " + c.Input())
	})
}

// channelFixtureReplying is channelFixtureWith with the coordinator's turns
// answered by reply.
func channelFixtureReplying(t *testing.T, script func(turn *enginetest.Turn) error, reply func(*coordtest.Turn)) (*testFixture, *Service, *fakeSink) {
	t.Helper()
	sink := newFakeSink()
	f, svc := newServiceFixture(t, sinkHost{fakeSink: sink}, script, func(c *coordtest.Turn) error {
		reply(c)
		return nil
	})
	return f, svc, sink
}

func TestChannelMessageReachesTheCoordinatorAndTheReplyComesBack(t *testing.T) {
	f, svc, sink := channelFixture(t)
	b, err := svc.BindChannel("telegram", "42", "Me", "", f.project.ID)
	require.NoError(t, err)
	assert.Equal(t, f.project.MainThreadID, b.ThreadID, "a project is bound through its main thread")
	assert.Equal(t, f.project.ID, b.ProjectID)

	handled, err := svc.PostFromChannel("telegram", "42", "How is it going?", nil)
	require.NoError(t, err)
	require.True(t, handled)

	got := sink.next(t)
	assert.Equal(t, "telegram", got.platform)
	assert.Equal(t, "42", got.chatID)
	assert.Equal(t, "Echo: How is it going?\n\n[Demo]", got.text, "replies carry the project name")

	// The question is a user message of the project conversation, marked as
	// coming from the chat, and the web sees the reply too.
	msgs := waitMessages(t, f.store, f.project.ID, func(m []db.ThreadEvent) bool { return len(m) == 2 })
	assert.Equal(t, db.EvUser, msgs[0].Kind)
	assert.Equal(t, db.SourceIM, msgs[0].Source)
	assert.Equal(t, "telegram", msgs[0].SourcePlatform)
	assert.Equal(t, "42", msgs[0].SourceChatID)
	assert.Equal(t, db.EvAssistant, msgs[1].Kind)
	assert.Empty(t, msgs[1].Source)

	// A message typed on the web is not echoed to the chat.
	_, err = svc.Coordinator.Post(f.project.ID, "From the web", nil, Source{})
	require.NoError(t, err)
	assert.Equal(t, "Echo: From the web\n\n[Demo]", sink.next(t).text)
	waitMessages(t, f.store, f.project.ID, func(m []db.ThreadEvent) bool { return len(m) == 4 })
	sink.none(t)
}

func TestFeishuProjectReplyKeepsMarkdownAtStartOfLine(t *testing.T) {
	f, svc, sink := channelFixture(t)
	_, err := svc.BindChannel("feishu", "42", "Me", "", f.project.ID)
	require.NoError(t, err)
	svc.Relay.Message(db.ThreadEvent{ThreadID: f.project.MainThreadID, Kind: db.EvAssistant, Content: "# Heading\n\n- item"})
	assert.Equal(t, "# Heading\n\n- item\n\n[Demo]", sink.next(t).text)
}

func TestUnboundChatIsNotHandled(t *testing.T) {
	f, svc, sink := channelFixture(t)
	handled, err := svc.PostFromChannel("telegram", "nobody", "hello", nil)
	require.NoError(t, err)
	assert.False(t, handled)
	sink.none(t)
	msgs := convo(t, f.store, f.project.ID)
	assert.Empty(t, msgs, "an unbound chat never touches a conversation")
}

func TestBoundPausedProjectReportsTheErrorToTheCaller(t *testing.T) {
	f, svc, _ := channelFixture(t)
	_, err := svc.BindChannel("telegram", "1", "", "", f.project.ID)
	require.NoError(t, err)
	p, _ := f.store.GetProject(f.project.ID)
	require.NoError(t, svc.SetPaused(p, true))

	handled, err := svc.PostFromChannel("telegram", "1", "hi", nil)
	assert.True(t, handled, "a bound chat is never passed on to @cc, even when the project cannot answer")
	assert.ErrorIs(t, err, ErrPaused)
}

func TestRepliesGoToEveryBoundChat(t *testing.T) {
	f, svc, sink := channelFixture(t)
	for _, c := range []string{"phone", "group"} {
		_, err := svc.BindChannel("telegram", c, "", "", f.project.ID)
		require.NoError(t, err)
	}
	_, err := svc.PostFromChannel("telegram", "phone", "ping", nil)
	require.NoError(t, err)
	first, second := sink.next(t), sink.next(t)
	assert.ElementsMatch(t, []string{"phone", "group"}, []string{first.chatID, second.chatID})
}

func TestMovingAChatChangesWhereRepliesGo(t *testing.T) {
	f, svc, sink := channelFixture(t)
	other := &db.Project{Name: "Other"}
	mkProject(t, f.store, other)
	require.NoError(t, svc.Layout.Ensure(other.ID))

	_, err := svc.BindChannel("telegram", "1", "", "", f.project.ID)
	require.NoError(t, err)
	_, err = svc.BindChannel("telegram", "1", "", "", other.ID)
	require.NoError(t, err)

	_, err = svc.PostFromChannel("telegram", "1", "hi", nil)
	require.NoError(t, err)
	assert.Equal(t, "Echo: hi\n\n[Other]", sink.next(t).text)
	none := convo(t, f.store, f.project.ID)
	assert.Empty(t, none)
}

func TestBindChannelValidates(t *testing.T) {
	f, svc, _ := channelFixture(t)
	_, err := svc.BindChannel("", "1", "", "", f.project.ID)
	assert.ErrorIs(t, err, ErrBindingInvalid)
	_, err = svc.BindChannel("telegram", "1", "", "", "no-such-project")
	assert.ErrorIs(t, err, db.ErrNotFound)

	p, _ := f.store.GetProject(f.project.ID)
	require.NoError(t, svc.SetArchived(p, true))
	_, err = svc.BindChannel("telegram", "1", "", "", f.project.ID)
	assert.ErrorIs(t, err, ErrArchived)
}

func TestThreadReportsAreFoldedToOneLine(t *testing.T) {
	f, svc, sink := channelFixture(t)
	_, err := svc.BindChannel("telegram", "1", "", "", f.project.ID)
	require.NoError(t, err)

	update := func(kind, text string) db.ThreadEvent {
		return db.ThreadEvent{ThreadID: f.project.MainThreadID, Kind: db.EvThreadUpdate, Content: text,
			Payload: `{"thread_id":"t1","seq":2,"title":"Fix login","kind":"` + kind + `","status":"idle"}`}
	}
	svc.Relay.Message(update(ReportFinished, "Fixed the login bug.\n\nDetails:\n- changed a.go\n- changed b.go"))
	assert.Equal(t, "Finished: Fixed the login bug.\n\n[#2 Fix login]", sink.next(t).text)

	svc.Relay.Message(update(ReportFailed, "exit status 1"))
	assert.Equal(t, "Failed: exit status 1\n\n[#2 Fix login]", sink.next(t).text)

	svc.Relay.Message(update(ReportNeedsInput, "Keep the legacy flag?"))
	got := sink.next(t).text
	assert.True(t, strings.HasPrefix(got, `Needs you: Keep the legacy flag?`), got)
	assert.Contains(t, got, "Reply with #2 and your answer.", "a thread waiting on the user is answered with #N")

	long := strings.Repeat("x", 1000)
	svc.Relay.Message(update(ReportFinished, long))
	assert.Less(t, len([]rune(sink.next(t).text)), 300, "a long report is cut")

	// What the chat or web already shows, and kinds without text, are skipped.
	svc.Relay.Message(db.ThreadEvent{ThreadID: f.project.MainThreadID, Kind: db.EvUser, Content: "mine"})
	svc.Relay.Message(db.ThreadEvent{ThreadID: f.project.MainThreadID, Kind: db.EvThreadStarted, Payload: `{"thread_ids":["a"]}`})
	svc.Relay.Message(db.ThreadEvent{ThreadID: f.project.MainThreadID, Kind: db.EvAssistant, Content: "  "})
	sink.none(t)

	svc.Relay.Message(db.ThreadEvent{ThreadID: f.project.MainThreadID, Kind: db.EvError, Content: "coordinator unavailable"})
	assert.Equal(t, "Error: coordinator unavailable\n\n[Demo]", sink.next(t).text)
}

func TestEveryApprovalIsAskedInTheChat(t *testing.T) {
	f, svc, sink := channelFixture(t)
	_, err := svc.BindChannel("telegram", "1", "", "", f.project.ID)
	require.NoError(t, err)

	worker := &db.Thread{ProjectID: f.project.ID, ParentID: f.project.MainThreadID, Title: "Fix login"}
	require.NoError(t, f.store.CreateThread(worker))
	th := *worker
	svc.Relay.NeedsUser(th, approvalEvent("r1"))
	assert.Equal(t, fmt.Sprintf("Approve: Run `ls`\nReply y to allow, always to allow it for this thread, or n to deny. To answer in your own words, start your reply with %s.\n\n[#%d Fix login]", decisionCode("r1"), th.Seq), sink.next(t).text)
	svc.Relay.NeedsUser(th, approvalEvent("r2")) // each one needs its answer
	sink.next(t)
	threadID, requestID, ok := awaitingOf(svc.Relay, "telegram", "1")
	require.True(t, ok)
	assert.Equal(t, [2]string{th.ID, "r1"}, [2]string{threadID, requestID}, "the oldest is answered first")

	// A request without an id cannot be answered from a chat.
	svc.Relay.NeedsUser(th, db.ThreadEvent{Kind: db.EvApproval, Content: "Run `ls`"})
	assert.Contains(t, sink.next(t).text, "Open Projects in the web UI to answer.")

	// A folder thread nobody bound hears nothing, whoever is bound elsewhere.
	folderThread := &db.Thread{ProjectID: mkProject(t, f.store, &db.Project{Name: "F"}).ID, Title: "folder"}
	require.NoError(t, f.store.CreateThread(folderThread))
	svc.Relay.NeedsUser(*folderThread, approvalEvent("r4"))
	sink.none(t)
}

func TestSinkFailureDoesNotStopLaterMessages(t *testing.T) {
	f, svc, sink := channelFixture(t)
	_, err := svc.BindChannel("telegram", "1", "", "", f.project.ID)
	require.NoError(t, err)
	sink.err = errors.New("bot offline")
	svc.Relay.Message(db.ThreadEvent{ThreadID: f.project.MainThreadID, Kind: db.EvAssistant, Content: "one"})
	svc.Relay.Message(db.ThreadEvent{ThreadID: f.project.MainThreadID, Kind: db.EvAssistant, Content: "two"})
	assert.Equal(t, "one\n\n[Demo]", sink.next(t).text)
	assert.Equal(t, "two\n\n[Demo]", sink.next(t).text, "delivered in order, after a failure")
}

func TestWithoutASinkNothingIsRelayed(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error { return nil })
	relay := NewRelay(f.store, nil)
	_, err := (&Service{Store: f.store}).BindChannel("telegram", "1", "", "", f.project.ID)
	require.NoError(t, err)
	relay.Message(db.ThreadEvent{ThreadID: f.project.MainThreadID, Kind: db.EvAssistant, Content: "hi"})
	relay.NeedsUser(db.Thread{ID: "t", ProjectID: f.project.ID}, approvalEvent("r"))
	relay.mu.Lock()
	defer relay.mu.Unlock()
	assert.Empty(t, relay.queue)
	assert.False(t, relay.running, "standalone hosts have no IM; the relay does nothing")
}

func TestWorkerTurnEndReachesChatsBoundToThatThreadOnly(t *testing.T) {
	f, svc, sink := channelFixture(t)
	th := startWorker(t, f)
	waitQuiet(t, f, svc, th.ID)
	_, err := svc.BindChannel("telegram", "own", "", th.ID, "")
	require.NoError(t, err)
	_, err = svc.BindChannel("telegram", "up", "", "", f.project.ID)
	require.NoError(t, err)

	_, err = svc.Send(context.Background(), th.ID, "again", nil, Source{})
	require.NoError(t, err)

	// The chat on the worker hears its reply once; the chat on the main thread
	// hears the coordinator's reply alone, never a folded line of the report
	// or the worker's raw text as well.
	byChat := map[string][]string{}
	deadline := time.After(5 * time.Second)
	for len(byChat["own"]) < 1 || len(byChat["up"]) < 1 {
		select {
		case m := <-sink.ch:
			byChat[m.chatID] = append(byChat[m.chatID], m.text)
		case <-deadline:
			t.Fatalf("got only %v", byChat)
		}
	}
	sink.none(t)
	tag := fmt.Sprintf("\n\n[#%d Worker]", th.Seq)
	assert.Equal(t, []string{"ok" + tag}, byChat["own"], "the worker's final text, named by its number and title")
	assert.NotContains(t, byChat["up"], "ok"+tag)
	require.Len(t, byChat["up"], 1)
	assert.Contains(t, byChat["up"][0], "Echo: ok")
	assert.NotContains(t, byChat["up"][0], "Finished:")
}

func TestWorkerFailureReachesItsChatAsAnError(t *testing.T) {
	f, svc, sink := channelFixtureWith(t, func(turn *enginetest.Turn) error {
		if strings.Contains(turn.Prompt, "boom") {
			return errors.New("it broke")
		}
		turn.Say("ok", 1, 1)
		return nil
	})
	th := startWorker(t, f)
	waitQuiet(t, f, svc, th.ID)
	_, err := svc.BindChannel("telegram", "own", "", th.ID, "")
	require.NoError(t, err)

	_, err = svc.Send(context.Background(), th.ID, "boom", nil, Source{})
	require.NoError(t, err)
	assert.Contains(t, sink.next(t).text, "Error: ")
	sink.none(t)
}

func TestFolderThreadReplyReachesItsChat(t *testing.T) {
	f, svc, sink := channelFixture(t)
	dir := t.TempDir()
	s, err := f.startFolder(dir, FolderThreadSpec{Task: "go"})
	require.NoError(t, err)
	waitQuiet(t, f, svc, s.ID)
	sink.none(t)
	_, err = svc.BindChannel("telegram", "fold", "", s.ID, "")
	require.NoError(t, err)

	_, err = svc.Send(context.Background(), s.ID, "more", nil, Source{})
	require.NoError(t, err)
	got := sink.next(t)
	assert.Equal(t, "fold", got.chatID)
	cur, err := f.store.GetThread(s.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, cur.Seq)
	assert.Equal(t, "ok\n\n["+threadTag(cur.Seq, cur.Title)+"]", got.text, "a folder thread is named like any other thread")
	assert.Contains(t, got.text, "[#1")
}

func TestArchivingAProjectUnbindsItsChats(t *testing.T) {
	f, svc, sink := channelFixture(t)
	th := startWorker(t, f)
	waitQuiet(t, f, svc, th.ID)
	_, err := svc.BindChannel("telegram", "main", "", "", f.project.ID)
	require.NoError(t, err)
	_, err = svc.BindChannel("telegram", "worker", "", th.ID, "")
	require.NoError(t, err)
	other := mkProject(t, f.store, &db.Project{Name: "Other"})
	_, err = svc.BindChannel("telegram", "other", "", "", other.ID)
	require.NoError(t, err)

	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	require.NoError(t, svc.SetArchived(p, true))
	// Each chat that lost its binding is told why, once.
	told := map[string]string{}
	for range 2 {
		m := sink.next(t)
		told[m.chatID] = m.text
	}
	for _, chat := range []string{"main", "worker"} {
		assert.Equal(t, `"Demo" was archived; this chat is no longer bound to it. Send /project to pick another.`, told[chat])
	}

	for _, chat := range []string{"main", "worker"} {
		handled, err := svc.PostFromChannel("telegram", chat, "hi", nil)
		assert.False(t, handled, "%s falls back to what an unbound chat does", chat)
		assert.NoError(t, err)
	}
	_, err = f.store.GetChannelBinding("telegram", "other")
	assert.NoError(t, err, "another project's chat stays bound")

	require.NoError(t, svc.SetArchived(p, false))
	left, err := f.store.ListChannelBindings(db.BindingFilter{ProjectID: f.project.ID})
	require.NoError(t, err)
	assert.Empty(t, left, "unarchiving does not bind chats again")
	sink.none(t)
}

// approvalEvent is a pending approval of `ls` as the transcript has it.
func approvalEvent(requestID string) db.ThreadEvent {
	return db.ThreadEvent{Kind: db.EvApproval, Content: "Run `ls`", Payload: `{"request_id":"` + requestID + `","tool":"Bash","state":"pending"}`}
}

func TestVerboseChatsSeeEachStepOthersOnlyTheReply(t *testing.T) {
	f, svc, sink := channelFixtureWith(t, func(turn *enginetest.Turn) error {
		turn.Say("Looking around.", 1, 1)
		turn.Use("tu1", "Bash", map[string]any{"command": "ls"})
		turn.Use("tu2", "Read", map[string]any{"file_path": "go.mod"})
		turn.Say("done", 1, 1)
		return nil
	})
	th := startWorker(t, f)
	waitQuiet(t, f, svc, th.ID)
	for _, chat := range []string{"loud", "quiet"} {
		_, err := svc.BindChannel("telegram", chat, "", th.ID, "")
		require.NoError(t, err)
	}
	handled, reply, err := svc.ChannelCommand("telegram", "loud", ChatVerbose, "on")
	require.NoError(t, err)
	require.True(t, handled)
	assert.Contains(t, reply, "Verbose is on")

	_, err = svc.Send(context.Background(), th.ID, "again", nil, Source{})
	require.NoError(t, err)
	byChat := map[string][]string{}
	deadline := time.After(5 * time.Second)
	for len(byChat["loud"]) < 3 || len(byChat["quiet"]) < 1 {
		select {
		case m := <-sink.ch:
			byChat[m.chatID] = append(byChat[m.chatID], m.text)
		case <-deadline:
			t.Fatalf("got only %v", byChat)
		}
	}
	sink.none(t)
	tag := fmt.Sprintf("\n\n[#%d Worker]", th.Seq)
	assert.Equal(t, []string{
		"Looking around.\n→ Run `ls`" + tag,
		"→ Read: go.mod" + tag,
		"done" + tag,
	}, byChat["loud"], "each tool call with what was said before it, then the reply once")
	assert.Equal(t, []string{"done" + tag}, byChat["quiet"])

	_, reply, err = svc.ChannelCommand("telegram", "loud", ChatVerbose, "")
	require.NoError(t, err)
	assert.Contains(t, reply, "Verbose is on")
	_, reply, err = svc.ChannelCommand("telegram", "loud", ChatVerbose, "off")
	require.NoError(t, err)
	assert.Contains(t, reply, "Verbose is off")
	b, err := f.store.GetChannelBinding("telegram", "loud")
	require.NoError(t, err)
	assert.False(t, b.Verbose)
	_, reply, err = svc.ChannelCommand("telegram", "loud", ChatVerbose, "loud")
	require.NoError(t, err)
	assert.Equal(t, "Usage: /verbose on|off", reply)
}

func TestFilesAChatSendsReachTheThreadAsAttachments(t *testing.T) {
	f, svc, sink := channelFixture(t)
	s, err := f.startFolder(t.TempDir(), FolderThreadSpec{Task: "go"})
	require.NoError(t, err)
	waitQuiet(t, f, svc, s.ID)
	_, err = svc.BindChannel("telegram", "fold", "", s.ID, "")
	require.NoError(t, err)

	sent := filepath.Join(t.TempDir(), "AgACAgUAAx.jpg")
	require.NoError(t, os.WriteFile(sent, []byte("not really a photo"), 0o644))
	handled, err := svc.PostFromChannel("telegram", "fold", "what is this", []ChannelFile{{Name: "photo.jpg", Path: sent}})
	require.NoError(t, err)
	require.True(t, handled)
	sink.next(t)
	waitQuiet(t, f, svc, s.ID)

	evs, err := f.store.ListThreadEvents(s.ID)
	require.NoError(t, err)
	var atts []Attachment
	for _, e := range evs {
		if e.Kind == db.EvUser && e.Content == "what is this" {
			atts = ParseAttachments(e.Payload)
		}
	}
	require.Len(t, atts, 1)
	assert.Equal(t, "photo.jpg", atts[0].Name, "named as the chat named it")
	abs, err := f.threads.layout.LibraryPath(s.ProjectID, atts[0].Path)
	require.NoError(t, err)
	body, err := os.ReadFile(abs)
	require.NoError(t, err)
	assert.Equal(t, "not really a photo", string(body), "a copy the thread owns, so the host may remove its own")
}

func TestChannelFilesPersistForCoordinatorAndFolder(t *testing.T) {
	f, svc, sink := channelFixture(t)
	folder := t.TempDir()
	_, err := svc.BindChannel("telegram", "project-files", "", "", f.project.ID)
	require.NoError(t, err)
	require.NoError(t, svc.ChannelToFolder("telegram", "folder-files", "", folder, "", true))

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("actual file bytes"))
	}))
	defer server.Close()
	for _, chatID := range []string{"project-files", "folder-files"} {
		t.Run(chatID, func(t *testing.T) {
			tmp := t.TempDir()
			download, err := chat.NewFileStore().DownloadFile(context.Background(), tmp, server.URL, "text/plain", "../../report.txt")
			require.NoError(t, err)
			handled, err := svc.PostFromChannel("telegram", chatID, "read this", []ChannelFile{{Name: download.Filename, Path: download.Path}})
			require.NoError(t, err)
			require.True(t, handled)
			require.NoError(t, os.Remove(download.Path))
			sink.next(t)
			binding, err := f.store.GetChannelBinding("telegram", chatID)
			require.NoError(t, err)
			thread, err := f.store.GetThread(binding.ThreadID)
			require.NoError(t, err)
			waitQuiet(t, f, svc, thread.ID)
			events, err := f.store.ListThreadEvents(thread.ID)
			require.NoError(t, err)
			var atts []Attachment
			for _, e := range events {
				if e.Kind == db.EvUser && e.Content == "read this" {
					atts = ParseAttachments(e.Payload)
				}
			}
			require.Len(t, atts, 1)
			assert.Equal(t, "report.txt", atts[0].Name)
			assert.True(t, strings.HasPrefix(atts[0].Path, "uploads/"))
			abs, err := f.threads.layout.LibraryPath(thread.ProjectID, atts[0].Path)
			require.NoError(t, err)
			body, err := os.ReadFile(abs)
			require.NoError(t, err)
			assert.Equal(t, "actual file bytes", string(body))
			assert.Contains(t, AttachmentNote(f.threads.layout.LibraryDir(thread.ProjectID), atts), abs)
			_, err = f.threads.layout.ResolveAttachments("unrelated-project", []string{atts[0].Path})
			assert.Error(t, err)
		})
	}
}

func TestAChatThatNeverTalkedStartsInItsFolder(t *testing.T) {
	f, svc, sink := channelFixture(t)
	dir := t.TempDir()
	require.NoError(t, svc.ChannelToFolder("telegram", "new", "Alice", dir, "", true))

	handled, reply, err := svc.ChannelCommand("telegram", "new", ChatStop, "")
	require.NoError(t, err)
	require.True(t, handled)
	assert.Contains(t, reply, "starts a new session in "+db.FolderName(dir))
	list, err := f.store.ListChannelBindings(db.BindingFilter{})
	require.NoError(t, err)
	assert.Empty(t, list, "a chat with only a folder is not listed on the web")

	handled, err = svc.PostFromChannel("telegram", "new", "hello", nil)
	require.NoError(t, err)
	require.True(t, handled)
	got := sink.next(t)
	assert.Equal(t, "new", got.chatID)
	b, err := f.store.GetChannelBinding("telegram", "new")
	require.NoError(t, err)
	assert.Empty(t, b.Folder)
	th, err := f.store.GetThread(b.ThreadID)
	require.NoError(t, err)
	p, err := f.store.GetProject(th.ProjectID)
	require.NoError(t, err)
	assert.Equal(t, db.ProjectFolder, p.Type)
	assert.Equal(t, db.PathKey(dir), db.PathKey(p.Path))
	assert.Equal(t, "ok\n\n["+threadTag(th.Seq, th.Title)+"]", got.text)
	waitQuiet(t, f, svc, th.ID)

	// Once it has a place, ifNew leaves it there.
	require.NoError(t, svc.ChannelToFolder("telegram", "new", "", t.TempDir(), "", true))
	b, err = f.store.GetChannelBinding("telegram", "new")
	require.NoError(t, err)
	assert.Empty(t, b.Folder)
}

func TestAChatThatNeverTalkedStartsUnderItsBotsProfile(t *testing.T) {
	f, svc, sink := channelFixture(t)
	work := filepath.Join(t.TempDir(), "work.json")
	require.NoError(t, os.WriteFile(work, []byte(`{"env":{"X":"1"}}`), 0o644))
	f.threads.env = profiles{settings: work}
	require.NoError(t, svc.ChannelToFolder("telegram", "new", "", t.TempDir(), "work", true))

	handled, err := svc.PostFromChannel("telegram", "new", "hello", nil)
	require.NoError(t, err)
	require.True(t, handled)
	sink.next(t)
	b, err := f.store.GetChannelBinding("telegram", "new")
	require.NoError(t, err)
	first, err := f.store.GetThread(b.ThreadID)
	require.NoError(t, err)
	assert.Equal(t, "work", first.Profile)
	waitQuiet(t, f, svc, first.ID)

	// The next session keeps the profile of the one before.
	_, _, err = svc.ChannelCommand("telegram", "new", ChatNew, "again")
	require.NoError(t, err)
	b, err = f.store.GetChannelBinding("telegram", "new")
	require.NoError(t, err)
	require.NotEqual(t, first.ID, b.ThreadID)
	next, err := f.store.GetThread(b.ThreadID)
	require.NoError(t, err)
	assert.Equal(t, "work", next.Profile)
	waitQuiet(t, f, svc, next.ID)

	// A profile that is gone falls back to the default.
	require.NoError(t, svc.ChannelToFolder("telegram", "other", "", t.TempDir(), "gone", true))
	_, err = svc.PostFromChannel("telegram", "other", "hello", nil)
	require.NoError(t, err)
	sink.next(t)
	b, err = f.store.GetChannelBinding("telegram", "other")
	require.NoError(t, err)
	other, err := f.store.GetThread(b.ThreadID)
	require.NoError(t, err)
	assert.Empty(t, other.Profile)
	waitQuiet(t, f, svc, other.ID)
}

func TestMovingAChatToAnotherFolderStartsThereNext(t *testing.T) {
	f, svc, sink := channelFixture(t)
	s, err := f.startFolder(t.TempDir(), FolderThreadSpec{Task: "go"})
	require.NoError(t, err)
	waitQuiet(t, f, svc, s.ID)
	_, err = svc.BindChannel("telegram", "c", "", s.ID, "")
	require.NoError(t, err)

	other := t.TempDir()
	require.NoError(t, svc.ChannelToFolder("telegram", "c", "", other, "", false))
	assert.ErrorIs(t, svc.ChannelToFolder("telegram", "c", "", filepath.Join(other, "missing"), "", false), ErrNotFolder)
	_, reply, err := svc.ChannelCommand("telegram", "c", ChatSession, "")
	require.NoError(t, err)
	assert.Contains(t, reply, "No sessions in this folder yet", "session selection follows the new folder, not the previous thread")

	_, err = svc.PostFromChannel("telegram", "c", "over here", nil)
	require.NoError(t, err)
	sink.next(t)
	b, err := f.store.GetChannelBinding("telegram", "c")
	require.NoError(t, err)
	assert.NotEqual(t, s.ID, b.ThreadID)
	th, err := f.store.GetThread(b.ThreadID)
	require.NoError(t, err)
	assert.Equal(t, "over here", th.Task)
	p, err := f.store.GetProject(th.ProjectID)
	require.NoError(t, err)
	assert.Equal(t, db.PathKey(other), db.PathKey(p.Path))
	waitQuiet(t, f, svc, th.ID)
}

type botAwareSink struct {
	agent.Outbox
	bots chan string
}

func (s botAwareSink) Text(_ context.Context, to agent.ChatRef, _ string) error {
	s.bots <- to.BotUUID
	return nil
}

func TestSessionReplyUsesTheBotChosenForTheBinding(t *testing.T) {
	f, svc, _ := channelFixture(t)
	thread, err := f.startFolder(t.TempDir(), FolderThreadSpec{Task: "first"})
	require.NoError(t, err)
	waitQuiet(t, f, svc, thread.ID)
	_, err = svc.BindChannel("telegram", "chat", "", thread.ID, "", "selected-bot")
	require.NoError(t, err)
	binding, err := f.store.GetChannelBinding("telegram", "chat")
	require.NoError(t, err)
	assert.Equal(t, "selected-bot", binding.BotUUID)
	sink := botAwareSink{bots: make(chan string, 1)}
	relay := NewRelay(f.store, sink)
	relay.ThreadReply(Report{Thread: *thread, Kind: ReportFinished, Text: "hello"})
	select {
	case got := <-sink.bots:
		assert.Equal(t, "selected-bot", got)
	case <-time.After(5 * time.Second):
		t.Fatal("session reply was not sent")
	}
}

func TestFolderBindingExistsBeforeFirstTurn(t *testing.T) {
	f, svc, sink := channelFixture(t)
	require.NoError(t, svc.ChannelToFolder("telegram", "new-chat", "", t.TempDir(), "", true))
	// A synchronous prompt is emitted immediately after the turn starts; it
	// must be addressed to the new binding just like a very fast final reply.
	f.threads.OnReply = func(rep Report) {
		binding, err := f.store.GetChannelBinding("telegram", "new-chat")
		assert.NoError(t, err)
		if err == nil {
			assert.Equal(t, rep.Thread.ID, binding.ThreadID)
		}
		svc.Relay.ThreadReply(rep)
	}
	handled, err := svc.PostFromChannel("telegram", "new-chat", "hello", nil)
	require.NoError(t, err)
	require.True(t, handled)
	assert.Equal(t, "new-chat", sink.next(t).chatID)
}

// Unbinding one chat removes only its binding; another chat bound to the same
// project keeps receiving. Unbinding again is a no-op.
func TestUnbindChannelRemovesOnlyThatChat(t *testing.T) {
	f, svc, sink := channelFixture(t)
	_, err := svc.BindChannel("telegram", "a", "", "", f.project.ID)
	require.NoError(t, err)
	_, err = svc.BindChannel("telegram", "b", "", "", f.project.ID)
	require.NoError(t, err)

	b, err := svc.UnbindChannel("telegram", "a")
	require.NoError(t, err)
	require.NotNil(t, b)
	assert.Equal(t, f.project.MainThreadID, b.ThreadID)
	_, err = svc.Store.GetChannelBinding("telegram", "a")
	assert.ErrorIs(t, err, db.ErrNotFound)
	// The Web's binding list reads ListChannelBindings: the unbound chat is gone
	// from it, the other chat stays.
	left, err := svc.Store.ListChannelBindings(db.BindingFilter{})
	require.NoError(t, err)
	var ids []string
	for _, row := range left {
		ids = append(ids, row.ChatID)
	}
	assert.NotContains(t, ids, "a")
	assert.Contains(t, ids, "b")

	// Idempotent: a second unbind reports nothing was bound.
	again, err := svc.UnbindChannel("telegram", "a")
	require.NoError(t, err)
	assert.Nil(t, again)

	// The unbound chat's message is not handled; the other chat's still is, and
	// the reply goes only to it.
	handled, err := svc.PostFromChannel("telegram", "a", "hello", nil)
	require.NoError(t, err)
	assert.False(t, handled)
	handled, err = svc.PostFromChannel("telegram", "b", "hello", nil)
	require.NoError(t, err)
	assert.True(t, handled)
	assert.Equal(t, "b", sink.next(t).chatID)
}

// A chat waiting to start in a folder can be unbound too (its row has a folder
// but no thread yet).
func TestUnbindChannelRemovesAFolderPendingBinding(t *testing.T) {
	_, svc, _ := channelFixture(t)
	folder := realTempDir(t)
	require.NoError(t, svc.ChannelToFolder("telegram", "p", "", folder, "", false))
	_, err := svc.Store.GetChannelBinding("telegram", "p")
	require.NoError(t, err)

	b, err := svc.UnbindChannel("telegram", "p")
	require.NoError(t, err)
	require.NotNil(t, b)
	assert.NotEmpty(t, b.Folder)
	_, err = svc.Store.GetChannelBinding("telegram", "p")
	assert.ErrorIs(t, err, db.ErrNotFound)
}
