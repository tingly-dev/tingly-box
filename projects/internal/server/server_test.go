package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project"
)

// fakeAnthropic is a minimal Anthropic Messages endpoint that streams a
// fixed reply and records the requests it got.
type fakeAnthropic struct {
	mu       sync.Mutex
	requests []map[string]any
	// reply, when set, decides the response: text, or a tool call when
	// tool is non-empty.
	reply func(body map[string]any) (text, tool string, input any)
}

func (f *fakeAnthropic) handler(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/v1/models":
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"id":"fake-model","display_name":"Fake Model","type":"model","created_at":"2025-01-01T00:00:00Z"}],"has_more":false,"first_id":"fake-model","last_id":"fake-model"}`)
		return
	case "/v1/messages":
	default:
		http.NotFound(w, r)
		return
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.mu.Lock()
	f.requests = append(f.requests, body)
	f.mu.Unlock()

	reply, tool := "Hello from fake", ""
	var toolInput any
	if f.reply != nil {
		reply, tool, toolInput = f.reply(body)
	} else if strings.Contains(fmt.Sprint(body["messages"]), "Write a short title") {
		reply = "Fake Title"
	}
	w.Header().Set("Content-Type", "text/event-stream")
	ev := func(name, data string) { fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, data) }
	ev("message_start", `{"type":"message_start","message":{"id":"m1","type":"message","role":"assistant","model":"fake-model","content":[],"stop_reason":null,"usage":{"input_tokens":42,"output_tokens":0}}}`)
	if tool != "" {
		in, _ := json.Marshal(toolInput)
		quoted, _ := json.Marshal(string(in))
		ev("content_block_start", fmt.Sprintf(`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_%d","name":%q,"input":{}}}`, len(f.chatRequests()), tool))
		ev("content_block_delta", fmt.Sprintf(`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":%s}}`, quoted))
		ev("content_block_stop", `{"type":"content_block_stop","index":0}`)
		ev("message_delta", `{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":7}}`)
		ev("message_stop", `{"type":"message_stop"}`)
		return
	}
	ev("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`)
	for _, part := range strings.SplitAfter(reply, " ") {
		b, _ := json.Marshal(part)
		ev("content_block_delta", fmt.Sprintf(`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":%s}}`, b))
	}
	ev("content_block_stop", `{"type":"content_block_stop","index":0}`)
	ev("message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}`)
	ev("message_stop", `{"type":"message_stop"}`)
}

func (f *fakeAnthropic) chatRequests() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.requests...)
}

type client struct {
	t    *testing.T
	base string
}

func (c client) do(method, path string, body any, out any) int {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, r)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(c.t, err)
	defer resp.Body.Close()
	if out != nil {
		require.NoError(c.t, json.NewDecoder(resp.Body).Decode(out))
	}
	return resp.StatusCode
}

func (c client) stream(path string, body any) []map[string]any {
	c.t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(c.base+path, "application/json", bytes.NewReader(b))
	require.NoError(c.t, err)
	defer resp.Body.Close()
	require.Equal(c.t, 200, resp.StatusCode)
	require.Equal(c.t, "text/event-stream", resp.Header.Get("Content-Type"))
	var events []map[string]any
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var ev map[string]any
		require.NoError(c.t, json.Unmarshal([]byte(line[6:]), &ev))
		events = append(events, ev)
	}
	return events
}

func types(events []map[string]any) []string {
	var out []string
	for _, e := range events {
		if e["type"] != "delta" || len(out) == 0 || out[len(out)-1] != "delta" {
			out = append(out, e["type"].(string))
		}
	}
	return out
}

// newServer runs a server on agents; nil runs every turn on a stand-in that
// just ends it, so no test starts the real Claude Code CLI (which would reach
// whatever gateway the default connection points at).
func newServer(t *testing.T, agents *project.Agents) (*db.Store, client) {
	return newServerAt(t, agents, t.TempDir())
}

