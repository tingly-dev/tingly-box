package project

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// reopenFixture is a project whose threads finish at once, the coordinator's
// MCP client, and what each thread turn was told.
type reopenFixture struct {
	*testFixture
	svc  *Service
	cs   *mcp.ClientSession
	user *db.ThreadEvent
	mu   sync.Mutex
	said []string
}

func newReopenFixture(t *testing.T, autoReopen bool) *reopenFixture {
	t.Helper()
	fx := &reopenFixture{}
	f, svc := newServiceFixture(t, testHost{}, func(turn *enginetest.Turn) error {
		fx.mu.Lock()
		fx.said = append(fx.said, turn.Prompt)
		fx.mu.Unlock()
		turn.Say("done", 1, 1)
		return nil
	}, nil)
	if autoReopen {
		p, err := svc.Store.GetProject(f.project.ID)
		require.NoError(t, err)
		p.AutoReopen = true
		require.NoError(t, svc.Store.SaveProject(p))
	}
	cs, _ := connectTools(t, svc, f.project.MainThreadID, false)
	user := svc.Coordinator.addEvent(f.project.ID, &db.ThreadEvent{Kind: db.EvUser, Content: "open it up again and finish it"})
	fx.testFixture, fx.svc, fx.cs, fx.user = f, svc, cs, user
	return fx
}

func (f *reopenFixture) start(t *testing.T, task string) *db.Thread {
	t.Helper()
	th, err := f.svc.Threads.Start(context.Background(), f.project, StartSpec{Task: task, Repo: "none"})
	require.NoError(t, err)
	return th
}

func (f *reopenFixture) call(t *testing.T, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := f.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	require.NoError(t, err)
	var text []string
	for _, c := range res.Content {
		text = append(text, c.(*mcp.TextContent).Text)
	}
	return strings.Join(text, "\n"), res.IsError
}

func (f *reopenFixture) prompts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.said...)
}

func (f *reopenFixture) status(t *testing.T, id string) string {
	t.Helper()
	th, err := f.store.GetThread(id)
	require.NoError(t, err)
	return th.Status
}

// reopenCard is the newest proposal card of the conversation that offers a
// reopen, with its payload.
func (f *reopenFixture) reopenCard(t *testing.T) *db.ThreadEvent {
	t.Helper()
	events, err := f.store.ListThreadEvents(f.project.MainThreadID)
	require.NoError(t, err)
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Kind == db.EvSuggestions && strings.Contains(events[i].Payload, `"reopen"`) {
			return &events[i]
		}
	}
	t.Fatal("no reopen card in the conversation")
	return nil
}

func (f *reopenFixture) notes(t *testing.T, id string) []string {
	t.Helper()
	events, err := f.store.ListThreadEvents(id)
	require.NoError(t, err)
	var out []string
	for _, e := range events {
		if e.Kind == db.EvSystem {
			out = append(out, e.Content)
		}
	}
	return out
}

func TestReopenThreadAsksOnACardAndTheCardContinuesTheThread(t *testing.T) {
	f := newReopenFixture(t, false)
	th := f.start(t, "done")
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	_, err := f.svc.Threads.Resolve(th.ID)
	require.NoError(t, err)

	out, isErr := f.call(t, "reopen_thread", map[string]any{
		"thread_id": th.ID[:8], "message": "Add the dot back.", "cite": []string{f.user.ID[:8]},
		"new_thread": map[string]any{"title": "Drop the title dot", "task": "Remove the dot from the title.", "repo": "none"}})
	require.False(t, isErr, out)
	assert.Contains(t, out, "asked the user")
	assert.Equal(t, db.ThreadResolved, f.status(t, th.ID), "nothing is reopened before the user picks")

	card := f.reopenCard(t)
	assert.Contains(t, card.Payload, `"seq":`)
	assert.Contains(t, card.Payload, "Add the dot back.")
	assert.Contains(t, card.Payload, "quoted by the system", "the cited words travel with the message")
	assert.Len(t, f.prompts(), 1, "only its first task ran; nothing reached it from the card")

	_, err = f.svc.Coordinator.PerformCardAction(context.Background(), f.project.MainThreadID, card.ID, ActionReopen, nil, Source{})
	require.NoError(t, err)
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	require.Eventually(t, func() bool {
		for _, p := range f.prompts() {
			if strings.Contains(p, "Add the dot back.") {
				return true
			}
		}
		return false
	}, 5*time.Second, 10*time.Millisecond, "the message reached the reopened thread")
	card2 := f.reopenCard(t)
	assert.Contains(t, card2.Payload, `"done":true`)
	assert.Contains(t, strings.Join(f.notes(t, th.ID), "\n"), "Reopened")
}

