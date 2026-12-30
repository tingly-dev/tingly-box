package protocoltest

// Trio uses the duo process lifecycle and assertion vocabulary on a third
// production server: client → TB3 (client TB) → TB2 (mid TB) → TB1 (vmodel).
// Both network links independently select their provider protocol.

import (
	"fmt"
	"net/http"
	"time"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/appconfig"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// AllTrioRoutes covers {v1,beta} × three link protocols × three upstream
// protocols. Slow variants exercise the same two conversions under pressure.
func AllTrioRoutes() []DuoRoute {
	var routes []DuoRoute
	for _, r := range AllDuoUsageRoutes() {
		routes = append(routes, DuoRoute{Name: r.Name(), Beta: r.Beta, Link: r.Link, Target: r.Provider})
	}
	return routes
}

func allTrioRoutesWithSlow() []DuoRoute {
	routes := AllTrioRoutes()
	for _, r := range AllTrioRoutes() {
		routes = append(routes, r.SlowVariant())
	}
	return routes
}

// FindTrioRoute resolves a fast or backpressure route.
func FindTrioRoute(name string) (DuoRoute, bool) {
	for _, r := range allTrioRoutesWithSlow() {
		if r.Name == name {
			return r, true
		}
	}
	return DuoRoute{}, false
}

// NewTrioEnv boots upstream first, then mid, then the client-facing TB.
// Each process owns its config, auth tokens, runtime and debug endpoints.
func NewTrioEnv(cfg DuoEnvConfig) (*DuoEnv, error) {
	cfg.withDefaults()
	env := &DuoEnv{client: &http.Client{Timeout: 120 * time.Second}, web: newDuoWebFixture()}
	var err error
	env.TB1, err = env.startInstance(duoInstanceSpec{Name: "upstream", Role: duoRoleUpstream, Stream: cfg.Upstream.Stream}, cfg)
	if err == nil {
		env.TB2, err = env.startInstance(duoInstanceSpec{Name: "mid", Role: duoRoleGateway, Trio: true,
			UpstreamURL: env.TB1.BaseURL, UpstreamToken: env.TB1.ModelToken, WebFixtureURL: env.web.URL(), HTTPTimeouts: cfg.Gateway.HTTPTimeouts}, cfg)
	}
	if err == nil {
		env.TB3, err = env.startInstance(duoInstanceSpec{Name: "client", Role: duoRoleGateway, Trio: true, ClientHop: true,
			UpstreamURL: env.TB2.BaseURL, UpstreamToken: env.TB2.ModelToken, WebFixtureURL: env.web.URL(), HTTPTimeouts: cfg.Gateway.HTTPTimeouts}, cfg)
	}
	if err != nil {
		env.Close()
		return nil, fmt.Errorf("boot trio: %w", err)
	}
	return env, nil
}

func seedTrioGateway(cfg *appconfig.AppConfig, upstreamURL, token string, clientHop bool) error {
	prefix := "/virtual"
	if clientHop {
		prefix = "/tingly"
	}
	providers := map[string]*typ.Provider{
		"chat":      {APIBase: upstreamURL + prefix + "/openai/v1", APIStyle: protocol.APIStyleOpenAI, OpenAIEndpointMode: ai.EndpointModeChat},
		"responses": {APIBase: upstreamURL + prefix + "/openai/v1", APIStyle: protocol.APIStyleOpenAI, OpenAIEndpointMode: ai.EndpointModeResponses},
		"anthropic": {APIBase: upstreamURL + prefix + "/anthropic", APIStyle: protocol.APIStyleAnthropic},
	}
	for target, p := range providers {
		p.UUID = "trio-next-" + target
		p.Name = p.UUID
		p.Enabled = true
		p.Token = token
		p.Timeout = int64(constant.DefaultRequestTimeout)
		if err := cfg.AddProvider(p); err != nil {
			return err
		}
	}
	for _, r := range allTrioRoutesWithSlow() {
		target, model := r.Target, duoTargetVModel(r)
		if clientHop {
			target, model = r.Link, r.RequestModel()
		}
		for _, scenario := range []typ.RuleScenario{typ.ScenarioAnthropic, typ.ScenarioOpenAI} {
			rule := newHarnessRule(r.RequestModel()+"-"+string(scenario), scenario, r.RequestModel(), model, harnessService(providers[target].UUID, model))
			if err := cfg.GetGlobalConfig().AddRequestConfig(rule); err != nil {
				return err
			}
		}
	}
	return nil
}
