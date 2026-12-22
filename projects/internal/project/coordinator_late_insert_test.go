package project

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// A user's message inserted just as the coordinator's turn ends is read by
// Claude Code only after that turn's result, in a turn it starts by itself.
// That turn answers the user, so it is the coordinator's: its tools work (not
// "No coordinator turn is active."), it must reply (no_update is refused), the
// coordinator shows busy and the next queued input waits for it, and its reply
// is kept once. Claude's turn may start before the loop has settled the
// previous one (the 30 ms case), after it, or race a queued message the loop
// takes up in between; in the last case whichever reaches Claude Code first
// runs with the tools and the other follows.
func TestLateInsertedMessageIsAnsweredWithTheCoordinatorsTools(t *testing.T) {
	for _, tc := range []struct {
		name string
		// settle waits for the loop to settle the turn before Claude's own
		// begins; queue sends the next message in between.
		settle, queue bool
	}{
		{name: "claude continues at once"},
		{name: "claude continues after the turn settled", settle: true},
		{name: "a queued message races claude's turn", queue: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fc := newFakeClaude(t)
			svc, store := liveService(t, fc)
			p, err := svc.Create(context.Background(), NewProjectSpec{Name: "Project"})
			require.NoError(t, err)
			sessions := svc.Coordinator.sessions

			// A first turn starts the process; the one under test runs on it, as
			// most turns do. The pause lets the engine collect the first turn
			// before it ends (a turn that ends within microseconds of the
			// process starting is not collected: a separate engine race).
			_, err = svc.Coordinator.Post(p.ID, "hello", nil, Source{})
			require.NoError(t, err)
			fc.next(t)
			time.Sleep(100 * time.Millisecond)
			fc.endTurn(t, "Hello.")
			require.Eventually(t, func() bool { return !svc.Coordinator.Busy(p.ID) }, 5*time.Second, 10*time.Millisecond)
			main, err := store.GetThread(p.MainThreadID)
			require.NoError(t, err)
			sid := main.SessionID

			_, err = svc.Coordinator.Post(p.ID, "start", nil, Source{})
			require.NoError(t, err)
			fc.next(t)
			fc.write(t, map[string]any{"type": "system", "subtype": "init", "session_id": "s1", "model": "m"})
			require.Eventually(t, func() bool { return svc.Coordinator.Insertable(p.ID) }, 5*time.Second, 10*time.Millisecond)
			_, err = svc.SendWith(context.Background(), p.MainThreadID, "one more thing", nil, Source{}, SendInsert)
			require.NoError(t, err)
			fc.next(t)

			// The turn answers and ends without having read the message.
			fc.write(t, map[string]any{"type": "assistant", "message": map[string]any{"id": "m1", "role": "assistant", "model": "m", "content": []any{map[string]any{"type": "text", "text": "First answer."}}}})
			fc.write(t, map[string]any{"type": "result", "subtype": "success", "is_error": false, "result": "First answer.", "session_id": "s1"})
			if tc.settle {
				require.Eventually(t, func() bool { return !svc.Coordinator.Busy(p.ID) }, 5*time.Second, 10*time.Millisecond)
			}
			if tc.queue {
				_, err = svc.Coordinator.Post(p.ID, "after that", nil, Source{})
				require.NoError(t, err)
			}
			// Claude Code takes up its input now: in a turn of its own, unless
			// the queued message reached it first.
			fc.write(t, map[string]any{"type": "system", "subtype": "init", "session_id": "s1", "model": "m"})

			adopted := func() bool {
				sessions.mu.Lock()
				defer sessions.mu.Unlock()
				return sessions.adopted[sid] != nil
			}
			queuedSent := false
			require.Eventually(t, func() bool {
				if adopted() {
					return true
				}
				select {
				case s := <-fc.got:
					require.Contains(t, s, "after that")
					queuedSent = true
				default:
				}
				return queuedSent
			}, 5*time.Second, 5*time.Millisecond, "claude's own turn is adopted, or the queued message reached it")

			tools := svc.sessionToolsMCP.coordinatorTurn(p.MainThreadID)
			require.NotNil(t, tools)
			call := func(tool string) *mcp.CallToolResult {
				res, err := tools.run(store, tool, false, func(*db.Project) (*mcp.CallToolResult, error) { return textResult("ok", false), nil })
				require.NoError(t, err)
				return res
			}
			replies := []string{"Hello.", "First answer."}
			if queuedSent {
				// One turn of ours answers both; it has the tools.
				require.Eventually(t, func() bool {
					sessions.mu.Lock()
					defer sessions.mu.Unlock()
					run := sessions.runs[sid]
					return run != nil && run.event != nil && run.event.Content == "after that"
				}, 5*time.Second, 5*time.Millisecond)
				assert.False(t, call("list_threads").IsError, "the turn has the coordinator's tools")
				fc.write(t, map[string]any{"type": "assistant", "message": map[string]any{"id": "m2", "role": "assistant", "model": "m", "content": []any{map[string]any{"type": "text", "text": "Done after that."}}}})
				fc.write(t, map[string]any{"type": "result", "subtype": "success", "is_error": false, "result": "Done after that.", "session_id": "s1"})
				replies = append(replies, "Done after that.")
			} else {
				assert.False(t, call("list_threads").IsError, "the turn answering the user has the coordinator's tools")
				assert.True(t, call(toolNoUpdate).IsError, "a turn answering the user must reply")
				assert.True(t, svc.Coordinator.Busy(p.ID), "the coordinator works while it answers")

				// What the user sends now waits for that answer.
				if !tc.queue {
					_, err = svc.Coordinator.Post(p.ID, "after that", nil, Source{})
					require.NoError(t, err)
				}
				select {
				case s := <-fc.got:
					t.Fatalf("a queued message reached the coordinator mid-turn: %q", s)
				case <-time.After(200 * time.Millisecond):
				}
				assert.False(t, call("list_threads").IsError, "the tools stay with the answering turn")

				fc.write(t, map[string]any{"type": "assistant", "message": map[string]any{"id": "m2", "role": "assistant", "model": "m", "content": []any{map[string]any{"type": "text", "text": "Answer to the late message."}}}})
				fc.write(t, map[string]any{"type": "result", "subtype": "success", "is_error": false, "result": "Answer to the late message.", "session_id": "s1"})
				assert.Contains(t, fc.next(t), "after that", "the queued message runs once the answer is done")
				fc.endTurn(t, "Done after that.")
				replies = append(replies, "Answer to the late message.", "Done after that.")
			}

			require.Eventually(t, func() bool { return !svc.Coordinator.Busy(p.ID) }, 5*time.Second, 10*time.Millisecond)
			assert.True(t, call("list_threads").IsError, "no turn, no tools")
			sessions.mu.Lock()
			assert.Zero(t, sessions.answerOutsideRun[sid], "the late message is answered")
			assert.Nil(t, sessions.adopted[sid])
			sessions.mu.Unlock()
			pending, err := store.PendingWorkerInputEventIDs(p.MainThreadID)
			require.NoError(t, err)
			assert.Empty(t, pending)

			events, err := store.ListThreadEvents(p.MainThreadID)
			require.NoError(t, err)
			var got []string
			for _, e := range events {
				if e.Kind == db.EvAssistant {
					got = append(got, e.Content)
				}
				assert.False(t, e.Kind == db.EvError, "nothing failed: %q", e.Content)
				assert.False(t, e.Kind == db.EvSystem && strings.Contains(e.Content, "background task"), "no misleading note: %q", e.Content)
			}
			assert.Equal(t, replies, got)
		})
	}
}