// newServerAt is newServer with the data root given, for a test that reads or
// writes the files under it.
func newServerAt(t *testing.T, agents *project.Agents, root string) (*db.Store, client) {
	if agents == nil {
		idle := &enginetest.Agent{Script: func(*enginetest.Turn) error { return nil }}
		agents = &project.Agents{Service: idle.Service()}
	}
	store, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	engine, svc := start(ctx, Deps{Store: store, Layout: project.Layout{Root: root}, Agents: agents})
	// Stop and wait for the runtime before the store closes and the temp
	// directories go: a turn still finishing would write into both.
	t.Cleanup(func() {
		cancel()
		stop, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		svc.Stop(stop)
	})
	srv := httptest.NewServer(engine)
	t.Cleanup(srv.Close)
	return store, client{t: t, base: srv.URL + "/api/v1"}
}

func TestChatEndToEnd(t *testing.T) {
	fake := &fakeAnthropic{}
	upstream := httptest.NewServer(http.HandlerFunc(fake.handler))
	defer upstream.Close()
	_, c := newServer(t, nil)

	require.Equal(t, 200, c.do("PUT", "/settings", map[string]any{
		"api_style": "anthropic", "base_url": upstream.URL, "api_key": "sk-test-123456789", "default_model": "",
	}, nil))
	var st map[string]any
	c.do("GET", "/settings", nil, &st)
	assert.Equal(t, true, st["api_key_set"])
	assert.Equal(t, "…6789", st["api_key_hint"])
	assert.NotContains(t, fmt.Sprint(st), "sk-test")
	assert.Equal(t, upstream.URL+"/v1/messages", st["endpoint"])
	assert.Equal(t, true, st["threads"].(map[string]any)["via_connection"])

	var conv db.Conversation
	require.Equal(t, 201, c.do("POST", "/conversations", map[string]any{}, &conv))
	events := c.stream("/conversations/"+conv.ID+"/messages", map[string]any{"content": "When do we ship?"})
	assert.Equal(t, []string{"user_message", "delta", "assistant_message", "title", "done"}, types(events))

	var cd struct {
		Conversation db.Conversation `json:"conversation"`
		Messages     []db.Message    `json:"messages"`
	}
	c.do("GET", "/conversations/"+conv.ID, nil, &cd)
	assert.Equal(t, "Fake Title", cd.Conversation.Title)
	require.Len(t, cd.Messages, 2)
	assert.Equal(t, 42, cd.Messages[1].InputTokens)

	events = c.stream("/conversations/"+conv.ID+"/regenerate", map[string]any{})
	assert.Equal(t, []string{"delta", "assistant_message", "done"}, types(events))
	var list struct {
		Conversations []map[string]any `json:"conversations"`
	}
	c.do("GET", "/conversations?q=ship", nil, &list)
	require.Len(t, list.Conversations, 1)
}

func TestSendWithoutConnectionKeepsNothing(t *testing.T) {
	store, c := newServer(t, nil)
	require.Equal(t, 200, c.do("PUT", "/settings", map[string]any{
		"api_style": "anthropic", "base_url": "http://127.0.0.1:1", "default_model": "",
	}, nil))
	var conv db.Conversation
	c.do("POST", "/conversations", map[string]any{}, &conv)
	var e map[string]any
	assert.Equal(t, 400, c.do("POST", "/conversations/"+conv.ID+"/messages", map[string]any{"content": "hi"}, &e))
	assert.Contains(t, e["error"], "no default model")
	n, _ := store.CountMessages(conv.ID)
	assert.Zero(t, n, "the user's message is not saved when the turn cannot start")
}

