package db

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestSeedPerfWorkspace fills the database at $PERF_SEED_DB with a workspace
// shaped like a busy real one (projects with many threads, folders with long
// sessions, a subagent with hundreds of steps), for measuring what the pages
// transfer (.research/workspace-network.md). Tool output is real source text
// from $PERF_SEED_SRC so it compresses like real output. Skipped unless set.
func TestSeedPerfWorkspace(t *testing.T) {
	path := os.Getenv("PERF_SEED_DB")
	if path == "" {
		t.Skip("PERF_SEED_DB not set")
	}
	src := os.Getenv("PERF_SEED_SRC")
	var files []string
	_ = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".go") {
			if b, err := os.ReadFile(p); err == nil && len(b) > 1500 {
				files = append(files, string(b))
			}
		}
		return nil
	})
	if len(files) == 0 {
		t.Fatal("no source files under PERF_SEED_SRC")
	}
	s, err := Open(path, WithProjectsDir(filepath.Join(filepath.Dir(path), "projects")))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r := rand.New(rand.NewSource(1))
	chunk := func(min, max int) string {
		f := files[r.Intn(len(files))]
		n := min + r.Intn(max-min)
		if n > len(f) {
			n = len(f)
		}
		return f[:n]
	}
	words := strings.Fields(files[0] + files[1])
	prose := func(min, max int) string {
		var b strings.Builder
		n := min + r.Intn(max-min)
		for b.Len() < n {
			b.WriteString(words[r.Intn(len(words))])
			b.WriteByte(' ')
		}
		return b.String()
	}
	clock := time.Now().Add(-72 * time.Hour)
	add := func(threadID string, e ThreadEvent) ThreadEvent {
		clock = clock.Add(time.Duration(200+r.Intn(3000)) * time.Millisecond)
		e.ThreadID, e.CreatedAt = threadID, clock
		if err := s.AddThreadEvent(&e); err != nil {
			t.Fatal(err)
		}
		return e
	}
	tools := []string{"Read", "Bash", "Grep", "Edit", "Read", "Read", "Bash", "Edit", "Write"}
	call := func(threadID, parent string) {
		name := tools[r.Intn(len(tools))]
		id := fmt.Sprintf("toolu_%016x", r.Int63())
		in, _ := json.Marshal(map[string]any{"file_path": "/repo/internal/" + words[r.Intn(len(words))] + ".go", "command": prose(20, 120)})
		switch name {
		case "Edit":
			in, _ = json.Marshal(map[string]any{"file_path": "/repo/internal/" + words[r.Intn(len(words))] + ".go", "old_string": chunk(200, 1500), "new_string": chunk(200, 1800)})
		case "Write":
			in, _ = json.Marshal(map[string]any{"file_path": "/repo/internal/" + words[r.Intn(len(words))] + ".go", "content": chunk(1500, 9000)})
		}
		add(threadID, ThreadEvent{Kind: EvToolUse, Content: name, Payload: string(in), RequestID: id, Parent: parent})
		out := chunk(300, 2500)
		if name == "Read" {
			out = chunk(2000, 14000)
		}
		// What agentboot keeps of a tool's output (engine.maxToolOutput).
		if len(out) > 4096 {
			out = out[:4096] + "\n… (truncated)"
		}
		add(threadID, ThreadEvent{Kind: EvToolResult, Content: out, Payload: `{"is_error":false}`, RequestID: id, Parent: parent})
	}
	// turns writes n turns of a Claude Code session; agentAt is the turn
	// that calls a subagent of `steps` steps (-1: none).
	turns := func(threadID string, n, agentAt, steps int) {
		for i := 0; i < n; i++ {
			add(threadID, ThreadEvent{Kind: EvUser, Content: prose(80, 600)})
			for k := 2 + r.Intn(9); k > 0; k-- {
				if r.Intn(3) == 0 {
					add(threadID, ThreadEvent{Kind: EvAssistant, Content: prose(80, 400)})
				}
				call(threadID, "")
			}
			if i == agentAt {
				id := fmt.Sprintf("toolu_agent%08x", r.Int31())
				in, _ := json.Marshal(map[string]any{"description": "Survey the codebase", "subagent_type": "Explore", "prompt": prose(300, 900)})
				add(threadID, ThreadEvent{Kind: EvToolUse, Content: "Agent", Payload: string(in), RequestID: id})
				for k := 0; k < steps/2; k++ {
					call(threadID, id)
				}
				add(threadID, ThreadEvent{Kind: EvToolResult, Content: prose(1500, 5000), RequestID: id})
			}
			add(threadID, ThreadEvent{Kind: EvAssistant, Content: prose(600, 3000)})
			u, _ := json.Marshal(map[string]any{"model": "claude-opus-5", "input_tokens": 1200 + r.Intn(9000), "output_tokens": 300 + r.Intn(4000), "cache_read_tokens": 40000 + r.Intn(90000), "cache_write_tokens": r.Intn(8000), "context_tokens": 60000 + r.Intn(90000), "context_window": 1000000, "duration_ms": 20000 + r.Intn(200000)})
			add(threadID, ThreadEvent{Kind: EvUsage, Payload: string(u)})
		}
	}
	statuses := []string{ThreadReady, ThreadResolved, ThreadIdle, ThreadFailed, ThreadResolved, ThreadReady, ThreadWaiting}
	root := filepath.Join(filepath.Dir(path), "work")
	for pi := 0; pi < 4; pi++ {
		dir := filepath.Join(root, fmt.Sprintf("repo%d", pi))
		_ = os.MkdirAll(dir, 0o755)
		p := &Project{Name: fmt.Sprintf("Project %d", pi+1), Goal: prose(100, 400), Repos: []Repo{{Path: dir}}}
		main := &Thread{Status: ThreadIdle}
		if err := s.CreateProjectWithMain(p, main, filepath.Join(filepath.Dir(path), "projects")); err != nil {
			t.Fatal(err)
		}
		for ti := 0; ti < 14; ti++ {
			th := &Thread{ProjectID: p.ID, ParentID: main.ID, Title: prose(20, 60), Task: prose(200, 1200), Status: statuses[r.Intn(len(statuses))], Origin: "coordinator", RepoPath: dir, Branch: fmt.Sprintf("tp/t%d", ti), BaseBranch: "main", Cwd: dir}
			if err := s.CreateThread(th); err != nil {
				t.Fatal(err)
			}
			turns(th.ID, 2+r.Intn(14), -1, 0)
			add(main.ID, ThreadEvent{Kind: EvUser, Content: prose(100, 600)})
			add(main.ID, ThreadEvent{Kind: EvAssistant, Content: prose(300, 1500)})
			ids, _ := json.Marshal(map[string]any{"thread_ids": []string{th.ID}})
			add(main.ID, ThreadEvent{Kind: EvThreadStarted, Payload: string(ids)})
			add(main.ID, ThreadEvent{Kind: EvReport, Content: prose(400, 2500), SourceRef: th.ID})
			add(main.ID, ThreadEvent{Kind: EvThreadUpdate, Content: prose(100, 400), SourceRef: th.ID})
			add(main.ID, ThreadEvent{Kind: EvAssistant, Content: prose(300, 1500)})
		}
	}
	for fi := 0; fi < 6; fi++ {
		dir := filepath.Join(root, fmt.Sprintf("folder%d", fi))
		_ = os.MkdirAll(dir, 0o755)
		f, err := s.OpenFolder(dir, "")
		if err != nil {
			t.Fatal(err)
		}
		for si := 0; si < 6; si++ {
			th := &Thread{ProjectID: f.ID, Title: prose(20, 60), Status: statuses[r.Intn(len(statuses))], Origin: "user", Cwd: dir, SessionID: fmt.Sprintf("%08x-0000-4000-8000-%012x", r.Int31(), r.Int63n(1<<47))}
			if err := s.CreateThread(th); err != nil {
				t.Fatal(err)
			}
			n, agentAt, steps := 3+r.Intn(20), -1, 0
			if si == 0 {
				n, agentAt, steps = 40, 30, 600
			}
			turns(th.ID, n, agentAt, steps)
		}
	}
}

