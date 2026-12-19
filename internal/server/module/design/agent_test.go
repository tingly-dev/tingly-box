package design

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
)

// fixture is a projects root with two Design projects and a scripted agent:
// no Claude Code process and no model call.
func agentFixture(t *testing.T, script func(*enginetest.Turn) error) (*Agent, *enginetest.Agent, string) {
	t.Helper()
	root := t.TempDir()
	for _, p := range []string{"one", "two", ".trash/old"} {
		if err := os.MkdirAll(filepath.Join(root, p), 0700); err != nil {
			t.Fatal(err)
		}
	}
	fake := &enginetest.Agent{Script: script}
	env := func(context.Context) ([]string, string) {
		return []string{"ANTHROPIC_BASE_URL=http://gateway"}, "tb-model"
	}
	a, err := NewAgent(root, fake.Service(), env)
	if err != nil {
		t.Fatal(err)
	}
	return a, fake, root
}

func drain(t *testing.T, turn AgentTurn) []map[string]any {
	t.Helper()
	var out []map[string]any
	timeout := time.After(5 * time.Second)
	for {
		select {
		case raw, ok := <-turn.Messages():
			if !ok {
				return out
			}
			var m map[string]any
			if err := json.Unmarshal(raw, &m); err != nil {
				t.Fatalf("event is not JSON: %s", raw)
			}
			out = append(out, m)
		case <-timeout:
			t.Fatal("turn did not end")
		}
	}
}

func TestAgentRunsInProjectFolderAndStreams(t *testing.T) {
	a, fake, root := agentFixture(t, func(turn *enginetest.Turn) error {
		if err := os.WriteFile(filepath.Join(turn.Opts.ProjectPath, "Main.dc.html"), []byte("<h1>Edited</h1>"), 0600); err != nil {
			return err
		}
		turn.Init("tb-model")
		turn.Say("Changed the heading.", 1, 1)
		return nil
	})
	session := "3f2c3c0e-6a4f-4d8e-9b1a-2f6c1d1e5a7b"
	turn, err := a.Start(context.Background(), AgentRun{Dir: filepath.Join(root, "one"), Prompt: "Change the heading", SystemPrompt: "design rules", Resume: session, AllowedTools: []string{"Read", "Edit"}})
	if err != nil {
		t.Fatal(err)
	}
	events := drain(t, turn)
	if err := turn.Wait(); err != nil {
		t.Fatal(err)
	}
	var text string
	for _, e := range events {
		if e["type"] == "assistant" {
			b, _ := json.Marshal(e)
			text = string(b)
		}
	}
	if !strings.Contains(text, "Changed the heading.") {
		t.Fatalf("no assistant text streamed: %v", events)
	}
	if first := events[0]; first["type"] != "system" || first["subtype"] != "init" || first["session_id"] != session {
		t.Fatalf("Go reads the session from the init line: %v", first)
	}
	if last := events[len(events)-1]; last["type"] != "result" {
		t.Fatalf("the turn did not end with Claude Code's result line: %v", last)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "one", "Main.dc.html")); string(b) != "<h1>Edited</h1>" {
		t.Fatal("the agent did not work in the project folder")
	}
	opts := fake.Launches()[0]
	want, _ := filepath.EvalSymlinks(filepath.Join(root, "one"))
	switch {
	case opts.ProjectPath != want:
		t.Fatalf("cwd %q, want %q", opts.ProjectPath, want)
	case opts.SessionID != session || !opts.Resume:
		t.Fatalf("did not continue the project's session: %q resume=%v", opts.SessionID, opts.Resume)
	case opts.AppendSystemPrompt != "design rules" || strings.Join(opts.AllowedTools, ",") != "Read,Edit":
		t.Fatal("system prompt not passed")
	case opts.PermissionMode != "acceptEdits":
		t.Fatalf("permission mode %q", opts.PermissionMode)
	case opts.Model != "tb-model" || len(opts.Env) == 0 || opts.Env[0] != "ANTHROPIC_BASE_URL=http://gateway":
		t.Fatal("not routed through the TB gateway")
	}
}

