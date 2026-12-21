package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/agentboot/process"
	"github.com/tingly-dev/tingly-box/sandbox"
)

// memStore records what the engine writes.
type memStore struct {
	mu      sync.Mutex
	entries map[string][]Entry
}

func newMemStore() *memStore { return &memStore{entries: map[string][]Entry{}} }

func (m *memStore) Append(id string, e Entry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries[id] = append(m.entries[id], e)
}
func (m *memStore) SetRunning(string) bool           { return true }
func (m *memStore) SetCompleted(string, string) bool { return true }
func (m *memStore) SetFailed(string, string) bool    { return true }
func (m *memStore) SetInterrupted(string)            {}

func (m *memStore) count(id string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.entries[id])
}

func TestReleaseRefusesBackgroundWorkAndSettlingCallback(t *testing.T) {
	e := New(Config{Store: newMemStore()})
	t.Cleanup(func() { e.Shutdown(context.Background()) })
	e.mu.Lock()
	e.live["s"] = []TaskBrief{{TaskID: "task"}}
	e.mu.Unlock()
	if err := e.Release("s"); !errors.Is(err, ErrBusy) {
		t.Fatalf("Release with background work = %v, want ErrBusy", err)
	}
	e.mu.Lock()
	delete(e.live, "s")
	e.settling["s"] = 1
	e.mu.Unlock()
	if err := e.Release("s"); !errors.Is(err, ErrBusy) {
		t.Fatalf("Release during callback = %v, want ErrBusy", err)
	}
}

func TestStart_LosingClaimRecordsNothing(t *testing.T) {
	store := newMemStore()
	e := New(Config{Store: store})
	t.Cleanup(func() { e.Shutdown(context.Background()) })

	// Simulate a concurrent send that already won the claim.
	e.mu.Lock()
	e.runs["s1"] = &run{cancel: func() {}, done: make(chan struct{})}
	e.mu.Unlock()

	if e.Start("s1", t.TempDir(), "second", true, nil) {
		t.Fatal("Start succeeded while another turn held the claim")
	}
	if n := store.count("s1"); n != 0 {
		t.Fatalf("losing Start wrote %d transcript entries, want none", n)
	}
	if err := e.Release("s1"); err != ErrBusy {
		t.Fatalf("Release during a turn = %v, want ErrBusy", err)
	}
}

// An edited profile keeps its settings path, so the path alone would let a
// resident process keep running on the settings it was launched with.
// The connection default carries its preferences in opts.Env (there is no
// settings file), so a change there — output tokens included — must restart a
// resident process instead of letting it run on the old env.
func TestLaunchSignature_ChangesWhenEnvChanges(t *testing.T) {
	low := agentboot.ExecutionOptions{Env: []string{"CLAUDE_CODE_MAX_OUTPUT_TOKENS=32000", "ANTHROPIC_MODEL=cc"}}
	high := agentboot.ExecutionOptions{Env: []string{"CLAUDE_CODE_MAX_OUTPUT_TOKENS=64000", "ANTHROPIC_MODEL=cc"}}
	if launchSignature(low) == launchSignature(high) {
		t.Fatal("a changed launch env must restart the resident process")
	}
	// Hosts build env from a map, so entry order must not matter.
	reordered := agentboot.ExecutionOptions{Env: []string{"ANTHROPIC_MODEL=cc", "CLAUDE_CODE_MAX_OUTPUT_TOKENS=64000"}}
	if launchSignature(reordered) != launchSignature(high) {
		t.Fatal("the signature must not depend on env order")
	}
}

