package fetcher

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/ai/quota"
)

func TestXAIBillingCreditsAndSettings(t *testing.T) {
	const billing = `{"config":{"creditUsagePercent":42.5,"currentPeriod":{"type":"USAGE_PERIOD_TYPE_WEEKLY","start":"2026-12-01T00:00:00Z","end":"2026-12-08T00:00:00Z"},"prepaidBalance":{"val":"1250"},"onDemandCap":{"val":5000},"onDemandUsed":{"val":300},"billingPeriodEnd":"2027-01-01T00:00:00Z"}}`
	var billingHits, settingsHits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer test-token" || r.Header.Get("x-grok-client-version") != "1.0.106" || r.Header.Get("User-Agent") != "grok-shell/1.0.106" {
			t.Errorf("wrong billing identity: %s %+v", r.Method, r.Header)
		}
		switch r.URL.RequestURI() {
		case "/billing?format=credits":
			billingHits.Add(1)
			fmt.Fprint(w, billing)
		case "/settings":
			settingsHits.Add(1)
			fmt.Fprint(w, `{"subscription_tier_display":"SuperGrok Heavy","subscription_tier":"heavy"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer s.Close()
	u, err := (&XAIFetcher{baseURL: s.URL}).Fetch(context.Background(), xaiTestProvider())
	if err != nil {
		t.Fatal(err)
	}
	checkInvariants(t, u)
	if u.Account == nil || u.Account.Tier != "SuperGrok Heavy" {
		t.Errorf("wrong plan: %+v", u.Account)
	}
	if p, ok := u.Pct(); !ok || p != 42.5 {
		t.Errorf("subscription percentage=%v known=%v", p, ok)
	}
	var wallet *quota.UsageWindow
	for _, w := range u.Windows {
		if w.Key == "prepaid" {
			wallet = w
		}
	}
	if wallet == nil || wallet.Available == nil || *wallet.Available != 12.5 || wallet.Kind != quota.WindowKindResource || wallet.CurrencyCode != "USD" || wallet.Countable() || wallet.ResetsAt != nil {
		t.Errorf("invalid prepaid wallet: %+v", wallet)
	}
	if u.Cost == nil || u.Cost.Used != 3 || u.Cost.Limit != 50 || u.Cost.CurrencyCode != "USD" || u.Cost.ResetsAt == nil || u.Cost.ResetsAt.Format("2006-01-02") != "2027-01-01" {
		t.Errorf("invalid on-demand spend: %+v", u.Cost)
	}
	if string(u.RawResponse) != billing {
		t.Error("billing raw response was replaced by settings")
	}
	if billingHits.Load() != 1 || settingsHits.Load() != 1 {
		t.Errorf("unexpected calls: billing=%d settings=%d", billingHits.Load(), settingsHits.Load())
	}
}

func TestXAIBillingBalanceWithoutAllowance(t *testing.T) {
	for _, tc := range []struct {
		name, amount string
		known        bool
		balance      float64
	}{
		{"positive", `{"val":1250}`, true, 12.5},
		{"zero", `{}`, true, 0},
		{"quoted", `{"val":"500"}`, true, 5},
		{"missing", `null`, false, 0},
		{"negative", `{"val":-1}`, false, 0},
		{"overflow", `{"val":"9223372036854775808"}`, false, 0},
		{"fractional", `{"val":1.5}`, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/settings" {
					http.NotFound(w, r)
					return
				}
				fmt.Fprintf(w, `{"config":{"prepaidBalance":%s}}`, tc.amount)
			}))
			defer s.Close()
			u, err := (&XAIFetcher{baseURL: s.URL}).Fetch(context.Background(), xaiTestProvider())
			if err != nil {
				t.Fatal(err)
			}
			checkInvariants(t, u)
			if _, ok := u.Pct(); ok {
				t.Error("wallet without an allowance fabricated a usage percentage")
			}
			if tc.known {
				if len(u.Windows) != 1 || u.Windows[0].Available == nil || *u.Windows[0].Available != tc.balance {
					t.Errorf("balance lost: %+v", u.Windows)
				}
			} else if len(u.Windows) != 0 {
				t.Errorf("invalid balance became available money: %+v", u.Windows)
			}
		})
	}
}

func TestXAISettingsOptional(t *testing.T) {
	for _, tc := range []struct {
		name, settings, tier string
		status               int
		cancel               bool
	}{
		{"tier-id", `{"subscription_tier":"SuperGrok"}`, "SuperGrok", 200, false},
		{"unauthorized", `{"error":"not allowed"}`, "", 403, false},
		{"unavailable", `{}`, "", 503, false},
		{"malformed", `not JSON`, "", 200, false},
		{"missing", `{}`, "", 200, false},
		{"canceled", `{}`, "", 200, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/settings" {
					if tc.cancel {
						cancel()
						<-r.Context().Done()
						return
					}
					w.WriteHeader(tc.status)
					fmt.Fprint(w, tc.settings)
					return
				}
				fmt.Fprint(w, `{"config":{"creditUsagePercent":20}}`)
			}))
			defer s.Close()
			u, err := (&XAIFetcher{baseURL: s.URL}).Fetch(ctx, xaiTestProvider())
			if err != nil {
				t.Fatal(err)
			}
			if p, ok := u.Pct(); !ok || p != 20 || u.LastError != "" {
				t.Errorf("settings failure discarded billing: %+v", u)
			}
			if tc.tier != "" {
				if u.Account == nil || u.Account.Tier != tc.tier {
					t.Errorf("tier=%+v", u.Account)
				}
			} else if u.Account != nil {
				t.Errorf("fabricated tier: %+v", u.Account)
			}
		})
	}
}

func TestXAIBillingTierFallback(t *testing.T) {
	for _, tc := range []struct {
		name, fields, settings, tier string
	}{
		{"official", `"subscription_tier":"SuperGrok Heavy"`, `{}`, "SuperGrok Heavy"},
		{"legacy", `"subscriptionTier":"SuperGrok"`, `{}`, "SuperGrok"},
		{"prefer official", `"subscription_tier":"SuperGrok Heavy","subscriptionTier":"SuperGrok"`, `{}`, "SuperGrok Heavy"},
		{"prefer settings", `"subscription_tier":"SuperGrok"`, `{"subscription_tier_display":"SuperGrok Heavy"}`, "SuperGrok Heavy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/settings" {
					fmt.Fprint(w, tc.settings)
					return
				}
				fmt.Fprintf(w, `{%s,"config":{"creditUsagePercent":20,"prepaidBalance":{"val":1250}}}`, tc.fields)
			}))
			defer s.Close()
			u, err := (&XAIFetcher{baseURL: s.URL}).Fetch(context.Background(), xaiTestProvider())
			if err != nil {
				t.Fatal(err)
			}
			if u.Account == nil || u.Account.Tier != tc.tier {
				t.Errorf("tier=%+v, want %q", u.Account, tc.tier)
			}
			if p, ok := u.Pct(); !ok || p != 20 {
				t.Errorf("tier fallback discarded allowance: %+v", u)
			}
		})
	}
}

func TestXAIOnDemandUnknownAndZero(t *testing.T) {
	for _, tc := range []struct {
		name, config string
		known        bool
		spent        float64
	}{
		{"used-only", `{"onDemandUsed":{"val":300}}`, true, 3},
		{"zero", `{"onDemandUsed":{},"onDemandCap":{"val":5000}}`, true, 0},
		{"cap-only", `{"onDemandCap":{"val":5000}}`, false, 0},
		{"negative", `{"onDemandUsed":{"val":-1}}`, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/settings" {
					http.NotFound(w, r)
					return
				}
				fmt.Fprintf(w, `{"config":%s}`, tc.config)
			}))
			defer s.Close()
			u, err := (&XAIFetcher{baseURL: s.URL}).Fetch(context.Background(), xaiTestProvider())
			if err != nil {
				t.Fatal(err)
			}
			if tc.known {
				if u.Cost == nil || u.Cost.Used != tc.spent {
					t.Errorf("spend=%+v", u.Cost)
				}
			} else if u.Cost != nil {
				t.Errorf("unknown spend became known: %+v", u.Cost)
			}
			if _, ok := u.Pct(); ok {
				t.Error("on-demand spend was treated as subscription usage")
			}
		})
	}
}

func TestXAISettingsTimeoutKeepsBilling(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/settings" {
			<-r.Context().Done()
			return
		}
		fmt.Fprint(w, `{"config":{"creditUsagePercent":20}}`)
	}))
	defer s.Close()
	type result struct {
		usage *quota.ProviderUsage
		err   error
	}
	done := make(chan result, 1)
	go func() { u, err := (&XAIFetcher{baseURL: s.URL}).Fetch(ctx, xaiTestProvider()); done <- result{u, err} }()
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatal(got.err)
		}
		if pct, ok := got.usage.Pct(); !ok || pct != 20 {
			t.Errorf("billing was discarded: %+v", got.usage)
		}
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("optional settings request exceeded its short budget")
	}
}
