package project

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/coordtest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// No style is the default: the agent writes as it would anyway, and nothing
// is added to its prompt.
func TestOutputStyleIsOffByDefault(t *testing.T) {
	p := &db.Project{}
	assert.Empty(t, OutputStyleFor(p, OutputStyleForThreads))
	assert.Empty(t, OutputStyleFor(p, OutputStyleForCoordinator))
}

// A preset's text, or the project's own, wrapped so the agent knows it shapes
// how it writes and not what its rules say a message must hold.
func TestOutputStyleForEachPresetAndCustom(t *testing.T) {
	for _, preset := range OutputStylePresets() {
		require.NotEmpty(t, preset.Text, preset.ID)
		got := OutputStyleFor(&db.Project{OutputStyle: preset.ID}, OutputStyleForThreads)
		assert.Contains(t, got, preset.Text, preset.ID)
		assert.True(t, strings.HasPrefix(got, "<output_style>"), preset.ID)
	}
	got := OutputStyleFor(&db.Project{OutputStyle: OutputStyleCustom, OutputStyleText: "Answer in haiku."}, OutputStyleForThreads)
	assert.Contains(t, got, "Answer in haiku.")
	assert.Contains(t, got, "still")
	assert.Empty(t, OutputStyleFor(&db.Project{OutputStyle: OutputStyleCustom}, OutputStyleForThreads), "custom with no text is no style")
	assert.Empty(t, OutputStyleFor(&db.Project{OutputStyle: "gone"}, OutputStyleForThreads), "an unknown preset is no style")
}

// The style can be for the threads only, the coordinator only, or both.
func TestOutputStyleScope(t *testing.T) {
	both := &db.Project{OutputStyle: OutputStyleConcise}
	assert.NotEmpty(t, OutputStyleFor(both, OutputStyleForThreads))
	assert.NotEmpty(t, OutputStyleFor(both, OutputStyleForCoordinator))

	threads := &db.Project{OutputStyle: OutputStyleConcise, OutputStyleScope: OutputStyleScopeThreads}
	assert.NotEmpty(t, OutputStyleFor(threads, OutputStyleForThreads))
	assert.Empty(t, OutputStyleFor(threads, OutputStyleForCoordinator))

	coord := &db.Project{OutputStyle: OutputStyleConcise, OutputStyleScope: OutputStyleScopeCoordinator}
	assert.Empty(t, OutputStyleFor(coord, OutputStyleForThreads))
	assert.NotEmpty(t, OutputStyleFor(coord, OutputStyleForCoordinator))
}

func TestSetOutputStyleChecksItsInput(t *testing.T) {
	f, svc := newServiceFixture(t, testHost{}, nil, nil)
	p := f.project

	require.ErrorContains(t, svc.SetOutputStyle(p, "chatty", "", ""), "unknown output style")
	require.ErrorContains(t, svc.SetOutputStyle(p, OutputStyleConcise, "", "everyone"), "unknown output style scope")
	require.ErrorContains(t, svc.SetOutputStyle(p, OutputStyleCustom, "  ", ""), "custom output style needs")
	require.ErrorContains(t, svc.SetOutputStyle(p, OutputStyleCustom, strings.Repeat("x", MaxOutputStyleText+1), ""), "more than")

	require.NoError(t, svc.SetOutputStyle(p, OutputStyleCustom, "  Answer in haiku.\n", OutputStyleScopeThreads))
	got, err := svc.Store.GetProject(p.ID)
	require.NoError(t, err)
	assert.Equal(t, OutputStyleCustom, got.OutputStyle)
	assert.Equal(t, "Answer in haiku.", got.OutputStyleText)
	assert.Equal(t, OutputStyleScopeThreads, got.OutputStyleScope)

	// A preset keeps the custom text, so switching back does not lose it.
	require.NoError(t, svc.SetOutputStyle(got, OutputStyleReport, "Answer in haiku.", ""))
	got, err = svc.Store.GetProject(p.ID)
	require.NoError(t, err)
	assert.Equal(t, OutputStyleReport, got.OutputStyle)
	assert.Equal(t, "Answer in haiku.", got.OutputStyleText)
	assert.Equal(t, "", got.OutputStyleScope)
}

// The coordinator runs with the style from its next turn, after its system
// prompt, and the conversation notes the change.
func TestCoordinatorRunsWithTheOutputStyleFromTheNextTurn(t *testing.T) {
	var seen prompts
	f, svc := newServiceFixture(t, testHost{}, nil, func(c *coordtest.Turn) error { seen.add(c); c.Reply("answer"); return nil })
	lastStyle := func() string {
		var got string
		for _, l := range f.agent.Launches() {
			if coordtest.IsCoordinator(l) {
				got = l.OutputStyle
			}
		}
		return got
	}

	_, err := svc.Coordinator.Post(f.project.ID, "one", nil, Source{})
	require.NoError(t, err)
	require.Eventually(t, settled(f, svc, 1, &seen), 5*time.Second, 10*time.Millisecond)
	require.Empty(t, lastStyle())

	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	require.NoError(t, svc.SetOutputStyle(p, OutputStyleConcise, "", ""))

	_, err = svc.Coordinator.Post(f.project.ID, "two", nil, Source{})
	require.NoError(t, err)
	require.Eventually(t, settled(f, svc, 2, &seen), 5*time.Second, 10*time.Millisecond)
	assert.Contains(t, lastStyle(), presetText(OutputStyleConcise))

	events, err := f.store.ListThreadEvents(f.project.MainThreadID)
	require.NoError(t, err)
	var noted bool
	for _, e := range events {
		noted = noted || (e.Kind == db.EvSystem && strings.Contains(e.Content, "output style"))
	}
	assert.True(t, noted, "the conversation shows the settings change")
}

// A thread runs with the style; a folder session has no project rules and
// gets none.
func TestThreadRunsWithTheOutputStyle(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("Done.", 4, 2)
		return nil
	})
	f.project.OutputStyle = OutputStyleReport
	require.NoError(t, f.store.SaveProject(f.project))

	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Title: "Write notes", Task: "write notes", Origin: "coordinator"})
	require.NoError(t, err)
	f.report(t)
	spec := f.agent.Launches()[0]
	assert.Equal(t, th.SessionID, spec.SessionID)
	assert.Contains(t, spec.OutputStyle, presetText(OutputStyleReport))
	assert.NotContains(t, spec.AppendSystemPrompt, presetText(OutputStyleReport), "the style travels on its own, for the agent's adapter to place")

	folder := realTempDir(t)
	s, err := f.startFolder(folder, FolderThreadSpec{Task: "what is here?"})
	require.NoError(t, err)
	waitStatus(t, f.store, s.ID, db.ThreadIdle)
	for _, l := range f.agent.Launches() {
		if l.SessionID == s.SessionID {
			assert.Empty(t, l.OutputStyle)
		}
	}
}

// A fork starts with the source's style.
func TestForkKeepsTheOutputStyle(t *testing.T) {
	f, svc := newServiceFixture(t, testHost{}, nil, nil)
	src := f.project
	require.NoError(t, svc.SetOutputStyle(src, OutputStyleCustom, "Answer in haiku.", OutputStyleScopeCoordinator))
	fork, err := svc.Fork(src.ID, ForkOptions{Name: "Fork"})
	require.NoError(t, err)
	got, err := svc.Store.GetProject(fork.ID)
	require.NoError(t, err)
	assert.Equal(t, OutputStyleCustom, got.OutputStyle)
	assert.Equal(t, "Answer in haiku.", got.OutputStyleText)
	assert.Equal(t, OutputStyleScopeCoordinator, got.OutputStyleScope)
}