// commitAgents run each thread turn by committing one file.
func commitAgents() *project.Agents {
	a := &enginetest.Agent{Script: func(turn *enginetest.Turn) error {
		if turn.Opts.CustomSystemPrompt != "" {
			if strings.Contains(turn.Prompt, `<event source="thread"`) {
				turn.Say("The login bug fix is ready for review.", 1, 1)
				return nil
			}
			data, err := os.ReadFile(turn.Opts.MCPConfigPath)
			if err != nil {
				return err
			}
			var config struct {
				MCPServers map[string]struct {
					URL string `json:"url"`
				} `json:"mcpServers"`
			}
			if err := json.Unmarshal(data, &config); err != nil {
				return err
			}
			client := mcp.NewClient(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
			session, err := client.Connect(turn.Ctx, &mcp.StreamableClientTransport{Endpoint: config.MCPServers["tingly-projects"].URL}, nil)
			if err != nil {
				return err
			}
			defer session.Close()
			result, err := session.CallTool(turn.Ctx, &mcp.CallToolParams{Name: "start_thread", Arguments: map[string]any{"title": "Fix login bug", "task": "Fix the login bug and commit."}})
			if err != nil {
				return err
			}
			if result.IsError {
				return fmt.Errorf("start_thread: %v", result.Content)
			}
			turn.Say("Started a thread for the login bug.", 1, 1)
			return nil
		}
		dir := turn.Opts.ProjectPath
		turn.Say("Fixing it.", 60, 10)
		if err := os.WriteFile(filepath.Join(dir, "fix.txt"), []byte("fixed\n"), 0o644); err != nil {
			return err
		}
		for _, args := range [][]string{{"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "fix"}} {
			if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
				return fmt.Errorf("%v: %s", err, out)
			}
		}
		turn.Say("Fixed the login bug; committed fix.txt.", 40, 10)
		return nil
	}}
	return &project.Agents{Service: a.Service()}
}

func gitRepo(t *testing.T) string {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init"}} {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	return dir
}

func TestCoordinatorRecoveryEndpoint(t *testing.T) {
	store, c := newServer(t, commitAgents())
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Recovery"}, &p))
	event := &db.ThreadEvent{ThreadID: p.MainThreadID, Kind: db.EvUser, Content: "interrupted"}
	require.NoError(t, store.AddWorkerInput(event))
	input, err := store.ClaimWorkerInput(p.MainThreadID)
	require.NoError(t, err)
	require.NoError(t, store.FinishWorkerInput(input.ID, false))
	var before struct {
		Recovery string `json:"coordinator_recovery"`
	}
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID, nil, &before))
	require.Equal(t, input.ID, before.Recovery)
	require.Equal(t, 400, c.do("POST", "/projects/"+p.ID+"/coordinator/recover", map[string]any{"input_id": input.ID, "action": "invalid"}, nil))
	require.Equal(t, 200, c.do("POST", "/projects/"+p.ID+"/coordinator/recover", map[string]any{"input_id": input.ID, "action": "skip"}, nil))
	var after struct {
		Recovery string `json:"coordinator_recovery"`
	}
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID, nil, &after))
	require.Empty(t, after.Recovery)
}

// The stop endpoint answers with the refreshed detail: an idle coordinator
// takes a stop as a no-op rather than an error.
func TestCoordinatorStopEndpoint(t *testing.T) {
	_, c := newServer(t, commitAgents())
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Stoppable"}, &p))
	var got struct {
		Busy        bool   `json:"coordinator_busy"`
		Recovery    string `json:"coordinator_recovery"`
		Coordinator struct {
			Status string `json:"status"`
		} `json:"coordinator"`
	}
	require.Equal(t, 200, c.do("POST", "/projects/"+p.ID+"/coordinator/stop", nil, &got))
	require.False(t, got.Busy)
	require.Empty(t, got.Recovery)
	require.Equal(t, db.ThreadIdle, got.Coordinator.Status)
}

