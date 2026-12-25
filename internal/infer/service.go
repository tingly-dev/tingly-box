package infer

import (
	"context"
	"errors"
	"fmt"
	"sync"

	tinfer "github.com/tingly-dev/tingly-infer"
	"github.com/tingly-dev/tingly-infer/setup"
)

// ErrNotConfigured is returned by Chat when no local model is ready.
var ErrNotConfigured = errors.New("infer: no local model is configured")

// Resolver turns a catalog model into the tinfer config of its installed
// files. The production resolver (SetupResolver) verifies files offline and
// never downloads; tests inject a fake.
type Resolver interface {
	Resolve(ctx context.Context, cfg Config, dir string, mc ModelConfig) (tinfer.ModelConfig, error)
}

// SetupResolver resolves catalog models with tinfer's setup package: Plan for
// the host profile, then Ensure with Offline set, which only verifies the
// pinned files and runtime already on disk.
type SetupResolver struct{}

func (SetupResolver) Resolve(ctx context.Context, cfg Config, dir string, mc ModelConfig) (tinfer.ModelConfig, error) {
	host := setup.Host{}
	if cfg.Profile != "" {
		host = setup.DetectHost()
		host.Profile = cfg.Profile
	}
	plan, err := setup.Plan(ctx, mc.Catalog, host)
	if err != nil {
		return tinfer.ModelConfig{}, err
	}
	res, err := setup.Ensure(ctx, plan, setup.Options{Dir: dir, Endpoint: cfg.Endpoint, Offline: true})
	if err != nil {
		return tinfer.ModelConfig{}, err
	}
	return res.ModelConfig(mc.ID)
}

// ModelState is one configured model as the service last resolved it.
type ModelState struct {
	ID      string `json:"id"`
	Catalog string `json:"catalog,omitempty"`
	Manual  bool   `json:"manual"`
	// Error is why the model is not serving (missing or damaged files, bad
	// options); empty when it is registered with the engine.
	Error string `json:"error,omitempty"`
}

// Service owns the infer configuration and the tinfer.Manager built from it.
// It is the engine the Infer provider dispatches to, and it stays the same
// object across reloads, so callers hold it once.
type Service struct {
	resolver Resolver
	dir      string

	// applyMu serializes Apply; mu guards the fields below and is never
	// held across resolving or reloading, so requests keep flowing.
	applyMu sync.Mutex
	mu      sync.RWMutex
	cfg     Config
	mgr     *tinfer.Manager
	states  []ModelState
	lastErr error
}

// Option configures a Service.
type Option func(*Service)

// WithResolver replaces the setup-based catalog resolver.
func WithResolver(r Resolver) Option { return func(s *Service) { s.resolver = r } }

// NewService prepares a service for cfg. defaultDir is used when cfg.Dir is
// empty (<TB config dir>/infer). Nothing is opened until Apply.
func NewService(cfg Config, defaultDir string, opts ...Option) *Service {
	s := &Service{resolver: SetupResolver{}, dir: defaultDir, cfg: cfg}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Dir is the install root in use.
func (s *Service) Dir() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.dirLocked()
}

func (s *Service) dirLocked() string {
	if s.cfg.Dir != "" {
		return s.cfg.Dir
	}
	return s.dir
}

// Start resolves and opens the configuration given to NewService.
func (s *Service) Start(ctx context.Context) error {
	s.mu.RLock()
	cfg := s.cfg
	s.mu.RUnlock()
	return s.Apply(ctx, cfg)
}

// Apply makes cfg the live configuration. Models that fail to resolve are
// reported in States and left out; the others serve. The manager is created
// on the first model and reloaded in place afterwards (idle models swap,
// busy ones drain first).
func (s *Service) Apply(ctx context.Context, cfg Config) error {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	if err := cfg.Validate(); err != nil {
		s.setErr(err)
		return err
	}
	s.mu.Lock()
	s.cfg = cfg
	dir := s.dirLocked()
	mgr := s.mgr
	s.mu.Unlock()

	configs := make([]tinfer.ModelConfig, 0, len(cfg.Models))
	states := make([]ModelState, 0, len(cfg.Models))
	for _, mc := range cfg.Models {
		st := ModelState{ID: mc.ID, Catalog: mc.Catalog, Manual: mc.Manual()}
		var base tinfer.ModelConfig
		var err error
		if !mc.Manual() {
			base, err = s.resolver.Resolve(ctx, cfg, dir, mc)
		}
		var entry tinfer.ModelConfig
		if err == nil {
			entry, err = mc.apply(base)
		}
		if err != nil {
			st.Error = err.Error()
		} else {
			configs = append(configs, entry)
		}
		states = append(states, st)
	}

	var err error
	switch {
	case mgr == nil && len(configs) == 0:
	case mgr == nil:
		if mgr, err = tinfer.NewManager(configs, cfg.MaxLoaded); err != nil {
			mgr, err = nil, fmt.Errorf("infer: %w", err)
		}
	default:
		if _, rerr := mgr.Reload(ctx, configs, cfg.MaxLoaded); rerr != nil {
			err = fmt.Errorf("infer: reload: %w", rerr)
		}
	}
	s.mu.Lock()
	s.states = states
	s.mgr = mgr
	s.lastErr = err
	s.mu.Unlock()
	return err
}

func (s *Service) setErr(err error) {
	s.mu.Lock()
	s.lastErr = err
	s.mu.Unlock()
}

// States lists the configured models and why any of them is not serving.
func (s *Service) States() []ModelState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]ModelState(nil), s.states...)
}

// Chat runs one request against the named model. emit receives visible text
// deltas; OnBlock, OnToolCall and the other ChatOptions callbacks pass through.
func (s *Service) Chat(ctx context.Context, model string, msgs []tinfer.Message, opt tinfer.ChatOptions, emit func(string) error) (tinfer.Result, error) {
	if s == nil {
		return tinfer.Result{}, ErrNotConfigured
	}
	s.mu.RLock()
	mgr, lastErr := s.mgr, s.lastErr
	s.mu.RUnlock()
	if mgr == nil {
		if lastErr != nil {
			return tinfer.Result{}, lastErr
		}
		return tinfer.Result{}, ErrNotConfigured
	}
	return mgr.Chat(ctx, model, msgs, opt, emit)
}

// IDs returns the model IDs the engine serves.
func (s *Service) IDs() []string {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	mgr := s.mgr
	s.mu.RUnlock()
	if mgr == nil {
		return nil
	}
	return mgr.IDs()
}

// Close releases all loaded models.
func (s *Service) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	mgr := s.mgr
	s.mgr = nil
	s.mu.Unlock()
	if mgr == nil {
		return nil
	}
	return mgr.Close()
}