func TestReopenCardCanBeDismissed(t *testing.T) {
	f := newReopenFixture(t, false)
	th := f.start(t, "done")
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	_, err := f.svc.Threads.Resolve(th.ID)
	require.NoError(t, err)

	_, isErr := f.call(t, "reopen_thread", map[string]any{"thread_id": th.ID[:8], "message": "More.",
		"new_thread": map[string]any{"title": "Start over", "task": "Do it again.", "repo": "none"}})
	require.False(t, isErr)

	card := f.reopenCard(t)
	_, err = f.svc.Coordinator.PerformCardAction(context.Background(), f.project.MainThreadID, card.ID, ActionDismiss, nil, Source{})
	require.NoError(t, err)
	after := f.reopenCard(t)
	assert.Contains(t, after.Payload, `"dismissed":true`)
	assert.Equal(t, db.ThreadResolved, f.status(t, th.ID))
	assert.Len(t, f.prompts(), 1, "the follow-up never ran")
}

// The card offers all three choices, and the fresh thread is required so
// "use new" is always there.
func TestReopenThreadNeedsANewThreadToOffer(t *testing.T) {
	f := newReopenFixture(t, false)
	th := f.start(t, "done")
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	_, err := f.svc.Threads.Resolve(th.ID)
	require.NoError(t, err)
	out, isErr := f.call(t, "reopen_thread", map[string]any{"thread_id": th.ID[:8], "message": "More."})
	assert.True(t, isErr)
	assert.Contains(t, out, "new_thread")
	assert.Equal(t, db.ThreadResolved, f.status(t, th.ID))
}

// The new-thread alternative rides on the same card, and starting it leaves
// the resolved thread alone.
func TestReopenCardOffersANewThreadInstead(t *testing.T) {
	f := newReopenFixture(t, false)
	th := f.start(t, "done")
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	_, err := f.svc.Threads.Resolve(th.ID)
	require.NoError(t, err)

	out, isErr := f.call(t, "reopen_thread", map[string]any{
		"thread_id": th.ID[:8], "message": "Add the dot back.",
		"new_thread": map[string]any{"title": "Drop the title dot", "task": "Remove the dot from the title.", "repo": "none"}})
	require.False(t, isErr, out)
	card := f.reopenCard(t)
	assert.Contains(t, card.Payload, "Drop the title dot")
	assert.Contains(t, card.Payload, `"id":"reopen"`)
	assert.Contains(t, card.Payload, `"id":"start"`)
	assert.Contains(t, card.Payload, `"id":"dismiss"`)

	_, err = f.svc.Coordinator.PerformCardAction(context.Background(), f.project.MainThreadID, card.ID, ActionStart, []int{0}, Source{})
	require.NoError(t, err)
	assert.Equal(t, db.ThreadResolved, f.status(t, th.ID), "the old thread stays resolved")
	threads, err := f.store.ListThreads(f.project.ID)
	require.NoError(t, err)
	found := false
	for _, o := range threads {
		if o.Title == "Drop the title dot" && o.ID != th.ID {
			found = true
		}
	}
	assert.True(t, found, "the new thread started")
}

func TestReopenThreadWithAutoReopenSkipsTheCard(t *testing.T) {
	f := newReopenFixture(t, true)
	th := f.start(t, "done")
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	_, err := f.svc.Threads.Resolve(th.ID)
	require.NoError(t, err)

	out, isErr := f.call(t, "reopen_thread", map[string]any{"thread_id": th.ID[:8], "message": "Add the dot back.",
		"new_thread": map[string]any{"title": "Start over", "task": "Do it again.", "repo": "none"}})
	require.False(t, isErr, out)
	assert.Contains(t, out, "reopened")
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	require.Eventually(t, func() bool {
		for _, p := range f.prompts() {
			if strings.Contains(p, "Add the dot back.") {
				return true
			}
		}
		return false
	}, 5*time.Second, 10*time.Millisecond)
	events, err := f.store.ListThreadEvents(f.project.MainThreadID)
	require.NoError(t, err)
	for _, e := range events {
		assert.NotContains(t, e.Payload, `"reopen"`, "no card with auto-reopen on")
	}
}

