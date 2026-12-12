package runtime

import (
	"context"
	"fmt"
	"sync"
	"time"

	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	coretool "github.com/tingly-dev/tingly-box/internal/tool"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// TransportInProcess is a source whose tools are Go handlers registered with
// the runtime (RegisterInProcessSource). Unlike a VirtualTool it is an
// ordinary MCP source: listed in the catalog, switched per tool, reached
// through MCP profiles, never injected into model requests.
const TransportInProcess TransportType = mcptools.TransportInProcess

// InProcessTools is what an in-process source provides.
type InProcessTools interface {
	ListTools(ctx context.Context) ([]ToolDefinition, error)
	CallTool(ctx context.Context, toolName string, arguments string) (coretool.ToolResult, error)
	// CallTimeout replaces the runtime's shared MCP request timeout for this
	// source's calls; zero keeps the shared one.
	CallTimeout() time.Duration
}

type inProcessRegistry struct {
	mu    sync.RWMutex
	tools map[string]InProcessTools
}

func (r *inProcessRegistry) get(id string) (InProcessTools, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tools[id]
	return t, ok
}

func (r *inProcessRegistry) set(id string, tools InProcessTools) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tools == nil {
		r.tools = map[string]InProcessTools{}
	}
	r.tools[id] = tools
}

// RegisterInProcessSource binds the Go tools behind the configured source id
// (transport "inprocess"). A configured in-process source with nothing
// registered reports itself unconfigured.
func (r *Runtime) RegisterInProcessSource(id string, tools InProcessTools) {
	if r == nil || r.toolSourceFactory == nil {
		return
	}
	r.toolSourceFactory.inProcess.set(id, tools)
}

// inProcessCallTimeout reports the call timeout a registered in-process
// source asks for.
func (r *Runtime) inProcessCallTimeout(sourceID string) time.Duration {
	if r == nil || r.toolSourceFactory == nil {
		return 0
	}
	t, ok := r.toolSourceFactory.inProcess.get(sourceID)
	if !ok {
		return 0
	}
	return t.CallTimeout()
}

// inProcessToolSource looks its tools up on every use, so a source created
// before RegisterInProcessSource ran still finds them.
type inProcessToolSource struct {
	*BaseToolSource
	config   typ.MCPSourceConfig
	registry *inProcessRegistry
}

func newInProcessToolSource(cfg typ.MCPSourceConfig, registry *inProcessRegistry) *inProcessToolSource {
	return &inProcessToolSource{BaseToolSource: NewBaseToolSource(cfg.ID, TransportInProcess), config: cfg, registry: registry}
}

func (s *inProcessToolSource) lookup() InProcessTools {
	t, _ := s.registry.get(s.config.ID)
	return t
}

func (s *inProcessToolSource) Connect(context.Context) error {
	if s.lookup() == nil {
		err := fmt.Errorf("in-process source %s has no tools registered", s.config.ID)
		s.setState(StateError, err)
		return err
	}
	s.setState(StateConnected, nil)
	return nil
}

func (s *inProcessToolSource) Disconnect(context.Context) error {
	s.setState(StateDisconnected, nil)
	return nil
}

func (s *inProcessToolSource) IsConnected() bool  { return s.GetConnectionState() == StateConnected }
func (s *inProcessToolSource) IsConfigured() bool { return s.lookup() != nil }

func (s *inProcessToolSource) ListTools(ctx context.Context) ([]ToolDefinition, error) {
	tools := s.lookup()
	if tools == nil {
		return nil, fmt.Errorf("in-process source %s has no tools registered", s.config.ID)
	}
	return tools.ListTools(ctx)
}

func (s *inProcessToolSource) CallTool(ctx context.Context, toolName string, arguments string) (out coretool.ToolResult, err error) {
	tools := s.lookup()
	if tools == nil {
		return coretool.ToolResult{}, fmt.Errorf("in-process source %s has no tools registered", s.config.ID)
	}
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("in-process tool %s panicked: %v", toolName, rec)
		}
	}()
	return tools.CallTool(ctx, toolName, arguments)
}

func (s *inProcessToolSource) GetSourceConfig() interface{} { return s.config }

func (s *inProcessToolSource) HealthCheck(context.Context) error { return nil }
