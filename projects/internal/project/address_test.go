package project

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

func TestParseMention(t *testing.T) {
	for in, want := range map[string]struct {
		n    int
		rest string
		ok   bool
	}{
		"#2 add the edge case":   {2, "add the edge case", true},
		"#12 go\non":             {12, "go\non", true},
		"#3\nnewline body":       {3, "newline body", true},
		"  #3   spaced  ":        {3, "spaced", true},
		"#2":                     {0, "", false},
		"#0 nothing":             {0, "", false},
		"#3rd place":             {0, "", false},
		"#3, then":               {0, "", false},
		"# 3 heading":            {0, "", false},
		"see #3 for details":     {0, "", false},
		"fix this #3 now":        {0, "", false},
		"##3 text":               {0, "", false},
		"@2 add the edge case":   {0, "", false},
		"@#12 go\non":            {0, "", false},
		"@bot #3 hi":             {0, "", false},
		"@opus write the report": {0, "", false},
		"@0 nothing":             {0, "", false},
		"email me@2 later":       {0, "", false},
	} {
		n, rest, ok := parseMention(in)
		assert.Equal(t, want.ok, ok, in)
		assert.Equal(t, want.n, n, in)
		assert.Equal(t, want.rest, rest, in)
	}
}

// boundOf is the thread chat id is bound to.
func boundOf(t *testing.T, f *testFixture, chatID string) string {
	t.Helper()
	b, err := f.store.GetChannelBinding("telegram", chatID)
	require.NoError(t, err)
	return b.ThreadID
}

func TestMentionSendsOneMessageToThatThread(t *testing.T) {
	f, svc, sink := channelFixture(t)
	th := startWorker(t, f)
	waitQuiet(t, f, svc, th.ID)
	_, err := svc.BindChannel("telegram", "1", "", "", f.project.ID)
	require.NoError(t, err)

	handled, err := svc.PostFromChannel("telegram", "1", "#1 add the edge case", nil)
	require.NoError(t, err)
	require.True(t, handled)
	evs := userEvents(t, f.store, th.ID)
	assert.Equal(t, "add the edge case", evs[len(evs)-1].Content)
	assert.Equal(t, db.SourceIM, evs[len(evs)-1].Source)
	assert.Equal(t, f.project.MainThreadID, boundOf(t, f, "1"), "the chat stays where it was")
	got := sink.next(t).text
	assert.Contains(t, got, "Echo: ok", "the reply comes back as the coordinator's answer to the thread's report")
	assert.NotContains(t, got, "Finished:", "no folded line of its own")

	n := len(userEvents(t, f.store, th.ID))
	_, err = svc.PostFromChannel("telegram", "1", "#9 hello", nil)
	assert.ErrorIs(t, err, ErrNoSuchThread)
	assert.ErrorContains(t, err, "#9")
	assert.Len(t, userEvents(t, f.store, th.ID), n, "a missing number sends nothing to any thread")

	handled, err = svc.PostFromChannel("telegram", "1", "#1 and again", nil)
	require.NoError(t, err)
	require.True(t, handled)
	evs = userEvents(t, f.store, th.ID)
	assert.Equal(t, "and again", evs[len(evs)-1].Content, "#N is the way to address a thread")
}

func TestOldAtMentionDoesNotRouteToThread(t *testing.T) {
	f, svc, _ := channelFixture(t)
	th := startWorker(t, f)
	waitQuiet(t, f, svc, th.ID)
	_, err := svc.BindChannel("telegram", "1", "", "", f.project.ID)
	require.NoError(t, err)

	n := len(userEvents(t, f.store, th.ID))
	_, err = svc.PostFromChannel("telegram", "1", "@1 add the edge case", nil)
	require.NoError(t, err)
	_, err = svc.PostFromChannel("telegram", "1", "@9 hello", nil)
	require.NoError(t, err, "@9 is plain text, not a missing thread")
	assert.Len(t, userEvents(t, f.store, th.ID), n, "@N never reaches a thread")
}