// TestPerfStreamFrames reports what a page's event stream carries while a
// session works, replaying every entry of the database at $PERF_SEED_DB as
// the thread_event frames the hub sends: whole, clipped, and each of those
// gzipped frame by frame (as Compress sends a stream). Skipped unless set.
func TestPerfStreamFrames(t *testing.T) {
	path := os.Getenv("PERF_SEED_DB")
	if path == "" {
		t.Skip("PERF_SEED_DB not set")
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var threads []Thread
	if err := s.db.Where("agent <> ?", AgentLLM).Find(&threads).Error; err != nil {
		t.Fatal(err)
	}
	var turns int64
	sizes := map[string]int{}
	streams := map[string]*gzipCounter{"whole": newGzipCounter(), "clipped": newGzipCounter()}
	for _, th := range threads {
		events, _, err := s.PageThreadEvents(th.ID, EventPage{Since: time.Unix(0, 0)})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range events {
			if e.Kind == EvUsage {
				turns++
			}
			whole, _ := json.Marshal(map[string]any{"type": "thread_event", "project_id": th.ProjectID, "data": e})
			one := []ThreadEvent{e}
			if err := s.ClipEvents(th.ID, one); err != nil {
				t.Fatal(err)
			}
			cut, _ := json.Marshal(map[string]any{"type": "thread_event", "project_id": th.ProjectID, "data": one[0]})
			sizes["whole"] += len(whole) + 8
			sizes["clipped"] += len(cut) + 8
			streams["whole"].frame(whole)
			streams["clipped"].frame(cut)
		}
	}
	for _, k := range []string{"whole", "clipped"} {
		t.Logf("%s: %d turns, %.1f KB per turn raw, %.1f KB per turn gzipped", k, turns,
			float64(sizes[k])/1024/float64(turns), float64(streams[k].n)/1024/float64(turns))
	}
}

type gzipCounter struct {
	n  int
	zw *gzip.Writer
}

func newGzipCounter() *gzipCounter {
	c := &gzipCounter{}
	c.zw, _ = gzip.NewWriterLevel(c, gzip.BestSpeed)
	return c
}

func (c *gzipCounter) Write(b []byte) (int, error) { c.n += len(b); return len(b), nil }

func (c *gzipCounter) frame(b []byte) {
	_, _ = c.zw.Write([]byte("data: "))
	_, _ = c.zw.Write(b)
	_, _ = c.zw.Write([]byte("\n\n"))
	_ = c.zw.Flush()
}
