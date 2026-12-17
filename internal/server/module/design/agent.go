package design

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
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

var _ sdk.AgentRunner = (*Agent)(nil)

var (
	// ErrAgentDir is a working directory that is not a Design project.
	ErrAgentDir = errors.New("design agent: not a project folder")
	// ErrAgentNotInjectable: the turn takes no input once started; the caller
	// queues the message for the next turn.
	ErrAgentNotInjectable = errors.New("design agent: the running turn takes no messages")
)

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
	for _, d := range run.AddDirs {
		if !filepath.IsAbs(d) || filepath.Clean(d) != d {
			return nil, fmt.Errorf("design agent: bad directory %q", d)
		}
	}
	opts := agentboot.ExecutionOptions{
		SessionID: session, Resume: resume,
		OutputFormat:       agentboot.OutputFormatStreamJSON,
		AppendSystemPrompt: run.SystemPrompt,
		// What the standalone app runs with: edits in the project without
		// asking, other tools only when allowed. Prompts are denied below.
		PermissionMode: "acceptEdits",
		AllowedTools:   run.AllowedTools,
	}
	// Extra readable directories go in a settings file for this turn only.
	var settings string
	if len(run.AddDirs) > 0 {
		b, err := a.svc.RenderSessionConfig(agentboot.AgentTypeClaude, agentboot.SessionConfig{Readable: run.AddDirs})
		if err != nil {
			return nil, err
		}
		f, err := os.CreateTemp("", "tb-design-agent-*.json")
		if err != nil {
			return nil, err
		}
		settings = f.Name()
		_, werr := f.Write(b)
		if err := errors.Join(werr, f.Close()); err != nil {
			os.Remove(settings)
			return nil, err
		}
		opts.SettingsPath = settings
	}
	if a.env != nil {
		opts.Env, opts.Model = a.env(ctx)
	}
	// ctx is the handler's: closing it ends the turn.
	turnCtx, cancel := context.WithCancel(ctx)
	h, err := a.svc.Execute(turnCtx, agentboot.AgentTypeClaude, dir, run.Prompt, opts)
	if err != nil {
		cancel()
		if settings != "" {
			os.Remove(settings)
		}
		return nil, err
	}
	t := &turn{h: h, cancel: cancel, settings: settings, events: make(chan json.RawMessage, 64), done: make(chan struct{})}
	go t.pump()
	return t, nil
}

type turn struct {
	h        agentboot.ExecutionHandle
	cancel   context.CancelFunc
	settings string
	events   chan json.RawMessage
	done     chan struct{}
	once     sync.Once
	err      error
}

func (t *turn) pump() {
	defer close(t.done)
	for ev := range t.h.Events() {
		switch e := ev.(type) {
		case agentboot.MessageEvent:
			if b, err := streamLine(e.Raw); err == nil {
				t.events <- b
			}
		// The Design panel has no place to answer a prompt: deny it, as
		// `claude -p` does for a tool it was not allowed, so the turn goes on.
		case agentboot.ApprovalRequestEvent:
			_ = t.h.Respond(e.ID, agentboot.ApprovalResponse{Reason: "not allowed in the Design agent"})
		case agentboot.AskRequestEvent:
			_ = t.h.Respond(e.ID, agentboot.AskResponse{Reason: "no one can answer in the Design agent"})
		}
	}
	_, t.err = t.h.Wait()
	t.cancel()
	if t.settings != "" {
		os.Remove(t.settings)
	}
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
