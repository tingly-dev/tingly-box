package project

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// Claude Code 2.1.337 follows up once per finished background task; after a
// subagent's hand-back the second follow-up often ends without a word. Found
// by the live harness journey `subagent` (an empty report and a second
// check-in to the coordinator).

func reportEvents(t *testing.T, f *testFixture, threadID string) []string {
	t.Helper()
	evs, err := f.store.ListThreadEvents(threadID)
	require.NoError(t, err)
	var out []string
	for _, e := range evs {
		if e.Kind == db.EvReport {
			out = append(out, e.Content)
		}
	}
	return out
}

// followUp settles a turn Claude started by itself, as turnEnded does for an
// unsolicited end.
func followUp(f *testFixture, threadID, text string) {
	f.threads.settle(threadID, engine.TurnEnd{Unsolicited: true}, outcomeDone, &turnTally{text: text})
}

func TestAnEmptyFollowUpTurnReportsNothing(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("The helper found 2 files.", 1, 1)
		return nil
	})
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "count"})
	require.NoError(t, err)
	assert.Equal(t, "The helper found 2 files.", f.report(t).Text)

	followUp(f, th.ID, "  ")
	f.noReport(t, 200*time.Millisecond)
	assert.Equal(t, []string{"The helper found 2 files."}, reportEvents(t, f, th.ID), "no empty report in the thread either")
	got, err := f.store.GetThread(th.ID)
	require.NoError(t, err)
	assert.Equal(t, "The helper found 2 files.", got.LastReport)
	assert.Equal(t, 2, got.Turns, "the turn still counts")
}

func TestAFollowUpTurnWithSomethingToSayReports(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("Started the review.", 1, 1)
		return nil
	})
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "review"})
	require.NoError(t, err)
	f.report(t)

	followUp(f, th.ID, "The review found one bug.")
	rep := f.report(t)
	assert.Equal(t, ReportFinished, rep.Kind)
	assert.Equal(t, "The review found one bug.", rep.Text)
	assert.Equal(t, []string{"Started the review.", "The review found one bug."}, reportEvents(t, f, th.ID))
}

// A report held for background tasks is not lost when the follow-up that
// replaces it says nothing: the held one goes out instead.
func TestAnEmptyFollowUpLetsTheHeldReportGo(t *testing.T) {
	f, tasks := backgroundFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("A helper is counting.", 1, 1)
		return nil
	})
	tasks.Store(1)
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Task: "count"})
	require.NoError(t, err)
	waitFirstTurn(t, f, th.ID)
	f.noReport(t, 100*time.Millisecond)

	tasks.Store(0)
	followUp(f, th.ID, "")
	rep := f.report(t)
	assert.Equal(t, "A helper is counting.", rep.Text)
	f.noReport(t, 200*time.Millisecond)
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
}
