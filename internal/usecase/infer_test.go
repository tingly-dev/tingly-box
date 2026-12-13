package usecase

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestConnectLocalInference(t *testing.T) {
	cfg := newTestProviderConfig(t)
	initial := len(cfg.ListProviders())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer testsecret" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/healthz":
			fmt.Fprint(w, `{"status":"ready","models":{"qwen":{"backend":"cuda","quant":"w4a8","resident":true},"missing":{"backend":"metal","quant":"w4a8","resident":false}}}`)
		case "/v1/chat/completions":
			fmt.Fprint(w, `{"model":"qwen","choices":[{"finish_reason":"length"}],"usage":{"completion_tokens":1}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	spec := LocalInference{Port: server.Listener.Addr().(*net.TCPAddr).Port, Model: "qwen", Alias: "local-chat", Backend: "cuda", Quant: "w4a8"}
	for _, key := range []string{"", "wrong"} {
		_, err := spec.Connect(t.Context(), cfg, key)
		require.Error(t, err)
	}
	for _, field := range []string{"model", "resident", "backend", "quant"} {
		bad := spec
		switch field {
		case "model":
			bad.Model = "unknown"
		case "resident":
			bad.Model = "missing"
			bad.Backend = "metal"
		case "backend":
			bad.Backend = "cpu"
		case "quant":
			bad.Quant = "w8a8"
		}
		_, err := bad.Connect(t.Context(), cfg, "testsecret")
		require.Error(t, err)
	}
	require.Len(t, cfg.ListProviders(), initial)
	require.Nil(t, cfg.GetRuleByRequestModelAndScenario(spec.Alias, typ.ScenarioOpenAI))
	for range 2 {
		status, err := spec.Connect(t.Context(), cfg, "testsecret")
		require.NoError(t, err)
		require.True(t, status.Resident)
	}
	require.Len(t, cfg.ListProviders(), initial+1)
	rule := cfg.GetRuleByRequestModelAndScenario(spec.Alias, typ.ScenarioOpenAI)
	require.NotNil(t, rule)
	require.Len(t, rule.Services, 1)
	require.Equal(t, "qwen", rule.Services[0].Model)
	spec.Alias = "occupied"
	existing, err := NewRuleUseCase(cfg).Create(CreateRuleRequest{Scenario: typ.ScenarioOpenAI, RequestModel: spec.Alias, Services: []*loadbalance.Service{{Provider: rule.Services[0].Provider, Model: "other", Weight: 1, Active: true}}})
	require.NoError(t, err)
	_, err = spec.Connect(t.Context(), cfg, "testsecret")
	require.ErrorContains(t, err, "already in use")
	preserved := cfg.GetRuleByRequestModelAndScenario(spec.Alias, typ.ScenarioOpenAI)
	require.Equal(t, existing.Rule.UUID, preserved.UUID)
	require.Equal(t, "other", preserved.Services[0].Model)
	spec.Alias = "local-other"
	_, err = spec.Connect(t.Context(), cfg, "testsecret")
	require.NoError(t, err)
	require.Len(t, cfg.ListProviders(), initial+1)
}

func TestConnectRejectsUnverifiedWorker(t *testing.T) {
	for _, mode := range []string{"open", "redirect", "generation"} {
		t.Run(mode, func(t *testing.T) {
			cfg := newTestProviderConfig(t)
			n := len(cfg.ListProviders())
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case mode == "open":
					w.WriteHeader(200)
				case r.Header.Get("Authorization") == "":
					w.WriteHeader(401)
				case mode == "redirect":
					http.Redirect(w, r, "/elsewhere", 302)
				case r.URL.Path == "/healthz":
					fmt.Fprint(w, `{"status":"ready","models":{"qwen":{"backend":"cpu","quant":"w8a8"}}}`)
				default:
					w.WriteHeader(503)
				}
			}))
			defer server.Close()
			spec := LocalInference{Port: server.Listener.Addr().(*net.TCPAddr).Port, Model: "qwen", Alias: "local-chat"}
			_, err := spec.Connect(t.Context(), cfg, "testsecret")
			require.Error(t, err)
			require.Len(t, cfg.ListProviders(), n)
			require.Nil(t, cfg.GetRuleByRequestModelAndScenario(spec.Alias, typ.ScenarioOpenAI))
		})
	}
}

func TestRegisterNativeInference(t *testing.T) {
	cfg := newTestProviderConfig(t)
	before := len(cfg.ListProviders())
	s := LocalInference{Alias: "local-chat", Model: "qwen"}
	require.NoError(t, s.RegisterNative(cfg))
	require.NoError(t, s.RegisterNative(cfg))
	require.Len(t, cfg.ListProviders(), before+1)
	for _, scenario := range []typ.RuleScenario{typ.ScenarioOpenAI, typ.ScenarioAnthropic} {
		rule := cfg.GetRuleByRequestModelAndScenario(s.Alias, scenario)
		require.NotNil(t, rule)
		require.Len(t, rule.Services, 1)
		require.Equal(t, s.Model, rule.Services[0].Model)
	}
	// A conflict in the second scenario must not publish the first.
	require.NoError(t, cfg.DeleteRule(cfg.GetRuleByRequestModelAndScenario(s.Alias, typ.ScenarioOpenAI).UUID))
	s.Model = "other"
	require.Error(t, s.RegisterNative(cfg))
	require.Nil(t, cfg.GetRuleByRequestModelAndScenario(s.Alias, typ.ScenarioOpenAI))
}
