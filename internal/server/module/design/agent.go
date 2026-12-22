package design

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/claude"
	sdk "github.com/tingly-dev/tingly-design/go"
)

// The Design editor's own Agent panel runs here on Agent Boot instead of the
// standalone app's `claude -p` (.design/image-workspace.md, #3241). The
// Tingly-Design Go module keeps everything that is Design's: the routes, the
// prompt, the project's kept conversation, the steps it shows. This side only
// runs one Claude Code turn in a project folder and streams it back.
//
// It implements the module's AgentRunner (Options.Agent).

// AgentRun and AgentTurn are the module's.
type (
	AgentRun  = sdk.AgentRun
	AgentTurn = sdk.AgentTurn
)

var (
	_ sdk.AgentRunner       = (*Agent)(nil)
	_ sdk.AgentTurnRequests = (*turn)(nil)
)

// ErrNoRequest answers a request the turn is not waiting on (already answered, or never asked).
var ErrNoRequest = errors.New("design agent: no such request")

var (
	// ErrAgentDir is a working directory that is not a Design project.
	ErrAgentDir = errors.New("design agent: not a project folder")
	// ErrAgentScope is a run without the module's file boundary.
	ErrAgentScope = errors.New("design agent: the run has no file boundary")
	// ErrAgentNotInjectable: the turn takes no input once started; the caller
	// queues the message for the next turn.
	ErrAgentNotInjectable = errors.New("design agent: the running turn takes no messages")
)

// repoRules keep a turn out of the project's repository, on top of the
// module's boundary. The editor's Commit runs git there on the host, and a
// repository config names programs git runs (filters). Claude Code only asks
// before such a write, and "allow for this run" on the card covers the whole
// tool. Relative to the turn's working directory; .git may also be a file.
var repoRules = []string{"Edit(./.git)", "Edit(./.git/**)"}

var sessionID = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// Agent runs Design turns on Agent Boot.
type Agent struct {
	root string
	svc  *agentboot.AgentService
	// env is the gateway environment and default model, as Projects threads
	// get them (projects Host.ThreadEnv).
	env func(context.Context) ([]string, string)
}

// NewAgent runs turns for the projects under root.
func NewAgent(root string, svc *agentboot.AgentService, env func(context.Context) ([]string, string)) (*Agent, error) {
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	return &Agent{root: real, svc: svc, env: env}, nil
}

// projectDir is dir if it is a project folder under the root.
func (a *Agent) projectDir(dir string) (string, error) {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return "", ErrAgentDir
	}
	name := filepath.Base(dir)
	if strings.HasPrefix(name, ".") {
		return "", ErrAgentDir
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(dir))
	if err != nil || parent != a.root {
		return "", ErrAgentDir
	}
	path := filepath.Join(a.root, name)
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return "", ErrAgentDir
	}
	return path, nil
}

// Start launches the turn.
func (a *Agent) Start(ctx context.Context, run AgentRun) (AgentTurn, error) {
	dir, err := a.projectDir(run.Dir)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(run.Prompt) == "" {
		return nil, errors.New("design agent: empty prompt")
	}
	session, resume := run.Resume, run.Resume != ""
	if resume && !sessionID.MatchString(session) {
		return nil, fmt.Errorf("design agent: bad session id")
	}
	if !resume {
		session = uuid.NewString()
	}
	// The module's file boundary (tingly-design .design/agent-scope.md) is
	// passed on as given. A run that lacks it, or would widen it, does not
	// start.
	if run.SettingSources != "" || run.PermissionMode != "default" || len(run.Tools) == 0 {
		return nil, ErrAgentScope
	}
	for _, d := range run.AddDirs {
		if !filepath.IsAbs(d) || filepath.Clean(d) != d {
			return nil, fmt.Errorf("design agent: bad directory %q", d)
		}
	}
	opts := agentboot.ExecutionOptions{
		SessionID: session, Resume: resume,
		OutputFormat:       agentboot.OutputFormatStreamJSON,
		AppendSystemPrompt: run.SystemPrompt,
		// Anything outside these is asked of the person through the editor's
		// request card (Respond below); the module refuses what reaches
		// outside the project before anyone is asked.
		PermissionMode:  run.PermissionMode,
		Tools:           run.Tools,
		AllowedTools:    run.AllowedTools,
		DisallowedTools: append(slices.Clone(run.DisallowedTools), repoRules...),
		AddDirs:         run.AddDirs,
		// No user or project settings file: their allow rules and hooks would
		// widen the boundary. This also leaves out their MCP servers, memory
		// files, skills and agents. The gateway and model are set below.
		SettingSources: &run.SettingSources,
	}
	if a.env != nil {
		opts.Env, opts.Model = a.env(ctx)
	}
	// Auto memory is not a setting source: it would still load, and it is a
	// folder outside the project that the agent writes to.
	opts.Env = append(opts.Env, "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1")
	// ctx is the handler's: closing it ends the turn.
	turnCtx, cancel := context.WithCancel(ctx)
	h, err := a.svc.Execute(turnCtx, agentboot.AgentTypeClaude, dir, run.Prompt, opts)
	if err != nil {
		cancel()
		return nil, err
	}
	t := &turn{h: h, cancel: cancel, events: make(chan json.RawMessage, 64), done: make(chan struct{}), asked: map[string]string{}}
	go t.pump()
	return t, nil
}

