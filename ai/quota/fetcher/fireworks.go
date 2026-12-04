package fetcher

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/ai/quota"
)

// FireworksFetcher reads a Fireworks account's month-to-date spend and its
// monthly spend limit. Fireworks is prepaid but exposes no credit-balance
// endpoint, so the balance is only reported as depleted when the account says so.
//
//	GET /v1/accounts                          account id, suspendState, tier
//	GET /v1/accounts/{id}/billing/summary     rated cost since the 1st
//	GET /v1/accounts/{id}/quotas/monthly-spend-usd   spend limit (best-effort)
//
// All three take the inference key as a bearer token per the docs; a key the
// account refuses degrades to an unreadable reading.
type FireworksFetcher struct {
	baseURL string // test override
	client  *http.Client
}

func NewFireworksFetcher() *FireworksFetcher { return &FireworksFetcher{} }

func (f *FireworksFetcher) Name() string                     { return "fireworks" }
func (f *FireworksFetcher) ProviderType() quota.ProviderType { return quota.ProviderTypeFireworks }
func (f *FireworksFetcher) RequiresAuth() ai.AuthType        { return ai.AuthTypeAPIKey }

func (f *FireworksFetcher) Validate(provider *ai.Provider) error {
	if provider == nil {
		return fmt.Errorf("provider is nil")
	}
	if provider.GetAccessToken() == "" {
		return fmt.Errorf("no API key available")
	}
	return nil
}

// Fireworks bodies are read leniently: a field that is missing or has an
// unexpected type is skipped, and only a body that is not a JSON object at all
// is an error. int64 fields arrive as strings and enums as numbers or names,
// so a typed struct would fail a whole reading over one surprise.

func fwObject(body []byte) (map[string]any, error) {
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("expected a JSON object, got %T", v)
	}
	return m, nil
}

func fwList(m map[string]any, key string) []map[string]any {
	items, _ := m[key].([]any)
	var out []map[string]any
	for _, it := range items {
		if obj, ok := it.(map[string]any); ok {
			out = append(out, obj)
		}
	}
	return out
}

