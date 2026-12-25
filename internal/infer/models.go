package infer

import (
	"context"
	"errors"
	"sort"
	"time"
)

// Open starts the engine if the switch is on (no-op when already open).
func (s *Service) Open(ctx context.Context) error { return s.ensureStarted(ctx) }

// RouteOptions shapes how "Use for…" routes a scenario to a local model.
type RouteOptions struct {
	// RequestModel is the request model the scenario's rule matches; empty
	// uses the local model id.
	RequestModel string `json:"request_model,omitempty"`
	// Fallback adds the local model behind an existing rule's services
	// instead of refusing when that rule routes elsewhere.
	Fallback bool `json:"fallback,omitempty"`
}

// RouteStore owns the Infer provider and the rules that route scenarios to
// local models. The server implements it over the provider store and the rule
// use case; this package cannot import the config package.
type RouteStore interface {
	// Scenarios lists the scenarios whose rules include the model.
	Scenarios(modelID string) []string
	// SetScenarios makes exactly these scenarios route to the model: it adds
	// the model's service where missing and removes it elsewhere. A rule that
	// already routes elsewhere is a CodeConflict *APIError unless opt.Fallback.
	SetScenarios(modelID string, scenarios []string, opt RouteOptions) error
	// Remove drops the model from every rule; rules left empty are deleted.
	Remove(modelID string) error
	// DropProvider deletes the Infer provider (no local model is left).
	DropProvider() error
}

// EngineStatus is the engine's view of one model.
type EngineStatus struct {
	State      string `json:"state"`
	Leases     int    `json:"leases"`
	LastLoadMs int64  `json:"last_load_ms,omitempty"`
	LoadError  string `json:"load_error,omitempty"`
}

// InferModel is one configured model as the Installed list shows it.
type InferModel struct {
	ModelState
	Title     string        `json:"title,omitempty"`
	Engine    *EngineStatus `json:"engine,omitempty"`
	Scenarios []string      `json:"scenarios"`
	Settings  ModelConfig   `json:"settings"`
}

// Models lists the configured models with engine status and routes.
func (s *Service) Models(ctx context.Context) []InferModel {
	cfg := s.Config()
	states := map[string]ModelState{}
	for _, st := range s.States() {
		states[st.ID] = st
	}
	s.mu.RLock()
	mgr := s.mgr
	s.mu.RUnlock()
	var engine map[string]EngineStatus
	if mgr != nil {
		engine = map[string]EngineStatus{}
		for id, st := range mgr.Status() {
			engine[id] = EngineStatus{State: st.State, Leases: st.Leases, LastLoadMs: st.LoadMillis, LoadError: st.LoadError}
		}
	}
	titles := map[string]string{}
	if cat, err := s.installer.Catalog(); err == nil {
		for _, m := range cat.Models {
			titles[m.Name] = m.Title
		}
	}
	out := make([]InferModel, 0, len(cfg.Models))
	for _, mc := range cfg.Models {
		st, ok := states[mc.ID]
		if !ok {
			st = ModelState{ID: mc.ID, Catalog: mc.Catalog, Manual: mc.Manual()}
		}
		m := InferModel{ModelState: st, Title: titles[mc.Catalog], Settings: mc, Scenarios: []string{}}
		if e, ok := engine[mc.ID]; ok {
			m.Engine = &e
		}
		if s.routes != nil {
			if sc := s.routes.Scenarios(mc.ID); sc != nil {
				m.Scenarios = sc
			}
		}
		out = append(out, m)
	}
	return out
}

func (s *Service) model(id string) (ModelConfig, error) {
	for _, mc := range s.Config().Models {
		if mc.ID == id {
			return mc, nil
		}
	}
	return ModelConfig{}, &APIError{Code: CodeNotFound, Message: "no local model " + id}
}

// SetRoutes makes exactly these scenarios route to the model ("Use for…").
func (s *Service) SetRoutes(ctx context.Context, id string, scenarios []string, opt RouteOptions) ([]string, error) {
	if err := s.requireEnabled(); err != nil {
		return nil, err
	}
	if _, err := s.model(id); err != nil {
		return nil, err
	}
	if s.routes == nil {
		return nil, errors.New("infer: routes are not available")
	}
	sort.Strings(scenarios)
	if err := s.routes.SetScenarios(id, scenarios, opt); err != nil {
		return nil, err
	}
	return s.routes.Scenarios(id), nil
}

