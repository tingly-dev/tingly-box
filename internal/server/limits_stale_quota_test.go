package server

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/ai/quota"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/limits"
	"github.com/tingly-dev/tingly-box/internal/routing"
)

// refusingFetcher reads 95% of a five-hour window until refuse is set, then
// fails the way a key without quota scope does.
type refusingFetcher struct{ refuse bool }

func (*refusingFetcher) Name() string                     { return "refusing" }
func (*refusingFetcher) ProviderType() quota.ProviderType { return quota.ProviderTypeAnthropic }
func (*refusingFetcher) Validate(*ai.Provider) error      { return nil }
func (*refusingFetcher) RequiresAuth() ai.AuthType        { return "" }
func (f *refusingFetcher) Fetch(_ context.Context, p *ai.Provider) (*quota.ProviderUsage, error) {
	if f.refuse {
		return nil, errors.New("unexpected status code: 403")
	}
	now := time.Now()
	u := &quota.ProviderUsage{ProviderUUID: p.UUID, ProviderType: quota.ProviderTypeAnthropic, FetchedAt: now, ExpiresAt: now.Add(5 * time.Minute)}
	u.AddWindow("five_hour", &quota.UsageWindow{Type: quota.WindowTypeSession, Kind: quota.WindowKindLimit,
		Used: 95, Limit: 100, WindowMinutes: 300, Unit: quota.UsageUnitPercent})
	return u, nil
}

type oneProvider struct{ p *ai.Provider }

func (o oneProvider) ListProviders() []*ai.Provider                  { return []*ai.Provider{o.p} }
func (o oneProvider) GetProviderByUUID(string) (*ai.Provider, error) { return o.p, nil }

// Provider limits' quota_percent acts on a current reading, and never on the
// last-known one the store keeps after the upstream refuses the key
// (.design/quota-freshness.md): that one is unknown, and unknown never blocks.
func TestLimitsQuotaPercentIgnoresReadingKeptPastARefusal(t *testing.T) {
	cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	store, err := quota.NewGormStore(filepath.Join(t.TempDir(), "quota.db"), logrus.New())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	provider := &ai.Provider{UUID: "p", Name: "work", Enabled: true, APIBase: "https://api.anthropic.com"}
	fetcher := &refusingFetcher{}
	mgr := quota.NewManager(quota.DefaultConfig(), store, oneProvider{provider}, logrus.New())
	if err := mgr.RegisterFetcher(fetcher); err != nil {
		t.Fatal(err)
	}

	// A new registry per look: its quota cache would otherwise hold the
	// first answer for a few seconds.
	assess := func() limits.Verdict {
		reg := limits.NewRegistry()
		wireLimitsQuota(routing.NewLimitsGuard(reg, cfg), mgr)
		return reg.Assess([]limits.Subject{{Key: "acct:p", Scope: limits.ScopeAcct, Limits: ai.Limits{QuotaPercent: 80}, Quota: "p"}})
	}

	ctx := context.Background()
	if _, err := mgr.RefreshProvider(ctx, "p"); err != nil {
		t.Fatal(err)
	}
	if v := assess(); v.Reasons&limits.ReasonQuota == 0 {
		t.Fatalf("a current 95%% reading must block at quota_percent 80, got %s/%s", v.State, v.Reasons)
	}

	fetcher.refuse = true
	if _, err := mgr.RefreshProvider(ctx, "p"); err != nil {
		t.Fatal(err)
	}
	if kept, _ := mgr.GetQuota(ctx, "p"); kept == nil || len(kept.Windows) == 0 || kept.Freshness != quota.FreshnessUnauthorized {
		t.Fatalf("precondition: want the 95%% reading kept for display as unauthorized, got %+v", kept)
	}
	if v := assess(); v.Reasons&limits.ReasonQuota != 0 {
		t.Errorf("quota_percent blocked the account on a kept (403) reading: %s/%s", v.State, v.Reasons)
	}
}