// fwString reads a string, or a number rendered as one.
func fwString(m map[string]any, key string) string {
	switch v := m[key].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

// fwNumber reads a number or a numeric string (proto int64 fields).
func fwNumber(m map[string]any, key string) (float64, bool) {
	switch v := m[key].(type) {
	case float64:
		return v, true
	case string:
		n, err := strconv.ParseFloat(v, 64)
		return n, err == nil
	}
	return 0, false
}

func (f *FireworksFetcher) Fetch(ctx context.Context, provider *ai.Provider) (*quota.ProviderUsage, error) {
	token := provider.GetAccessToken()
	client := f.client
	if client == nil {
		client = quota.NewHTTPClient(provider.ProxyURL, 30*time.Second)
	}
	root := f.baseURL
	if root == "" {
		root = apiRoot(provider.APIBase, "https://api.fireworks.ai", "/inference/v1", "/inference")
	}

	accountsBody, status, err := fireworksGet(ctx, client, root+"/v1/accounts", token)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return unreadableUsage(provider, quota.ProviderTypeFireworks,
			"this key cannot read the account's billing"), nil
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("list accounts: status %d%s", status, errorDetail(accountsBody))
	}
	accountsObj, err := fwObject(accountsBody)
	if err != nil {
		return nil, fmt.Errorf("decode accounts: %w", err)
	}
	var acct map[string]any
	if list := fwList(accountsObj, "accounts"); len(list) > 0 {
		acct = list[0]
	}
	id := strings.TrimPrefix(fwString(acct, "name"), "accounts/")
	if id == "" {
		return unreadableUsage(provider, quota.ProviderTypeFireworks, "no account found for this key"), nil
	}
	suspendState := fwString(acct, "suspendState")

	now := time.Now().UTC()
	usage := &quota.ProviderUsage{
		ProviderUUID: provider.UUID,
		ProviderName: provider.Name,
		ProviderType: quota.ProviderTypeFireworks,
		FetchedAt:    now,
		ExpiresAt:    now.Add(5 * time.Minute),
		Account:      &quota.UsageAccount{ID: id, Tier: fwString(acct, "ratelimitTier")},
	}

	raw := map[string]json.RawMessage{"accounts": accountsBody}

	// The end date is exclusive and only its date counts, so tomorrow covers today.
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	q := url.Values{}
	q.Set("startTime", monthStart.Format(time.RFC3339))
	q.Set("endTime", now.AddDate(0, 0, 1).Format("2006-01-02")+"T00:00:00Z")
	var spent float64
	var haveSpend bool
	currency := "USD"
	body, status, err := fireworksGet(ctx, client, root+"/v1/accounts/"+url.PathEscape(id)+"/billing/summary?"+q.Encode(), token)
	if err == nil && status == http.StatusOK {
		if summary, perr := fwObject(body); perr == nil {
			haveSpend = true
			raw["summary"] = body
			for _, item := range fwList(summary, "lineItems") {
				cost, _ := item["totalCost"].(map[string]any)
				units, _ := fwNumber(cost, "units")
				nanos, _ := fwNumber(cost, "nanos")
				spent += units + nanos/1e9
				if code := fwString(cost, "currencyCode"); code != "" {
					currency = code
				}
			}
		}
	}

	var limit float64
	body, status, err = fireworksGet(ctx, client, root+"/v1/accounts/"+url.PathEscape(id)+"/quotas/monthly-spend-usd", token)
	if err == nil && status == http.StatusOK {
		if qr, perr := fwObject(body); perr == nil {
			raw["quota"] = body
			limit, _ = fwNumber(qr, "value")
			if !haveSpend {
				if used, ok := fwNumber(qr, "usage"); ok {
					spent, haveSpend = used, true
				}
			}
		}
	}

	if haveSpend {
		w := &quota.UsageWindow{
			Type:          quota.WindowTypeMonthly,
			Kind:          quota.WindowKindLimit,
			Used:          spent,
			Unit:          quota.UsageUnitCurrency,
			CurrencyCode:  currency,
			WindowMinutes: 30 * 24 * 60,
			Label:         "Monthly Spend",
		}
		if limit > 0 {
			w.Limit = limit
			w.UsedPercent = calcPercent(spent, limit)
			avail := max(limit-spent, 0)
			w.Available = &avail
			w.Description = fmt.Sprintf("$%.2f of $%.2f spend limit", spent, limit)
		} else {
			w.Unlimited = true
			w.Description = fmt.Sprintf("This month: $%.2f (no limit read)", spent)
		}
		usage.AddWindow("monthly", w)
		usage.Cost = &quota.UsageCost{Used: spent, Limit: limit, CurrencyCode: currency, Label: "Month to date"}
	}

	switch suspendState {
	case "CREDIT_DEPLETED":
		zero := 0.0
		usage.AddWindow("balance", &quota.UsageWindow{
			Type: quota.WindowTypeBalance, Available: &zero, Unknown: true,
			Unit: quota.UsageUnitCurrency, CurrencyCode: "USD",
			Label: "Balance", Description: "Credits depleted",
		})
	case "FAILED_PAYMENTS", "BLOCKED_BY_ABUSE_RULE":
		usage.MarkUnreadable("account suspended: "+suspendState, now)
	}

	if !haveSpend && usage.Windows == nil && usage.LastError == "" {
		usage.MarkUnreadable("this key cannot read the account's billing", now)
	}

	if b, err := json.Marshal(raw); err == nil {
		usage.RawResponse = b
	}
	return usage, nil
}

// fireworksGet returns the body and status of an authenticated GET; a
// transport failure (including a timeout) is the error.
func fireworksGet(ctx context.Context, client *http.Client, rawURL, token string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, 0, fmt.Errorf("read response: %w", err)
	}
	return body, resp.StatusCode, nil
}
