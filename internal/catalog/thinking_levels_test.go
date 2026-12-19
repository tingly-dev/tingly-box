package catalog

import (
	"context"
	"slices"
	"testing"

	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// The effective thinking level set: the rule flag replaces the catalog; the
// template's per-model thinking_levels comes before the Claude capability
// catalog; unknown models give no set.
func TestEffectiveThinkingLevels(t *testing.T) {
	tm := NewProviderCatalogManager(EmbeddedOnly())
	if err := tm.Initialize(context.Background()); err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	// Give one templated model its own level list (on a copy of the template).
	orig, err := tm.GetTemplate("openai-com")
	if err != nil {
		t.Fatalf("GetTemplate: %v", err)
	}
	cp := *orig
	cp.Models = append(slices.Clone(orig.Models),
		ModelInfo{ID: "levels-model", ThinkingLevels: []string{"high", "low", "Bad Value", "low"}},
		ModelInfo{ID: "claude-opus-4-7-proxy", ThinkingLevels: []string{"off", "medium"}},
	)
	tm.mu.Lock()
	tm.templates["openai-com"] = &cp
	tm.mu.Unlock()

	openai := &typ.Provider{APIStyle: protocol.APIStyleOpenAI, APIBase: "https://api.openai.com/v1"}
	custom := &typ.Provider{APIStyle: protocol.APIStyleOpenAI, APIBase: "https://llm.internal.example/v1"}

	cases := []struct {
		name     string
		flag     string
		provider *typ.Provider
		model    string
		want     []string
	}{
		{"template levels, normalized", "", openai, "levels-model", []string{"low", "high"}},
		{"rule flag replaces the catalog", "max,off", openai, "levels-model", []string{"off", "max"}},
		{"template entry wins over the Claude catalog", "", openai, "claude-opus-4-7-proxy", []string{"off", "medium"}},
		{"Claude catalog, mandatory thinking has no off", "", custom, "claude-opus-5-5", []string{"low", "medium", "high", "xhigh", "max"}},
		{"Claude catalog, optional thinking adds off", "", custom, "claude-opus-4-7", []string{"off", "low", "medium", "high", "xhigh", "max"}},
		{"Claude without effort support says nothing", "", custom, "claude-3-5-haiku", nil},
		{"unknown model", "", custom, "some-model", nil},
		{"rule flag on an unknown model", "low,high", custom, "some-model", []string{"low", "high"}},
		{"invalid-only flag falls back", "two words", custom, "some-model", nil},
		{"vendor and custom levels in the flag", "turbo,ultra,none", custom, "some-model", []string{"none", "ultra", "turbo"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := tm.EffectiveThinkingLevels(c.flag, c.provider, c.model); !slices.Equal(got, c.want) {
				t.Errorf("EffectiveThinkingLevels(%q, %s) = %v, want %v", c.flag, c.model, got, c.want)
			}
		})
	}

	var nilTM *ProviderCatalogManager
	if got := nilTM.EffectiveThinkingLevels("high", custom, "x"); !slices.Equal(got, []string{"high"}) {
		t.Errorf("nil manager with flag = %v", got)
	}
	if got := nilTM.EffectiveThinkingLevels("", custom, "x"); got != nil {
		t.Errorf("nil manager without flag = %v", got)
	}
}