func TestReopenThreadLeavesAnOpenThreadAlone(t *testing.T) {
	f := newReopenFixture(t, false)
	th := f.start(t, "done")
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	out, isErr := f.call(t, "reopen_thread", map[string]any{"thread_id": th.ID[:8], "message": "More.",
		"new_thread": map[string]any{"title": "Start over", "task": "Do it again.", "repo": "none"}})
	require.False(t, isErr, out)
	assert.Contains(t, out, "already open")
	assert.Len(t, f.prompts(), 1, "nothing new ran")
}

func TestReopenThreadRefusesAForgedCite(t *testing.T) {
	f := newReopenFixture(t, false)
	th := f.start(t, "done")
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	_, err := f.svc.Threads.Resolve(th.ID)
	require.NoError(t, err)
	out, isErr := f.call(t, "reopen_thread", map[string]any{"thread_id": th.ID[:8], "message": "More.", "cite": []string{"nope"},
		"new_thread": map[string]any{"title": "Start over", "task": "Do it again.", "repo": "none"}})
	assert.True(t, isErr)
	assert.Contains(t, out, "not one of the user's own recent messages")
	assert.Equal(t, db.ThreadResolved, f.status(t, th.ID))
}

func TestMessageThreadNamesReopenOnAResolvedThread(t *testing.T) {
	f := newReopenFixture(t, false)
	th := f.start(t, "done")
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	_, err := f.svc.Threads.Resolve(th.ID)
	require.NoError(t, err)
	out, isErr := f.call(t, "message_thread", map[string]any{"thread_id": th.ID[:8], "message": "one more thing"})
	assert.True(t, isErr)
	assert.Contains(t, out, "call reopen_thread")
}

// An archived thread is the user's to manage: naming it answers that it is
// archived, no tool acts on it, and it is neither listed nor in the thread
// list of the coordinator's input.
func TestTheCoordinatorCannotTouchAnArchivedThread(t *testing.T) {
	f := newReopenFixture(t, false)
	th := f.start(t, "done")
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	other := f.start(t, "done")
	waitStatus(t, f.store, other.ID, db.ThreadIdle)
	_, err := f.svc.Threads.ArchiveSession(th.ID)
	require.NoError(t, err)

	id, cite := th.ID[:8], []string{f.user.ID[:8]}
	calls := map[string]map[string]any{
		"get_thread":     {"thread_id": id},
		"message_thread": {"thread_id": id, "message": "hi"},
		"stop_thread":    {"thread_id": id, "cite": cite},
		"resolve_thread": {"thread_id": id, "cite": cite},
		"reopen_thread":  {"thread_id": id, "message": "hi", "new_thread": map[string]any{"title": "New", "task": "Do it.", "repo": "none"}},
		"rename_thread":  {"thread_id": id, "title": "New title"},
	}
	for name, args := range calls {
		out, isErr := f.call(t, name, args)
		assert.True(t, isErr, name)
		assert.Contains(t, out, "is archived: only the user can restore it", name)
	}
	out, _ := f.call(t, "list_threads", map[string]any{})
	assert.NotContains(t, out, threadName(th))
	assert.Contains(t, out, threadName(other))

	all, err := f.store.ListThreads(f.project.ID)
	require.NoError(t, err)
	prompt := coordinatorContext(f.svc.Layout, f.project, all, th.CreatedAt)
	assert.NotContains(t, prompt, threadName(th))
	assert.Contains(t, prompt, threadName(other))
}

