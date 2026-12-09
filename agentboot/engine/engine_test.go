package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/claude"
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

func TestLaunchSignatureChangesWhenTheSandboxChanges(t *testing.T) {
	off := agentboot.ExecutionOptions{}
	on := agentboot.ExecutionOptions{Sandbox: &process.Sandbox{Runtime: "bwrap", Policy: sandbox.Policy{Storage: sandbox.Storage{Mounts: []sandbox.Mount{{Path: "/w"}}}}}}
	more := agentboot.ExecutionOptions{Sandbox: &process.Sandbox{Runtime: "bwrap", Policy: sandbox.Policy{Storage: sandbox.Storage{Mounts: []sandbox.Mount{{Path: "/w"}, {Path: "/lib"}}}}}}
	if launchSignature(off) == launchSignature(on) || launchSignature(on) == launchSignature(more) {
		t.Fatal("turning the sandbox on or changing its mounts must restart the resident process")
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
	newEngine := func() *Engine { return &Engine{launch: map[string]launchState{}} }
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
		if got := e.launch["id"]; got != want {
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

// launchFieldDisposition says how a change to one ExecutionOptions field reaches
// a resident process: restarts the process (it is in launchSignature),
// appliedLive (applyLive sends it to the running process), or notALaunchSetting
// (per-turn, session identity, or an output/lifecycle sink — see the field
// table in .design/agentboot-live-control.md).
type launchFieldDisposition int

const (
	restarts launchFieldDisposition = iota
	appliedLive
	notALaunchSetting
)

func (d launchFieldDisposition) String() string {
	switch d {
	case appliedLive:
		return "live-applied"
	case notALaunchSetting:
		return "non-launch"
	default:
		return "launch"
	}
}

// TestLaunchSignatureCoversEveryOption is the effect-timing table S5 asked for.
// It enumerates every ExecutionOptions field with reflection, fails when a new
// field is not classified, and checks that a change to each launch-time field
// moves the signature while a change to a live or non-launch field does not.
func TestLaunchSignatureCoversEveryOption(t *testing.T) {
	dir := t.TempDir()
	write := func(name, doc string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	settingsA := write("settings-a.json", `{"env":{"A":"1"}}`)
	settingsB := write("settings-b.json", `{"env":{"A":"2"}}`)
	mcpA := write("mcp-a.json", `{"mcpServers":{"a":{}}}`)
	mcpB := write("mcp-b.json", `{"mcpServers":{"b":{}}}`)
	addA := write("add-a.json", `{"mcpServers":{"a":{}}}`)
	addB := write("add-b.json", `{"mcpServers":{"b":{}}}`)

	base := func() agentboot.ExecutionOptions {
		return agentboot.ExecutionOptions{
			ProjectPath:              "/repo",
			Sandbox:                  &process.Sandbox{Runtime: "bwrap"},
			OutputFormat:             agentboot.OutputFormatStreamJSON,
			Timeout:                  time.Minute,
			Env:                      []string{"A=1", "B=2"},
			Entrypoint:               "sdk-cli",
			SessionID:                "s1",
			Resume:                   false,
			ControlMetadata:          map[string]string{"k": "v"},
			Model:                    "m1",
			FallbackModel:            "f1",
			Effort:                   "low",
			MaxTurns:                 1,
			AllowedTools:             []string{"Read"},
			DisallowedTools:          []string{"Bash(rm)"},
			MCPServers:               map[string]interface{}{"x": map[string]interface{}{"url": "u1"}},
			MCPConfigPath:            mcpA,
			StrictMcpConfig:          false,
			AdditionalMCPConfigPaths: []string{addA},
			CustomSystemPrompt:       "sys",
			AppendSystemPrompt:       "app",
			PermissionMode:           "default",
			SettingsPath:             settingsA,
			PermissionPromptTool:     "stdio",
			Stderr:                   io.Discard,
			Store:                    nil,
		}
	}

	cases := []struct {
		field string
		kind  launchFieldDisposition
		edit  func(*agentboot.ExecutionOptions)
	}{
		{"ProjectPath", notALaunchSetting, func(o *agentboot.ExecutionOptions) { o.ProjectPath = "/other" }},
		{"Sandbox", restarts, func(o *agentboot.ExecutionOptions) { o.Sandbox = &process.Sandbox{Runtime: "landlock"} }},
		{"OutputFormat", notALaunchSetting, func(o *agentboot.ExecutionOptions) { o.OutputFormat = agentboot.OutputFormatText }},
		{"Timeout", notALaunchSetting, func(o *agentboot.ExecutionOptions) { o.Timeout = 2 * time.Minute }},
		{"Env", restarts, func(o *agentboot.ExecutionOptions) { o.Env = []string{"A=9"} }},
		{"Entrypoint", restarts, func(o *agentboot.ExecutionOptions) { o.Entrypoint = "cli" }},
		{"SessionID", notALaunchSetting, func(o *agentboot.ExecutionOptions) { o.SessionID = "s2" }},
		{"Resume", notALaunchSetting, func(o *agentboot.ExecutionOptions) { o.Resume = true }},
		{"ControlMetadata", notALaunchSetting, func(o *agentboot.ExecutionOptions) { o.ControlMetadata = map[string]string{"k": "w"} }},
		{"Model", appliedLive, func(o *agentboot.ExecutionOptions) { o.Model = "m2" }},
		{"FallbackModel", restarts, func(o *agentboot.ExecutionOptions) { o.FallbackModel = "f2" }},
		{"Effort", restarts, func(o *agentboot.ExecutionOptions) { o.Effort = "high" }},
		{"MaxTurns", restarts, func(o *agentboot.ExecutionOptions) { o.MaxTurns = 5 }},
		{"AllowedTools", restarts, func(o *agentboot.ExecutionOptions) { o.AllowedTools = []string{"Write"} }},
		{"DisallowedTools", restarts, func(o *agentboot.ExecutionOptions) { o.DisallowedTools = []string{"Bash(ls)"} }},
		{"MCPServers", restarts, func(o *agentboot.ExecutionOptions) {
			o.MCPServers = map[string]interface{}{"x": map[string]interface{}{"url": "u2"}}
		}},
		{"MCPConfigPath", restarts, func(o *agentboot.ExecutionOptions) { o.MCPConfigPath = mcpB }},
		{"StrictMcpConfig", restarts, func(o *agentboot.ExecutionOptions) { o.StrictMcpConfig = true }},
		{"AdditionalMCPConfigPaths", restarts, func(o *agentboot.ExecutionOptions) { o.AdditionalMCPConfigPaths = []string{addB} }},
		{"CustomSystemPrompt", restarts, func(o *agentboot.ExecutionOptions) { o.CustomSystemPrompt = "sys2" }},
		{"AppendSystemPrompt", restarts, func(o *agentboot.ExecutionOptions) { o.AppendSystemPrompt = "app2" }},
		{"PermissionMode", appliedLive, func(o *agentboot.ExecutionOptions) { o.PermissionMode = "plan" }},
		{"SettingsPath", restarts, func(o *agentboot.ExecutionOptions) { o.SettingsPath = settingsB }},
		{"PermissionPromptTool", restarts, func(o *agentboot.ExecutionOptions) { o.PermissionPromptTool = "http" }},
		{"Stderr", notALaunchSetting, func(o *agentboot.ExecutionOptions) { o.Stderr = os.Stderr }},
		{"Store", notALaunchSetting, func(o *agentboot.ExecutionOptions) { o.Store = newMemStore() }},
	}

	classified := make(map[string]bool, len(cases))
	for _, c := range cases {
		classified[c.field] = true
	}
	typ := reflect.TypeOf(base())
	for i := 0; i < typ.NumField(); i++ {
		if name := typ.Field(i).Name; !classified[name] {
			t.Errorf("ExecutionOptions.%s is not classified in the effect-timing table; a change to it would be silently ignored", name)
		}
	}

	for _, c := range cases {
		t.Run(c.field, func(t *testing.T) {
			opts := base()
			c.edit(&opts)
			changed := launchSignature(opts) != launchSignature(base())
			if wantChanged := c.kind == restarts; changed != wantChanged {
				if wantChanged {
					t.Errorf("%s: signature did not change; a launch-time change would be ignored until a natural restart", c.field)
				} else {
					t.Errorf("%s: signature changed, but it is %s and must not restart the process", c.field, c.kind)
				}
			}
		})
	}
}

// The signature is stable: the same configuration always hashes the same
// whatever order the host built env and tool lists in, so a resident process is
// not restarted for a value that did not really change.
func TestLaunchSignatureIsStable(t *testing.T) {
	a := agentboot.ExecutionOptions{
		Env:             []string{"B=2", "A=1"},
		AllowedTools:    []string{"Write", "Read"},
		DisallowedTools: []string{"b", "a"},
		MCPServers:      map[string]interface{}{"a": 1, "b": 2},
	}
	b := agentboot.ExecutionOptions{
		Env:             []string{"A=1", "B=2"},
		AllowedTools:    []string{"Read", "Write"},
		DisallowedTools: []string{"a", "b"},
		MCPServers:      map[string]interface{}{"b": 2, "a": 1},
	}
	if launchSignature(a) != launchSignature(b) {
		t.Fatal("the signature depends on list or map ordering; an equal configuration would restart the process")
	}
	if launchSignature(a) != launchSignature(a) {
		t.Fatal("the signature is not deterministic")
	}
}

// CommonOptions is what Driver.buildArgs hands the CLI. Every field is either
// mapped from an ExecutionOptions field above or a config/session value; this
// guards the mapping so a new field cannot be added without deciding how a
// change to it takes effect.
func TestCommonOptionsEffectTimingIsClassified(t *testing.T) {
	timing := map[string]launchFieldDisposition{
		"Model":                    appliedLive,
		"FallbackModel":            restarts,
		"Effort":                   restarts,
		"MaxTurns":                 restarts,
		"CustomSystemPrompt":       restarts,
		"AppendSystemPrompt":       restarts,
		"ContinueConversation":     notALaunchSetting, // config, not per-execution
		"Resume":                   notALaunchSetting, // session id, chosen per turn
		"AllowedTools":             restarts,
		"DisallowedTools":          restarts,
		"MCPServers":               restarts,
		"MCPConfigPath":            restarts,
		"StrictMcpConfig":          restarts,
		"PermissionMode":           appliedLive,
		"SettingsPath":             restarts,
		"AdditionalMCPConfigPaths": restarts,
		"PermissionPromptTool":     restarts,
	}
	typ := reflect.TypeOf(claude.CommonOptions{})
	for i := 0; i < typ.NumField(); i++ {
		name := typ.Field(i).Name
		if _, ok := timing[name]; !ok {
			t.Errorf("claude.CommonOptions.%s is not classified; decide whether a change restarts or is applied live", name)
		}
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
	newEngine := func() *Engine { return &Engine{launch: map[string]launchState{}} }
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
		if got := e.launch["id"]; got != want {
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
		if got, ok := e.launch["id"]; ok && got.live == want.live {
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
	e := &Engine{launch: map[string]launchState{}}
	f := &fakeLive{}
	if err := e.refreshLive(context.Background(), "s1", f, path); err != nil || len(f.applied) != 0 {
		t.Fatalf("a process the engine never launched was sent %v (%v)", f.applied, err)
	}
	e.setLaunch("s1", launchState{live: liveSettings(agentboot.ExecutionOptions{SettingsPath: path})})
	if err := e.refreshLive(context.Background(), "s1", f, path); err != nil || len(f.applied) != 0 {
		t.Fatalf("unchanged rules were sent: %v (%v)", f.applied, err)
	}
	write(`{"permissions":{"allow":["Bash(ls)","Bash(task codegen)"]}}`)
	if err := e.refreshLive(context.Background(), "s1", f, path); err != nil || len(f.applied) != 1 {
		t.Fatalf("changed rules: sent %v (%v)", f.applied, err)
	}
	if !strings.Contains(fmt.Sprint(f.applied[0]), "Bash(task codegen)") {
		t.Fatalf("sent %v", f.applied[0])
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
