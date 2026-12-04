package project

import (
	"encoding/json"
	"testing"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// The all-projects stream is the sidebar's: it carries thread, project and
// coordinator frames, and — since notifications watch it — a decision card
// the user must pick, but no other transcript entry.
func TestHubAllProjectsSeesDecisionsOnly(t *testing.T) {
	hub := NewHub()
	read := func(key string) <-chan []byte {
		ch, cancel := hub.Subscribe(key)
		t.Cleanup(cancel)
		return ch
	}
	all, project := read(AllProjects), read("p1")

	hub.Publish(Event{Type: EventThreadEvent, ProjectID: "p1", Data: &db.ThreadEvent{ID: "d1", Kind: db.EvDecision}})
	hub.Publish(Event{Type: EventThreadEvent, ProjectID: "p1", Data: &db.ThreadEvent{ID: "t1", Kind: db.EvToolResult}})
	hub.Publish(Event{Type: EventThread, ProjectID: "p1", Data: &db.Thread{}})

	kind := func(ch <-chan []byte) string {
		var ev Event
		if err := json.Unmarshal(<-ch, &ev); err != nil {
			t.Fatal(err)
		}
		// Unmarshalled, Data is a map; the kind sits next to the other fields.
		if m, ok := ev.Data.(map[string]any); ok {
			if k, ok := m["kind"].(string); ok {
				return ev.Type + ":" + k
			}
		}
		return ev.Type
	}
	if got := kind(all); got != "thread_event:"+db.EvDecision {
		t.Fatalf("all-projects stream first frame %q, want the decision card", got)
	}
	if got := kind(all); got != "thread" {
		t.Fatalf("all-projects stream second frame %q, want the thread frame (no tool_result)", got)
	}
	if extra := len(all); extra != 0 {
		t.Fatalf("all-projects stream got %d more frames, want none", extra)
	}
	for i, want := range []string{"thread_event:" + db.EvDecision, "thread_event:" + db.EvToolResult, "thread"} {
		if got := kind(project); got != want {
			t.Fatalf("project stream frame %d = %q, want %q", i, got, want)
		}
	}
}

// A page that reads its transcript clipped gets long tool output cut on the
// stream too; a page that did not ask gets every entry whole.
func TestHubClipsForClippedSubscribers(t *testing.T) {
	hub := NewHub()
	hub.clip = func(e db.ThreadEvent) db.ThreadEvent {
		e.Content, e.Clipped = e.Content[:db.ClipLimit], true
		return e
	}
	whole, cancelWhole := hub.Subscribe("p1")
	defer cancelWhole()
	clipped, cancelClipped := hub.SubscribeClipped("p1")
	defer cancelClipped()

	long := string(make([]byte, 3*db.ClipLimit))
	hub.Publish(Event{Type: EventThreadEvent, ProjectID: "p1", Data: &db.ThreadEvent{ID: "r", Kind: db.EvToolResult, Content: long}})
	hub.Publish(Event{Type: EventThreadEvent, ProjectID: "p1", Data: &db.ThreadEvent{ID: "s", Kind: db.EvToolResult, Content: "short"}})

	read := func(ch <-chan []byte) db.ThreadEvent {
		var ev struct{ Data db.ThreadEvent }
		if err := json.Unmarshal(<-ch, &ev); err != nil {
			t.Fatal(err)
		}
		return ev.Data
	}
	if e := read(whole); e.Clipped || len(e.Content) != len(long) {
		t.Fatalf("whole subscriber: clipped %v, %d bytes", e.Clipped, len(e.Content))
	}
	if e := read(clipped); !e.Clipped || len(e.Content) != db.ClipLimit {
		t.Fatalf("clipped subscriber: clipped %v, %d bytes", e.Clipped, len(e.Content))
	}
	for _, ch := range []<-chan []byte{whole, clipped} {
		if e := read(ch); e.Clipped || e.Content != "short" {
			t.Fatalf("short entry: clipped %v, %q", e.Clipped, e.Content)
		}
	}
}