func TestSessionByTitle(t *testing.T) {
	f, svc, _ := channelFixture(t)
	th := startWorker(t, f)
	waitQuiet(t, f, svc, th.ID)
	_, err := svc.BindChannel("telegram", "1", "", "", f.project.ID)
	require.NoError(t, err)

	_, reply, err := svc.ChannelCommand("telegram", "1", ChatSession, "work")
	require.NoError(t, err)
	assert.Contains(t, reply, "[#1 Worker]", "part of a title, any case")
	_, reply, err = svc.ChannelCommand("telegram", "1", ChatSession, "WORKER")
	require.NoError(t, err)
	assert.Contains(t, reply, "[#1 Worker]")
	_, _, err = svc.ChannelCommand("telegram", "1", ChatSession, "nothing like it")
	assert.ErrorIs(t, err, ErrNoSuchThread)
}

func TestSessionListsAndSwitches(t *testing.T) {
	f, svc, sink := channelFixture(t)
	th := startWorker(t, f)
	waitQuiet(t, f, svc, th.ID)
	_, err := svc.BindChannel("telegram", "1", "", "", f.project.ID)
	require.NoError(t, err)

	_, reply, err := svc.ChannelCommand("telegram", "1", ChatSession, "")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(reply, "#0 the project conversation (this chat)\n#1 Worker: idle\n"), reply)

	_, reply, err = svc.ChannelCommand("telegram", "1", ChatSession, "#1")
	require.NoError(t, err)
	assert.Equal(t, "This chat now talks to [#1 Worker]. /session 0 returns to the project conversation of Demo.", reply)
	assert.Equal(t, th.ID, boundOf(t, f, "1"))
	bindings, err := f.store.ListChannelBindings(db.BindingFilter{ProjectID: f.project.ID})
	require.NoError(t, err)
	require.Len(t, bindings, 1)
	assert.Equal(t, f.project.ID, bindings[0].TargetProjectID, "switching focus keeps the project binding")
	assert.Equal(t, th.ID, bindings[0].ThreadID)
	assert.Equal(t, th.Title, bindings[0].FocusTitle)

	// A plain message now goes to the worker, and its reply to this chat.
	_, err = svc.PostFromChannel("telegram", "1", "keep going", nil)
	require.NoError(t, err)
	assert.Equal(t, "ok\n\n[#1 Worker]", sink.next(t).text)
	waitQuiet(t, f, svc, th.ID)

	_, reply, err = svc.ChannelCommand("telegram", "1", ChatSession, "")
	require.NoError(t, err)
	assert.Contains(t, reply, "#1 Worker: idle (this chat)")

	_, reply, err = svc.ChannelCommand("telegram", "1", ChatSession, "0")
	require.NoError(t, err)
	assert.Equal(t, "This chat now talks to the project conversation of Demo.", reply)
	assert.Equal(t, f.project.MainThreadID, boundOf(t, f, "1"))
	bindings, err = f.store.ListChannelBindings(db.BindingFilter{ProjectID: f.project.ID})
	require.NoError(t, err)
	require.Len(t, bindings, 1)
	assert.Equal(t, f.project.ID, bindings[0].TargetProjectID)

	_, _, err = svc.ChannelCommand("telegram", "1", ChatSession, "7")
	assert.ErrorIs(t, err, ErrNoSuchThread)
	_, _, err = svc.ChannelCommand("telegram", "1", ChatSession, "no such title")
	assert.ErrorIs(t, err, ErrNoSuchThread)
}

func TestSessionListStarsAPinnedSession(t *testing.T) {
	f, svc, _ := channelFixture(t)
	th := startWorker(t, f)
	waitQuiet(t, f, svc, th.ID)
	_, err := svc.BindChannel("telegram", "1", "", "", f.project.ID)
	require.NoError(t, err)

	now := time.Now()
	_, err = svc.Threads.Pin(th.ID, &now)
	require.NoError(t, err)
	_, reply, err := svc.ChannelCommand("telegram", "1", ChatSession, "")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(reply, "#0 the project conversation (this chat)\n#1 Worker ⭐: idle"), reply,
		"a pinned session carries a star; a pin does not move it, so #0 still leads")

	_, err = svc.Threads.Pin(th.ID, nil)
	require.NoError(t, err)
	_, reply, err = svc.ChannelCommand("telegram", "1", ChatSession, "")
	require.NoError(t, err)
	assert.Contains(t, reply, "#1 Worker: idle")
}