// Restart answers with the refreshed detail, leaves an interrupted input for
// the user to decide, and an idle coordinator takes it as a no-op.
func TestCoordinatorRestartEndpoint(t *testing.T) {
	store, c := newServer(t, commitAgents())
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Restartable"}, &p))
	require.NoError(t, store.AddWorkerInput(&db.ThreadEvent{ThreadID: p.MainThreadID, Kind: db.EvUser, Content: "interrupted"}))
	input, err := store.ClaimWorkerInput(p.MainThreadID)
	require.NoError(t, err)
	require.NoError(t, store.FinishWorkerInput(input.ID, false))
	var got struct {
		Busy     bool   `json:"coordinator_busy"`
		Recovery string `json:"coordinator_recovery"`
	}
	require.Equal(t, 200, c.do("POST", "/projects/"+p.ID+"/coordinator/restart", nil, &got))
	require.False(t, got.Busy)
	require.Equal(t, input.ID, got.Recovery)
	require.Equal(t, 404, c.do("POST", "/projects/nope/coordinator/restart", nil, nil))
}

func TestProjectDetailCarriesTheCoordinatorStatus(t *testing.T) {
	store, c := newServer(t, commitAgents())
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Status"}, &p))
	main, err := store.GetThread(p.MainThreadID)
	require.NoError(t, err)
	main.Turns, main.ReportedModel = 3, "cc-model"
	main.AddUsage(db.Usage{Input: 900, Output: 50, CacheRead: 700, ContextTokens: 800, ContextWindow: 200000, DurationMS: 2500}, time.Now().UTC())
	require.NoError(t, store.SaveThread(main))
	require.NoError(t, store.AddWorkerInput(&db.ThreadEvent{ThreadID: p.MainThreadID, Kind: db.EvUser, Content: "one"}))
	require.NoError(t, store.AddWorkerInput(&db.ThreadEvent{ThreadID: p.MainThreadID, Kind: db.EvUser, Content: "two"}))
	var got struct {
		Coordinator struct {
			Turns         int    `json:"turns"`
			InputTokens   int64  `json:"input_tokens"`
			CacheRead     int64  `json:"cache_read_tokens"`
			ContextTokens int64  `json:"context_tokens"`
			ContextWindow int    `json:"context_window"`
			LastTurnMS    int64  `json:"last_turn_ms"`
			ReportedModel string `json:"reported_model"`
		} `json:"coordinator"`
		Queued int `json:"coordinator_queued"`
	}
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID, nil, &got))
	require.Equal(t, 3, got.Coordinator.Turns)
	require.EqualValues(t, 900, got.Coordinator.InputTokens)
	require.EqualValues(t, 700, got.Coordinator.CacheRead)
	require.EqualValues(t, 800, got.Coordinator.ContextTokens)
	require.Equal(t, 200000, got.Coordinator.ContextWindow)
	require.EqualValues(t, 2500, got.Coordinator.LastTurnMS)
	require.Equal(t, "cc-model", got.Coordinator.ReportedModel)
	require.Equal(t, 2, got.Queued)
}

