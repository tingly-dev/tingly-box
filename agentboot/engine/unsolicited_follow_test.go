package engine

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/claude"
	"github.com/tingly-dev/tingly-box/agentboot/pool"
	"github.com/tingly-dev/tingly-box/agentboot/process"
)

// Claude Code may begin a turn of its own the instant the previous turn's
// result is out (it read a message only then), while the engine still holds
// that turn's run. The session must not read as free in between: once Claude's
// turn has begun, the previous turn's end leaves the session busy, a Start is
// refused, and OnUnsolicitedTurn comes before that turn's first entry.
func TestEngine_ClaudesTurnRightAfterAResultKeepsTheSessionBusy(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 30; i++ {
		p := newLiveProc(t, func(h *process.FakeHandle, dec *json.Decoder, in chan map[string]any) {
			read(dec, in)
			send(t, h, map[string]any{"type": "system", "subtype": "init", "session_id": "s1"})
			result(t, h)
			// At once: Claude's own turn.
			send(t, h, map[string]any{"type": "system", "subtype": "init", "session_id": "s1"})
			send(t, h, map[string]any{"type": "assistant", "message": map[string]any{"id": "m2", "role": "assistant", "model": "m", "content": []any{map[string]any{"type": "text", "text": "own"}}}})
			result(t, h)
			read(dec, in)
			h.FinishOutput()
			h.SignalExit(nil)
		})
		store := newMemStore()
		ends := make(chan TurnEnd, 4)
		var e *Engine
		var began atomic.Bool
		var entriesAtStart atomic.Int64
		var freeBetween, started atomic.Bool
		svc, err := agentboot.NewAgentService(agentboot.DefaultConfig())
		if err != nil {
			t.Fatal(err)
		}
		svc.RegisterAgent(agentboot.AgentTypeClaude, claude.NewAgentWithFactory(claude.Config{}, p.factory))
		e = New(Config{Agent: svc, Store: store, Pool: pool.New(pool.Config{}),
			OnUnsolicitedTurn: func(id string) {
				store.mu.Lock()
				entriesAtStart.Store(int64(len(store.entries[id])))
				store.mu.Unlock()
				began.Store(true)
			},
			OnTurnEnd: func(id string, end TurnEnd) {
				if !end.Unsolicited && began.Load() {
					freeBetween.Store(!e.Busy(id))
					started.Store(e.Start(id, dir, "again", true, nil))
				}
				ends <- end
			}})
		if !e.Start("id", dir, "first", false, nil) {
			t.Fatal("Start refused")
		}
		rec := recorder{ends: ends}
		first, second := rec.wait(t), rec.wait(t)
		if first.Unsolicited || !second.Unsolicited {
			t.Fatalf("ends = %+v, %+v; want ours, then Claude's", first, second)
		}
		if freeBetween.Load() {
			t.Fatal("the session read as free while Claude's own turn ran")
		}
		if started.Load() {
			t.Fatal("a turn started while Claude's own turn ran")
		}
		if !began.Load() {
			t.Fatal("OnUnsolicitedTurn was not called")
		}
		var own int64 = -1
		store.mu.Lock()
		for n, en := range store.entries["id"] {
			if en.Role == "assistant" && en.Content == "own" {
				own = int64(n)
			}
		}
		store.mu.Unlock()
		if own < entriesAtStart.Load() {
			t.Fatalf("Claude's reply (entry %d) came before OnUnsolicitedTurn (at %d entries)", own, entriesAtStart.Load())
		}
		e.Shutdown(context.Background())
	}
}
