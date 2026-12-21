package config

import (
	"testing"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestNormalizeXAIEndpointModes(t *testing.T) {
	cfg, err := NewConfig(WithConfigDir(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		auth       ai.AuthType
		issuer     ai.Issuer
		mode, want ai.OpenAIEndpointMode
	}{
		{"unset", ai.AuthTypeOAuth, ai.IssuerXAI, "", ai.EndpointModeBoth},
		{"old-chat", ai.AuthTypeOAuth, ai.IssuerXAI, ai.EndpointModeChat, ai.EndpointModeBoth},
		{"responses", ai.AuthTypeOAuth, ai.IssuerXAI, ai.EndpointModeResponses, ai.EndpointModeBoth},
		{"current", ai.AuthTypeOAuth, ai.IssuerXAI, ai.EndpointModeBoth, ai.EndpointModeBoth},
		{"other-oauth", ai.AuthTypeOAuth, ai.IssuerKimiCode, ai.EndpointModeChat, ai.EndpointModeChat},
		{"api-key", ai.AuthTypeAPIKey, "", ai.EndpointModeChat, ai.EndpointModeChat},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &typ.Provider{UUID: tc.name, Name: "Grok " + tc.name, APIBase: "https://cli-chat-proxy.grok.com/v1", AuthType: tc.auth,
				OpenAIEndpointMode: tc.mode, Token: "key"}
			if tc.auth == ai.AuthTypeOAuth {
				p.OAuthDetail = &ai.OAuthDetail{Issuer: tc.issuer, AccessToken: "keep-token", UserID: "keep-user"}
			}
			if err := cfg.AddProvider(p); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if normalizeOAuthEndpointModes(cfg) {
					t.Error("DB repair must not mark config JSON dirty")
				}
			}
			got, err := cfg.GetProviderByUUID(p.UUID)
			if err != nil {
				t.Fatal(err)
			}
			if got.OpenAIEndpointMode != tc.want || got.Name != p.Name || got.APIBase != p.APIBase || got.GetAccessToken() != p.GetAccessToken() {
				t.Errorf("unexpected provider after migration: %+v", got)
			}
		})
	}
}
