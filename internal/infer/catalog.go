package infer

import (
	"context"
	"sort"

	"github.com/tingly-dev/tingly-box/ai"

	"github.com/tingly-dev/tingly-infer/catalog"
	"github.com/tingly-dev/tingly-infer/setup"
)

// Installer is the slice of tinfer's setup package the service uses, so tests
// can run install jobs against a fake (or a fake Hugging Face hub).
type Installer interface {
	Catalog() (*catalog.Catalog, error)
	Plan(ctx context.Context, cat *catalog.Catalog, name string, host setup.Host) (*setup.ModelPlan, error)
	Ensure(ctx context.Context, plan *setup.ModelPlan, opts setup.Options) (*setup.Result, error)
	Doctor(ctx context.Context, plan *setup.ModelPlan, opts setup.Options) (*setup.Report, error)
	Remove(ctx context.Context, plan *setup.ModelPlan, opts setup.Options) ([]string, error)
	Host() setup.Host
	// Runtime installs (or, with opts.Offline, only verifies) a pinned native
	// runtime and returns its directory.
	Runtime(ctx context.Context, kind setup.Runtime, host setup.Host, opts setup.Options) (string, error)
}

// SetupInstaller is the production Installer: tinfer's embedded catalog and
// setup functions, unchanged.
type SetupInstaller struct{}

func (SetupInstaller) Catalog() (*catalog.Catalog, error) { return catalog.Load() }
func (SetupInstaller) Plan(ctx context.Context, cat *catalog.Catalog, name string, host setup.Host) (*setup.ModelPlan, error) {
	return setup.PlanFromCatalog(ctx, cat, name, host)
}
func (SetupInstaller) Ensure(ctx context.Context, plan *setup.ModelPlan, opts setup.Options) (*setup.Result, error) {
	return setup.Ensure(ctx, plan, opts)
}
func (SetupInstaller) Doctor(ctx context.Context, plan *setup.ModelPlan, opts setup.Options) (*setup.Report, error) {
	return setup.Doctor(ctx, plan, opts)
}
func (SetupInstaller) Remove(ctx context.Context, plan *setup.ModelPlan, opts setup.Options) ([]string, error) {
	return setup.Remove(ctx, plan, opts)
}
func (SetupInstaller) Host() setup.Host { return setup.DetectHost() }
func (SetupInstaller) Runtime(ctx context.Context, kind setup.Runtime, host setup.Host, opts setup.Options) (string, error) {
	plan, err := setup.PlanRuntime(kind, host)
	if err != nil {
		return "", err
	}
	res, err := setup.EnsureRuntime(ctx, plan, opts)
	if err != nil {
		return "", err
	}
	return res.Dir, nil
}

// EngineModels lists the catalog models a builtin Infer provider offers
// (.design/infer-extension.md §0.2): the chat models (cpu, gpu and vision
// hardware) for llama, the MLX safetensors directories for mlx.
func EngineModels(engine string) ([]string, error) {
	cat, err := catalog.Load()
	if err != nil {
		return nil, err
	}
	return engineModels(cat, engine), nil
}

func engineModels(cat *catalog.Catalog, engine string) []string {
	out := []string{}
	for _, m := range cat.Models {
		if hardwareEngine(m.Hardware) == engine {
			out = append(out, m.Name)
		}
	}
	return out
}

// hardwareEngine is the builtin provider engine that serves a catalog
// hardware class; empty for classes no chat provider lists (speech, image).
func hardwareEngine(h catalog.Hardware) string {
	switch h {
	case catalog.HardwareCPU, catalog.HardwareGPU, catalog.HardwareVision:
		return ai.InferEngineLlama
	case catalog.HardwareMLX:
		return ai.InferEngineMLX
	}
	return ""
}

// mlxHost reports whether h can run the MLX backend (macOS on Apple silicon).
func mlxHost(h setup.Host) bool { return h.GOOS == "darwin" && h.GOARCH == "arm64" }

