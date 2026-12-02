package fetcher

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"time"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/ai/quota"
)

// Billing owns its HTTP identity; it does not depend on the inference client
// or the OAuth handshake package.
const xaiBillingClientVersion = "1.0.98"

// XAIFetcher reads Grok Build's subscription allowance, not paid API usage.
// Wire reference: xai-org/grok-build,
// crates/codegen/xai-grok-shell/src/extensions/billing.rs (GET billing?format=credits).
type XAIFetcher struct {
	baseURL string // test override
}

func NewXAIFetcher() *XAIFetcher                       { return &XAIFetcher{} }
func (f *XAIFetcher) Name() string                     { return "xai" }
func (f *XAIFetcher) ProviderType() quota.ProviderType { return quota.ProviderTypeXAI }
func (f *XAIFetcher) RequiresAuth() ai.AuthType        { return ai.AuthTypeOAuth }

func (f *XAIFetcher) Validate(provider *ai.Provider) error {
	if provider == nil {
		return fmt.Errorf("provider is nil")
	}
	if provider.AuthType != ai.AuthTypeOAuth || provider.OAuthIssuer() != ai.IssuerXAI {
		return fmt.Errorf("Grok Build quota requires an xAI login")
	}
	if provider.GetAccessToken() == "" {
		return fmt.Errorf("no access token available")
	}
	if provider.IsOAuthExpired() {
		return fmt.Errorf("OAuth token is expired")
	}
	return nil
}

type xaiBillingResponse struct {
	Config *struct {
		CreditUsagePercent *float64 `json:"creditUsagePercent"`
		CurrentPeriod      *struct {
			Type  string `json:"type"`
			Start string `json:"start"`
			End   string `json:"end"`
		} `json:"currentPeriod"`
		MonthlyLimit       *xaiCent `json:"monthlyLimit"`
		Used               *xaiCent `json:"used"`
		BillingPeriodStart string   `json:"billingPeriodStart"`
		BillingPeriodEnd   string   `json:"billingPeriodEnd"`
	} `json:"config"`
	SubscriptionTier string `json:"subscriptionTier"`
}

// Proto int64 JSON may encode cents as strings; an empty Cent means zero.
type xaiCent struct {
	Val json.Number `json:"val"`
}

func (f *XAIFetcher) Fetch(ctx context.Context, provider *ai.Provider) (*quota.ProviderUsage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		endpoint(f.baseURL, "https://cli-chat-proxy.grok.com/v1", "/billing?format=credits"), nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+provider.GetAccessToken())
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-XAI-Token-Auth", "xai-grok-cli")
	req.Header.Set("x-grok-client-version", xaiBillingClientVersion)
	req.Header.Set("x-grok-client-identifier", "grok-shell")
	req.Header.Set("User-Agent", "grok-shell/"+xaiBillingClientVersion)
	client := quota.NewHTTPClient(provider.ProxyURL, 30*time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code: %d%s", resp.StatusCode, errorDetail(body))
	}
	var data xaiBillingResponse
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	now := time.Now()
	usage := &quota.ProviderUsage{
		ProviderUUID: provider.UUID, ProviderName: provider.Name, ProviderType: quota.ProviderTypeXAI,
		FetchedAt: now, ExpiresAt: now.Add(5 * time.Minute), RawResponse: json.RawMessage(body),
	}
	if data.SubscriptionTier != "" {
		usage.Account = &quota.UsageAccount{Tier: data.SubscriptionTier}
	}
	c := data.Config
	if c == nil {
		return usage, nil
	}
	start, end := c.BillingPeriodStart, c.BillingPeriodEnd
	minutes := 0
	label := "Grok Build"
	if c.CurrentPeriod != nil {
		start, end = c.CurrentPeriod.Start, c.CurrentPeriod.End
		switch c.CurrentPeriod.Type {
		case "USAGE_PERIOD_TYPE_WEEKLY":
			minutes, label = 7*24*60, "Grok Build weekly"
		case "USAGE_PERIOD_TYPE_MONTHLY":
			label = "Grok Build monthly"
		}
	}
	var resetsAt *time.Time
	if parsed, err := time.Parse(time.RFC3339Nano, end); err == nil {
		resetsAt = &parsed
		if began, err := time.Parse(time.RFC3339Nano, start); err == nil && parsed.After(began) {
			minutes = int(parsed.Sub(began).Minutes())
		}
	}
	var percent float64
	if c.CreditUsagePercent != nil {
		percent = *c.CreditUsagePercent
	} else if c.MonthlyLimit != nil && c.Used != nil {
		limit, err := c.MonthlyLimit.Val.Float64()
		if err != nil || limit <= 0 {
			return usage, nil
		}
		used := 0.0
		if c.Used.Val != "" {
			used, err = c.Used.Val.Float64()
			if err != nil {
				return nil, fmt.Errorf("decode used credits: %w", err)
			}
		}
		percent = used / limit * 100
	} else {
		return usage, nil // absent usage must not become an untouched allowance
	}
	percent = math.Max(0, math.Min(100, percent))
	usage.AddWindow("grok_build", &quota.UsageWindow{
		Type: windowTypeForMinutes(minutes), Kind: quota.WindowKindLimit,
		Used: percent, Limit: 100, UsedPercent: percent, Unit: quota.UsageUnitPercent,
		WindowMinutes: minutes, ResetsAt: resetsAt, Label: label,
	})
	return usage, nil
}
