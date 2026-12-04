package project

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

func clipStore(t *testing.T) (*db.Store, string) {
	t.Helper()
	s, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	p := &db.Project{Name: "p"}
	if err := s.CreateProject(p); err != nil {
		t.Fatal(err)
	}
	th := &db.Thread{ProjectID: p.ID, Status: db.ThreadIdle}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	return s, th.ID
}

func addEvents(t *testing.T, s *db.Store, threadID string, events ...db.ThreadEvent) {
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
	deep := "/" + strings.Repeat("deep/", 80) + "a.go" // 405 bytes: longer than clipString, within clipSummary
	write, _ := json.Marshal(map[string]any{"file_path": deep, "content": long})
	agentIn, _ := json.Marshal(map[string]any{"description": "look", "prompt": long})
	addEvents(t, s, id,
		db.ThreadEvent{Kind: db.EvToolUse, Content: "Agent", Payload: string(agentIn), RequestID: "agent"},
		db.ThreadEvent{Kind: db.EvToolUse, Content: "Write", Payload: string(write), RequestID: "w"},
		db.ThreadEvent{Kind: db.EvToolResult, Content: "ok", RequestID: "w"},
		db.ThreadEvent{Kind: db.EvToolUse, Content: "Read", Payload: `{"file_path":"/repo/a.go"}`, RequestID: "r"},
		db.ThreadEvent{Kind: db.EvToolResult, Content: long, RequestID: "r"},
		db.ThreadEvent{Kind: db.EvAssistant, Content: long},
		db.ThreadEvent{Kind: db.EvToolResult, Content: long, RequestID: "agent"},
	)
	all, _, err := s.PageThreadEvents(id, db.EventPage{})
	if err != nil {
		t.Fatal(err)
	}
	// The page holds only the last two: the Agent call is not on it.
	page := all[len(all)-3:]
	if err := ClipEvents(s, id, page); err != nil {
		t.Fatal(err)
	}
	read, text, report := page[0], page[1], page[2]
	if !read.Clipped || len(read.Content) > clipOutput || !strings.HasPrefix(long, read.Content) || len(read.Content) < clipOutput-1 {
		t.Fatalf("read output: clipped %v, %d bytes", read.Clipped, len(read.Content))
	}
	if text.Clipped || text.Content != long {
		t.Fatal("assistant text was cut")
	}
	if report.Clipped || report.Content != long {
		t.Fatal("a subagent's report was cut although its call is not on the page")
	}

	if err := ClipEvents(s, id, all); err != nil {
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
	whole, _, err := s.PageThreadEvents(id, db.EventPage{Call: "r"})
	if err != nil || len(whole) != 2 || whole[1].Content != long || whole[1].Clipped {
		t.Fatalf("call read: %d events, %v", len(whole), err)
	}
}
