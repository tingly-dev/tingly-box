package fetcher

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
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

type fireworksAccountsResponse struct {
	Accounts []struct {
		Name          string `json:"name"` // "accounts/<id>"
		DisplayName   string `json:"displayName"`
		SuspendState  string `json:"suspendState"`
		RatelimitTier string `json:"ratelimitTier"`
	} `json:"accounts"`
}

type fireworksMoney struct {
	CurrencyCode string `json:"currencyCode"`
	Units        string `json:"units"` // int64 as string
	Nanos        int64  `json:"nanos"`
}

func (m fireworksMoney) amount() float64 {
	units, _ := strconv.ParseFloat(m.Units, 64)
	return units + float64(m.Nanos)/1e9
}

type fireworksSummaryResponse struct {
	LineItems []struct {
		TotalCost fireworksMoney `json:"totalCost"`
	} `json:"lineItems"`
}

type fireworksQuotaResponse struct {
	Value    string  `json:"value"` // int64 as string
	MaxValue string  `json:"maxValue"`
	Usage    float64 `json:"usage"`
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
	var accounts fireworksAccountsResponse
	if err := json.Unmarshal(accountsBody, &accounts); err != nil {
		return nil, fmt.Errorf("decode accounts: %w", err)
	}
	if len(accounts.Accounts) == 0 {
		return unreadableUsage(provider, quota.ProviderTypeFireworks, "no account found for this key"), nil
	}
	acct := accounts.Accounts[0]
	id := acct.Name
	if len(id) > len("accounts/") && id[:len("accounts/")] == "accounts/" {
		id = id[len("accounts/"):]
	}

	now := time.Now().UTC()
	usage := &quota.ProviderUsage{
		ProviderUUID: provider.UUID,
		ProviderName: provider.Name,
		ProviderType: quota.ProviderTypeFireworks,
		FetchedAt:    now,
		ExpiresAt:    now.Add(5 * time.Minute),
		Account:      &quota.UsageAccount{ID: id, Tier: acct.RatelimitTier},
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
		var summary fireworksSummaryResponse
		if json.Unmarshal(body, &summary) == nil {
			haveSpend = true
			raw["summary"] = body
			for _, item := range summary.LineItems {
				spent += item.TotalCost.amount()
				if item.TotalCost.CurrencyCode != "" {
					currency = item.TotalCost.CurrencyCode
				}
			}
		}
	}

	var limit float64
	body, status, err = fireworksGet(ctx, client, root+"/v1/accounts/"+url.PathEscape(id)+"/quotas/monthly-spend-usd", token)
	if err == nil && status == http.StatusOK {
		var qr fireworksQuotaResponse
		if json.Unmarshal(body, &qr) == nil {
			raw["quota"] = body
			limit, _ = strconv.ParseFloat(qr.Value, 64)
			if !haveSpend {
				spent, haveSpend = qr.Usage, true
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

	switch acct.SuspendState {
	case "CREDIT_DEPLETED":
		zero := 0.0
		usage.AddWindow("balance", &quota.UsageWindow{
			Type: quota.WindowTypeBalance, Available: &zero, Unknown: true,
			Unit: quota.UsageUnitCurrency, CurrencyCode: "USD",
			Label: "Balance", Description: "Credits depleted",
		})
	case "FAILED_PAYMENTS", "BLOCKED_BY_ABUSE_RULE":
		usage.MarkUnreadable("account suspended: "+acct.SuspendState, now)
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