// EngineAvailable reports whether this host gets a builtin provider for the
// engine: llama always; mlx only on macOS arm64 and only once the catalog has
// models for it.
func EngineAvailable(engine string, h setup.Host) bool {
	switch engine {
	case ai.InferEngineLlama:
		return true
	case ai.InferEngineMLX:
		if !mlxHost(h) {
			return false
		}
		models, err := EngineModels(engine)
		return err == nil && len(models) > 0
	}
	return false
}

// InferHost describes this machine for the UI.
type InferHost struct {
	OS           string           `json:"os"`
	Arch         string           `json:"arch"`
	Profile      string           `json:"profile"`
	TotalRAMGiB  float64          `json:"total_ram_gib,omitempty"`
	AvailRAMGiB  float64          `json:"available_ram_gib,omitempty"`
	RAMKnown     bool             `json:"ram_known"`
	RuntimeNotes []RuntimeSupport `json:"runtimes"`
}

// RuntimeSupport says whether a pinned native runtime exists for this host.
type RuntimeSupport struct {
	Runtime   string `json:"runtime"`
	Version   string `json:"version"`
	Supported bool   `json:"supported"`
	Reason    string `json:"reason,omitempty"`
}

// CatalogEntry is one catalog model as the Discover list shows it.
type CatalogEntry struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	License     string `json:"license"`
	Hardware    string `json:"hardware"`
	Note        string `json:"note,omitempty"`
	TotalBytes  int64  `json:"total_bytes"`
	// RAM is ok, tight, insufficient or unknown for this host.
	RAM            string `json:"ram"`
	MinRAMGiB      int    `json:"min_ram_gib"`
	RecommendedGiB int    `json:"recommended_ram_gib"`
	// Recommended marks the best fitting chat model for this host.
	Recommended bool `json:"recommended,omitempty"`
	// Installed is the configured model id using this entry, if any.
	Installed string `json:"installed,omitempty"`
	// Job is the running install job for this entry, if any.
	Job string `json:"job,omitempty"`
}

// PlanFile is one pinned file of a plan.
type PlanFile struct {
	Role string `json:"role"`
	Path string `json:"path"`
	Repo string `json:"repo"`
	Size int64  `json:"size"`
}

// PlanRuntime is one native runtime of a plan.
type PlanRuntime struct {
	Runtime   string `json:"runtime"`
	Version   string `json:"version"`
	Target    string `json:"target"`
	Required  bool   `json:"required"`
	Supported bool   `json:"supported"`
	Reason    string `json:"reason,omitempty"`
	Note      string `json:"note,omitempty"`
}

// InferPlan is what installing a catalog model will do on this host.
type InferPlan struct {
	Entry    CatalogEntry  `json:"entry"`
	Dir      string        `json:"dir"`
	Files    []PlanFile    `json:"files"`
	Runtimes []PlanRuntime `json:"runtimes"`
	Warnings []string      `json:"warnings,omitempty"`
}

const gib = 1 << 30

func (s *Service) host() setup.Host {
	h := s.installer.Host()
	if p := s.Config().Profile; p != "" {
		h.Profile = p
	}
	return h
}

// HostInfo reports this machine and which runtimes have pinned builds.
func (s *Service) HostInfo() InferHost {
	h := s.host()
	out := InferHost{OS: h.GOOS, Arch: h.GOARCH, Profile: h.Profile, RAMKnown: h.RAMKnown,
		TotalRAMGiB: float64(h.TotalRAM) / gib, AvailRAMGiB: float64(h.AvailableRAM) / gib}
	for _, rt := range []setup.Runtime{setup.RuntimeLlama, setup.RuntimeWhisper, setup.RuntimeSDCPP} {
		p, err := setup.PlanRuntime(rt, h)
		rs := RuntimeSupport{Runtime: string(rt), Version: p.Version, Supported: err == nil && p.Supported, Reason: p.Reason}
		if err != nil {
			rs.Reason = err.Error()
		}
		out.RuntimeNotes = append(out.RuntimeNotes, rs)
	}
	return out
}

