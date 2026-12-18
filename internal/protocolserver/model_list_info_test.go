package protocolserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/catalog"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/transform"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// Model details on /v1/models come from the catalog entry of the upstream
// model a rule routes to — even when the provider has a custom display name
// and the rule exposes an alias instead of the upstream model id.
func TestRuleModelInfo_MatchesByProviderAndUpstreamModel(t *testing.T) {
	cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
	require.NoError(t, err)
	tm := catalog.NewProviderCatalogManager(catalog.EmbeddedOnly())
	require.NoError(t, tm.Initialize(context.Background()))
	cfg.SetTemplateManager(tm)

	p := &typ.Provider{
		Name:     "my deepseek", // not a template id
		APIBase:  "https://api.deepseek.com/v1",
		APIStyle: protocol.APIStyleOpenAI,
		AuthType: typ.AuthTypeAPIKey,
		Token:    "sk-test",
		Enabled:  true,
	}
	require.NoError(t, cfg.AddProvider(p))

	rule := typ.Rule{
		RequestModel: "fast-thinker", // alias, not the upstream id
		Active:       true,
		Services: []*loadbalance.Service{
			{Provider: p.UUID, Model: "deepseek-v4-pro", Active: true},
		},
	}
	info, meta := ruleModelInfo(cfg, rule)
	require.NotNil(t, meta)
	assert.Equal(t, 1000000, info.Context)
	assert.Equal(t, 384000, info.MaxOutput)

	// A rule that keeps the upstream name still resolves via the request model.
	// deepseek-chat/deepseek-reasoner were retired upstream and dropped from
	// the catalog by #2760, so use a current model here.
	rule.RequestModel = "deepseek-flash"
	rule.Services[0].Model = ""
	info, meta = ruleModelInfo(cfg, rule)
	require.NotNil(t, meta)
	assert.Equal(t, 384000, info.MaxOutput)
}

