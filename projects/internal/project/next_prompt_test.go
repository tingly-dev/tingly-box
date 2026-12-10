package project

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/coordtest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// nextPromptLog collects the next_prompt events a project's stream carries.
type nextPromptLog struct {
	mu   sync.Mutex
	list []NextPrompt
}

func watchNextPrompts(t *testing.T, hub *Hub, projectID string) *nextPromptLog {
	t.Helper()
	ch, cancel := hub.Subscribe(projectID)
	t.Cleanup(cancel)
	l := &nextPromptLog{}
	go func() {
		for b := range ch {
			var ev struct {
				Type string     `json:"type"`
				Data NextPrompt `json:"data"`
			}
			if json.Unmarshal(b, &ev) == nil && ev.Type == EventNextPrompt {
				l.mu.Lock()
				l.list = append(l.list, ev.Data)
				l.mu.Unlock()
			}
		}
	}()
	return l
}

func (l *nextPromptLog) all() []NextPrompt {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]NextPrompt(nil), l.list...)
}

// wait returns the log once one of its events satisfies ok.
func (l *nextPromptLog) wait(t *testing.T, ok func(NextPrompt) bool) []NextPrompt {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, np := range l.all() {
			if ok(np) {
				return l.all()
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no such next_prompt event; got %+v", l.all())
	return nil
}

func enableSuggestions(t *testing.T, store *db.Store, p *db.Project) {
	t.Helper()
	p.PromptSuggestions = true
	require.NoError(t, store.SaveProject(p))
}

// With the project's switch on, a thread runs Claude Code with suggestions,
// and the one it writes after a turn reaches the page as a next_prompt event,
// not as a transcript entry. The thread's next turn takes it back.
func TestThreadNextPromptIsPublishedAndClearedByTheNextTurn(t *testing.T) {
	turns := make(chan struct{}, 4)
	f := newFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("fixed it", 1, 1)
		turn.Suggest("run the tests")
		turns <- struct{}{}
		return nil
	})
	enableSuggestions(t, f.store, f.project)
	log := watchNextPrompts(t, f.threads.hub, f.project.ID)
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Title: "Fix", Task: "Fix the bug", Origin: "user"})
	require.NoError(t, err)
	<-turns
	log.wait(t, func(np NextPrompt) bool { return np.ThreadID == th.ID && np.Text == "run the tests" })
	require.True(t, f.agent.Launches()[0].PromptSuggestions, "thread launched without suggestions")
	require.Equal(t, "run the tests", f.threads.NextPrompt(th.ID))

	events, err := f.store.ListThreadEvents(th.ID)
	require.NoError(t, err)
	for _, e := range events {
		require.NotContains(t, e.Content, "run the tests", "the suggestion was saved in the transcript")
	}

	waitIdle(t, f.store, th.ID)
	n := len(log.all())
	_, err = f.threads.Send(context.Background(), th.ID, "run the tests", Source{}, nil)
	require.NoError(t, err)
	<-turns
	got := log.wait(t, func(np NextPrompt) bool { return np.ThreadID == th.ID && np.Text == "" })
	require.Greater(t, len(got), n)
}

// Off, the default: Claude Code is not asked for suggestions, and a stray one
// (from a process started before the switch went off) is not shown.
func TestThreadNextPromptOffByDefault(t *testing.T) {
	turns := make(chan struct{}, 2)
	f := newFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("fixed it", 1, 1)
		turn.Suggest("run the tests")
		turns <- struct{}{}
		return nil
	})
	require.False(t, f.project.PromptSuggestions)
	log := watchNextPrompts(t, f.threads.hub, f.project.ID)
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Title: "Fix", Task: "Fix the bug", Origin: "user"})
	require.NoError(t, err)
	<-turns
	waitIdle(t, f.store, th.ID)
	require.False(t, f.agent.Launches()[0].PromptSuggestions)
	time.Sleep(50 * time.Millisecond)
	for _, np := range log.all() {
		require.Empty(t, np.Text, "a suggestion was shown with the switch off")
	}
	require.Empty(t, f.threads.NextPrompt(th.ID))
}

// The coordinator's suggestion is shown after a turn the user started. After
// a turn a thread's report started, a prediction of what the user types next
// answers nobody, so none is shown.
func TestCoordinatorNextPromptOnlyAfterTheUsersTurn(t *testing.T) {
	reports := make(chan struct{}, 4)
	f, svc := newServiceFixture(t, testHost{}, func(turn *enginetest.Turn) error {
		turn.Say("done", 1, 1)
		return nil
	}, func(c *coordtest.Turn) error {
		if c.FromUser() {
			c.Reply("I can start a thread for that.")
			c.Suggest("start it")
			return nil
		}
		c.Reply(noUpdate)
		c.Suggest("from a report")
		reports <- struct{}{}
		return nil
	})
	enableSuggestions(t, f.store, f.project)
	main := mainThread(t, f.store, f.project.ID)
	log := watchNextPrompts(t, f.threads.hub, f.project.ID)

	_, err := svc.Coordinator.Post(f.project.ID, "Fix the login bug", nil, Source{})
	require.NoError(t, err)
	log.wait(t, func(np NextPrompt) bool { return np.ThreadID == main && np.Text == "start it" })
	launches := f.agent.Launches()
	require.True(t, launches[len(launches)-1].PromptSuggestions, "coordinator launched without suggestions")

	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Title: "Fix", Task: "Fix it", Origin: "coordinator"})
	require.NoError(t, err)
	_, err = svc.Coordinator.NotifyFromThread(context.Background(), th, "done, PR is up")
	require.NoError(t, err)
	select {
	case <-reports:
	case <-time.After(5 * time.Second):
		t.Fatal("the report started no coordinator turn")
	}
	time.Sleep(100 * time.Millisecond)
	for _, np := range log.all() {
		require.NotEqual(t, "from a report", np.Text)
	}
	require.NotEqual(t, "from a report", f.threads.NextPrompt(main))
}

func waitIdle(t *testing.T, store *db.Store, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		th, err := store.GetThread(id)
		require.NoError(t, err)
		if th.Status != db.ThreadWorking {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("thread still working")
}