func TestCoordinatorStatusReadsLikeAThreadsStatus(t *testing.T) {
	var failed atomic.Bool
	failing := &enginetest.Agent{Script: func(turn *enginetest.Turn) error {
		// Once: a later turn's prompt may carry the conversation before it.
		if strings.Contains(turn.Prompt, "please fail") && failed.CompareAndSwap(false, true) {
			return errors.New("scripted failure")
		}
		turn.Say("ok", 1, 1)
		return nil
	}}
	_, c := newServer(t, &project.Agents{Service: failing.Service()})
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "State"}, &p))
	var detail struct {
		Coordinator struct {
			Status     string `json:"status"`
			WaitReason string `json:"wait_reason"`
		} `json:"coordinator"`
	}
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID, nil, &detail))
	require.Equal(t, db.ThreadIdle, detail.Coordinator.Status)

	// The main thread's row carries the status (worker-loop.md Q5): a turn
	// that fails leaves its message interrupted, which waits on the user, as
	// a thread's question does.
	require.Equal(t, 200, c.do("POST", "/projects/threads/"+p.MainThreadID+"/messages", map[string]any{"content": "please fail"}, nil))
	require.Eventually(t, func() bool {
		return c.do("GET", "/projects/"+p.ID, nil, &detail) == 200 && detail.Coordinator.Status == db.ThreadWaiting
	}, 5*time.Second, 10*time.Millisecond)
	require.NotEmpty(t, detail.Coordinator.WaitReason)
	var row struct {
		Thread db.Thread `json:"thread"`
	}
	require.Equal(t, 200, c.do("GET", "/projects/threads/"+p.MainThreadID, nil, &row))
	require.Equal(t, db.ThreadWaiting, row.Thread.Status, "the thread read says the same")

	// A new message goes on (Q4): it skips the interrupted one, and the
	// coordinator rests again.
	require.Equal(t, 200, c.do("POST", "/projects/threads/"+p.MainThreadID+"/messages", map[string]any{"content": "go on"}, nil))
	require.Eventually(t, func() bool {
		detail.Coordinator.Status, detail.Coordinator.WaitReason = "", ""
		return c.do("GET", "/projects/"+p.ID, nil, &detail) == 200 && detail.Coordinator.Status == db.ThreadIdle
	}, 5*time.Second, 10*time.Millisecond)
	require.Empty(t, detail.Coordinator.WaitReason)
}

