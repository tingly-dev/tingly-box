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

func fireworksServer(t *testing.T, routes map[string]struct {
	status int
	body   string
}) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fw-key" {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		route, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(route.status)
		_, _ = w.Write([]byte(route.body))
	}))
}

type fwRoute = struct {
	status int
	body   string
}

func fwProvider() *ai.Provider {
	return &ai.Provider{UUID: "u", Name: "Fireworks", Token: "fw-key"}
}

func TestFireworksFetcher_Success(t *testing.T) {
	srv := fireworksServer(t, map[string]fwRoute{
		"/v1/accounts":                               {200, `{"accounts":[{"name":"accounts/acme","suspendState":"UNSUSPENDED","ratelimitTier":2}]}`},
		"/v1/accounts/acme/billing/summary":          {200, `{"lineItems":[{"totalCost":{"currencyCode":"USD","units":"3","nanos":500000000}},{"totalCost":{"currencyCode":"USD","units":"1","nanos":500000000}}]}`},
		"/v1/accounts/acme/quotas/monthly-spend-usd": {200, `{"value":"50","maxValue":"500","usage":5}`},
	})
	defer srv.Close()

	usage, err := (&FireworksFetcher{baseURL: srv.URL}).Fetch(context.Background(), fwProvider())
	if err != nil {
		t.Fatal(err)
	}
	checkInvariants(t, usage)
	if usage.ProviderType != quota.ProviderTypeFireworks || usage.Account.ID != "acme" || usage.Account.Tier != "2" {
		t.Errorf("unexpected identity: %+v %+v", usage.ProviderType, usage.Account)
	}
	if usage.Cost == nil || usage.Cost.Used != 5 || usage.Cost.Limit != 50 {
		t.Errorf("cost = %+v", usage.Cost)
	}
	if len(usage.Windows) != 1 || usage.Windows[0].UsedPercent != 10 || usage.Windows[0].Limit != 50 {
		t.Errorf("windows = %+v", usage.Windows)
	}
}

func TestFireworksFetcher_NoLimitQuota(t *testing.T) {
	srv := fireworksServer(t, map[string]fwRoute{
		"/v1/accounts":                      {200, `{"accounts":[{"name":"accounts/acme"}]}`},
		"/v1/accounts/acme/billing/summary": {200, `{"lineItems":[]}`},
	})
	defer srv.Close()

	usage, err := (&FireworksFetcher{baseURL: srv.URL}).Fetch(context.Background(), fwProvider())
	if err != nil {
		t.Fatal(err)
	}
	checkInvariants(t, usage)
	if len(usage.Windows) != 1 || !usage.Windows[0].Unlimited {
		t.Errorf("windows = %+v", usage.Windows)
	}
}

func TestFireworksFetcher_CreditDepleted(t *testing.T) {
	srv := fireworksServer(t, map[string]fwRoute{
		"/v1/accounts":                      {200, `{"accounts":[{"name":"accounts/acme","suspendState":"CREDIT_DEPLETED"}]}`},
		"/v1/accounts/acme/billing/summary": {200, `{"lineItems":[]}`},
	})
	defer srv.Close()

	usage, err := (&FireworksFetcher{baseURL: srv.URL}).Fetch(context.Background(), fwProvider())
	if err != nil {
		t.Fatal(err)
	}
	checkInvariants(t, usage)
	var balance *quota.UsageWindow
	for _, w := range usage.Windows {
		if w.Type == quota.WindowTypeBalance {
			balance = w
		}
	}
	if balance == nil || balance.Available == nil || *balance.Available != 0 {
		t.Errorf("balance window = %+v", balance)
	}
}

func TestFireworksFetcher_NoPermission(t *testing.T) {
	for _, status := range []int{401, 403} {
		srv := fireworksServer(t, map[string]fwRoute{"/v1/accounts": {status, `{"message":"forbidden"}`}})
		usage, err := (&FireworksFetcher{baseURL: srv.URL}).Fetch(context.Background(), fwProvider())
		srv.Close()
		if err != nil {
			t.Fatalf("status %d: %v", status, err)
		}
		if usage.LastError == "" || len(usage.Windows) != 0 {
			t.Errorf("status %d: want unreadable usage, got %+v", status, usage)
		}
	}
}

