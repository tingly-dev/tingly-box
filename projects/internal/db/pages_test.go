package db

import (
	"strings"
	"testing"
)

func clipStore(t *testing.T) (*Store, string) {
	t.Helper()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	p := &Project{Name: "p"}
	if err := s.CreateProject(p); err != nil {
		t.Fatal(err)
	}
	th := &Thread{ProjectID: p.ID, Status: ThreadIdle}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	return s, th.ID
}

func addEvents(t *testing.T, s *Store, threadID string, events ...ThreadEvent) {
	t.Helper()
	for _, e := range events {
		e.ThreadID = threadID
		if err := s.AddThreadEvent(&e); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPageThreadEventsByTool(t *testing.T) {
	s, id := clipStore(t)
	addEvents(t, s, id,
		ThreadEvent{Kind: EvUser, Content: "go"},
		ThreadEvent{Kind: EvToolUse, Content: "TodoWrite", Payload: `{"todos":[]}`, RequestID: "t1"},
		ThreadEvent{Kind: EvToolResult, Content: "Todos updated", RequestID: "t1"},
		ThreadEvent{Kind: EvToolUse, Content: "Read", RequestID: "r"},
		ThreadEvent{Kind: EvToolResult, Content: "file", RequestID: "r"},
		ThreadEvent{Kind: EvToolUse, Content: "TodoWrite", RequestID: "sub", Parent: "agent"},
		ThreadEvent{Kind: EvToolUse, Content: "TaskCreate", RequestID: "t2"},
	)
	got, more, err := s.PageThreadEvents(id, EventPage{Tools: []string{"TodoWrite", "TaskCreate"}})
	if err != nil || more {
		t.Fatal(err, more)
	}
	var ids []string
	for _, e := range got {
		ids = append(ids, e.Kind+":"+e.RequestID)
	}
	if strings.Join(ids, ",") != "tool_use:t1,tool_result:t1,tool_use:t2" {
		t.Fatalf("got %v", ids)
	}
}

func TestListThreadsNeeding(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	open, gone := &Project{Name: "open"}, &Project{Name: "gone"}
	main := &Thread{}
	if err := s.CreateProjectWithMain(open, main, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateProject(gone); err != nil {
		t.Fatal(err)
	}
	mk := func(p *Project, status string) *Thread {
		th := &Thread{ProjectID: p.ID, Status: status}
		if err := s.CreateThread(th); err != nil {
			t.Fatal(err)
		}
		return th
	}
	waiting, failed := mk(open, ThreadWaiting), mk(open, ThreadFailed)
	mk(open, ThreadReady)
	archived := mk(open, ThreadWaiting)
	now := archived.CreatedAt
	archived.ArchivedAt = &now
	if err := s.SaveThread(archived); err != nil {
		t.Fatal(err)
	}
	mk(gone, ThreadWaiting)
	gone.ArchivedAt = &now
	if err := s.SaveProject(gone); err != nil {
		t.Fatal(err)
	}
	main.Status = ThreadWaiting
	if err := s.SaveThread(main); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListThreadsNeeding(ThreadWaiting, ThreadFailed)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, th := range got {
		ids[th.ID] = true
	}
	if len(got) != 2 || !ids[waiting.ID] || !ids[failed.ID] {
		t.Fatalf("got %d threads", len(got))
	}
}
