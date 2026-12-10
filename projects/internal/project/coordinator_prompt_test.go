package project

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/coordtest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// A project's own coordinator prompt replaces the built-in one from the next
// turn: the resident process is relaunched with it. Setting the built-in text
// back, or nothing, follows the built-in prompt again.
func TestCoordinatorPromptIsTheProjectsOwnFromTheNextTurn(t *testing.T) {
	var seen prompts
	f, svc := newServiceFixture(t, testHost{}, nil, func(c *coordtest.Turn) error { seen.add(c); c.Reply("answer"); return nil })
	lastPrompt := func() string {
		var got string
		for _, l := range f.agent.Launches() {
			if coordtest.IsCoordinator(l) {
				got = l.CustomSystemPrompt
			}
		}
		return got
	}

	_, err := svc.Coordinator.Post(f.project.ID, "one", nil, Source{})
	require.NoError(t, err)
	require.Eventually(t, settled(f, svc, 1, &seen), 5*time.Second, 10*time.Millisecond)
	require.Equal(t, DefaultCoordinatorPrompt(), lastPrompt())

	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	require.NoError(t, svc.SetCoordinatorPrompt(p, "  You coordinate this project, tersely.\n"))
	p, err = f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	require.Equal(t, "You coordinate this project, tersely.", p.CoordinatorPrompt)

	_, err = svc.Coordinator.Post(f.project.ID, "two", nil, Source{})
	require.NoError(t, err)
	require.Eventually(t, settled(f, svc, 2, &seen), 5*time.Second, 10*time.Millisecond)
	require.Equal(t, "You coordinate this project, tersely.", lastPrompt(), "the process was relaunched with the new prompt")

	events, err := f.store.ListThreadEvents(f.project.MainThreadID)
	require.NoError(t, err)
	var noted bool
	for _, e := range events {
		noted = noted || (e.Kind == db.EvSystem && strings.Contains(e.Content, "coordinator system prompt"))
	}
	require.True(t, noted, "the conversation shows the settings change")

	require.NoError(t, svc.SetCoordinatorPrompt(p, DefaultCoordinatorPrompt()+"\n"))
	require.Empty(t, p.CoordinatorPrompt, "the built-in text follows the built-in prompt")
	require.Equal(t, DefaultCoordinatorPrompt(), CoordinatorPrompt(p))

	err = svc.SetCoordinatorPrompt(p, strings.Repeat("x", MaxCoordinatorPrompt+1))
	require.ErrorContains(t, err, "more than")
}