func TestModelListMeta(t *testing.T) {
	cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
	require.NoError(t, err)
	tm := catalog.NewProviderCatalogManager(catalog.EmbeddedOnly())
	require.NoError(t, tm.Initialize(context.Background()))
	cfg.SetTemplateManager(tm)
	p := &typ.Provider{
		Name: "private-provider", APIBase: "https://api.openai.com/v1", APIStyle: ai.APIStyleOpenAI,
		AuthType: typ.AuthTypeAPIKey, Token: "sk-test", Enabled: true, OpenAIEndpointMode: ai.EndpointModeBoth,
	}
	require.NoError(t, cfg.AddProvider(p))
	require.NoError(t, cfg.SetRequestConfigs([]typ.Rule{
		{RequestModel: "alias", Active: true, Services: []*loadbalance.Service{
			{Provider: p.UUID, Model: "inactive", Active: false},
			{Provider: p.UUID, Model: "gpt-6.2-astra", Active: true},
		}},
		{RequestModel: "gpt-6.2-sol", Active: true, Services: []*loadbalance.Service{
			{Provider: p.UUID, Model: "uncatalogued", Active: true},
		}},
		{RequestModel: "forced", Active: true, Flags: typ.RuleFlags{OpenAIEndpointOverride: "chat", MaxOutputTokens: 8192, ThinkingLevels: "high,low"},
			Services: []*loadbalance.Service{{Provider: p.UUID, Model: "gpt-6.2-astra", Active: true}}},
	}))
	ph := &ProtocolHandler{deps: ProtocolHandlerDeps{Config: cfg}}
	for name, handler := range map[string]gin.HandlerFunc{"openai": ph.HandleOpenAIListModels, "anthropic": ph.HandleAnthropicListModels} {
		t.Run(name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
			handler(c)
			require.Equal(t, http.StatusOK, w.Code)
			assert.NotContains(t, w.Body.String(), p.Name)
			var body struct {
				Data []map[string]any `json:"data"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			require.Len(t, body.Data, 3)
			forced := body.Data[2]
			require.Equal(t, "forced", forced["id"])
			assert.Equal(t, map[string]any{
				"supported_endpoints": []any{"responses"},
				"prefer_endpoint":     "chat/completions",
				"context_window":      float64(1050000),
				"max_output_tokens":   float64(8192),
				"thinking_levels":     []any{"low", "high"},
			}, forced["meta"])
			if name == "openai" {
				assert.Equal(t, float64(8192), forced["max_output"])
			} else {
				assert.Equal(t, float64(8192), forced["max_tokens"])
			}
			first := body.Data[0]
			require.Equal(t, "alias", first["id"])
			assert.Equal(t, map[string]any{
				"supported_endpoints": []any{"responses"},
				"prefer_endpoint":     "responses",
				"context_window":      float64(1050000), "max_output_tokens": float64(128000),
			}, first["meta"])
			if name == "openai" {
				assert.Equal(t, "tingly-box", first["owned_by"])
				assert.Equal(t, float64(128000), first["max_output"])
			} else {
				assert.Equal(t, float64(128000), first["max_tokens"])
				assert.Equal(t, float64(1050000), first["max_input_tokens"])
			}
			assert.Equal(t, map[string]any{"supported_endpoints": []any{"chat/completions", "responses"}, "prefer_endpoint": "responses"}, body.Data[1]["meta"])
		})
	}
}

func TestUpstreamEndpoints(t *testing.T) {
	for _, tt := range []struct {
		provider typ.Provider
		want     []string
	}{
		{typ.Provider{APIStyle: ai.APIStyleOpenAI}, []string{"chat/completions"}},
		{typ.Provider{APIStyle: ai.APIStyleAnthropic}, []string{"messages"}},
		{typ.Provider{APIStyle: ai.APIStyleGoogle}, []string{"generateContent", "streamGenerateContent"}},
		{typ.Provider{APIStyle: ai.APIStyleOpenAI, AuthType: typ.AuthTypeAPIKey, APIBaseAnthropic: "https://example.org", OpenAIEndpointMode: ai.EndpointModeResponses}, []string{"responses", "messages"}},
		{typ.Provider{}, nil},
	} {
		assert.Equal(t, tt.want, upstreamEndpoints(&tt.provider, ai.EndpointModeUnknown))
	}
}

func TestPreferredEndpoint(t *testing.T) {
	dual := []string{"chat/completions", "responses", "messages"}
	chat := typ.RuleFlags{OpenAIEndpointOverride: "chat"}
	assert.Equal(t, "chat/completions", preferredEndpoint(dual, ai.APIStyleOpenAI, chat))
	assert.Equal(t, "chat/completions", preferredEndpoint([]string{"responses"}, ai.APIStyleOpenAI, chat))
	assert.Equal(t, "responses", preferredEndpoint([]string{"chat/completions"}, ai.APIStyleOpenAI, typ.RuleFlags{OpenAIEndpointOverride: "responses"}))
	assert.Equal(t, "messages", preferredEndpoint([]string{"messages"}, ai.APIStyleAnthropic, chat))
	assert.Equal(t, "generateContent", preferredEndpoint([]string{"generateContent"}, ai.APIStyleGoogle, chat))
	assert.Equal(t, "messages", preferredEndpoint(dual, ai.APIStyleAnthropic, typ.RuleFlags{}))
	chat.AnthropicEndpointOverride = "anthropic"
	assert.Equal(t, "messages", preferredEndpoint(dual, ai.APIStyleOpenAI, chat))
	assert.Equal(t, "generateContent", preferredEndpoint([]string{"generateContent", "streamGenerateContent"}, ai.APIStyleGoogle, typ.RuleFlags{}))
	assert.Empty(t, preferredEndpoint(nil, ai.APIStyleOpenAI, chat))
}

// Each attempt clamps into the level set of the model it actually sends to:
// the rule flag first, else that model's catalog entry; nothing when unknown.
func TestPreVendorTransforms_ThinkingLevels(t *testing.T) {
	tm := catalog.NewProviderCatalogManager(catalog.EmbeddedOnly())
	require.NoError(t, tm.Initialize(context.Background()))
	ph := &ProtocolHandler{deps: ProtocolHandlerDeps{TemplateManager: tm}}
	p := &typ.Provider{APIStyle: ai.APIStyleAnthropic, APIBase: "https://claude.example/v1"}

	last := func(flags typ.RuleFlags, model string) *transform.ThinkingLevelsTransform {
		list := ph.preVendorTransforms(flags, p, model)
		if len(list) == 0 {
			return nil
		}
		tl, _ := list[len(list)-1].(*transform.ThinkingLevelsTransform)
		return tl
	}
	tl := last(typ.RuleFlags{ThinkingLevels: "max,low", ThinkingEffort: "high"}, "mystery")
	require.NotNil(t, tl, "rule flag adds the clamp, after the rule thinking step")
	assert.Equal(t, []string{"low", "max"}, tl.Levels)

	tl = last(typ.RuleFlags{}, "claude-opus-5-5")
	require.NotNil(t, tl, "catalog fallback")
	assert.Equal(t, []string{"low", "medium", "high", "xhigh", "max"}, tl.Levels)

	assert.Nil(t, last(typ.RuleFlags{}, "mystery"), "unknown model: no clamp")
}
