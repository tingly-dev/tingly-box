package guardrails

import (
	"context"
	"errors"
	"github.com/tingly-dev/spii"
	"sync"
	"time"

	guardrailscore "github.com/tingly-dev/tingly-box/internal/guardrails/core"
	guardrailsutils "github.com/tingly-dev/tingly-box/internal/guardrails/utils"
)

var ErrNoPolicyEngine = errors.New("guardrails runtime has no policy engine")

// PolicyRunner is the runtime-owned evaluation surface used by Guardrails.
type PolicyRunner interface {
	Evaluate(ctx context.Context, input guardrailscore.Input) (guardrailscore.Result, error)
}

// Guardrails is the shared runtime entry point. It can grow to hold more
// runtime-owned state, while the Policy field remains the evaluation-only component.
type Guardrails struct {
	Policy            PolicyRunner
	HasActivePolicies bool
	History           *guardrailsutils.Store
	Config            guardrailscore.Config
	anonymizer        *spii.Anonymizer

	mu sync.RWMutex
}

func (g *Guardrails) PolicyEngine() PolicyRunner {
	if g == nil {
		return nil
	}
	g.mu.RLock()
	policy := g.Policy
	g.mu.RUnlock()
	return policy
}

func (g *Guardrails) SetPolicyEngine(policy PolicyRunner) {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.Policy = policy
	g.mu.Unlock()
}

func (g *Guardrails) SetActivation(cfg guardrailscore.Config, active bool) {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.Config = cfg
	g.HasActivePolicies = active
	g.mu.Unlock()
}

func (g *Guardrails) IsActive() bool {
	if g == nil {
		return false
	}
	g.mu.RLock()
	active := g.HasActivePolicies
	g.mu.RUnlock()
	return active
}

func (g *Guardrails) ConfigSnapshot() guardrailscore.Config {
	if g == nil {
		return guardrailscore.Config{}
	}
	g.mu.RLock()
	cfg := g.Config
	g.mu.RUnlock()
	return cfg
}

func (g *Guardrails) HistoryStore() *guardrailsutils.Store {
	if g == nil {
		return nil
	}
	g.mu.RLock()
	history := g.History
	g.mu.RUnlock()
	return history
}

func (g *Guardrails) SetHistoryStore(history *guardrailsutils.Store) {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.History = history
	g.mu.Unlock()
}

// Evaluate delegates to the configured policy engine when present.
func (g *Guardrails) Evaluate(ctx context.Context, input guardrailscore.Input) (guardrailscore.Result, error) {
	if g == nil {
		return guardrailscore.Result{}, ErrNoPolicyEngine
	}
	g.mu.RLock()
	policy := g.Policy
	g.mu.RUnlock()
	if policy == nil {
		return guardrailscore.Result{}, ErrNoPolicyEngine
	}
	return policy.Evaluate(ctx, input)
}

func (g *Guardrails) AddHistory(input guardrailscore.Input, result guardrailscore.Result, phase, blockMessage string) {
	if g == nil {
		return
	}
	history := g.HistoryStore()
	if history == nil {
		return
	}

	entry := guardrailsutils.Entry{
		Time:         time.Now(),
		Scenario:     input.Scenario,
		Model:        input.Model,
		Provider:     input.ProviderName(),
		Direction:    string(input.Direction),
		Phase:        phase,
		Verdict:      string(result.Verdict),
		BlockMessage: blockMessage,
		Preview:      input.Content.LatestPreview(160),
		Reasons:      append([]guardrailscore.PolicyResult(nil), result.Reasons...),
	}
	if input.Content.Command != nil {
		entry.CommandName = input.Content.Command.Name
	}
	history.Add(entry)
}

// Anonymizer returns the PII anonymizer configured for this runtime, or nil
// when none was set (callers then fall back to random per-request aliases).
func (g *Guardrails) Anonymizer() *spii.Anonymizer {
	if g == nil {
		return nil
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.anonymizer
}

// SetAnonymizer installs the PII anonymizer (immutable, safe to share).
func (g *Guardrails) SetAnonymizer(a *spii.Anonymizer) {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.anonymizer = a
	g.mu.Unlock()
}