// Uninstall stops routing to the model, removes it from the config (the
// engine drains it) and, for a catalog model, deletes its files unless
// keepFiles. Shared runtimes and the Hugging Face cache stay.
func (s *Service) Uninstall(ctx context.Context, id string, keepFiles bool) ([]string, error) {
	mc, err := s.model(id)
	if err != nil {
		return nil, err
	}
	if mc.Catalog != "" {
		s.jobsMu.Lock()
		_, busy := s.byName[mc.Catalog]
		s.jobsMu.Unlock()
		if busy {
			return nil, &APIError{Code: CodeInUse, Message: "an install of " + mc.Catalog + " is running", Hint: "Pause it first."}
		}
	}
	if s.routes != nil {
		if err := s.routes.Remove(id); err != nil {
			return nil, err
		}
	}
	if err := s.mutate(ctx, func(cfg *Config) error {
		kept := cfg.Models[:0]
		for _, m := range cfg.Models {
			if m.ID != id {
				kept = append(kept, m)
			}
		}
		cfg.Models = kept
		return nil
	}); err != nil {
		return nil, err
	}
	var removed []string
	if mc.Catalog != "" && !keepFiles && !s.catalogStillUsed(mc.Catalog) {
		plan, _, err := s.plan(ctx, mc.Catalog)
		if err != nil {
			return nil, classify(err)
		}
		if removed, err = s.installer.Remove(ctx, plan, s.setupOptions(s.Config())); err != nil {
			return removed, classify(err)
		}
	}
	if len(s.Config().Models) == 0 && s.routes != nil {
		if err := s.routes.DropProvider(); err != nil {
			return removed, err
		}
	}
	return removed, nil
}

func (s *Service) catalogStillUsed(name string) bool {
	for _, mc := range s.Config().Models {
		if mc.Catalog == name {
			return true
		}
	}
	return false
}

// InferSettings are the extension-wide options of the `infer` section.
type InferSettings struct {
	Dir       string `json:"dir"`
	Endpoint  string `json:"endpoint"`
	Offline   bool   `json:"offline"`
	Profile   string `json:"profile"`
	MaxLoaded int    `json:"max_loaded"`
	// EffectiveDir is Dir or, when empty, the default install root.
	EffectiveDir string `json:"effective_dir"`
}

// Settings returns the current settings.
func (s *Service) Settings() InferSettings {
	cfg := s.Config()
	return InferSettings{Dir: cfg.Dir, Endpoint: cfg.Endpoint, Offline: cfg.Offline, Profile: cfg.Profile,
		MaxLoaded: cfg.MaxLoaded, EffectiveDir: s.dirFor(cfg)}
}

// UpdateSettings saves and applies new settings; models re-resolve against
// the new directory and profile.
func (s *Service) UpdateSettings(ctx context.Context, in InferSettings) (InferSettings, error) {
	switch in.Profile {
	case "", "cpu", "metal", "amd", "cuda":
	default:
		return InferSettings{}, &APIError{Code: CodeInvalid, Message: "profile must be cpu, metal, amd or cuda"}
	}
	if err := s.mutate(ctx, func(cfg *Config) error {
		cfg.Dir, cfg.Endpoint, cfg.Offline, cfg.Profile, cfg.MaxLoaded = in.Dir, in.Endpoint, in.Offline, in.Profile, in.MaxLoaded
		return nil
	}); err != nil {
		return InferSettings{}, err
	}
	return s.Settings(), nil
}

// DoctorFile and DoctorRuntime are one checked resource.
type DoctorFile struct {
	Role   string `json:"role"`
	Path   string `json:"path"`
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
}

type DoctorRuntime struct {
	Runtime  string `json:"runtime"`
	Version  string `json:"version"`
	State    string `json:"state"`
	Required bool   `json:"required"`
	Detail   string `json:"detail,omitempty"`
}

// DoctorReport is the offline verification of one catalog model.
type DoctorReport struct {
	OK       bool            `json:"ok"`
	Files    []DoctorFile    `json:"files"`
	Runtimes []DoctorRuntime `json:"runtimes"`
	Errors   []string        `json:"errors,omitempty"`
	Warnings []string        `json:"warnings,omitempty"`
	Took     string          `json:"took"`
}

// Doctor re-verifies a catalog model's files and runtime offline (digests
// and receipts). Manual models have nothing pinned to check.
func (s *Service) Doctor(ctx context.Context, id string) (*DoctorReport, error) {
	mc, err := s.model(id)
	if err != nil {
		return nil, err
	}
	if mc.Catalog == "" {
		return nil, &APIError{Code: CodeInvalid, Message: id + " is a Manual model; nothing pinned to verify"}
	}
	plan, _, err := s.plan(ctx, mc.Catalog)
	if err != nil {
		return nil, classify(err)
	}
	start := time.Now()
	rep, err := s.installer.Doctor(ctx, plan, s.setupOptions(s.Config()))
	if err != nil {
		return nil, classify(err)
	}
	out := &DoctorReport{OK: rep.OK, Errors: rep.Errors, Warnings: rep.Warnings, Took: time.Since(start).Round(time.Millisecond).String()}
	for _, f := range rep.Files {
		out.Files = append(out.Files, DoctorFile{Role: f.Role, Path: f.Path, State: f.State, Detail: f.Detail})
	}
	for _, r := range rep.Runtimes {
		out.Runtimes = append(out.Runtimes, DoctorRuntime{Runtime: string(r.Runtime), Version: r.Version, State: r.State, Required: r.Required, Detail: r.Detail})
	}
	return out, nil
}
