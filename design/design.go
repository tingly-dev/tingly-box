// Package design provides an embeddable Design foundation. The host imports
// this facade; Design never imports the Tingly Box root module. No editor,
// external Design service, agent process or HTTP listener starts implicitly.
package design

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot"
)

// AgentRunner is implemented by agentboot.AgentService, including the service
// already used by remote. The host retains process ownership and shutdown.
type AgentRunner interface {
	Run(context.Context, agentboot.RunRequest, agentboot.Prompter, agentboot.MessageSink) (*agentboot.Result, error)
}

var _ AgentRunner = (*agentboot.AgentService)(nil)

type Options struct {
	DataDir       string        // optional durable SQLite store; mutually exclusive with Store
	Store         Store         // nil with empty DataDir selects an ephemeral MemoryStore
	Agents        AgentRunner   // nil disables agent execution
	ScriptTimeout time.Duration // zero selects two seconds
}

type App struct {
	ownedStore    io.Closer
	store         Store
	agents        AgentRunner
	scriptTimeout time.Duration
}

func New(opts Options) (*App, error) {
	if opts.Store != nil && opts.DataDir != "" {
		return nil, ErrInvalid
	}
	if opts.ScriptTimeout < 0 {
		return nil, ErrInvalid
	}
	if opts.ScriptTimeout == 0 {
		opts.ScriptTimeout = 2 * time.Second
	}
	var owned io.Closer
	if opts.DataDir != "" {
		if err := os.MkdirAll(opts.DataDir, 0700); err != nil {
			return nil, err
		}
		store, err := OpenSQLiteStore(filepath.Join(opts.DataDir, "design.db"))
		if err != nil {
			return nil, err
		}
		opts.Store, owned = store, store
	}
	if opts.Store == nil {
		opts.Store = NewMemoryStore()
	}
	return &App{ownedStore: owned, store: opts.Store, agents: opts.Agents, scriptTimeout: opts.ScriptTimeout}, nil
}

func (a *App) Read(ctx context.Context, target string) (Document, error) {
	if !validTarget(target) {
		return Document{}, ErrInvalid
	}
	return a.store.Read(ctx, target)
}

func (a *App) Commit(ctx context.Context, w Writeback) (Document, error) {
	if err := validateWriteback(w); err != nil {
		return Document{}, err
	}
	return a.store.Commit(ctx, w)
}

// RunAgent forwards directly to the shared agentboot runner. A remote
// IMPrompter may be passed unchanged. Each call supplies its own prompter and
// sink so concurrent callers cannot share approval state accidentally. Agent
// output never commits a writeback automatically. This API is in-process only.
func (a *App) RunAgent(ctx context.Context, req agentboot.RunRequest, prompter agentboot.Prompter, sink agentboot.MessageSink) (*agentboot.Result, error) {
	if a.agents == nil {
		return nil, ErrAgentUnavailable
	}
	if prompter == nil {
		prompter = denyPrompter{}
	}
	return a.agents.Run(ctx, req, prompter, sink)
}

type denyPrompter struct{}

func (denyPrompter) OnApproval(context.Context, agentboot.ApprovalRequestEvent) (agentboot.ApprovalResponse, error) {
	return agentboot.ApprovalResponse{Approved: false, Reason: "design: no prompter configured"}, nil
}
func (denyPrompter) OnAsk(context.Context, agentboot.AskRequestEvent) (agentboot.AskResponse, error) {
	return agentboot.AskResponse{Approved: false, Reason: "design: no prompter configured"}, nil
}

// Close releases only the store created by New. Injected stores and agents
// remain owned by the host. The host must stop serving requests before closing.
func (a *App) Close() error {
	if a.ownedStore != nil {
		return a.ownedStore.Close()
	}
	return nil
}