func TestAgentStartsANewSessionWhenNoneIsKept(t *testing.T) {
	a, fake, root := agentFixture(t, func(turn *enginetest.Turn) error { return nil })
	turn, err := a.Start(context.Background(), AgentRun{Dir: filepath.Join(root, "two"), Prompt: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	drain(t, turn)
	opts := fake.Launches()[0]
	if opts.Resume || !sessionID.MatchString(opts.SessionID) {
		t.Fatalf("want a fresh session id, got %q resume=%v", opts.SessionID, opts.Resume)
	}
}

func TestAgentRefusesFoldersOutsideTheProjects(t *testing.T) {
	a, fake, root := agentFixture(t, func(*enginetest.Turn) error { return nil })
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "file"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{
		root, outside, filepath.Join(root, "linked"), filepath.Join(root, ".trash"), filepath.Join(root, ".trash", "old"),
		filepath.Join(root, "missing"), filepath.Join(root, "file"), filepath.Join(root, "one", ".."), "one", "",
	} {
		if _, err := a.Start(context.Background(), AgentRun{Dir: dir, Prompt: "hi"}); !errors.Is(err, ErrAgentDir) {
			t.Errorf("%q: got %v, want ErrAgentDir", dir, err)
		}
	}
	if _, err := a.Start(context.Background(), AgentRun{Dir: filepath.Join(root, "one"), Prompt: "hi", Resume: "../../etc"}); err == nil {
		t.Error("accepted a malformed session id")
	}
	if _, err := a.Start(context.Background(), AgentRun{Dir: filepath.Join(root, "one"), Prompt: "  "}); err == nil {
		t.Error("accepted an empty prompt")
	}
	if n := len(fake.Launches()); n != 0 {
		t.Fatalf("%d turns launched for refused runs", n)
	}
}

func TestAgentStopEndsOnlyThatTurn(t *testing.T) {
	release := make(chan struct{})
	a, _, root := agentFixture(t, func(turn *enginetest.Turn) error {
		select {
		case <-turn.Ctx.Done():
			return turn.Ctx.Err()
		case <-release:
			turn.Say("finished", 1, 1)
			return nil
		}
	})
	first, err := a.Start(context.Background(), AgentRun{Dir: filepath.Join(root, "one"), Prompt: "slow"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.Start(context.Background(), AgentRun{Dir: filepath.Join(root, "two"), Prompt: "slow"})
	if err != nil {
		t.Fatal(err)
	}
	first.Stop()
	drain(t, first)
	if err := first.Wait(); err == nil {
		t.Fatal("stopped turn reported success")
	}
	select {
	case _, ok := <-second.Messages():
		if !ok {
			t.Fatal("stopping one turn ended another")
		}
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	drain(t, second)
	if err := second.Wait(); err != nil {
		t.Fatalf("the other turn failed: %v", err)
	}
	first.Stop() // after the end: harmless
}

func TestAgentDeniesPromptsItCannotShow(t *testing.T) {
	a, _, root := agentFixture(t, func(turn *enginetest.Turn) error {
		r, err := turn.Approve("req-1", "Bash", map[string]any{"command": "rm -rf /"})
		if err != nil {
			return err
		}
		if r.Approved {
			return errors.New("approved without a person")
		}
		ask, err := turn.Ask("req-2", "Which colour?")
		if err != nil {
			return err
		}
		if ask.Approved {
			return errors.New("answered without a person")
		}
		return nil
	})
	turn, err := a.Start(context.Background(), AgentRun{Dir: filepath.Join(root, "one"), Prompt: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	drain(t, turn)
	if err := turn.Wait(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentSendQueuesForTheNextTurn(t *testing.T) {
	a, _, root := agentFixture(t, func(*enginetest.Turn) error { return nil })
	turn, err := a.Start(context.Background(), AgentRun{Dir: filepath.Join(root, "one"), Prompt: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if err := turn.Send("more"); !errors.Is(err, ErrAgentNotInjectable) {
		t.Fatalf("got %v", err)
	}
	drain(t, turn)
}

func TestAgentAddDirsAreReadableOnly(t *testing.T) {
	skills := t.TempDir()
	var settings string
	a, _, root := agentFixture(t, func(turn *enginetest.Turn) error {
		b, err := os.ReadFile(turn.Opts.SettingsPath)
		settings = string(b)
		return err
	})
	turn, err := a.Start(context.Background(), AgentRun{Dir: filepath.Join(root, "one"), Prompt: "hi", AddDirs: []string{skills}})
	if err != nil {
		t.Fatal(err)
	}
	drain(t, turn)
	if err := turn.Wait(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(settings, skills) {
		t.Fatalf("extra directory not granted: %s", settings)
	}
	if _, err := a.Start(context.Background(), AgentRun{Dir: filepath.Join(root, "one"), Prompt: "hi", AddDirs: []string{"relative"}}); err == nil {
		t.Fatal("accepted a relative directory")
	}
}

func TestAgentTurnEndsWithItsContext(t *testing.T) {
	a, _, root := agentFixture(t, func(turn *enginetest.Turn) error {
		<-turn.Ctx.Done()
		return turn.Ctx.Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	turn, err := a.Start(ctx, AgentRun{Dir: filepath.Join(root, "one"), Prompt: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	cancel() // the handler closing
	drain(t, turn)
	if err := turn.Wait(); err == nil {
		t.Fatal("a cancelled turn reported success")
	}
}

var _ = agentboot.AgentTypeClaude

// The Workspace with the runner: the editor's own agent routes, behind the
// workspace's session, edit the project folder and keep its conversation.
func TestWorkspaceAgent(t *testing.T) {
	root := t.TempDir()
	fake := &enginetest.Agent{Script: func(turn *enginetest.Turn) error {
		turn.Init("tb-model")
		if err := os.WriteFile(filepath.Join(turn.Opts.ProjectPath, "Main.dc.html"), []byte("<h1>By the agent</h1>"), 0600); err != nil {
			return err
		}
		turn.Say("Done.", 1, 1)
		return nil
	}}
	agent, err := NewAgent(root, fake.Service(), nil)
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(root, func() string { return "admin" }, agent, Render{})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	var cookie *http.Cookie
	call := func(method, path, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, Prefix+path, strings.NewReader(body))
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		if path == "/session" {
			r.Header.Set("Authorization", "Bearer admin")
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		if path == "/session" {
			cookie = w.Result().Cookies()[0]
		}
		return w.Body.String()
	}
	const p = "/api/projects/demo/"
	call("POST", p+"delegate", `{"prompt":"hi"}`, 401)
	call("POST", "/session", "", 200)
	if health := call("GET", "/api/health", "", 200); !strings.Contains(health, `"agent":true`) {
		t.Fatalf("agent not advertised: %s", health)
	}
	call("POST", "/api/projects", `{"name":"demo","kind":"design","title":"Demo"}`, 200)
	call("POST", p+"delegate", `{"prompt":"Make the title bolder"}`, 200)
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(call("GET", p+"conversation", "", 200), "session") {
		if time.Now().After(deadline) {
			t.Fatal("the run kept no conversation")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "demo", "Main.dc.html")); string(b) != "<h1>By the agent</h1>" {
		t.Fatalf("the agent did not edit the project: %q", b)
	}
	if got := fake.Launches(); len(got) != 1 || !strings.HasSuffix(got[0].ProjectPath, string(filepath.Separator)+"demo") {
		t.Fatalf("launches: %+v", got)
	}
	call("POST", p+"delegate", `{"prompt":"Again"}`, 200)
	for len(fake.Launches()) < 2 {
		if time.Now().After(deadline) {
			t.Fatal("second run did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if second := fake.Launches()[1]; !second.Resume || second.SessionID != fake.Launches()[0].SessionID {
		t.Fatalf("the project's conversation was not continued: %+v", second)
	}
}