func TestProjectEndToEnd(t *testing.T) {
	fake := &fakeAnthropic{reply: func(body map[string]any) (string, string, any) {
		msgs, _ := body["messages"].([]any)
		last, _ := json.Marshal(msgs[len(msgs)-1])
		switch {
		case strings.Contains(string(last), "tool_result"):
			return "Started a thread for the login bug.", "", nil
		case strings.Contains(string(last), "Coordinator check-in"):
			return "The login bug fix is ready for review.", "", nil
		default:
			return "", "start_thread", map[string]string{"title": "Fix login bug", "task": "Fix the login bug and commit."}
		}
	}}
	upstream := httptest.NewServer(http.HandlerFunc(fake.handler))
	defer upstream.Close()
	store, c := newServer(t, commitAgents())
	require.Equal(t, 200, c.do("PUT", "/settings", map[string]any{"api_style": "anthropic", "base_url": upstream.URL, "default_model": "fake-model"}, nil))

	repo := gitRepo(t)
	var insp map[string]any
	c.do("POST", "/projects/repos/inspect", map[string]any{"path": repo}, &insp)
	assert.Equal(t, true, insp["ok"])
	assert.Equal(t, "main", insp["branch"])
	c.do("POST", "/projects/repos/inspect", map[string]any{"path": t.TempDir()}, &insp)
	assert.Contains(t, insp["error"], "not a git repository")

	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Auth", "goal": "Login works", "repos": []string{repo}}, &p))
	require.Len(t, p.Repos, 1)
	assert.Equal(t, "main", p.Repos[0].BaseBranch)

	// Live events.
	resp, err := http.Get(c.base + "/projects/" + p.ID + "/events")
	require.NoError(t, err)
	defer resp.Body.Close()
	sse := bufio.NewScanner(resp.Body)
	require.True(t, sse.Scan()) // ": connected"

	require.NotEmpty(t, p.MainThreadID)
	assert.Equal(t, db.ProjectProject, p.Type)
	main := "/projects/threads/" + p.MainThreadID
	require.Equal(t, 200, c.do("POST", main+"/messages", map[string]any{"content": "Users can't log in, please fix."}, nil))

	// The coordinator starts a thread; it commits and the coordinator relays the report.
	var msgs struct {
		Events []db.ThreadEvent `json:"events"`
	}
	require.Eventually(t, func() bool {
		c.do("GET", main+"/events?limit=200", nil, &msgs)
		for _, m := range msgs.Events {
			if strings.Contains(m.Content, "ready for review") {
				return true
			}
		}
		return false
	}, 10*time.Second, 50*time.Millisecond)
	kinds := []string{}
	for _, m := range msgs.Events {
		kinds = append(kinds, m.Kind)
	}
	assert.Equal(t, []string{"user", "thread_started", "assistant", "thread_update", "assistant"}, kinds)

	var detail struct {
		Threads []db.Thread `json:"threads"`
		Counts  map[string]int
	}
	c.do("GET", "/projects/"+p.ID, nil, &detail)
	require.Len(t, detail.Threads, 1)
	th := detail.Threads[0]
	assert.Equal(t, db.ThreadReady, th.Status)
	assert.Equal(t, p.MainThreadID, th.ParentID)
	assert.Equal(t, 1, th.Seq)
	assert.Equal(t, db.AgentClaudeCode, th.Agent)
	var started []db.ThreadEvent
	for _, m := range msgs.Events {
		if m.Kind == db.EvThreadStarted {
			started = append(started, m)
		}
	}
	require.Len(t, started, 1)
	var worker struct {
		Events []db.ThreadEvent `json:"events"`
	}
	c.do("GET", "/projects/threads/"+th.ID+"/events", nil, &worker)
	require.NotEmpty(t, worker.Events)
	assert.Equal(t, db.SourceThread, worker.Events[0].Source, "the coordinator's task is a message from the main thread")
	assert.Equal(t, p.MainThreadID, worker.Events[0].SourceRef)
	assert.Equal(t, 1, detail.Counts["ready"])

	var gotEvent bool
	deadline := time.After(2 * time.Second)
	lines := make(chan string)
	go func() {
		for sse.Scan() {
			lines <- sse.Text()
		}
	}()
	for !gotEvent {
		select {
		case l := <-lines:
			gotEvent = strings.Contains(l, `"type":"thread"`)
		case <-deadline:
			t.Fatal("no thread event on the stream")
		}
	}

	// Threads are addressed by id alone; the project is read from the thread.
	var got struct {
		Thread db.Thread `json:"thread"`
	}
	require.Equal(t, 200, c.do("GET", "/projects/threads/"+th.ID, nil, &got))
	assert.Equal(t, p.ID, got.Thread.ProjectID)
	require.Equal(t, 404, c.do("GET", "/projects/threads/not-a-thread", nil, nil))
	var listed struct {
		Threads []db.Thread `json:"threads"`
	}
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID+"/threads", nil, &listed))
	require.Len(t, listed.Threads, 1, "the main thread is the conversation, not one of the project's threads")

	var diff struct {
		Files []struct {
			Path      string `json:"path"`
			Status    string `json:"status"`
			Additions int    `json:"additions"`
		} `json:"files"`
	}
	require.Equal(t, 400, c.do("GET", "/projects/threads/"+th.ID+"/prs/12/diff", nil, nil), "a PR the thread does not hold")
	require.NoError(t, store.UpdateThreadLinks(th.ID, func(l []db.ThreadLink) []db.ThreadLink {
		return append(l, db.ThreadLink{Kind: db.LinkPR, Repo: "acme/widgets", Number: 12, State: db.LinkStateOpen, Head: th.Branch, Base: th.BaseBranch, Role: db.LinkOpened})
	}))
	require.Equal(t, 400, c.do("GET", "/projects/threads/"+th.ID+"/prs/x/diff", nil, nil))
	require.Equal(t, 200, c.do("GET", "/projects/threads/"+th.ID+"/prs/12/diff", nil, &diff))
	require.Len(t, diff.Files, 1)
	assert.Equal(t, "fix.txt", diff.Files[0].Path)
	var fileDiff map[string]any
	require.Equal(t, 200, c.do("GET", "/projects/threads/"+th.ID+"/prs/12/diff/file?path=fix.txt", nil, &fileDiff))
	assert.Contains(t, fileDiff["patch"], "+")
	require.Equal(t, 400, c.do("GET", "/projects/threads/"+th.ID+"/prs/12/diff/file?path=", nil, nil))

	for _, bad := range []any{nil, map[string]any{}, map[string]any{"method": "merge"}, map[string]any{"method": "rebase"}} {
		require.Equal(t, 400, c.do("POST", "/projects/threads/"+th.ID+"/merge", bad, nil), "%v", bad)
	}
	// Merging is done on GitHub; this repository has no origin, so both methods say so
	// and nothing is merged locally (the GitHub side is tested in the project package).
	for _, method := range []string{"squash", "merge_request"} {
		var refused map[string]any
		require.Equal(t, 400, c.do("POST", "/projects/threads/"+th.ID+"/merge", map[string]any{"method": method}, &refused), method)
		assert.Contains(t, refused["error"], "no origin remote", method)
	}
	assert.NoFileExists(t, filepath.Join(repo, "fix.txt"))

	// Memory and library.
	require.Equal(t, 200, c.do("PUT", "/projects/"+p.ID+"/memory/auth.md", map[string]any{"content": "Use OAuth."}, nil))
	var mem map[string]any
	c.do("GET", "/projects/"+p.ID+"/memory", nil, &mem)
	assert.Len(t, mem["files"], 2)
	assert.Equal(t, 400, c.do("PUT", "/projects/"+p.ID+"/memory/bad%20name.md", map[string]any{"content": "x"}, nil))

	var usage map[string]any
	c.do("GET", "/projects/"+p.ID+"/usage", nil, &usage)
	assert.Len(t, usage["by_thread"], 1)

	// Pause blocks new work; archive then delete.
	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"paused": true}, nil))
	assert.Equal(t, 409, c.do("POST", main+"/messages", map[string]any{"content": "more"}, nil))
	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"paused": false, "archived": true}, nil))
	var list map[string][]map[string]any
	c.do("GET", "/projects?archived=true", nil, &list)
	assert.Len(t, list["projects"], 1)
	// DELETE is a soft delete that needs the project's name: the project
	// disappears, its rows and everything on disk stay, and it can come back.
	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"archived": false}, nil))
	assert.Equal(t, 400, c.do("DELETE", "/projects/"+p.ID, nil, nil), "a bare DELETE (the old archive call) deletes nothing")
	assert.Equal(t, 400, c.do("DELETE", "/projects/"+p.ID, map[string]any{"confirm_name": "Au"}, nil))
	assert.Equal(t, 200, c.do("GET", "/projects/"+p.ID, nil, nil))
	require.Equal(t, 200, c.do("DELETE", "/projects/"+p.ID, map[string]any{"confirm_name": "Auth"}, nil))
	assert.Equal(t, 404, c.do("GET", "/projects/"+p.ID, nil, nil))
	assert.Equal(t, 404, c.do("GET", "/projects/threads/"+th.ID, nil, nil), "its threads went with it")
	assert.Equal(t, 404, c.do("PATCH", "/projects/"+p.ID, map[string]any{"archived": false}, nil), "unarchiving cannot bring it back")
	c.do("GET", "/projects?archived=true", nil, &list)
	assert.Empty(t, list["projects"])
	var deleted map[string][]db.Project
	require.Equal(t, 200, c.do("GET", "/projects/deleted", nil, &deleted))
	require.Len(t, deleted["projects"], 1)
	assert.Equal(t, p.ID, deleted["projects"][0].ID)
	var left map[string]any
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID+"/leftovers", nil, &left))
	assert.NotEmpty(t, left["items"])
	_, err = store.GetThread(th.ID)
	require.NoError(t, err)
	assert.DirExists(t, th.Cwd)
	var restored db.Project
	require.Equal(t, 200, c.do("POST", "/projects/"+p.ID+"/restore", nil, &restored))
	assert.Nil(t, restored.DeletedAt)
	assert.NotNil(t, restored.ArchivedAt, "it comes back archived")
	assert.Equal(t, 200, c.do("GET", "/projects/threads/"+th.ID, nil, nil))
	assert.Equal(t, 404, c.do("POST", "/projects/no-such/restore", nil, nil))
}

