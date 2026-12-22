package harness

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project"
)

// U1: the user tells a thread something directly, outside the project
// conversation. The thread's next report reaches the coordinator with those
// words attached as the user's own, so the coordinator can tell a thread that
// acted on the user's word from one that acted on its own. Only what came
// after the thread's previous report is attached.
func TestReportCarriesWhatTheUserToldTheThreadDirectly(t *testing.T) {
	w := New(t, Options{Files: projectsRepo, Brain: quietStart(endTool), Actor: Diligent("done")})
	checkIns := func() []string {
		var out []string
		for _, r := range w.Requests() {
			if r.CheckIn() {
				// The report's own event, before the check-in note.
				out = append(out, r.Prompt[strings.LastIndex(r.Prompt, `<event source="thread"`):])
			}
		}
		return out
	}

	w.Say("Add an end-of-turn tool.")
	th := w.ThreadIs(endTool, db.ThreadReady)
	w.Quiet()
	require.Len(t, checkIns(), 1)
	assert.NotContains(t, checkIns()[0], "<user_said", "nothing was said to the thread yet")

	_, err := w.Threads.Send(t.Context(), th.ID, "Merge it, squash please.", project.Source{}, nil)
	require.NoError(t, err)
	w.Eventually("the second report", func() bool { return len(checkIns()) == 2 })
	w.Quiet()
	second := checkIns()[1]
	assert.Contains(t, second, `<user_said msg="`)
	assert.Contains(t, second, `via="web"`)
	assert.Contains(t, second, ">Merge it, squash please.</user_said>")

	// The coordinator's own message to the thread is not the user's.
	_, err = w.Threads.Send(t.Context(), th.ID, "Carry on.", project.Source{Kind: db.SourceThread, Ref: w.Project.MainThreadID}, nil)
	require.NoError(t, err)
	w.Eventually("the third report", func() bool { return len(checkIns()) == 3 })
	w.Quiet()
	assert.NotContains(t, checkIns()[2], "<user_said", "what the user said before the last report is not attached again")
}
