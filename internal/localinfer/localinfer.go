// Package localinfer wires tingly-infer (github.com/tingly-dev/tingly-infer)
// into tingly-box as an in-process local model provider.
//
// It turns the operator-owned local_inference configuration into an
// infer.Manager and exposes the small Chat/IDs/Close surface the local client
// in internal/client calls. Model paths and runtime libraries come only from
// this configuration; requests never select files.
package localinfer

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/tingly-dev/tingly-infer"
)

// Config is the local_inference section of config.json.
type Config struct {
	Models    []ModelConfig `json:"models,omitempty" yaml:"models,omitempty"`
	MaxLoaded int           `json:"max_loaded,omitempty" yaml:"max_loaded,omitempty"`
}

// Enabled reports whether any local model is configured.
func (c Config) Enabled() bool { return len(c.Models) > 0 }

// ModelConfig describes one local model and its runtime options.
type ModelConfig struct {
	ID   string `json:"id" yaml:"id"`
	Path string `json:"path" yaml:"path"`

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

// Manager owns the infer.Manager built from Config.
type Manager struct {
	m *infer.Manager
}

// New validates cfg and creates the shared Manager. Model files are verified
// by infer when the manager is created (Preload entries are opened here).
func New(cfg Config) (*Manager, error) {
	if !cfg.Enabled() {
		return nil, errors.New("local_inference: no models configured")
	}
	seen := make(map[string]bool, len(cfg.Models))
	configs := make([]infer.ModelConfig, 0, len(cfg.Models))
	for i, mc := range cfg.Models {
		if mc.ID == "" || mc.Path == "" {
			return nil, fmt.Errorf("local_inference.models[%d]: id and path are required", i)
		}
		if seen[mc.ID] {
			return nil, fmt.Errorf("local_inference: duplicate model id %q", mc.ID)
		}
		seen[mc.ID] = true
		opts, err := mc.options()
		if err != nil {
			return nil, fmt.Errorf("local_inference model %q: %w", mc.ID, err)
		}
		entry := infer.ModelConfig{
			ID:         mc.ID,
			Path:       mc.Path,
			Options:    opts,
			Preload:    mc.Preload,
			PinnedOnly: mc.PinnedOnly,
		}
		if mc.KeepAlive != "" {
			d, err := time.ParseDuration(mc.KeepAlive)
			if err != nil || d < 0 {
				return nil, fmt.Errorf("local_inference model %q: invalid keep_alive %q", mc.ID, mc.KeepAlive)
			}
			entry.KeepAlive = d
		}
		configs = append(configs, entry)
	}
	mgr, err := infer.NewManager(configs, cfg.MaxLoaded)
	if err != nil {
		return nil, fmt.Errorf("local_inference: %w", err)
	}
	return &Manager{m: mgr}, nil
}

func (mc ModelConfig) options() (infer.CPUOptions, error) {
	opts := infer.CPUOptions{
		Backend:         mc.Backend,
		Library:         mc.Library,
		Context:         mc.Context,
		Parallel:        mc.Parallel,
		Queue:           mc.Queue,
		GPULayers:       mc.GPULayers,
		GPUDevice:       mc.GPUDevice,
		GPUSplit:        mc.GPUSplit,
		GPUSplitMode:    mc.GPUSplitMode,
		MMProj:          mc.MMProj,
		PrefixSlots:     mc.PrefixSlots,
		MinPrefixTokens: mc.MinPrefixTokens,
		Sessions:        mc.Sessions,
		Policy: infer.Policy{
			MaxOutputTokens:  mc.MaxOutputTokens,
			DefaultMaxTokens: mc.DefaultMaxTokens,
			DisableTools:     mc.DisableTools,
			DisableThinking:  mc.DisableThinking,
			ContextOverflow:  mc.ContextOverflow,
		},
	}
	if mc.QueueTimeout != "" {
		d, err := time.ParseDuration(mc.QueueTimeout)
		if err != nil || d <= 0 {
			return opts, fmt.Errorf("invalid queue_timeout %q", mc.QueueTimeout)
		}
		opts.QueueTimeout = d
	}
	if mc.SessionTTL != "" {
		d, err := time.ParseDuration(mc.SessionTTL)
		if err != nil || d <= 0 {
			return opts, fmt.Errorf("invalid session_ttl %q", mc.SessionTTL)
		}
		opts.SessionTTL = d
	}
	if mc.Isolation {
		opts.Isolation = &infer.Isolation{}
	}
	return opts, nil
}

// Chat runs one request against the named model. emit receives visible text
// deltas; OnBlock, OnToolCall and the other ChatOptions callbacks pass through.
func (m *Manager) Chat(ctx context.Context, model string, msgs []infer.Message, opt infer.ChatOptions, emit func(string) error) (infer.Result, error) {
	if m == nil || m.m == nil {
		return infer.Result{}, errors.New("local inference is not configured")
	}
	return m.m.Chat(ctx, model, msgs, opt, emit)
}

// IDs returns the configured model IDs.
func (m *Manager) IDs() []string {
	if m == nil || m.m == nil {
		return nil
	}
	return m.m.IDs()
}

// Close releases all loaded models.
func (m *Manager) Close() error {
	if m == nil || m.m == nil {
		return nil
	}
	return m.m.Close()
}