// The composer's effort picks persist beside each model pick, only ladder
// levels are accepted, and a folder has no thread default to set.
func TestProjectEffortSettings(t *testing.T) {
	_, c := newServer(t, nil)
	var p db.Project
	require.Equal(t, http.StatusCreated, c.do("POST", "/projects", map[string]any{"name": "efforts"}, &p))

	var saved db.Project
	require.Equal(t, http.StatusOK, c.do("PATCH", "/projects/"+p.ID, map[string]any{"coordinator_effort": "high", "thread_effort": "low"}, &saved))
	assert.Equal(t, "high", saved.CoordinatorEffort)
	assert.Equal(t, "low", saved.ThreadEffort)

	// Back to the default.
	require.Equal(t, http.StatusOK, c.do("PATCH", "/projects/"+p.ID, map[string]any{"coordinator_effort": ""}, &saved))
	assert.Equal(t, "", saved.CoordinatorEffort)

	// The server refuses what the ladder does not speak.
	assert.Equal(t, http.StatusBadRequest, c.do("PATCH", "/projects/"+p.ID, map[string]any{"coordinator_effort": "ultra"}, nil))

	// A folder has no thread defaults.
	var f db.Project
	require.Equal(t, http.StatusOK, c.do("POST", "/projects", map[string]any{"type": "folder", "name": "notes", "path": t.TempDir()}, &f))
	assert.Equal(t, http.StatusBadRequest, c.do("PATCH", "/projects/"+f.ID, map[string]any{"thread_effort": "high"}, nil))
}

