package server

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/ai/quota"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/limits"
	"github.com/tingly-dev/tingly-box/internal/routing"
)

// keptReading is what the quota store returns after a 403: the last good
// reading (95% of the five-hour window), with LastError saying the newest
// attempt was refused. See .design/quota-freshness.md.
type keptReading struct{}

func (keptReading) GetQuota(context.Context, string) (*quota.ProviderUsage, error) {
	fetched := time.Now().Add(-3 * time.Hour)
	failed := time.Now()
	u := &quota.ProviderUsage{ProviderUUID: "p", ProviderType: quota.ProviderTypeAnthropic,
		FetchedAt: fetched, ExpiresAt: fetched.Add(5 * time.Minute),
		LastError: "unexpected status code: 403", LastErrorAt: &failed}
	u.AddWindow("five_hour", &quota.UsageWindow{Type: quota.WindowTypeSession, Kind: quota.WindowKindLimit,
		Used: 95, Limit: 100, WindowMinutes: 300, Unit: quota.UsageUnitPercent})
	return u, nil
}

// Provider limits' quota_percent blocks an account on the kept reading — a
// routing decision made on data the refresher was refused, hours old — where
// the service_quota smart op beside it already ignores readings with an error.
func TestStaleQuotaRepro_LimitsQuotaPercentBlocksOnKeptReading(t *testing.T) {
	if os.Getenv("TB_STALE_QUOTA_REPRO") == "" {
		t.Skip("repro for .design/quota-freshness.md; set TB_STALE_QUOTA_REPRO=1 (fails until the fix lands)")
	}
	cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	reg := limits.NewRegistry()
	guard := routing.NewLimitsGuard(reg, cfg)
	wireLimitsQuota(guard, keptReading{})

	v := reg.Assess([]limits.Subject{{Key: "acct:p", Scope: limits.ScopeAcct, Limits: ai.Limits{QuotaPercent: 80}, Quota: "p"}})
	if v.Reasons&limits.ReasonQuota != 0 {
		t.Errorf("quota_percent blocked the account on a kept (403) reading: verdict %s/%s — unknown must never block", v.State, v.Reasons)
	}
}
