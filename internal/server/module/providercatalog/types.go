package providercatalog

import "github.com/tingly-dev/tingly-box/internal/catalog"

// ProviderCatalogResponse represents the response for provider template endpoints
type ProviderCatalogResponse struct {
	Success bool                                `json:"success"`
	Data    map[string]*catalog.ProviderCatalog `json:"data,omitempty"`
	Message string                              `json:"message,omitempty"`
	Version string                              `json:"version,omitempty"`
}

// SingleProviderCatalogResponse represents the response for a single template
type SingleProviderCatalogResponse struct {
	Success bool                     `json:"success"`
	Data    *catalog.ProviderCatalog `json:"data,omitempty"`
	Message string                   `json:"message,omitempty"`
}

// ProviderCatalogIcon is the "icons" view of one catalog entry: only what a
// caller needs to draw the provider's logo. The full entry is several times
// larger because it carries the provider's model list, which icon-only readers
// (dashboard tables, quota history, agent/team pages) never look at.
type ProviderCatalogIcon struct {
	ID               string `json:"id"`
	Icon             string `json:"icon,omitempty"`
	AuthType         string `json:"auth_type,omitempty"`
	CanonicalDomain  string `json:"canonical_domain,omitempty"`
	BaseURLOpenAI    string `json:"base_url_openai,omitempty"`
	BaseURLAnthropic string `json:"base_url_anthropic,omitempty"`
}

// ProviderCatalogIconsResponse is the ?view=icons shape of
// ProviderCatalogResponse: the same envelope, keyed by provider id, with each
// entry reduced to ProviderCatalogIcon.
type ProviderCatalogIconsResponse struct {
	Success bool                            `json:"success"`
	Data    map[string]*ProviderCatalogIcon `json:"data,omitempty"`
	Message string                          `json:"message,omitempty"`
	Version string                          `json:"version,omitempty"`
}
