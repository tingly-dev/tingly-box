package protocolserver

import (
	"crypto/sha256"
	"sync"

	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/guardrails"
	guardrailscore "github.com/tingly-dev/tingly-box/internal/guardrails/core"
	guardrailsmutate "github.com/tingly-dev/tingly-box/internal/guardrails/mutate"
)

// GuardrailsState is the single source of truth for the guardrails runtime
// pointer: the mutex-guarded swap/read primitives, and the lifecycle
// operations (activation refresh) driven by config edits, hot-reload, and
// server construction. It is owned by protocolserver
// (the gateway evaluates guardrails on live requests); the host server's
// admin handlers reach it through the narrow GuardrailsRuntime interface
// implemented by *Server via thin forwarding methods.
//
// The gateway-facing half — building the evaluation envelope and applying
// guardrails during a live model request — lives in guardrails_runtime_ai.go.
// Those functions take the current runtime snapshot as an explicit parameter
// (via Current() below) rather than reaching into shared state directly.
type GuardrailsState struct {
	cfg *config.Config

	runtime *guardrails.Guardrails
	mu      sync.RWMutex
}

// NewGuardrailsState builds the guardrails runtime holder for cfg. The
// runtime pointer starts nil; call Set (or the host's init path) to activate.
//
// It also installs the process-wide PII alias key derived from the persisted
// config.RandomUUID. Using a per-install value that survives restarts keeps PII
// alias tokens stable across processes, which is required so re-masking a
// re-sent conversation is byte-identical and does not invalidate the upstream
// prompt cache (see internal/guardrails/mutate/alias.go).
func NewGuardrailsState(cfg *config.Config) *GuardrailsState {
	guardrailsmutate.SetAliasKey(piiAliasKey(cfg))
	return &GuardrailsState{cfg: cfg}
}

// piiAliasKey derives the HMAC key for deterministic PII aliasing from the
// persisted per-install RandomUUID. Returns nil (legacy random aliasing) when
// the config or its UUID is unavailable.
func piiAliasKey(cfg *config.Config) []byte {
	if cfg == nil || cfg.RandomUUID == "" {
		return nil
	}
	// Domain-separated so the raw RandomUUID is never used directly as a key
	// and cannot collide with other uses of that value.
	sum := sha256.Sum256([]byte("tingly-box/pii-alias-key/v1\x00" + cfg.RandomUUID))
	return sum[:]
}

// Current returns the active runtime snapshot (nil when guardrails are off).
func (g *GuardrailsState) Current() *guardrails.Guardrails {
	if g == nil {
		return nil
	}
	g.mu.RLock()
	runtime := g.runtime
	g.mu.RUnlock()
	return runtime
}

func (g *GuardrailsState) SetRef(runtime *guardrails.Guardrails) {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.runtime = runtime
	g.mu.Unlock()
}

func cloneGuardrailsRuntime(src *guardrails.Guardrails) *guardrails.Guardrails {
	if src == nil {
		return nil
	}
	cloned := &guardrails.Guardrails{}
	cloned.SetPolicyEngine(src.PolicyEngine())
	cloned.SetHistoryStore(src.HistoryStore())
	cloned.SetActivation(src.ConfigSnapshot(), src.IsActive())
	return cloned
}

// ----------------------------------------------------------------------
// Runtime Gate And Shared State
// ----------------------------------------------------------------------

// EnabledForScenario centralizes feature-flag checks so protocol handlers
// do not repeat scenario/global guardrails gating logic.
func (g *GuardrailsState) EnabledForScenario(scenario string) bool {
	if g == nil {
		return false
	}
	return GuardrailsEnabledForScenario(g.cfg, g.Current(), scenario)
}

// SupportedScenarios returns a copy of the scenarios guardrails can gate.
func (g *GuardrailsState) SupportedScenarios() []string {
	out := make([]string, len(GuardrailsSupportedScenarios))
	copy(out, GuardrailsSupportedScenarios)
	return out
}

func hasActiveGuardrailsPolicies(cfg guardrailscore.Config) bool {
	if len(cfg.Policies) == 0 || len(cfg.Groups) == 0 {
		return false
	}

	enabledGroups := make(map[string]struct{}, len(cfg.Groups))
	for _, group := range cfg.Groups {
		if !group.Enabled {
			continue
		}
		enabledGroups[group.ID] = struct{}{}
	}
	if len(enabledGroups) == 0 {
		return false
	}

	for _, policy := range cfg.Policies {
		if !policy.Enabled {
			continue
		}
		for _, groupID := range policy.Groups {
			if _, ok := enabledGroups[groupID]; ok {
				return true
			}
		}
	}
	return false
}

func (g *GuardrailsState) refreshActivationState() {
	runtime := g.Current()
	if runtime == nil {
		return
	}

	nextCfg := guardrailscore.Config{}
	nextActive := false
	if g.cfg == nil || g.cfg.ConfigDir == "" {
		next := cloneGuardrailsRuntime(runtime)
		next.SetActivation(nextCfg, nextActive)
		g.SetRef(next)
		return
	}

	cfgPath, err := config.FindConfig(g.cfg.ConfigDir)
	if err != nil {
		return
	}

	cfg, err := guardrails.LoadConfig(cfgPath)
	if err != nil {
		logrus.WithError(err).Debug("Guardrails activation state: failed to load config")
		next := cloneGuardrailsRuntime(runtime)
		next.SetActivation(nextCfg, nextActive)
		g.SetRef(next)
		return
	}
	nextCfg = cfg
	nextActive = hasActiveGuardrailsPolicies(cfg)
	next := cloneGuardrailsRuntime(runtime)
	next.SetActivation(nextCfg, nextActive)
	g.SetRef(next)
}

// Set swaps in a new runtime, carrying over the previous history store when
// the incoming runtime lacks one, then refreshes activation state. context
// labels warning logs.
func (g *GuardrailsState) Set(runtime *guardrails.Guardrails, context string) {
	prev := g.Current()
	if runtime != nil && prev != nil && runtime.HistoryStore() == nil {
		runtime.SetHistoryStore(prev.HistoryStore())
	}
	g.SetRef(runtime)
	if runtime != nil {
		g.refreshActivationState()
	}
}