func TestFireworksFetcher_BillingDenied(t *testing.T) {
	srv := fireworksServer(t, map[string]fwRoute{
		"/v1/accounts":                      {200, `{"accounts":[{"name":"accounts/acme"}]}`},
		"/v1/accounts/acme/billing/summary": {403, `{}`},
	})
	defer srv.Close()
	usage, err := (&FireworksFetcher{baseURL: srv.URL}).Fetch(context.Background(), fwProvider())
	if err != nil {
		t.Fatal(err)
	}
	if usage.LastError == "" || usage.Cost != nil {
		t.Errorf("want unreadable usage, got %+v", usage)
	}
}

func TestFireworksFetcher_ServerError(t *testing.T) {
	srv := fireworksServer(t, map[string]fwRoute{"/v1/accounts": {500, `boom`}})
	defer srv.Close()
	_, err := (&FireworksFetcher{baseURL: srv.URL}).Fetch(context.Background(), fwProvider())
	if err == nil || !strings.Contains(err.Error(), "500") {
		t.Errorf("err = %v", err)
	}
}

func TestFireworksFetcher_Malformed(t *testing.T) {
	srv := fireworksServer(t, map[string]fwRoute{"/v1/accounts": {200, `not json`}})
	defer srv.Close()
	if _, err := (&FireworksFetcher{baseURL: srv.URL}).Fetch(context.Background(), fwProvider()); err == nil {
		t.Error("want decode error")
	}
}

func TestFireworksFetcher_Timeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
	}))
	defer srv.Close()
	f := &FireworksFetcher{baseURL: srv.URL, client: &http.Client{Timeout: 50 * time.Millisecond}}
	if _, err := f.Fetch(context.Background(), fwProvider()); err == nil {
		t.Error("want timeout error")
	}
}

func TestFireworksFetcher_Validate(t *testing.T) {
	f := NewFireworksFetcher()
	if f.Validate(nil) == nil || f.Validate(&ai.Provider{}) == nil || f.Validate(fwProvider()) != nil {
		t.Error("Validate misbehaves")
	}
}

func TestFireworksFetcher_TolerantDecoding(t *testing.T) {
	srv := fireworksServer(t, map[string]fwRoute{
		// wrong types on fields we read, plus fields we do not know
		"/v1/accounts": {200, `{"accounts":[{"name":"accounts/acme","suspendState":3,"ratelimitTier":"gold","extra":{"x":1}}]}`},
		// units as a number, nanos as a string, one junk item, one without a cost
		"/v1/accounts/acme/billing/summary": {200, `{"lineItems":[{"totalCost":{"currencyCode":"USD","units":2,"nanos":"500000000"}},"junk",{"category":"x"}],"usageBuckets":"?"}`},
		// value as a number rather than an int64 string
		"/v1/accounts/acme/quotas/monthly-spend-usd": {200, `{"value":50,"usage":"n/a"}`},
	})
	defer srv.Close()

	usage, err := (&FireworksFetcher{baseURL: srv.URL}).Fetch(context.Background(), fwProvider())
	if err != nil {
		t.Fatal(err)
	}
	checkInvariants(t, usage)
	if usage.Cost == nil || usage.Cost.Used != 2.5 || usage.Cost.Limit != 50 {
		t.Errorf("cost = %+v", usage.Cost)
	}
	if usage.Account.Tier != "gold" {
		t.Errorf("tier = %q", usage.Account.Tier)
	}
}

func TestFireworksFetcher_UnusableOptionalBodies(t *testing.T) {
	srv := fireworksServer(t, map[string]fwRoute{
		"/v1/accounts":                               {200, `{"accounts":[{"name":"accounts/acme"}]}`},
		"/v1/accounts/acme/billing/summary":          {200, `[1,2]`},
		"/v1/accounts/acme/quotas/monthly-spend-usd": {200, `"nope"`},
	})
	defer srv.Close()

	usage, err := (&FireworksFetcher{baseURL: srv.URL}).Fetch(context.Background(), fwProvider())
	if err != nil {
		t.Fatalf("a wrong-typed optional body must not fail the fetch: %v", err)
	}
	if usage.LastError == "" || usage.Cost != nil {
		t.Errorf("want unreadable usage, got %+v", usage)
	}
}

func TestFireworksFetcher_AccountsWrongType(t *testing.T) {
	srv := fireworksServer(t, map[string]fwRoute{"/v1/accounts": {200, `[1,2]`}})
	defer srv.Close()
	if _, err := (&FireworksFetcher{baseURL: srv.URL}).Fetch(context.Background(), fwProvider()); err == nil {
		t.Error("want an error for a body that is not an object")
	}
}
