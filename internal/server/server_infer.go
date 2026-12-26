package server

import (
	"context"
	"log"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/ai"
	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/constant"
	infersvc "github.com/tingly-dev/tingly-box/internal/infer"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/internal/usecase"
)

// startInfer builds the Infer service (.design/infer-extension.md) and hands
// it to the client pool, so the builtin Infer providers (infer://llama,
// infer://mlx) dispatch to it.
// Building it has no side effects; the engine opens at boot only when the
// `_global.infer` switch is on and models are configured, otherwise on first
// use after the switch is turned on. Models that fail to resolve are logged
// and left out; the rest serve.
func (s *Server) startInfer(cfg *serverconfig.Config) {
	svc := infersvc.NewService(cfg.Infer, filepath.Join(cfg.ConfigDir, "infer"),
		infersvc.WithStore(inferStore{cfg: cfg}),
		infersvc.WithRoutes(inferRoutes{cfg: cfg}),
		infersvc.WithEnabled(s.inferEnabled),
	)
	s.infer = svc
	s.clientPool.SetInferEngine(svc)
	// The builtin providers follow the switch (.design/infer-extension.md §0.2).
	s.syncInferProviders()
	cfg.RegisterScenarioFlagHook(func(scenario typ.RuleScenario, flag string, _ bool) {
		if scenario == typ.ScenarioGlobal && flag == constant.ExtensionInfer {
			s.syncInferProviders()
		}
	})
	if !cfg.Infer.Enabled() {
		return
	}
	if !s.inferEnabled() {
		logrus.Info("Infer has models configured but is turned off; turn it on in Power-ups to serve them")
		return
	}
	if err := svc.Open(context.Background()); err != nil {
		logrus.WithError(err).Error("Infer is configured but failed to start")
	}
	for _, st := range svc.States() {
		if st.Error != "" {
			logrus.WithField("model", st.ID).Warnf("Infer model not serving: %s", st.Error)
		}
	}
	logrus.Infof("Infer ready with %d model(s)", len(svc.IDs()))
}

func (s *Server) stopInfer() {
	if s.infer == nil {
		return
	}
	if err := s.infer.Close(); err != nil {
		log.Printf("Infer close: %v", err)
	} else {
		log.Println("Infer stopped")
	}
	s.infer = nil
}

// inferStore persists the `infer` section through the server config.
type inferStore struct{ cfg *serverconfig.Config }

func (st inferStore) SaveInfer(c infersvc.Config) error {
	st.cfg.Infer = c
	return st.cfg.Save()
}

// inferProviderSpecs are the builtin Infer providers, one per local engine.
var inferProviderSpecs = []struct{ engine, uuid, name, base string }{
	{ai.InferEngineLlama, ai.InferLlamaUUID, ai.InferLlamaName, ai.InferLlamaBase},
	{ai.InferEngineMLX, ai.InferMLXUUID, ai.InferMLXName, ai.InferMLXBase},
}

// syncInferProviders makes the builtin Infer providers match the switch: on,
// each engine this host supports has its provider, enabled; off, they stay
// (so rules keep pointing at them) but are disabled, which hides them from
// Model Select. They carry no credential.
func (s *Server) syncInferProviders() {
	if s.infer == nil {
		return
	}
	on := s.inferEnabled()
	for _, spec := range inferProviderSpecs {
		want := on && s.infer.EngineAvailable(spec.engine)
		if _, err := ensureInferProvider(s.config, spec.uuid, spec.name, spec.base, want); err != nil {
			logrus.WithError(err).WithField("provider", spec.name).Warn("Infer: could not sync the builtin provider")
		}
	}
}

// ensureInferProvider creates the builtin provider when enabled and missing,
// and otherwise only flips Enabled. It returns the provider, or nil when it
// does not exist and is not wanted.
func ensureInferProvider(cfg *serverconfig.Config, id, name, base string, enabled bool) (*typ.Provider, error) {
	if p, err := cfg.GetProviderByUUID(id); err == nil && p != nil {
		if p.Enabled == enabled {
			return p, nil
		}
		p.Enabled = enabled
		return p, cfg.UpdateProvider(p.UUID, p)
	}
	if !enabled {
		return nil, nil
	}
	p := &typ.Provider{
		UUID:     id,
		Name:     name,
		APIBase:  base,
		APIStyle: protocol.APIStyleAnthropic,
		AuthType: typ.AuthTypeInfer,
		Enabled:  true,
		Timeout:  600,
		Source:   ai.ProviderSourceBuiltin,
	}
	if err := cfg.AddProvider(p); err != nil {
		return nil, err
	}
	return p, nil
}

// inferRoutes implements infersvc.RouteStore over the rules for the L1
// "Use for…" API (kept, not used by the MVP UI): one service entry per routed
// scenario on the builtin tingly-infer-llama provider. Only entries pointing
// at that provider are touched; a rule left with no service by a removal is
// deleted.
type inferRoutes struct{ cfg *serverconfig.Config }