type turn struct {
	h      agentboot.ExecutionHandle
	cancel context.CancelFunc
	events chan json.RawMessage
	done   chan struct{}
	once   sync.Once
	err    error
	mu     sync.Mutex
	asked  map[string]string // request id -> "approval" | "ask", until answered
}

func (t *turn) pump() {
	defer close(t.done)
	for ev := range t.h.Events() {
		switch e := ev.(type) {
		case agentboot.MessageEvent:
			if b, err := streamLine(e.Raw); err == nil {
				t.events <- b
			}
		// A tool it was not given, or a question: the module's session shows
		// it on the editor's request card (or refuses it when no one can
		// answer, after a wait) and answers through Respond.
		case agentboot.ApprovalRequestEvent:
			t.ask(e.ID, "approval", e.ToolName, e.Input, e.Reason)
		case agentboot.AskRequestEvent:
			reason := e.Message
			if reason == "" {
				reason = e.Reason
			}
			t.ask(e.ID, "ask", e.ToolName, e.Input, reason)
		}
	}
	_, t.err = t.h.Wait()
	t.cancel()
	close(t.events)
}

// streamLine is a parsed message as Claude Code's stream-json line: its typed
// fields, with what the parser kept of the original line on top (system/init
// carries fields the typed message drops).
func streamLine(msg any) ([]byte, error) {
	b, err := json.Marshal(msg)
	if err != nil {
		return nil, err
	}
	m, ok := msg.(claude.Message)
	if !ok {
		return b, nil
	}
	var line map[string]any
	if err := json.Unmarshal(b, &line); err != nil {
		return nil, err
	}
	for k, v := range m.GetRawData() {
		line[k] = v
	}
	return json.Marshal(line)
}

func (t *turn) Messages() <-chan json.RawMessage { return t.events }

// ask hands a request on as the module's neutral line ({"td":1,"type":"request",…}).
func (t *turn) ask(id, kind, tool string, input map[string]any, reason string) {
	req := map[string]any{"id": id, "kind": kind}
	if tool != "" {
		req["tool"] = tool
	}
	if input != nil {
		req["input"] = input
	}
	if reason != "" {
		req["reason"] = reason
	}
	b, err := json.Marshal(map[string]any{"td": 1, "type": "request", "request": req})
	if err != nil {
		// Nothing the editor could show: refuse it so the turn goes on.
		t.answer(id, kind, sdk.AgentDecision{Message: "the request could not be shown"})
		return
	}
	t.mu.Lock()
	t.asked[id] = kind
	t.mu.Unlock()
	t.events <- b
}

// Respond answers a request the turn handed on (sdk.AgentTurnRequests).
func (t *turn) Respond(requestID string, d sdk.AgentDecision) error {
	t.mu.Lock()
	kind, ok := t.asked[requestID]
	delete(t.asked, requestID)
	t.mu.Unlock()
	if !ok {
		return ErrNoRequest
	}
	return t.answer(requestID, kind, d)
}

func (t *turn) answer(id, kind string, d sdk.AgentDecision) error {
	reason := d.Message
	if !d.Allow && reason == "" {
		switch d.By {
		case "person":
			reason = "The person declined this in the Design editor."
		case "auto":
			reason = "No one answered in the Design editor, so it was declined."
		default:
			reason = "Not allowed in the Design agent."
		}
	}
	if kind == "ask" {
		return t.h.Respond(id, agentboot.AskResponse{Approved: d.Allow, Response: d.Answer, Reason: reason})
	}
	return t.h.Respond(id, agentboot.ApprovalResponse{Approved: d.Allow, Reason: reason})
}

// Send: a one-shot turn reads no input once started; the TD module queues the
// message for the next turn.
func (t *turn) Send(string) error { return ErrAgentNotInjectable }

func (t *turn) Stop() {
	t.once.Do(func() {
		t.cancel()
		t.h.Cancel()
	})
}

func (t *turn) Wait() error {
	<-t.done
	return t.err
}
