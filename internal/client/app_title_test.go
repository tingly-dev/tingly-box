package client

import (
	"context"
	"testing"
)

func TestAppTitleSentToTrustedRouterOnly(t *testing.T) {
	for baseURL, want := range map[string]string{
		"https://api.trustedrouter.com":            appTitle,
		"https://api.trustedrouter.com/v1":         appTitle,
		"https://api.example.com/v1":               "",
		"https://api.trustedrouter.com.example/v1": "",
	} {
		provider := apiKeyProvider()

		openaiCapture := &captureTransport{}
		openaiClient, err := newOpenAIClientWithTransport(provider, baseURL, openaiCapture)
		if err != nil {
			t.Fatalf("openai client: %v", err)
		}
		_ = openaiClient.Client().Get(context.Background(), "models", nil, nil)

		anthropicCapture := &captureTransport{}
		anthropicClient, err := newAnthropicClientWithTransport(provider, baseURL, anthropicCapture, WireV1)
		if err != nil {
			t.Fatalf("anthropic client: %v", err)
		}
		_ = anthropicClient.Client().Get(context.Background(), "v1/models", nil, nil)

		for name, capture := range map[string]*captureTransport{"openai": openaiCapture, "anthropic": anthropicCapture} {
			if capture.lastReq == nil {
				t.Fatalf("%s %s: no request sent", name, baseURL)
			}
			if got := capture.lastReq.Header.Get("X-Title"); got != want {
				t.Errorf("%s %s: X-Title = %q, want %q", name, baseURL, got, want)
			}
		}
	}
}