func (r inferRoutes) provider(create bool) (*typ.Provider, error) {
	if p, err := r.cfg.GetProviderByUUID(ai.InferLlamaUUID); err == nil && p != nil {
		return p, nil
	}
	if !create {
		return nil, nil
	}
	return ensureInferProvider(r.cfg, ai.InferLlamaUUID, ai.InferLlamaName, ai.InferLlamaBase, true)
}

func ours(svc *loadbalance.Service, providerUUID, modelID string) bool {
	return svc != nil && svc.Provider == providerUUID && svc.Model == modelID
}

func (r inferRoutes) Scenarios(modelID string) []string {
	p, _ := r.provider(false)
	if p == nil {
		return []string{}
	}
	out := []string{}
	for _, rule := range r.cfg.GetRequestConfigs() {
		for _, svc := range rule.Services {
			if ours(svc, p.UUID, modelID) {
				out = append(out, string(rule.Scenario))
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

func (r inferRoutes) SetScenarios(modelID string, scenarios []string, opt infersvc.RouteOptions) error {
	want := map[string]bool{}
	for _, sc := range scenarios {
		if !typ.CanBindRulesToScenario(typ.RuleScenario(sc)) {
			return &infersvc.APIError{Code: infersvc.CodeInvalid, Message: "unknown scenario " + sc}
		}
		want[sc] = true
	}
	requestModel := opt.RequestModel
	if requestModel == "" {
		requestModel = modelID
	}
	p, err := r.provider(len(want) > 0)
	if err != nil {
		return err
	}
	if p == nil {
		return nil
	}
	// Check every conflict first so a refused request changes nothing.
	for sc := range want {
		rule := r.cfg.GetRuleByRequestModelAndScenario(requestModel, typ.RuleScenario(sc))
		if rule == nil || opt.Fallback {
			continue
		}
		mine := false
		for _, svc := range rule.Services {
			if ours(svc, p.UUID, modelID) {
				mine = true
			}
		}
		if !mine && len(rule.Services) > 0 {
			return &infersvc.APIError{Code: infersvc.CodeConflict,
				Message: sc + " already routes " + requestModel + " to " + describeServices(r.cfg, rule.Services),
				Hint:    "Add the local model as a fallback instead, or change that rule in Routing."}
		}
	}
	for sc := range want {
		scenario := typ.RuleScenario(sc)
		rule := r.cfg.GetRuleByRequestModelAndScenario(requestModel, scenario)
		svc := &loadbalance.Service{Provider: p.UUID, Model: modelID, Weight: 1, Active: true, TimeWindow: 300}
		if rule == nil {
			if _, err := usecase.NewRuleUseCase(r.cfg).Create(usecase.CreateRuleRequest{
				Scenario: scenario, RequestModel: requestModel, Services: []*loadbalance.Service{svc},
			}); err != nil {
				return err
			}
			continue
		}
		present := false
		maxTier := 0
		for _, s := range rule.Services {
			if ours(s, p.UUID, modelID) {
				present = true
			}
			if s != nil && s.Tier > maxTier {
				maxTier = s.Tier
			}
		}
		if present {
			continue
		}
		updated := *rule
		if len(rule.Services) > 0 {
			svc.Tier = maxTier + 1 // behind what the rule already routes to
		}
		updated.Services = append(append([]*loadbalance.Service(nil), rule.Services...), svc)
		if err := r.cfg.UpdateRule(rule.UUID, updated); err != nil {
			return err
		}
	}
	// Scenarios no longer wanted lose the model's entry.
	for _, rule := range r.cfg.GetRequestConfigs() {
		if want[string(rule.Scenario)] {
			continue
		}
		if err := r.dropFrom(rule, p.UUID, modelID); err != nil {
			return err
		}
	}
	return nil
}

func (r inferRoutes) dropFrom(rule typ.Rule, providerUUID, modelID string) error {
	kept := make([]*loadbalance.Service, 0, len(rule.Services))
	for _, svc := range rule.Services {
		if !ours(svc, providerUUID, modelID) {
			kept = append(kept, svc)
		}
	}
	if len(kept) == len(rule.Services) {
		return nil
	}
	if len(kept) == 0 {
		return r.cfg.DeleteRule(rule.UUID)
	}
	rule.Services = kept
	loadbalance.NormalizeServiceTiers(rule.Services)
	return r.cfg.UpdateRule(rule.UUID, rule)
}

func (r inferRoutes) Remove(modelID string) error {
	p, err := r.provider(false)
	if err != nil || p == nil {
		return err
	}
	for _, rule := range r.cfg.GetRequestConfigs() {
		if err := r.dropFrom(rule, p.UUID, modelID); err != nil {
			return err
		}
	}
	return nil
}

// DropProvider keeps the builtin provider: it belongs to the switch, not to
// the last installed model.
func (r inferRoutes) DropProvider() error { return nil }

func describeServices(cfg *serverconfig.Config, services []*loadbalance.Service) string {
	names := make([]string, 0, len(services))
	for _, svc := range services {
		if svc == nil {
			continue
		}
		name := svc.Provider
		if p, err := cfg.GetProviderByUUID(svc.Provider); err == nil && p != nil {
			name = p.Name
		}
		names = append(names, name+"/"+svc.Model)
	}
	return strings.Join(names, ", ")
}