// Catalog lists every catalog model with its fit on this host. It touches no
// network and reads no model files.
func (s *Service) Catalog(ctx context.Context) ([]CatalogEntry, error) {
	cat, err := s.installer.Catalog()
	if err != nil {
		return nil, err
	}
	h := s.host()
	installed := map[string]string{}
	for _, mc := range s.Config().Models {
		if mc.Catalog != "" {
			installed[mc.Catalog] = mc.ID
		}
	}
	jobs := s.runningJobsByName()
	out := make([]CatalogEntry, 0, len(cat.Models))
	best := -1
	for i := range cat.Models {
		m := &cat.Models[i]
		e := entryFor(m, h)
		e.Installed = installed[m.Name]
		e.Job = jobs[m.Name]
		out = append(out, e)
		// The recommendation is the largest chat model that fits comfortably.
		if m.Hardware == catalog.HardwareCPU && e.RAM == string(catalog.RAMOK) &&
			(best < 0 || m.RecommendedRAMGiB > out[best].RecommendedGiB ||
				(m.RecommendedRAMGiB == out[best].RecommendedGiB && m.TotalBytes() > out[best].TotalBytes)) {
			best = len(out) - 1
		}
	}
	if best < 0 {
		// Unknown or small memory: fall back to the catalog default.
		for i := range out {
			if out[i].Name == cat.Default {
				best = i
			}
		}
	}
	if best >= 0 {
		out[best].Recommended = true
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Recommended && !out[j].Recommended })
	return out, nil
}

func entryFor(m *catalog.Model, h setup.Host) CatalogEntry {
	fit := m.CheckRAM(h.TotalRAM, h.AvailableRAM, h.RAMKnown)
	return CatalogEntry{
		Name: m.Name, Title: m.Title, Description: m.Description, License: m.License,
		Hardware: string(m.Hardware), Note: m.Note, TotalBytes: m.TotalBytes(),
		RAM: string(fit.Verdict), MinRAMGiB: m.MinRAMGiB, RecommendedGiB: m.RecommendedRAMGiB,
	}
}

func (s *Service) plan(ctx context.Context, name string) (*setup.ModelPlan, *catalog.Catalog, error) {
	cat, err := s.installer.Catalog()
	if err != nil {
		return nil, nil, err
	}
	if _, ok := cat.Get(name); !ok {
		return nil, nil, &APIError{Code: CodeNotFound, Message: "no catalog model named " + name}
	}
	p, err := s.installer.Plan(ctx, cat, name, s.host())
	if err != nil {
		return nil, nil, err
	}
	return p, cat, nil
}

// Plan describes what installing name will download and need on this host.
func (s *Service) Plan(ctx context.Context, name string) (*InferPlan, error) {
	p, _, err := s.plan(ctx, name)
	if err != nil {
		return nil, err
	}
	out := &InferPlan{Entry: entryFor(&p.Model, p.Host), Dir: s.Dir(), Warnings: p.Warnings}
	for _, f := range p.Files {
		out.Files = append(out.Files, PlanFile{Role: f.Role, Path: f.RelPath, Repo: f.Repo, Size: f.Size})
	}
	for _, r := range p.Runtimes {
		out.Runtimes = append(out.Runtimes, PlanRuntime{Runtime: string(r.Runtime), Version: r.Version, Target: r.Target,
			Required: r.Required, Supported: r.Supported, Reason: r.Reason, Note: r.Note})
	}
	return out, nil
}

func (s *Service) setupOptions(cfg Config) setup.Options {
	return setup.Options{Dir: s.dirFor(cfg), Endpoint: cfg.Endpoint, Offline: cfg.Offline}
}