func TestLaunchSignature_ChangesWhenTheSettingsFileChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"model":"a"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	opts := agentboot.ExecutionOptions{SettingsPath: path}
	before := launchSignature(opts)
	if err := os.WriteFile(path, []byte(`{"model":"b"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if launchSignature(opts) == before {
		t.Fatal("signature unchanged after the profile's settings changed; the resident process would not restart")
	}
}

func TestLaunchSignatureChangesWhenTheSystemPromptChanges(t *testing.T) {
	a := agentboot.ExecutionOptions{CustomSystemPrompt: "You coordinate."}
	b := agentboot.ExecutionOptions{CustomSystemPrompt: "You coordinate, briefly."}
	if launchSignature(a) == launchSignature(b) {
		t.Fatal("a replaced system prompt is read at launch: changing it must restart the resident process")
	}
	if launchSignature(a) != launchSignature(agentboot.ExecutionOptions{CustomSystemPrompt: "You coordinate."}) {
		t.Fatal("the same prompt must not restart it")
	}
}

func TestLaunchSignatureChangesWhenTheOutputStyleChanges(t *testing.T) {
	a := agentboot.ExecutionOptions{OutputStyle: "Be brief."}
	b := agentboot.ExecutionOptions{OutputStyle: "Write a report."}
	if launchSignature(a) == launchSignature(b) {
		t.Fatal("the output style is part of the system prompt, read at launch: changing it must restart the resident process")
	}
	if launchSignature(agentboot.ExecutionOptions{}) != launchSignature(agentboot.ExecutionOptions{OutputStyle: ""}) {
		t.Fatal("no style must not restart it")
	}
}

func TestLaunchSignatureChangesWhenTheSandboxChanges(t *testing.T) {
	off := agentboot.ExecutionOptions{}
	on := agentboot.ExecutionOptions{Sandbox: &process.Sandbox{Runtime: "bwrap", Policy: sandbox.Policy{Storage: sandbox.Storage{Mounts: []sandbox.Mount{{Path: "/w"}}}}}}
	more := agentboot.ExecutionOptions{Sandbox: &process.Sandbox{Runtime: "bwrap", Policy: sandbox.Policy{Storage: sandbox.Storage{Mounts: []sandbox.Mount{{Path: "/w"}, {Path: "/lib"}}}}}}
	if launchSignature(off) == launchSignature(on) || launchSignature(on) == launchSignature(more) {
		t.Fatal("turning the sandbox on or changing its mounts must restart the resident process")
	}
}

func TestLaunchSignatureChangesWhenTheAddedDirectoriesChange(t *testing.T) {
	one := agentboot.ExecutionOptions{AddDirs: []string{"/a"}}
	two := agentboot.ExecutionOptions{AddDirs: []string{"/a", "/b"}}
	if launchSignature(one) == launchSignature(two) {
		t.Fatal("extra directories (and their skills) are read at launch: a new one must restart the resident process")
	}
	if launchSignature(agentboot.ExecutionOptions{}) != launchSignature(agentboot.ExecutionOptions{AddDirs: []string{}}) {
		t.Fatal("none must keep the signature a process had before")
	}
}

func TestLaunchSignatureChangesWhenMCPChanges(t *testing.T) {
	a := agentboot.ExecutionOptions{MCPServers: map[string]interface{}{"projects": map[string]interface{}{"url": "http://localhost/one"}}}
	b := agentboot.ExecutionOptions{MCPServers: map[string]interface{}{"projects": map[string]interface{}{"url": "http://localhost/two"}}}
	if launchSignature(a) == launchSignature(b) {
		t.Fatal("MCP configuration changes must restart the resident process")
	}
}

func TestLaunchSignatureChangesWhenProfileMCPFileChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	if err := os.WriteFile(path, []byte(`{"mcpServers":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	opts := agentboot.ExecutionOptions{AdditionalMCPConfigPaths: []string{path}}
	before := launchSignature(opts)
	if err := os.WriteFile(path, []byte(`{"mcpServers":{"tb":{"type":"http","url":"http://localhost/mcp"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if launchSignature(opts) == before {
		t.Fatal("resident session would keep the previous MCP config")
	}
}

// recorder collects OnTurnEnd calls.
type recorder struct{ ends chan TurnEnd }

func (r recorder) wait(t *testing.T) TurnEnd {
	t.Helper()
	select {
	case end := <-r.ends:
		return end
	case <-time.After(5 * time.Second):
		t.Fatal("no OnTurnEnd")
		return TurnEnd{}
	}
}

func newScripted(t *testing.T, script func(*enginetest.Turn) error, prompter func(string) agentboot.Prompter) (*Engine, *memStore, recorder) {
	t.Helper()
	store := newMemStore()
	rec := recorder{ends: make(chan TurnEnd, 4)}
	a := &enginetest.Agent{Script: script}
	e := New(Config{Agent: a.Service(), Store: store, Prompter: prompter, OnTurnEnd: func(_ string, end TurnEnd) { rec.ends <- end }})
	t.Cleanup(func() { e.Shutdown(context.Background()) })
	return e, store, rec
}

func TestOnTurnEnd_ReportsEachOutcomeOnce(t *testing.T) {
	boom := errors.New("boom")
	e, store, rec := newScripted(t, func(turn *enginetest.Turn) error {
		switch turn.Prompt {
		case "fail":
			return boom
		case "block":
			<-turn.Ctx.Done()
			return turn.Ctx.Err()
		}
		turn.Say("done", 3, 2)
		return nil
	}, nil)

	if !e.Start("s1", t.TempDir(), "hello", false, nil) {
		t.Fatal("Start refused")
	}
	if end := rec.wait(t); end != (TurnEnd{}) {
		t.Fatalf("completed turn: %+v", end)
	}
	if e.Busy("s1") {
		t.Fatal("still busy after OnTurnEnd")
	}
	var sawText bool
	for _, en := range store.entries["s1"] {
		sawText = sawText || (en.Role == "assistant" && en.Content == "done")
	}
	if !sawText {
		t.Fatalf("assistant text not recorded: %+v", store.entries["s1"])
	}

	e.Start("s1", t.TempDir(), "fail", true, nil)
	if end := rec.wait(t); !errors.Is(end.Err, boom) || end.Stopped {
		t.Fatalf("failed turn: %+v", end)
	}

	e.Start("s1", t.TempDir(), "block", true, nil)
	for !e.Busy("s1") {
		time.Sleep(time.Millisecond)
	}
	e.Stop("s1")
	if end := rec.wait(t); !end.Stopped || end.Err != nil {
		t.Fatalf("stopped turn: %+v", end)
	}
}

// hostPrompter answers every approval itself.
type hostPrompter struct{ asked chan string }

func (p hostPrompter) OnApproval(_ context.Context, req agentboot.ApprovalRequestEvent) (agentboot.ApprovalResponse, error) {
	p.asked <- req.ToolName
	return agentboot.ApprovalResponse{Approved: true}, nil
}

func (p hostPrompter) OnAsk(context.Context, agentboot.AskRequestEvent) (agentboot.AskResponse, error) {
	return agentboot.AskResponse{Approved: true, Response: "yes"}, nil
}

func TestPrompter_HostAnswersApprovals(t *testing.T) {
	hp := hostPrompter{asked: make(chan string, 1)}
	e, store, rec := newScripted(t, func(turn *enginetest.Turn) error {
		resp, err := turn.Approve("req-1", "Bash", map[string]any{"command": "ls"})
		if err != nil {
			return err
		}
		if !resp.Approved {
			return errors.New("denied")
		}
		return nil
	}, func(string) agentboot.Prompter { return hp })

	e.Start("s1", t.TempDir(), "go", false, nil)
	if end := rec.wait(t); end.Err != nil {
		t.Fatalf("turn: %+v", end)
	}
	if got := <-hp.asked; got != "Bash" {
		t.Fatalf("host prompter asked about %q", got)
	}
	for _, en := range store.entries["s1"] {
		if en.Kind == KindApprovalRequest {
			t.Fatal("the engine recorded an approval the host answered")
		}
	}
}

// Model and permission mode are changed on the live process, so they must
// not be part of what forces a restart.
func TestLaunchSignature_IgnoresModelAndPermissionMode(t *testing.T) {
	a := launchSignature(agentboot.ExecutionOptions{Model: "a", PermissionMode: "default"})
	b := launchSignature(agentboot.ExecutionOptions{Model: "b", PermissionMode: "plan"})
	if a != b {
		t.Fatal("a model or permission-mode change would restart the process instead of being applied live")
	}
}

type fakeLive struct {
	models, modes []string
	applied       []map[string]any
	err           error
	settingsErr   error
}

func (f *fakeLive) ApplySettings(_ context.Context, s map[string]any) error {
	f.applied = append(f.applied, s)
	return f.settingsErr
}

func (f *fakeLive) SetModel(_ context.Context, m string) error {
	f.models = append(f.models, m)
	return f.err
}

func (f *fakeLive) SetPermissionMode(_ context.Context, m string) error {
	f.modes = append(f.modes, m)
	return f.err
}

func TestApplyLive(t *testing.T) {
	newEngine := func() *Engine { return &Engine{residents: map[string]*resident{"id": {}}} }
	have := launchState{sig: "s", model: "a", mode: "default"}

	t.Run("nothing changed sends nothing", func(t *testing.T) {
		f := &fakeLive{}
		if !newEngine().applyLive("id", f, have, have) || len(f.models)+len(f.modes) != 0 {
			t.Fatalf("sent %v %v", f.models, f.modes)
		}
	})
	t.Run("changed model and mode are applied and remembered", func(t *testing.T) {
		e, f := newEngine(), &fakeLive{}
		want := launchState{sig: "s", model: "b", mode: "plan"}
		if !e.applyLive("id", f, have, want) {
			t.Fatal("applyLive failed")
		}
		if len(f.models) != 1 || f.models[0] != "b" || len(f.modes) != 1 || f.modes[0] != "plan" {
			t.Fatalf("sent %v %v", f.models, f.modes)
		}
		if got := e.residents["id"].launch; got != want {
			t.Fatalf("remembered %+v, want %+v", got, want)
		}
	})
	t.Run("a refused change asks for a restart", func(t *testing.T) {
		e, f := newEngine(), &fakeLive{err: errors.New("rejected")}
		if e.applyLive("id", f, have, launchState{sig: "s", model: "b", mode: "default"}) {
			t.Fatal("a refused model change must fall back to a restart")
		}
	})
	t.Run("going back to the launch default mode needs a restart", func(t *testing.T) {
		f := &fakeLive{}
		if newEngine().applyLive("id", f, have, launchState{sig: "s", model: "a", mode: ""}) || len(f.modes) != 0 {
			t.Fatal("an unnamed mode cannot be sent live")
		}
	})
}

func TestInject_WithoutARunningTurnIsNotInjectable(t *testing.T) {
	e, _, _ := newScripted(t, func(*enginetest.Turn) error { return nil }, nil)
	if err := e.Inject("none", "hello"); !errors.Is(err, ErrNotInjectable) {
		t.Fatalf("Inject = %v, want ErrNotInjectable", err)
	}
}

func TestLaunchSignatureChangesForEffort(t *testing.T) {
	if launchSignature(agentboot.ExecutionOptions{Effort: "low"}) == launchSignature(agentboot.ExecutionOptions{Effort: "high"}) {
		t.Fatal("a changed effort must restart the resident process before the next turn")
	}
}

func rewriteSettings(t *testing.T, path, doc string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeSettings(t *testing.T, doc string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	rewriteSettings(t, path, doc)
	return path
}

// Permission rules are applied to the live process (applyLive), so editing
// them must not change what forces a restart; any other key still does.
func TestLaunchSignature_IgnoresPermissionRules(t *testing.T) {
	path := writeSettings(t, "{}")
	sig := func(doc string) string {
		rewriteSettings(t, path, doc)
		return launchSignature(agentboot.ExecutionOptions{SettingsPath: path})
	}
	base := sig(`{"env":{"A":"1"},"permissions":{"allow":["Bash(a)"]}}`)
	for name, doc := range map[string]string{
		"rules added":       `{"env":{"A":"1"},"permissions":{"allow":["Bash(a)","Bash(b)"],"ask":["Bash(c)"]}}`,
		"rules removed":     `{"env":{"A":"1"}}`,
		"auto mode rules":   `{"env":{"A":"1"},"permissions":{"allow":["Bash(a)"]},"autoMode":{"allow":["x"]}}`,
		"key order differs": `{"permissions":{"allow":["Bash(a)"]},"env":{"A":"1"}}`,
	} {
		if got := sig(doc); got != base {
			t.Errorf("%s changed the launch signature", name)
		}
	}
	if sig(`{"env":{"A":"2"},"permissions":{"allow":["Bash(a)"]}}`) == base {
		t.Error("a changed env must still change the launch signature")
	}
	if sig(`not json`) == sig(`also not json`) {
		t.Error("an unparseable settings file is still hashed whole")
	}
}

func TestLiveSettingsAndDelta(t *testing.T) {
	opts := func(doc string) agentboot.ExecutionOptions {
		return agentboot.ExecutionOptions{SettingsPath: writeSettings(t, doc)}
	}
	if got := liveSettings(opts(`{"env":{"A":"1"}}`)); got != "" {
		t.Errorf("no rules: %q", got)
	}
	if got := liveSettings(agentboot.ExecutionOptions{}); got != "" {
		t.Errorf("no settings file: %q", got)
	}
	with := liveSettings(opts(`{"env":{"A":"1"},"permissions":{"allow":["Bash(a)"]},"autoMode":{"allow":["x"]}}`))
	if with != `{"autoMode":{"allow":["x"]},"permissions":{"allow":["Bash(a)"]}}` {
		t.Errorf("live part = %s", with)
	}

	b, _ := json.Marshal(liveDelta("", with))
	if string(b) != with {
		t.Errorf("delta from nothing = %s, want everything", b)
	}
	only := `{"permissions":{"allow":["Bash(b)"]}}`
	b, _ = json.Marshal(liveDelta(with, only))
	if string(b) != `{"autoMode":{},"permissions":{"allow":["Bash(b)"]}}` {
		t.Errorf("a dropped key is sent empty: %s", b)
	}
	b, _ = json.Marshal(liveDelta(only, ""))
	if string(b) != `{"permissions":{}}` {
		t.Errorf("all rules gone: %s", b)
	}
}

func TestApplyLive_PermissionRules(t *testing.T) {
	newEngine := func() *Engine { return &Engine{residents: map[string]*resident{"id": {}}} }
	have := launchState{sig: "s", model: "a", mode: "default", live: `{"permissions":{"allow":["Bash(a)"]}}`}

	t.Run("changed rules are pushed and remembered", func(t *testing.T) {
		e, f := newEngine(), &fakeLive{}
		want := have
		want.live = `{"permissions":{"allow":["Bash(a)","Bash(b)"]}}`
		if !e.applyLive("id", f, have, want) {
			t.Fatal("applyLive asked for a restart")
		}
		if len(f.applied) != 1 || len(f.models)+len(f.modes) != 0 {
			t.Fatalf("applied %v, models %v, modes %v", f.applied, f.models, f.modes)
		}
		if got := e.residents["id"].launch; got != want {
			t.Fatalf("remembered %+v, want %+v", got, want)
		}
	})
	t.Run("a refused push never restarts and is tried again", func(t *testing.T) {
		e, f := newEngine(), &fakeLive{settingsErr: errors.New("unsupported")}
		want := have
		want.live = `{"permissions":{"allow":["Bash(b)"]}}`
		if !e.applyLive("id", f, have, want) {
			t.Fatal("a refused rule push must not ask for a restart")
		}
		if got := e.residents["id"].launch; got.live == want.live {
			t.Fatalf("remembered rules the process refused: %+v", got)
		}
		e.applyLive("id", f, have, want)
		if len(f.applied) != 2 {
			t.Fatalf("pushed %d times, want one try per turn", len(f.applied))
		}
	})
	t.Run("mode and rules together", func(t *testing.T) {
		e, f := newEngine(), &fakeLive{}
		want := launchState{sig: "s", model: "a", mode: "plan", live: ""}
		if !e.applyLive("id", f, have, want) {
			t.Fatal("applyLive asked for a restart")
		}
		if len(f.modes) != 1 || len(f.applied) != 1 {
			t.Fatalf("modes %v, applied %v", f.modes, f.applied)
		}
	})
	t.Run("a refused mode still asks for a restart", func(t *testing.T) {
		e, f := newEngine(), &fakeLive{err: errors.New("no")}
		want := have
		want.mode = "plan"
		if e.applyLive("id", f, have, want) {
			t.Fatal("a refused mode change restarts as before")
		}
	})
}

// A settings file whose permission rules changed is sent to the running
// process at once, and only what changed; the engine then knows it was sent.
func TestRefreshLiveSendsChangedRulesOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	write := func(s string) {
		if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"permissions":{"allow":["Bash(ls)"]}}`)
	e := &Engine{residents: map[string]*resident{}}
	f := &fakeLive{}
	if err := e.refreshLive(context.Background(), "s1", f, path); err != nil || len(f.applied) != 0 {
		t.Fatalf("a process the engine never launched was sent %v (%v)", f.applied, err)
	}
	e.residents["s1"] = &resident{}
	e.setLaunch("s1", launchState{live: liveSettings(agentboot.ExecutionOptions{SettingsPath: path})})
	if err := e.refreshLive(context.Background(), "s1", f, path); err != nil || len(f.applied) != 0 {
		t.Fatalf("unchanged rules were sent: %v (%v)", f.applied, err)
	}
	write(`{"permissions":{"allow":["Bash(ls)","Bash(task codegen)"]}}`)
	if err := e.refreshLive(context.Background(), "s1", f, path); err != nil || len(f.applied) != 1 {
		t.Fatalf("changed rules: sent %v (%v)", f.applied, err)
	}
	if got, want := sentSettings(t, f.applied[0]), `{"permissions":{"allow":["Bash(ls)","Bash(task codegen)"]}}`; got != want {
		t.Fatalf("sent %s, want %s", got, want)
	}
	if err := e.refreshLive(context.Background(), "s1", f, path); err != nil || len(f.applied) != 1 {
		t.Fatalf("the same rules were sent twice: %v", f.applied)
	}
	write(`{"permissions":{"allow":["Bash(ls)"]}}`)
	f.settingsErr = errors.New("process gone")
	if err := e.refreshLive(context.Background(), "s1", f, path); err == nil {
		t.Fatal("a failed send is an error")
	}
	f.settingsErr = nil
	if err := e.refreshLive(context.Background(), "s1", f, path); err != nil || len(f.applied) != 3 {
		t.Fatalf("a failed send is tried again: %v", f.applied)
	}
	if got, want := sentSettings(t, f.applied[2]), `{"permissions":{"allow":["Bash(ls)"]}}`; got != want {
		t.Fatalf("the retry sent %s, want %s", got, want)
	}
}

// sentSettings is the JSON ApplySettings was given, which is what goes on the
// wire. fmt would print the map's json.RawMessage values as bytes on Go 1.26.
func sentSettings(t *testing.T, settings map[string]any) string {
	t.Helper()
	b, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// What a process runs with is kept on its resident and goes with it: a
// session with no process records nothing, and a closed one forgets it.
func TestLaunchStateLivesOnTheResident(t *testing.T) {
	e := &Engine{residents: map[string]*resident{}}
	st := launchState{sig: "s", model: "m", mode: "plan"}
	e.setLaunch("id", st)
	if len(e.residents) != 0 {
		t.Fatal("setLaunch registered a process that does not exist")
	}
	r := &resident{launch: st}
	e.residents["id"] = r
	e.forgetLaunch("id")
	if r.launch != (launchState{}) {
		t.Fatalf("a closed process still reads as started with %+v", r.launch)
	}
}

func TestRestartBeforeLaunchReportsUnstartedTurn(t *testing.T) {
	e, _, rec := newScripted(t, func(*enginetest.Turn) error {
		t.Error("the canceled turn launched")
		return nil
	}, nil)
	entered := make(chan struct{})
	if !e.Start("id", t.TempDir(), "first", false, func(ctx context.Context) agentboot.ExecutionOptions {
		close(entered)
		<-ctx.Done()
		return agentboot.ExecutionOptions{}
	}) {
		t.Fatal("Start refused")
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("launch callback did not start")
	}
	if err := e.Restart("id"); err != nil {
		t.Fatal(err)
	}
	if end := rec.wait(t); !end.Stopped || !end.NotStarted || end.Err != nil {
		t.Fatalf("turn end = %+v, want stopped before launch", end)
	}
}