func TestProjectWorktreeSetting(t *testing.T) {
	_, c := newServer(t, nil)
	var p db.Project
	require.Equal(t, http.StatusCreated, c.do("POST", "/projects", map[string]any{"name": "shared"}, &p))
	assert.False(t, p.DisableWorktree)
	require.Equal(t, http.StatusOK, c.do("PATCH", "/projects/"+p.ID, map[string]any{"disable_worktree": true}, &p))
	assert.True(t, p.DisableWorktree)
	var detail struct {
		Project db.Project `json:"project"`
	}
	require.Equal(t, http.StatusOK, c.do("GET", "/projects/"+p.ID, nil, &detail))
	assert.True(t, detail.Project.DisableWorktree)
	id := p.ID
	p = db.Project{}
	require.Equal(t, http.StatusOK, c.do("PATCH", "/projects/"+id, map[string]any{"disable_worktree": false}, &p))
	assert.False(t, p.DisableWorktree)
}

// The events stream outlives the server's WriteTimeout: cut at it, every open
// page reconnects and re-fetches everything it shows.
func TestEventStreamOutlivesWriteTimeout(t *testing.T) {
	store, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	srv := httptest.NewUnstartedServer(New(ctx, Deps{Store: store, Layout: project.Layout{Root: t.TempDir()}, Agents: commitAgents()}))
	srv.Config.WriteTimeout = 200 * time.Millisecond
	srv.Start()
	t.Cleanup(srv.Close)
	c := client{t: t, base: srv.URL + "/api/v1"}

	resp, err := http.Get(c.base + "/projects/events")
	require.NoError(t, err)
	defer resp.Body.Close()
	lines := make(chan string)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()

	time.Sleep(500 * time.Millisecond)
	var p db.Project
	require.Equal(t, http.StatusCreated, c.do("POST", "/projects", map[string]any{"name": "late"}, &p))
	require.Equal(t, http.StatusOK, c.do("PATCH", "/projects/"+p.ID, map[string]any{"starred": true}, nil))
	deadline := time.After(3 * time.Second)
	for {
		select {
		case line, ok := <-lines:
			require.True(t, ok, "the stream was cut")
			if strings.HasPrefix(line, "data: ") && strings.Contains(line, p.ID) {
				return
			}
		case <-deadline:
			t.Fatal("no event after the write timeout")
		}
	}
}
