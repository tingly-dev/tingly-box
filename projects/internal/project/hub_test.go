package project

import (
	"context"
	"encoding/json"
	"testing"
	"time"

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
		e.Content, e.Clipped = e.Content[:clipOutput], true
		return e
	}
	whole, cancelWhole := hub.Subscribe("p1")
	defer cancelWhole()
	clipped, cancelClipped := hub.SubscribeClipped("p1")
	defer cancelClipped()

	long := string(make([]byte, 3*clipOutput))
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
	if e := read(clipped); !e.Clipped || len(e.Content) != clipOutput {
		t.Fatalf("clipped subscriber: clipped %v, %d bytes", e.Clipped, len(e.Content))
	}
	for _, ch := range []<-chan []byte{whole, clipped} {
		if e := read(ch); e.Clipped || e.Content != "short" {
			t.Fatalf("short entry: clipped %v, %q", e.Clipped, e.Content)
		}
	}
}

// Binding and schedule writes reach the streams through the store's hooks:
// bindings on the all-projects stream (pages list every binding), schedules
// there and on their project's stream.
func TestServicePushesBindingAndScheduleChanges(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	svc := NewService(store, Layout{Root: t.TempDir()}, Agents{}, testHost{})
	t.Cleanup(func() { svc.Stop(context.Background()) })
	p, err := svc.Create(context.Background(), NewProjectSpec{Name: "P"})
	if err != nil {
		t.Fatal(err)
	}
	all, cancelAll := svc.Hub.Subscribe(AllProjects)
	defer cancelAll()
	own, cancelOwn := svc.Hub.Subscribe(p.ID)
	defer cancelOwn()
	next := func(ch <-chan []byte) Event {
		t.Helper()
		select {
		case b := <-ch:
			var ev Event
			if err := json.Unmarshal(b, &ev); err != nil {
				t.Fatal(err)
			}
			return ev
		case <-time.After(time.Second):
			t.Fatal("no event")
			return Event{}
		}
	}

	if _, err := svc.BindChannel("telegram", "42", "", p.MainThreadID, ""); err != nil {
		t.Fatal(err)
	}
	if ev := next(all); ev.Type != EventChannelBindings {
		t.Fatalf("all-projects stream got %q after a bind, want %q", ev.Type, EventChannelBindings)
	}

	if err := store.CreateSchedule(&db.Schedule{ProjectID: p.ID, Prompt: "hi", Cron: "0 9 * * *", Timezone: "UTC"}, 0); err != nil {
		t.Fatal(err)
	}
	for name, ch := range map[string]<-chan []byte{"all-projects": all, "project": own} {
		if ev := next(ch); ev.Type != EventSchedules || ev.ProjectID != p.ID {
			t.Fatalf("%s stream got %q for %q after a schedule write, want %q for the project", name, ev.Type, ev.ProjectID, EventSchedules)
		}
	}
}
