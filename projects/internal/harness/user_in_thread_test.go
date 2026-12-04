package harness

import (
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/coordtest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// U1: when the user steers a thread in the thread itself, the thread's next
// report says so with a count the system keeps (not the thread's word), and a
// coordinator message sent to it is answered with a reminder that the user
// is directing it. A coordinator-started thread nobody wrote to carries none.
func TestUserInThreadReachesTheCoordinatorAsAFact(t *testing.T) {
	var mu sync.Mutex
	var reports, results []string
	w := New(t, Options{
		Files: projectsRepo,
		Actor: Diligent("done"),
		Brain: func(c *coordtest.Turn) error {
			switch {
			case c.CheckIn():
				mu.Lock()
				reports = append(reports, c.InputEnvelope())
				n := len(reports)
				mu.Unlock()
				if n == 2 {
					out, _ := c.Call("message_thread", map[string]any{
						"thread_id": c.ThreadRef(endTool), "message": "This departs from the task; redo it as a tool."})
					mu.Lock()
					results = append(results, out)
					mu.Unlock()
				}
				c.Call("no_update", map[string]string{})
			default:
				startThread(c, endTool, "Add the no_update tool.")
				c.Reply("Started.")
			}
			return nil
		},
	})

	w.Say("Add an end-of-turn tool.")
	w.ThreadIs(endTool, db.ThreadReady)
	w.Quiet()
	w.SayInThread(endTool, "Make it a flag instead of a tool.")
	w.Eventually("second report", func() bool { mu.Lock(); defer mu.Unlock(); return len(reports) >= 2 })
	w.Quiet()

	mu.Lock()
	defer mu.Unlock()
	require.GreaterOrEqual(t, len(reports), 2)
	assert.NotContains(t, reports[0], "user_messages", "nobody wrote in the thread yet")
	assert.Contains(t, reports[1], `user_messages="1"`)
	assert.Contains(t, reports[1], "user_last_at=")
	require.Len(t, results, 1)
	assert.Contains(t, results[0], "written to this thread directly (1 message,")
	assert.True(t, strings.Contains(results[0], "ask the user instead"))
}