// handoff is a thread that rests with its branch pushed, as after a merge: a
// merged PR of it is recorded and origin has the branch.
func (f *reopenFixture) handoff(t *testing.T) *db.Thread {
	t.Helper()
	th, err := f.svc.Threads.Start(context.Background(), f.project, StartSpec{Task: "done"})
	require.NoError(t, err)
	th = waitStatus(t, f.store, th.ID, db.ThreadIdle)
	require.NotEmpty(t, th.Branch)
	remote := t.TempDir()
	run(t, remote, "git", "init", "-q", "--bare", "-b", "main")
	run(t, f.repo, "git", "remote", "add", "origin", remote)
	run(t, f.repo, "git", "push", "-q", "origin", th.Branch)
	run(t, f.repo, "git", "fetch", "-q", "origin")
	require.NoError(t, f.store.UpdateThreadLinks(th.ID, func([]db.ThreadLink) []db.ThreadLink {
		return []db.ThreadLink{{Kind: db.LinkPR, Number: 7, State: db.LinkStateMerged, Head: th.Branch}}
	}))
	return th
}

func TestResolveThreadNeedsTheUsersWordsOrAFinishedHandoff(t *testing.T) {
	resolve := func(t *testing.T, mutate func(f *reopenFixture, th *db.Thread)) (string, bool, string) {
		f := newReopenFixture(t, false)
		th := f.handoff(t)
		if mutate != nil {
			mutate(f, th)
		}
		out, isErr := f.call(t, "resolve_thread", map[string]any{"thread_id": th.ID[:8]})
		return out, isErr, f.status(t, th.ID)
	}

	out, isErr, status := resolve(t, nil)
	assert.False(t, isErr, out)
	assert.Equal(t, "resolved", out)
	assert.Equal(t, db.ThreadResolved, status)

	refused := map[string]struct {
		mutate func(f *reopenFixture, th *db.Thread)
		gap    string
	}{
		"no merged PR": {func(f *reopenFixture, th *db.Thread) {
			require.NoError(t, f.store.UpdateThreadLinks(th.ID, func([]db.ThreadLink) []db.ThreadLink { return nil }))
		}, "no merged PR of this thread's branch is recorded"},
		"a merged PR of another branch": {func(f *reopenFixture, th *db.Thread) {
			require.NoError(t, f.store.UpdateThreadLinks(th.ID, func(l []db.ThreadLink) []db.ThreadLink { l[0].Head = "tp/other"; return l }))
		}, "no merged PR of this thread's branch is recorded"},
		"another PR still open": {func(f *reopenFixture, th *db.Thread) {
			require.NoError(t, f.store.UpdateThreadLinks(th.ID, func(l []db.ThreadLink) []db.ThreadLink {
				return append(l, db.ThreadLink{Kind: db.LinkPR, Number: 8, State: db.LinkStateOpen, Head: "tp/x"})
			}))
		}, "PR #8 is still open"},
		"a commit after the merge": {func(f *reopenFixture, th *db.Thread) {
			run(t, th.Cwd, "git", "commit", "-q", "--allow-empty", "-m", "later")
		}, "1 commit after the merge"},
		"uncommitted changes": {func(f *reopenFixture, th *db.Thread) {
			// The worktree is read live: the stored flag alone would not do.
			run(t, th.Cwd, "git", "commit", "-q", "--allow-empty", "-m", "prep")
			require.NoError(t, os.WriteFile(filepath.Join(th.Cwd, "dirty.txt"), []byte("x\n"), 0o644))
		}, "uncommitted changes"},
	}
	for name, c := range refused {
		t.Run(name, func(t *testing.T) {
			out, isErr, status := resolve(t, c.mutate)
			assert.True(t, isErr, out)
			assert.Contains(t, out, c.gap)
			assert.NotEqual(t, db.ThreadResolved, status)
		})
	}
}

// With the user's own words, a thread the check would refuse is resolved.
func TestResolveThreadWithCiteResolvesWhatTheCheckRefuses(t *testing.T) {
	f := newReopenFixture(t, false)
	th := f.handoff(t)
	run(t, th.Cwd, "git", "commit", "-q", "--allow-empty", "-m", "later")
	out, isErr := f.call(t, "resolve_thread", map[string]any{"thread_id": th.ID[:8]})
	assert.True(t, isErr)
	assert.Contains(t, out, "commit after the merge")
	assert.Equal(t, db.ThreadIdle, f.status(t, th.ID))

	out, isErr = f.call(t, "resolve_thread", map[string]any{"thread_id": th.ID[:8], "cite": []string{f.user.ID[:8]}})
	require.False(t, isErr, out)
	assert.Equal(t, "resolved", out)
	assert.Equal(t, db.ThreadResolved, f.status(t, th.ID))
}
