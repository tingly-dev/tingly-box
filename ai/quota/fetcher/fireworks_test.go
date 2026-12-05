package fetcher

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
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
		"/v1/accounts":                      {200, `{"accounts":[{"name":"accounts/acme","suspendState":"UNSUSPENDED","ratelimitTier":2}]}`},
		"/v1/accounts/acme/billing/summary": {200, `{"lineItems":[{"category":"Text","groupingValue":"m1","totalCost":{"currencyCode":"USD","units":"3","nanos":500000000}},{"category":"Text","groupingValue":"m2","totalCost":{"currencyCode":"USD","units":"1","nanos":500000000}}]}`},
		"/v1/accounts/acme/quotas":          {200, `{"quotas":[{"name":"accounts/acme/quotas/monthly-spend-usd","value":"50","maxValue":"500","usage":5}]}`},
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
	// The headline is the quota's own usage; the summary's items are not added up.
	if len(usage.Windows) != 1 || usage.Windows[0].Used != 5 || usage.Windows[0].Limit != 50 || usage.Windows[0].UsedPercent != 10 {
		t.Errorf("windows = %+v", usage.Windows)
	}
	if usage.Cost != nil {
		t.Errorf("cost = %+v, want none", usage.Cost)
	}
	if len(usage.Breakdowns) != 2 || usage.Breakdowns[0].Label != "m1" || usage.Breakdowns[0].Windows[0].Used != 3.5 ||
		usage.Breakdowns[1].Label != "m2" || usage.Breakdowns[1].Windows[0].Used != 1.5 {
		t.Errorf("breakdowns = %+v", usage.Breakdowns)
	}
}

func TestFireworksFetcher_NoQuotaRead(t *testing.T) {
	srv := fireworksServer(t, map[string]fwRoute{
		"/v1/accounts":                      {200, `{"accounts":[{"name":"accounts/acme"}]}`},
		"/v1/accounts/acme/billing/summary": {200, `{"lineItems":[]}`},
	})
	defer srv.Close()

	usage, err := (&FireworksFetcher{baseURL: srv.URL}).Fetch(context.Background(), fwProvider())
	if err != nil {
		t.Fatal(err)
	}
	if len(usage.Windows) != 0 || usage.LastError == "" {
		t.Errorf("want unreadable usage with no window, got %+v", usage)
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
		"/v1/accounts/acme/quotas": {200, `{"quotas":[{"name":"accounts/acme/quotas/monthly-spend-usd","value":50,"usage":"n/a"},"junk"]}`},
	})
	defer srv.Close()

	usage, err := (&FireworksFetcher{baseURL: srv.URL}).Fetch(context.Background(), fwProvider())
	if err != nil {
		t.Fatal(err)
	}
	checkInvariants(t, usage)
	if len(usage.Windows) != 1 || usage.Windows[0].Limit != 50 {
		t.Errorf("windows = %+v", usage.Windows)
	}
	if len(usage.Breakdowns) != 2 || usage.Breakdowns[0].Windows[0].Used != 2.5 || usage.Breakdowns[1].Windows[0].Used != 0 {
		t.Errorf("breakdowns = %+v", usage.Breakdowns)
	}
	if usage.Account.Tier != "gold" {
		t.Errorf("tier = %q", usage.Account.Tier)
	}
}

