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
	resolver  Resolver
	installer Installer
	store     Store
	routes    RouteStore
	enabled   func() bool
	dir       string

	baseCtx context.Context
	stopAll context.CancelFunc

	// startMu guards started: the engine opens on first use while the
	// switch is on and closes when it is turned off.
	startMu sync.Mutex
	started bool
	// mutateMu serializes config changes (save, then apply).
	mutateMu sync.Mutex

	jobsMu sync.Mutex
	jobs   map[string]*job
	byName map[string]*job
	slots  chan struct{}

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

// WithInstaller replaces tinfer's setup functions (tests).
func WithInstaller(i Installer) Option { return func(s *Service) { s.installer = i } }

// Store persists the `infer` config section.
type Store interface {
	SaveInfer(Config) error
}

// WithStore persists config changes (installs, removals, settings).
func WithStore(st Store) Option { return func(s *Service) { s.store = st } }

// WithRoutes syncs the Infer provider and the rules "Use for…" creates.
func WithRoutes(r RouteStore) Option { return func(s *Service) { s.routes = r } }

// WithEnabled reads the `_global.infer` switch. Without it the service is
// always on.
func WithEnabled(f func() bool) Option { return func(s *Service) { s.enabled = f } }

// NewService prepares a service for cfg. defaultDir is used when cfg.Dir is
// empty (<TB config dir>/infer). Nothing is opened until Start or the first
// request while enabled.
func NewService(cfg Config, defaultDir string, opts ...Option) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{
		resolver: SetupResolver{}, installer: SetupInstaller{}, enabled: func() bool { return true },
		dir: defaultDir, cfg: cfg, baseCtx: ctx, stopAll: cancel,
		jobs: map[string]*job{}, byName: map[string]*job{}, slots: make(chan struct{}, maxRunningJobs),
	}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Enabled reports the `_global.infer` switch.
func (s *Service) Enabled() bool { return s.enabled() }

func (s *Service) requireEnabled() error {
	if !s.enabled() {
		return ErrDisabled
	}
	return nil
}

// Config returns a copy of the live configuration.
func (s *Service) Config() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.clone()
}

func (c Config) clone() Config {
	c.Models = append([]ModelConfig(nil), c.Models...)
	return c
}

func (s *Service) dirFor(cfg Config) string {
	if cfg.Dir != "" {
		return cfg.Dir
	}
	return s.dir
}

// mutate applies fn to a copy of the config, validates and persists it, then
// makes it live. The engine opens if it was not open yet.
func (s *Service) mutate(ctx context.Context, fn func(*Config) error) error {
	s.mutateMu.Lock()
	defer s.mutateMu.Unlock()
	cfg := s.Config()
	if err := fn(&cfg); err != nil {
		return err
	}
	if err := cfg.Validate(); err != nil {
		return &APIError{Code: CodeInvalid, Message: err.Error()}
	}
	if s.store != nil {
		if err := s.store.SaveInfer(cfg); err != nil {
			return err
		}
	}
	s.startMu.Lock()
	s.started = true
	s.startMu.Unlock()
	return s.Apply(ctx, cfg)
}

// ensureStarted opens the engine on first use while the switch is on, and
// closes it when the switch has been turned off.
func (s *Service) ensureStarted(ctx context.Context) error {
	s.startMu.Lock()
	defer s.startMu.Unlock()
	if !s.enabled() {
		if s.started {
			s.started = false
			s.closeEngine()
		}
		return ErrDisabled
	}
	if s.started {
		return nil
	}
	s.started = true
	return s.Start(ctx)
}

func (s *Service) closeEngine() {
	s.mu.Lock()
	mgr := s.mgr
	s.mgr = nil
	s.mu.Unlock()
	if mgr != nil {
		_ = mgr.Close()
	}
}

// Dir is the install root in use.
func (s *Service) Dir() string {
	return s.dirFor(s.Config())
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
	dir := s.dirFor(cfg)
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
		} else if mc.Source != "" && mc.Library == "" {
			// A custom model uses the pinned runtime of its engine, verified
			// offline like a catalog install's.
			opts := s.setupOptions(cfg)
			opts.Offline = true
			kind := setup.RuntimeLlama
			if mc.Backend == tinfer.BackendMLX {
				kind = setup.RuntimeMLX
			}
			base.Options.Library, err = s.installer.Runtime(ctx, kind, s.host(), opts)
		}
		var entry tinfer.ModelConfig
		if err == nil {
			entry, err = mc.apply(base)
		}
		if err == nil {
			// One unsupported MLX entry must not stop the other models:
			// tinfer refuses the whole catalog when one entry fails.
			err = checkMLX(entry, s.host())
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
	case len(configs) == 0:
		// tinfer cannot reload to zero models: close the manager instead.
		if cerr := mgr.Close(); cerr != nil {
			err = fmt.Errorf("infer: close: %w", cerr)
		}
		mgr = nil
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
	if err := s.ensureStarted(ctx); err != nil && errors.Is(err, ErrDisabled) {
		return tinfer.Result{}, err
	}
	if !s.configured(model) {
		// Not a configured model: a catalog name still needs installing; a
		// custom name is looked up on this machine and registered if found.
		if err := s.adopt(ctx, model); err != nil {
			return tinfer.Result{}, err
		}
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

// configured reports whether model is one of the configured models.
func (s *Service) configured(model string) bool {
	for _, mc := range s.Config().Models {
		if mc.ID == model {
			return true
		}
	}
	return false
}

// EngineAvailable reports whether this host gets the builtin provider of a
// local engine (see the package function).
func (s *Service) EngineAvailable(engine string) bool {
	return EngineAvailable(engine, s.installer.Host())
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
	s.stopAll()
	s.jobsMu.Lock()
	running := make([]*job, 0, len(s.byName))
	for _, j := range s.byName {
		running = append(running, j)
	}
	s.jobsMu.Unlock()
	for _, j := range running {
		<-j.done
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
