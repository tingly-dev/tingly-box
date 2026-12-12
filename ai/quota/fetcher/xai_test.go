package fetcher

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/ai/quota"
)

func xaiTestProvider() *ai.Provider {
	return &ai.Provider{UUID: "xai-test", Name: "Grok", AuthType: ai.AuthTypeOAuth,
		OAuthDetail: &ai.OAuthDetail{Issuer: ai.IssuerXAI, AccessToken: "test-token"}}
}

func TestXAIFetcher(t *testing.T) {
	for _, tc := range []struct {
		name, body       string
		percent          float64
		minutes, windows int
	}{
		{"weekly", `{"subscriptionTier":"SuperGrok","config":{"creditUsagePercent":42.5,"currentPeriod":{"type":"USAGE_PERIOD_TYPE_WEEKLY","start":"2026-12-01T00:00:00Z","end":"2026-12-08T00:00:00Z"}}}`, 42.5, 10080, 1},
		{"zero usage", `{"config":{"creditUsagePercent":0}}`, 0, 0, 1},
		{"missing usage", `{"config":{"currentPeriod":{"type":"USAGE_PERIOD_TYPE_WEEKLY"}}}`, 0, 0, 0},
		{"no config", `{}`, 0, 0, 0},
		{"legacy cents", `{"config":{"monthlyLimit":{"val":"2000"},"used":{"val":500},"billingPeriodStart":"2026-11-01T00:00:00Z","billingPeriodEnd":"2026-12-01T00:00:00Z"}}`, 25, 43200, 1},
		{"legacy zero", `{"config":{"monthlyLimit":{"val":2000},"used":{}}}`, 0, 0, 1},
		{"no legacy limit", `{"config":{"monthlyLimit":{},"used":{"val":500}}}`, 0, 0, 0},
		{"prefer percent", `{"config":{"creditUsagePercent":75,"monthlyLimit":{"val":2000},"used":{"val":500}}}`, 75, 0, 1},
		{"over limit", `{"config":{"creditUsagePercent":120}}`, 100, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/settings" {
					http.NotFound(w, r)
					return
				}
				if r.Method != "GET" || r.URL.RequestURI() != "/billing?format=credits" {
					t.Errorf("unexpected billing request: %s %s", r.Method, r.URL)
				}
				for key, want := range map[string]string{
					"Authorization": "Bearer test-token", "X-XAI-Token-Auth": "xai-grok-cli",
					"x-grok-client-version": "1.0.106", "x-grok-client-identifier": "grok-shell",
					"User-Agent": "grok-shell/1.0.106",
				} {
					if got := r.Header.Get(key); got != want {
						t.Errorf("%s = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(tc.body))
			}))
			defer s.Close()
			usage, err := (&XAIFetcher{baseURL: s.URL}).Fetch(context.Background(), xaiTestProvider())
			if err != nil {
				t.Fatal(err)
			}
			checkInvariants(t, usage)
			if len(usage.Windows) != tc.windows {
				t.Fatalf("windows = %d, want %d", len(usage.Windows), tc.windows)
			}
			if usage.ProviderType != quota.ProviderTypeXAI || string(usage.RawResponse) != tc.body {
				t.Fatal("missing provider type or raw billing response")
			}
			if tc.windows > 0 {
				w := usage.Windows[0]
				if w.Percent() != tc.percent || w.WindowMinutes != tc.minutes || w.Kind != quota.WindowKindLimit {
					t.Errorf("unexpected window: %+v", w)
				}
				if tc.minutes > 0 && w.ResetsAt == nil {
					t.Error("missing reset time")
				}
			} else if _, ok := usage.Pct(); ok {
				t.Error("absent usage became countable")
			}
			if tc.name == "weekly" && (usage.Account == nil || usage.Account.Tier != "SuperGrok") {
				t.Error("missing subscription tier")
			}
		})
	}
}

func TestXAIFetcherErrors(t *testing.T) {
	for _, tc := range []struct {
		status     int
		body, want string
	}{
		{401, `{"error":"expired token"}`, "401"},
		{426, `{"error":"Upgrade Required"}`, "Upgrade Required"},
		{200, `not json`, "decode response"},
	} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}))
		_, err := (&XAIFetcher{baseURL: s.URL}).Fetch(context.Background(), xaiTestProvider())
		s.Close()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("error = %v, want %q", err, tc.want)
		}
	}
}

func TestXAIFetcherValidate(t *testing.T) {
	f := NewXAIFetcher()
	if err := f.Validate(xaiTestProvider()); err != nil {
		t.Fatal(err)
	}
	expired := xaiTestProvider()
	expired.OAuthDetail.ExpiresAt = time.Now().Add(-time.Hour).Format(time.RFC3339)
	wrongIssuer := xaiTestProvider()
	wrongIssuer.OAuthDetail.Issuer = ai.IssuerCodex
	missingToken := xaiTestProvider()
	missingToken.OAuthDetail.AccessToken = ""
	for _, p := range []*ai.Provider{nil, {AuthType: ai.AuthTypeAPIKey, Token: "key"}, expired, wrongIssuer, missingToken} {
		if err := f.Validate(p); err == nil {
			t.Errorf("accepted invalid provider: %+v", p)
		}
	}
}