func TestPendingFolderCanSelectAnExistingSession(t *testing.T) {
	f, svc, _ := channelFixture(t)
	session, err := f.startFolder(t.TempDir(), FolderThreadSpec{Task: "first"})
	require.NoError(t, err)
	waitStatus(t, f.store, session.ID, db.ThreadIdle)
	_, err = svc.BindChannel("telegram", "1", "", "", session.ProjectID)
	require.NoError(t, err)
	_, list, err := svc.ChannelCommand("telegram", "1", ChatSession, "")
	require.NoError(t, err)
	assert.Contains(t, list, "#1")
	_, _, err = svc.ChannelCommand("telegram", "1", ChatSession, "1")
	require.NoError(t, err)
	b, err := f.store.GetChannelBinding("telegram", "1")
	require.NoError(t, err)
	assert.Equal(t, session.ID, b.ThreadID)
	assert.Equal(t, session.ProjectID, b.TargetProjectID)
	assert.Empty(t, b.TargetThreadID, "focusing a session does not change a folder binding")
	assert.Empty(t, b.Folder)
}

func TestAResolvedThreadHandsItsChatsBackToItsParent(t *testing.T) {
	f, svc, _ := channelFixture(t)
	th := startWorker(t, f)
	waitQuiet(t, f, svc, th.ID)
	_, err := svc.BindChannel("telegram", "1", "", th.ID, "")
	require.NoError(t, err)

	_, err = f.threads.Resolve(th.ID)
	require.NoError(t, err)
	assert.Equal(t, f.project.MainThreadID, boundOf(t, f, "1"))

	_, reply, err := svc.ChannelCommand("telegram", "1", ChatSession, "1")
	require.NoError(t, err)
	assert.Contains(t, reply, "is done")
	assert.Equal(t, f.project.MainThreadID, boundOf(t, f, "1"), "a done thread is not focused")
}

func TestStopNamesAThread(t *testing.T) {
	started := make(chan struct{}, 2)
	f, svc, _ := channelFixtureWith(t, longScript(started))
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Title: "Long", Task: "long", Repo: "none", Origin: "coordinator"})
	require.NoError(t, err)
	<-started
	_, err = svc.BindChannel("telegram", "1", "", "", f.project.ID)
	require.NoError(t, err)

	_, reply, err := svc.ChannelCommand("telegram", "1", ChatStop, "#1")
	require.NoError(t, err)
	assert.Equal(t, "Stopped [#1 Long].", reply)
	waitStatus(t, f.store, th.ID, db.ThreadIdle)

	_, reply, err = svc.ChannelCommand("telegram", "1", ChatStop, "")
	require.NoError(t, err)
	assert.Contains(t, reply, "cannot be stopped", "without a number it is the project conversation")
}

// longScript says ok, except a prompt with "long" runs until stopped,
// signalling started first.
func longScript(started chan<- struct{}) func(turn *enginetest.Turn) error {
	return func(turn *enginetest.Turn) error {
		if strings.Contains(turn.Prompt, "long") {
			started <- struct{}{}
			<-turn.Ctx.Done()
			return turn.Ctx.Err()
		}
		turn.Say("ok", 1, 1)
		return nil
	}
}

func TestMatchThreadTitles(t *testing.T) {
	ths := []db.Thread{{Seq: 1, Title: "Fix login"}, {Seq: 2, Title: "Fix login page"}, {Seq: 3, Title: "Add login tests"}}
	seqs := func(q string) []int {
		var out []int
		for _, t := range matchThreadTitles(ths, q) {
			out = append(out, t.Seq)
		}
		return out
	}
	assert.Equal(t, []int{1}, seqs("fix LOGIN"), "exact beats prefix")
	assert.Equal(t, []int{1, 2}, seqs("fix"), "prefix, several")
	assert.Equal(t, []int{1, 2, 3}, seqs("login"), "part of the title")
	assert.Empty(t, seqs("zebra"))
}
