// Package infer is Tingly Box's integration of tingly-infer
// (github.com/tingly-dev/tingly-infer, imported as tinfer): local models served
// in-process as the Infer provider (.design/infer-extension.md).
//
// Config is the operator-owned `infer` section of config.json. A model is
// either a catalog entry (only the catalog short name is stored; files and the
// runtime are resolved through tinfer's setup package, offline, at start) or a
// Manual entry with an explicit GGUF path. Requests never select files.
package infer

import (
	"errors"
	"fmt"
	"strings"
	"time"

	tinfer "github.com/tingly-dev/tingly-infer"
	"github.com/tingly-dev/tingly-infer/setup"
)

// Config is the `infer` section of config.json (v2).
type Config struct {
	// Dir is the install root (models/, lib/). Empty uses <TB config dir>/infer.
	Dir string `json:"dir,omitempty" yaml:"dir,omitempty"`
	// Endpoint is a Hugging Face endpoint or mirror; empty uses HF_ENDPOINT.
	Endpoint string `json:"endpoint,omitempty" yaml:"endpoint,omitempty"`
	// Offline forbids downloads; only verified local files are used.
	Offline bool `json:"offline,omitempty" yaml:"offline,omitempty"`
	// Profile is the native runtime target (cpu, metal, amd, cuda); empty
	// detects it.
	Profile string `json:"profile,omitempty" yaml:"profile,omitempty"`

	Models    []ModelConfig `json:"models,omitempty" yaml:"models,omitempty"`
	MaxLoaded int           `json:"max_loaded,omitempty" yaml:"max_loaded,omitempty"`
}

// Enabled reports whether any model is configured.
func (c Config) Enabled() bool { return len(c.Models) > 0 }

// ModelConfig describes one local model and its runtime options.
type ModelConfig struct {
	ID string `json:"id" yaml:"id"`
	// Catalog is the tinfer catalog short name (e.g. qwen2.5-0.5b). Exactly
	// one of Catalog and Path is set.
	Catalog string `json:"catalog,omitempty" yaml:"catalog,omitempty"`
	// Path is a Manual model: an operator-chosen weights file.
	Path string `json:"path,omitempty" yaml:"path,omitempty"`
	// Source is set on a custom model registered from Model Select
	// (SourceFile or SourceHFCache, locate.go); its llama.cpp runtime is the
	// pinned one unless Library is set.
	Source string `json:"source,omitempty" yaml:"source,omitempty"`

	Backend      string `json:"backend,omitempty" yaml:"backend,omitempty"`
	Library      string `json:"library,omitempty" yaml:"library,omitempty"`
	Context      int    `json:"context,omitempty" yaml:"context,omitempty"`
	Parallel     int    `json:"parallel,omitempty" yaml:"parallel,omitempty"`
	Queue        int    `json:"queue,omitempty" yaml:"queue,omitempty"`
	GPULayers    int    `json:"gpu_layers,omitempty" yaml:"gpu_layers,omitempty"`
	GPUDevice    string `json:"gpu_device,omitempty" yaml:"gpu_device,omitempty"`
	GPUSplit     string `json:"gpu_split,omitempty" yaml:"gpu_split,omitempty"`
	GPUSplitMode string `json:"gpu_split_mode,omitempty" yaml:"gpu_split_mode,omitempty"`
	MMProj       string `json:"mmproj,omitempty" yaml:"mmproj,omitempty"`

	PrefixSlots     int    `json:"prefix_slots,omitempty" yaml:"prefix_slots,omitempty"`
	MinPrefixTokens int    `json:"min_prefix_tokens,omitempty" yaml:"min_prefix_tokens,omitempty"`
	Sessions        int    `json:"sessions,omitempty" yaml:"sessions,omitempty"`
	QueueTimeout    string `json:"queue_timeout,omitempty" yaml:"queue_timeout,omitempty"`
	SessionTTL      string `json:"session_ttl,omitempty" yaml:"session_ttl,omitempty"`
	KeepAlive       string `json:"keep_alive,omitempty" yaml:"keep_alive,omitempty"`

	Preload    bool `json:"preload,omitempty" yaml:"preload,omitempty"`
	PinnedOnly bool `json:"pinned_only,omitempty" yaml:"pinned_only,omitempty"`
	Isolation  bool `json:"isolation,omitempty" yaml:"isolation,omitempty"`

	MaxOutputTokens  int    `json:"max_output_tokens,omitempty" yaml:"max_output_tokens,omitempty"`
	DefaultMaxTokens int    `json:"default_max_tokens,omitempty" yaml:"default_max_tokens,omitempty"`
	DisableTools     bool   `json:"disable_tools,omitempty" yaml:"disable_tools,omitempty"`
	DisableThinking  bool   `json:"disable_thinking,omitempty" yaml:"disable_thinking,omitempty"`
	ContextOverflow  string `json:"context_overflow,omitempty" yaml:"context_overflow,omitempty"`
}

// Manual reports whether the model is an operator-chosen file rather than a
// catalog install.
func (mc ModelConfig) Manual() bool { return mc.Catalog == "" }