func TestFireworksFetcher_UnusableOptionalBodies(t *testing.T) {
	srv := fireworksServer(t, map[string]fwRoute{
		"/v1/accounts":                      {200, `{"accounts":[{"name":"accounts/acme"}]}`},
		"/v1/accounts/acme/billing/summary": {200, `[1,2]`},
		"/v1/accounts/acme/quotas":          {200, `"nope"`},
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

func TestFireworksFetcher_Breakdowns(t *testing.T) {
	srv := fireworksServer(t, map[string]fwRoute{
		"/v1/accounts": {200, `{"accounts":[{"name":"accounts/acme"}]}`},
		"/v1/accounts/acme/billing/summary": {200, `{"lineItems":[
			{"category":"Text Completion","groupingKey":"model","groupingValue":"glm-5p3","totalCost":{"currencyCode":"USD","units":"1","nanos":0}},
			{"category":"Text Completion","groupingKey":"model","groupingValue":"kimi-k3","totalCost":{"currencyCode":"USD","units":"2","nanos":0}},
			{"category":"Text Completion","groupingKey":"model","groupingValue":"kimi-k3","secondaryGroupingKey":"is_batch","totalCost":{"currencyCode":"USD","units":"0","nanos":500000000}},
			{"category":"Embeddings","groupingValue":"free-model","totalCost":{"currencyCode":"USD","units":"0","nanos":0}}]}`},
		"/v1/accounts/acme/quotas": {200, `{"quotas":[
			{"name":"accounts/acme/quotas/monthly-spend-usd","value":"50","usage":3.5},
			{"name":"accounts/acme/quotas/h100-us-iowa-1","value":"8","usage":2},
			{"name":"accounts/acme/quotas/unused","value":"0","usage":0}]}`},
	})
	defer srv.Close()

	usage, err := (&FireworksFetcher{baseURL: srv.URL}).Fetch(context.Background(), fwProvider())
	if err != nil {
		t.Fatal(err)
	}
	checkInvariants(t, usage)

	var billed, quotas []*quota.UsageBreakdown
	for _, bd := range usage.Breakdowns {
		switch bd.Group {
		case "billing":
			billed = append(billed, bd)
		case "quota":
			quotas = append(quotas, bd)
		}
	}
	// Every line item stays its own entry, in the order it came: nothing is
	// merged by model, sorted or dropped for costing nothing.
	var got []string
	for _, bd := range billed {
		got = append(got, fmt.Sprintf("%s=%v", bd.Label, bd.Windows[0].Used))
	}
	if want := "glm-5p3=1,kimi-k3=2,kimi-k3=0.5,free-model=0"; strings.Join(got, ",") != want {
		t.Errorf("billing entries = %v, want %v", got, want)
	}
	if len(quotas) != 2 || quotas[0].Key != "h100-us-iowa-1" || quotas[0].Windows[0].UsedPercent != 25 || quotas[0].Windows[0].Unit != quota.UsageUnitPercent || quotas[0].Windows[0].Description != "2 of 8" ||
		quotas[1].Key != "unused" || !quotas[1].Windows[0].Unknown {
		t.Errorf("quota breakdowns = %+v", quotas)
	}
	if len(usage.Windows) != 1 || usage.Windows[0].Limit != 50 || usage.Windows[0].Used != 3.5 {
		t.Errorf("top-level windows = %+v", usage.Windows)
	}
}

// TestFireworksFetcher_CapturedSample replays a capture of a real enterprise
// account (testdata/fireworks_sample.json, also documented in
// build/Taskfile.quota.yml). The capture has the account name blanked, so the
// replay puts one back; the rest is as Fireworks sent it.
func TestFireworksFetcher_CapturedSample(t *testing.T) {
	raw, err := os.ReadFile("testdata/fireworks_sample.json")
	if err != nil {
		t.Fatal(err)
	}
	var sample struct {
		Accounts map[string]any `json:"accounts"`
		Quota    map[string]any `json:"quota"`
		Summary  map[string]any `json:"summary"`
	}
	if err := json.Unmarshal(raw, &sample); err != nil {
		t.Fatal(err)
	}
	sample.Accounts["accounts"].([]any)[0].(map[string]any)["name"] = "accounts/acme"
	sample.Quota["name"] = "accounts/acme/quotas/monthly-spend-usd"
	enc := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	srv := fireworksServer(t, map[string]fwRoute{
		"/v1/accounts":                      {200, enc(sample.Accounts)},
		"/v1/accounts/acme/billing/summary": {200, enc(sample.Summary)},
		"/v1/accounts/acme/quotas":          {200, enc(map[string]any{"quotas": []any{sample.Quota}})},
	})
	defer srv.Close()

	usage, err := (&FireworksFetcher{baseURL: srv.URL}).Fetch(context.Background(), fwProvider())
	if err != nil {
		t.Fatal(err)
	}
	checkInvariants(t, usage)

	if usage.Account.ID != "acme" || usage.Account.Tier != "3" {
		t.Errorf("account = %+v", usage.Account)
	}
	// The headline is the quota's usage, uncapped here (the 9999999 sentinel).
	if len(usage.Windows) != 1 || usage.Windows[0].Used != 249118.73 || !usage.Windows[0].Unlimited {
		t.Errorf("windows = %+v", usage.Windows)
	}
	if usage.Cost != nil {
		t.Errorf("cost = %+v, want none", usage.Cost)
	}
	// All 19 line items, as sent and in order, each with its own totalCost.
	var billed []*quota.UsageBreakdown
	for _, bd := range usage.Breakdowns {
		if bd.Group == "billing" {
			billed = append(billed, bd)
		}
	}
	if len(billed) != 19 {
		t.Fatalf("billing entries = %d, want 19", len(billed))
	}
	if billed[0].Label != "DeepSeek V4.1 Flash 1017" || billed[0].Windows[0].Used != 0 {
		t.Errorf("first entry = %+v %+v", billed[0], billed[0].Windows[0])
	}
	if d := billed[1].Windows[0].Description; d != "LLM input tokens (cached) · 54.95M · $14.29" {
		t.Errorf("GLM 5.3 cached input shows %q, want category, quantity and cost", d)
	}
	var found bool
	for _, bd := range billed {
		w := bd.Windows[0]
		if bd.Label == "Kimi K3" && w.Label == "LLM input tokens (uncached)" {
			found = math.Abs(w.Used-2244.222915) < 1e-6
		}
	}
	if !found {
		t.Error("Kimi K3 uncached input should be 2244.222915, its own totalCost")
	}
}

func TestFireworksFetcher_NoSpendCapSentinel(t *testing.T) {
	srv := fireworksServer(t, map[string]fwRoute{
		"/v1/accounts":                      {200, `{"accounts":[{"name":"accounts/acme"}]}`},
		"/v1/accounts/acme/billing/summary": {200, `{"lineItems":[]}`},
		"/v1/accounts/acme/quotas":          {200, `{"quotas":[{"name":"accounts/acme/quotas/monthly-spend-usd","value":"9999999","usage":249118.73}]}`},
	})
	defer srv.Close()

	usage, err := (&FireworksFetcher{baseURL: srv.URL}).Fetch(context.Background(), fwProvider())
	if err != nil {
		t.Fatal(err)
	}
	checkInvariants(t, usage)
	w := usage.Windows[0]
	if !w.Unlimited || w.Limit != 0 || w.Used != 249118.73 || !strings.Contains(w.Description, "no spend limit") {
		t.Errorf("window = %+v", w)
	}
}

func TestFireworksFetcher_SummaryAsksForTheMonth(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/accounts":
			_, _ = w.Write([]byte(`{"accounts":[{"name":"accounts/acme"}]}`))
		case "/v1/accounts/acme/billing/summary":
			query = r.URL.RawQuery
			_, _ = w.Write([]byte(`{"lineItems":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	if _, err := (&FireworksFetcher{baseURL: srv.URL}).Fetch(context.Background(), fwProvider()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "startTime=") || !strings.Contains(query, "endTime=") {
		t.Errorf("summary query = %q, want a month range", query)
	}
}

func TestFwQuantity(t *testing.T) {
	for in, want := range map[float64]string{
		42: "42", 999: "999", 1000: "1K", 1500: "1.5K", 54948565: "54.95M",
		748074305: "748.07M", 3099128080: "3.1B", 1028847673198: "1.03T",
	} {
		if got := fwQuantity(map[string]any{"quantity": in}); got != want {
			t.Errorf("fwQuantity(%v) = %q, want %q", in, got, want)
		}
	}
	if got := fwQuantity(map[string]any{}); got != "" {
		t.Errorf("a missing quantity should show nothing, got %q", got)
	}
}
