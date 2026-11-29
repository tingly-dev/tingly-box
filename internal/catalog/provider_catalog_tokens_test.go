package catalog

import (
	"context"
	"testing"

	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// TestGetMaxTokensForModelByProvider_UnknownIsZero pins the #2842 contract:
// a model (or provider) the catalog does not know yields 0 — "unknown" — not
// a default that callers would turn into a hard cap. A known MaxOutput is
// returned unchanged.
func TestGetMaxTokensForModelByProvider_UnknownIsZero(t *testing.T) {
	tm := NewProviderCatalogManager(EmbeddedOnly())
	if err := tm.Initialize(context.Background()); err != nil {
		t.Fatalf("Initialize: %v", err)
	}

	// openai-com declares gpt-6.2-sol with max_output 128000.
	known := &typ.Provider{Name: "openai", APIStyle: protocol.APIStyleOpenAI, APIBase: "https://api.openai.com/v1"}
	if got := tm.GetMaxTokensForModelByProvider(known, "gpt-6.2-sol"); got != 128000 {
		t.Errorf("known model max tokens = %d, want 128000", got)
	}

	tests := []struct {
		name     string
		provider *typ.Provider
		model    string
	}{
		{
			name:     "custom provider with no template",
			provider: &typ.Provider{Name: "custom", APIStyle: protocol.APIStyleOpenAI, APIBase: "https://llm.internal.example/v1"},
			model:    "gpt-6.2-sol",
		},
		{
			name:     "known provider, model absent from template",
			provider: known,
			model:    "a-model-released-after-this-catalog",
		},
		{
			name:     "nil provider",
			provider: nil,
			model:    "gpt-6.2-sol",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tm.GetMaxTokensForModelByProvider(tt.provider, tt.model); got != 0 {
				t.Errorf("unknown model max tokens = %d, want 0 (unknown)", got)
			}
		})
	}

	// A nil manager is "no catalog" and must not invent a limit either.
	var nilManager *ProviderCatalogManager
	if got := nilManager.GetMaxTokensForModelByProvider(known, "gpt-6.2-sol"); got != 0 {
		t.Errorf("nil manager max tokens = %d, want 0", got)
	}
}

// TestGetMaxTokensForModel_UnknownIsZero covers the template-id variant for
// the same contract.
func TestGetMaxTokensForModel_UnknownIsZero(t *testing.T) {
	tm := NewProviderCatalogManager(EmbeddedOnly())
	if err := tm.Initialize(context.Background()); err != nil {
		t.Fatalf("Initialize: %v", err)
	}

	if got := tm.GetMaxTokensForModel("anthropic-com", "claude-fable-5-2"); got != 128000 {
		t.Errorf("known model max tokens = %d, want 128000", got)
	}
	if got := tm.GetMaxTokensForModel("anthropic-com", "unknown-model"); got != 0 {
		t.Errorf("unknown model max tokens = %d, want 0", got)
	}
	if got := tm.GetMaxTokensForModel("no-such-template", "claude-fable-5-2"); got != 0 {
		t.Errorf("unknown template max tokens = %d, want 0", got)
	}
}
