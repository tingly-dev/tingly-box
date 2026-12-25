package server

import (
	"context"
	"log"
	"path/filepath"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/ai"
	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	infersvc "github.com/tingly-dev/tingly-box/internal/infer"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/internal/usecase"
)

// startInfer builds the Infer service (.design/infer-extension.md) and hands
// it to the client pool, so Infer providers (infer://local) dispatch to it.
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

// inferRoutes implements infersvc.RouteStore over the provider store and the
// rules: the Infer provider (infer://local) and one service entry per routed
// scenario. Only entries pointing at the Infer provider are touched; a rule
// left with no service by a removal is deleted.
type inferRoutes struct{ cfg *serverconfig.Config }

func (r inferRoutes) provider(create bool) (*typ.Provider, error) {
	for _, p := range r.cfg.ListProviders() {
		if p.IsInfer() {
			return p, nil
		}
	}
	if !create {
		return nil, nil
	}
	p := &typ.Provider{
		UUID:     uuid.New().String(),
		Name:     "Infer",
		APIBase:  ai.InferBase,
		APIStyle: protocol.APIStyleAnthropic,
		AuthType: typ.AuthTypeAPIKey,
		Token:    "infer",
		Enabled:  true,
		Timeout:  600,
		Source:   ai.ProviderSourceBuiltin,
	}
	if err := r.cfg.AddProvider(p); err != nil {
		return nil, err
	}
	return p, nil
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

func (r inferRoutes) DropProvider() error {
	p, err := r.provider(false)
	if err != nil || p == nil {
		return err
	}
	return r.cfg.DeleteProvider(p.UUID)
}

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
