// Package advisortest provides shared helpers for wiring the built-in Advisor
// in tests. The Advisor has no source configuration any more: a test registers
// the tool with code defaults and selects it through the rule flag.
package advisortest

import (
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// Provider returns a ProviderResolver that always resolves to a synthetic
// provider backed by the given URL, key, and API style.
func Provider(url, key string, style protocol.APIStyle) func(string) (*typ.Provider, error) {
	return func(string) (*typ.Provider, error) {
		return ProviderEntry(url, key, style), nil
	}
}

// ProviderEntry returns the concrete provider the resolver points at. Add it to
// a test config so ProviderResolver can find it by UUID.
func ProviderEntry(url, key string, style protocol.APIStyle) *typ.Provider {
	return &typ.Provider{
		UUID:     "test",
		Name:     "test-advisor",
		APIBase:  url,
		Token:    key,
		APIStyle: style,
		Enabled:  true,
	}
}

// Config builds an AdvisorConfig wired to a synthetic provider.
func Config(url, key, model string, style protocol.APIStyle, maxUses int) *typ.AdvisorConfig {
	return &typ.AdvisorConfig{
		ProviderUUID:      "test",
		ProviderResolver:  Provider(url, key, style),
		Model:             model,
		MaxUsesPerRequest: maxUses,
	}
}

// SelectFlags is the rule flags that select the synthetic advisor for provider
// "test" and the given model.
func SelectFlags(model string) typ.RuleFlags {
	return typ.RuleFlags{AdvisorService: &typ.AdvisorService{Provider: "test", Model: model}}
}