// Validate checks the static shape of cfg: unique ids, exactly one source per
// model and parseable durations. Files are checked when the model resolves.
func (c Config) Validate() error {
	seen := make(map[string]bool, len(c.Models))
	for i, mc := range c.Models {
		if mc.ID == "" {
			return fmt.Errorf("infer.models[%d]: id is required", i)
		}
		if seen[mc.ID] {
			return fmt.Errorf("infer: duplicate model id %q", mc.ID)
		}
		seen[mc.ID] = true
		if (mc.Catalog == "") == (mc.Path == "") {
			return fmt.Errorf("infer model %q: set exactly one of catalog and path", mc.ID)
		}
		// tingly-infer v0.3.0 dropped the GoInfer engines: only llama.cpp
		// (empty, auto, llama) and mlx are served now.
		switch mc.Backend {
		case "", "auto", "llama", tinfer.BackendMLX:
		default:
			return fmt.Errorf("infer model %q: backend %q is no longer supported; use llama (or empty) and offload_layers/gpu_layers to pick CPU or GPU, or mlx", mc.ID, mc.Backend)
		}
		if _, err := mc.apply(tinfer.ModelConfig{}); err != nil {
			return fmt.Errorf("infer model %q: %w", mc.ID, err)
		}
	}
	if c.MaxLoaded < 0 {
		return errors.New("infer: max_loaded must not be negative")
	}
	return nil
}

// apply layers the TB-side options of mc over base, the config the source
// produced (the Manual path, or what setup resolved for a catalog model).
// Zero fields keep base's value, so a catalog model keeps its resolved
// runtime library and projector unless the operator overrides them.
func (mc ModelConfig) apply(base tinfer.ModelConfig) (tinfer.ModelConfig, error) {
	out := base
	out.ID = mc.ID
	if mc.Path != "" {
		out.Path = mc.Path
	}
	o := &out.Options
	setStr(&o.Backend, mc.Backend)
	setStr(&o.Library, mc.Library)
	setInt(&o.Context, mc.Context)
	setInt(&o.Parallel, mc.Parallel)
	setInt(&o.Queue, mc.Queue)
	setInt(&o.OffloadLayers, mc.GPULayers)
	setStr(&o.Devices, mc.GPUDevice)
	setStr(&o.Split, mc.GPUSplit)
	setStr(&o.SplitMode, mc.GPUSplitMode)
	setStr(&o.MMProj, mc.MMProj)
	setInt(&o.PrefixSlots, mc.PrefixSlots)
	setInt(&o.MinPrefixTokens, mc.MinPrefixTokens)
	setInt(&o.Sessions, mc.Sessions)
	o.Policy = tinfer.Policy{
		MaxOutputTokens:  mc.MaxOutputTokens,
		DefaultMaxTokens: mc.DefaultMaxTokens,
		DisableTools:     mc.DisableTools,
		DisableThinking:  mc.DisableThinking,
		ContextOverflow:  mc.ContextOverflow,
	}
	if mc.QueueTimeout != "" {
		d, err := time.ParseDuration(mc.QueueTimeout)
		if err != nil || d <= 0 {
			return out, fmt.Errorf("invalid queue_timeout %q", mc.QueueTimeout)
		}
		o.QueueTimeout = d
	}
	if mc.SessionTTL != "" {
		d, err := time.ParseDuration(mc.SessionTTL)
		if err != nil || d <= 0 {
			return out, fmt.Errorf("invalid session_ttl %q", mc.SessionTTL)
		}
		o.SessionTTL = d
	}
	if mc.Isolation {
		o.Isolation = &tinfer.Isolation{}
	}
	out.Preload = mc.Preload
	out.PinnedOnly = mc.PinnedOnly
	if mc.KeepAlive != "" {
		d, err := time.ParseDuration(mc.KeepAlive)
		if err != nil || d < 0 {
			return out, fmt.Errorf("invalid keep_alive %q", mc.KeepAlive)
		}
		out.KeepAlive = d
	}
	return out, nil
}

func setStr(dst *string, v string) {
	if v != "" {
		*dst = v
	}
}

func setInt(dst *int, v int) {
	if v != 0 {
		*dst = v
	}
}

// checkMLX refuses, per model, what the MLX backend does not run
// (.design/infer-extension.md §0.7): any host but macOS on Apple silicon, and
// the llama.cpp-only options (one sequence per instance; no sessions, prefix
// slots, batching, projector or isolated worker).
func checkMLX(mc tinfer.ModelConfig, h setup.Host) error {
	o := mc.Options
	if o.Backend != tinfer.BackendMLX {
		return nil
	}
	if !mlxHost(h) {
		return errors.New("MLX models run on macOS with Apple silicon only")
	}
	var bad []string
	if o.Parallel > 1 {
		bad = append(bad, "parallel (use 1)")
	}
	if o.Sessions != 0 {
		bad = append(bad, "sessions")
	}
	if o.PrefixSlots != 0 {
		bad = append(bad, "prefix_slots")
	}
	if o.Batch {
		bad = append(bad, "batching")
	}
	if o.MMProj != "" {
		bad = append(bad, "mmproj")
	}
	if o.Isolation != nil {
		bad = append(bad, "isolation")
	}
	if len(bad) > 0 {
		return fmt.Errorf("the MLX backend does not support %s", strings.Join(bad, ", "))
	}
	return nil
}
