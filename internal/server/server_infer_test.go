package server

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/config"
	infersvc "github.com/tingly-dev/tingly-box/internal/infer"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/internal/usecase"
)

func inferRulesOf(cfg *config.Config, requestModel string) map[typ.RuleScenario]typ.Rule {
	out := map[typ.RuleScenario]typ.Rule{}
	for _, r := range cfg.GetRequestConfigs() {
		if r.RequestModel == requestModel {
			out[r.Scenario] = r
		}
	}
	return out
}

func TestInferRoutesSyncRulesAndProvider(t *testing.T) {
	cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
	require.NoError(t, err)
	defer cfg.StoreManager().Close()
	r := inferRoutes{cfg: cfg}

	// Use for openai + anthropic: the provider appears, one rule each.
	require.NoError(t, r.SetScenarios("chat", []string{"openai", "anthropic"}, infersvc.RouteOptions{}))
	p, err := r.provider(false)
	require.NoError(t, err)
	require.NotNil(t, p)
	require.True(t, p.IsInfer())
	require.Equal(t, []string{"anthropic", "openai"}, r.Scenarios("chat"))
	rules := inferRulesOf(cfg, "chat")
	require.Len(t, rules, 2)
	require.Equal(t, p.UUID, rules[typ.ScenarioOpenAI].Services[0].Provider)

	// Narrowing to openai drops the anthropic rule it created.
	require.NoError(t, r.SetScenarios("chat", []string{"openai"}, infersvc.RouteOptions{}))
	require.Equal(t, []string{"openai"}, r.Scenarios("chat"))
	require.Len(t, inferRulesOf(cfg, "chat"), 1)

	require.Error(t, r.SetScenarios("chat", []string{"no_such_scenario"}, infersvc.RouteOptions{}))

	// A rule that routes elsewhere is a conflict unless added as fallback.
	require.NoError(t, cfg.AddProvider(&typ.Provider{UUID: "remote-uuid", Name: "Remote", APIBase: "https://api.example.com",
		APIStyle: protocol.APIStyleAnthropic, AuthType: typ.AuthTypeAPIKey, Token: "k", Enabled: true}))
	_, err = usecase.NewRuleUseCase(cfg).Create(usecase.CreateRuleRequest{
		Scenario: typ.ScenarioClaudeCode, RequestModel: "team-alias",
		Services: []*loadbalance.Service{{Provider: "remote-uuid", Model: "claude-teamRule", Weight: 1, Active: true}},
	})
	require.NoError(t, err)
	err = r.SetScenarios("chat", []string{"openai", "claude_code"}, infersvc.RouteOptions{RequestModel: "team-alias"})
	var apiErr *infersvc.APIError
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, infersvc.CodeConflict, apiErr.Code)
	require.Equal(t, []string{"openai"}, r.Scenarios("chat"), "a refused request changes nothing")

	require.NoError(t, r.SetScenarios("chat", []string{"claude_code"}, infersvc.RouteOptions{RequestModel: "team-alias", Fallback: true}))
	teamRule := inferRulesOf(cfg, "team-alias")[typ.ScenarioClaudeCode]
	require.Len(t, teamRule.Services, 2)
	require.Equal(t, "remote-uuid", teamRule.Services[0].Provider)
	require.Equal(t, 1, teamRule.Services[1].Tier, "the local model sits behind the existing target")
	require.Empty(t, inferRulesOf(cfg, "chat"), "openai was not asked for this time")

	// Remove keeps the user's own service and rule.
	require.NoError(t, r.Remove("chat"))
	teamRule = inferRulesOf(cfg, "team-alias")[typ.ScenarioClaudeCode]
	require.Len(t, teamRule.Services, 1)
	require.Equal(t, "remote-uuid", teamRule.Services[0].Provider)
	require.Empty(t, r.Scenarios("chat"))

	// The builtin provider belongs to the switch, not to the last model.
	require.NoError(t, r.DropProvider())
	p, err = r.provider(false)
	require.NoError(t, err)
	require.NotNil(t, p)
	require.Equal(t, ai.InferLlamaUUID, p.UUID)
}

func TestEnsureInferProviderFollowsSwitch(t *testing.T) {
	cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
	require.NoError(t, err)
	defer cfg.StoreManager().Close()

	// Off and never created: nothing appears.
	p, err := ensureInferProvider(cfg, ai.InferLlamaUUID, ai.InferLlamaName, ai.InferLlamaBase, false)
	require.NoError(t, err)
	require.Nil(t, p)

	p, err = ensureInferProvider(cfg, ai.InferLlamaUUID, ai.InferLlamaName, ai.InferLlamaBase, true)
	require.NoError(t, err)
	require.Equal(t, typ.AuthTypeInfer, p.AuthType)
	require.True(t, p.IsBuiltin())
	require.Equal(t, ai.InferEngineLlama, p.InferEngine())

	// Off again: kept (rules keep their provider id) but disabled.
	_, err = ensureInferProvider(cfg, ai.InferLlamaUUID, ai.InferLlamaName, ai.InferLlamaBase, false)
	require.NoError(t, err)
	got, err := cfg.GetProviderByUUID(ai.InferLlamaUUID)
	require.NoError(t, err)
	require.False(t, got.Enabled)

	// Its model list is the catalog's chat models, never fetched upstream.
	resolved, err := cfg.ResolveProviderModels(false, false, ai.InferLlamaUUID)
	require.NoError(t, err)
	require.Equal(t, config.ModelListSourceInfer, resolved.Source)
	require.Contains(t, resolved.Models, "qwen2.5-0.5b")
	require.NotContains(t, resolved.Models, "whisper-small")
}
