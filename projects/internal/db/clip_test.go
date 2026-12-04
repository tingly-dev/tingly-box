package db

import (
	"encoding/json"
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

func TestClipEventsCutsLongToolOutputAndInput(t *testing.T) {
	s, id := clipStore(t)
	long := strings.Repeat("é", 3000)                  // 6000 bytes, two per character
	deep := "/" + strings.Repeat("deep/", 80) + "a.go" // 405 bytes: longer than clipString
	write, _ := json.Marshal(map[string]any{"file_path": deep, "content": long})
	agentIn, _ := json.Marshal(map[string]any{"description": "look", "prompt": long})
	addEvents(t, s, id,
		ThreadEvent{Kind: EvToolUse, Content: "Agent", Payload: string(agentIn), RequestID: "agent"},
		ThreadEvent{Kind: EvToolUse, Content: "Write", Payload: string(write), RequestID: "w"},
		ThreadEvent{Kind: EvToolResult, Content: "ok", RequestID: "w"},
		ThreadEvent{Kind: EvToolUse, Content: "Read", Payload: `{"file_path":"/repo/a.go"}`, RequestID: "r"},
		ThreadEvent{Kind: EvToolResult, Content: long, RequestID: "r"},
		ThreadEvent{Kind: EvAssistant, Content: long},
		ThreadEvent{Kind: EvToolResult, Content: long, RequestID: "agent"},
	)
	all, _, err := s.PageThreadEvents(id, EventPage{})
	if err != nil {
		t.Fatal(err)
	}
	// The page holds only the last two: the Agent call is not on it.
	page := all[len(all)-3:]
	if err := s.ClipEvents(id, page); err != nil {
		t.Fatal(err)
	}
	read, text, report := page[0], page[1], page[2]
	if !read.Clipped || len(read.Content) > ClipLimit || !strings.HasPrefix(long, read.Content) || len(read.Content) < ClipLimit-1 {
		t.Fatalf("read output: clipped %v, %d bytes", read.Clipped, len(read.Content))
	}
	if text.Clipped || text.Content != long {
		t.Fatal("assistant text was cut")
	}
	if report.Clipped || report.Content != long {
		t.Fatal("a subagent's report was cut although its call is not on the page")
	}

	if err := s.ClipEvents(id, all); err != nil {
		t.Fatal(err)
	}
	if all[0].Clipped || all[0].Payload != string(agentIn) {
		t.Fatal("the Agent call's prompt was cut")
	}
	var in map[string]string
	if err := json.Unmarshal([]byte(all[1].Payload), &in); err != nil || !all[1].Clipped {
		t.Fatalf("write input: clipped %v, %v", all[1].Clipped, err)
	}
	if in["file_path"] != deep || len(in["content"]) > clipString || !strings.HasPrefix(long, in["content"]) {
		t.Fatalf("write input %q / %d bytes", in["file_path"], len(in["content"]))
	}
	if all[2].Clipped {
		t.Fatal("a short result was marked clipped")
	}

	// The call read on its own comes whole.
	whole, _, err := s.PageThreadEvents(id, EventPage{Call: "r"})
	if err != nil || len(whole) != 2 || whole[1].Content != long || whole[1].Clipped {
		t.Fatalf("call read: %d events, %v", len(whole), err)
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
