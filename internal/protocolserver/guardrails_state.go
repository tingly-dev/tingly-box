package protocolserver

import (
	"sync"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/spii"

	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/guardrails"
	guardrailscore "github.com/tingly-dev/tingly-box/internal/guardrails/core"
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
	cfg        *config.Config
	anonymizer *spii.Anonymizer

	runtime *guardrails.Guardrails
	mu      sync.RWMutex
}

// NewGuardrailsState builds the guardrails runtime holder for cfg. The
// runtime pointer starts nil; call Set (or the host's init path) to activate.
//
// It builds one immutable spii.Anonymizer keyed with cfg.PIIAliasKey and
// injects it into every runtime it holds. A keyed anonymizer gives the same
// PII value the same alias token in every request and after every restart, so
// re-masking a re-sent conversation is byte-identical and the upstream prompt
// cache is not invalidated. The key is per-state, not process-global.
func NewGuardrailsState(cfg *config.Config) *GuardrailsState {
	return &GuardrailsState{cfg: cfg, anonymizer: newPIIAnonymizer(cfg)}
}

// newPIIAnonymizer returns a keyed anonymizer, or nil (random per-request
// aliases) when the config has no alias key.
func newPIIAnonymizer(cfg *config.Config) *spii.Anonymizer {
	if cfg == nil || cfg.PIIAliasKey == "" {
		return nil
	}
	an, err := spii.New(spii.WithKey([]byte(cfg.PIIAliasKey)))
	if err != nil {
		logrus.WithError(err).Warn("Guardrails: keyed PII aliases unavailable, using random aliases")
		return nil
	}
	return an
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
	if runtime != nil && runtime.Anonymizer() == nil {
		runtime.SetAnonymizer(g.anonymizer)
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
	cloned.SetAnonymizer(src.Anonymizer())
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
