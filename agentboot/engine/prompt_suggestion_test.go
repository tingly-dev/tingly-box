package engine

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/agentboot/process"
)

func suggestion(t *testing.T, h *process.FakeHandle, text string) {
	send(t, h, map[string]any{"type": "prompt_suggestion", "suggestion": text, "uuid": "u-" + text, "session_id": "s1"})
}

func suggestions(s *memStore, id string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, e := range s.entries[id] {
		if e.Kind == KindPromptSuggestion {
			out = append(out, e.Content)
		}
	}
	return out
}

func waitSuggestions(t *testing.T, s *memStore, id string, n int) []string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if got := suggestions(s, id); len(got) >= n {
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("suggestions = %v, want %d", suggestions(s, id), n)
	return nil
}

// Claude Code writes its suggestion a moment after the turn's result, while
// the session is idle. The engine records it as a transcript entry of its own
// kind, without taking it for a turn Claude started.
func TestEngine_SuggestionAfterTheResultIsRecorded(t *testing.T) {
	release := make(chan struct{})
	p := newLiveProc(t, func(h *process.FakeHandle, dec *json.Decoder, in chan map[string]any) {
		read(dec, in)
		send(t, h, map[string]any{"type": "system", "subtype": "init", "session_id": "s1"})
		result(t, h)
		<-release
		suggestion(t, h, "run the tests")
		read(dec, in)
		h.FinishOutput()
		h.SignalExit(nil)
	})
	e, rec := p.engine(t)
	var unsolicited bool
	e.onUnsolicited = func(string) { unsolicited = true }
	if !e.Start("id", t.TempDir(), "fix the bug", false, nil) {
		t.Fatal("Start refused")
	}
	if end := rec.wait(t); end.Err != nil {
		t.Fatalf("turn end = %+v", end)
	}
	close(release)
	if got := waitSuggestions(t, p.store, "id", 1); got[0] != "run the tests" {
		t.Fatalf("suggestions = %v", got)
	}
	if e.Busy("id") || unsolicited {
		t.Fatal("a suggestion must not read as a turn")
	}
}

// The suggestion for a turn can reach the host after the next message was
// already sent: Claude Code wrote it before reading that message. It answers a
// turn that is over, so it is dropped; the next turn's own suggestion is not.
func TestEngine_SuggestionArrivingDuringTheNextTurnIsDropped(t *testing.T) {
	p := newLiveProc(t, func(h *process.FakeHandle, dec *json.Decoder, in chan map[string]any) {
		read(dec, in)
		send(t, h, map[string]any{"type": "system", "subtype": "init", "session_id": "s1"})
		result(t, h)
		read(dec, in) // the second message is on its way...
		suggestion(t, h, "stale")
		send(t, h, map[string]any{"type": "system", "subtype": "init", "session_id": "s1"})
		result(t, h)
		suggestion(t, h, "push it")
		read(dec, in)
		h.FinishOutput()
		h.SignalExit(nil)
	})
	e, rec := p.engine(t)
	dir := t.TempDir()
	if !e.Start("id", dir, "first", false, nil) {
		t.Fatal("Start refused")
	}
	rec.wait(t)
	if !e.Start("id", dir, "second", true, nil) {
		t.Fatal("second Start refused")
	}
	rec.wait(t)
	got := waitSuggestions(t, p.store, "id", 1)
	time.Sleep(50 * time.Millisecond)
	got = suggestions(p.store, "id")
	if len(got) != 1 || got[0] != "push it" {
		t.Fatalf("suggestions = %v, want only the second turn's", got)
	}
}

// A one-shot turn's process has only that turn: its suggestion is the turn's.
func TestEngine_OneShotSuggestionIsRecorded(t *testing.T) {
	e, store, rec := newScripted(t, func(turn *enginetest.Turn) error {
		turn.Say("fixed it", 1, 1)
		turn.Suggest("run the tests")
		return nil
	}, nil)
	if !e.Start("id", t.TempDir(), "fix it", false, nil) {
		t.Fatal("Start refused")
	}
	rec.wait(t)
	if got := suggestions(store, "id"); len(got) != 1 || got[0] != "run the tests" {
		t.Fatalf("suggestions = %v", got)
	}
}

// Turning suggestions on or off needs a new process: the flag is read at launch.
func TestLaunchSignature_PromptSuggestions(t *testing.T) {
	if launchSignature(agentboot.ExecutionOptions{}) == launchSignature(agentboot.ExecutionOptions{PromptSuggestions: true}) {
		t.Fatal("PromptSuggestions does not change the launch signature")
	}
}
