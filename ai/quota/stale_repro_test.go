package quota

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	typ "github.com/tingly-dev/tingly-box/ai"
)

// Repro for .design/quota-freshness.md: a fetch refused for lack of permission
// keeps the last good reading for people to look at, and that kept reading
// must not reach anything an agent or an automated decision reads as current
// quota. These tests state the wanted behaviour and fail on main; they are
// skipped unless TB_STALE_QUOTA_REPRO=1 until the fix lands.

// flipFetcher answers once with a 95% five-hour window, then fails the way a
// key without quota scope does.
type flipFetcher struct{ calls int }

func (*flipFetcher) Name() string                 { return "flip" }
func (*flipFetcher) ProviderType() ProviderType   { return ProviderTypeAnthropic }
func (*flipFetcher) Validate(*typ.Provider) error { return nil }
func (*flipFetcher) RequiresAuth() typ.AuthType   { return "" }
func (f *flipFetcher) Fetch(_ context.Context, p *typ.Provider) (*ProviderUsage, error) {
	f.calls++
	if f.calls > 1 {
		return nil, errors.New("unexpected status code: 403 (key lacks quota scope)")
	}
	now := time.Now()
	u := &ProviderUsage{ProviderUUID: p.UUID, ProviderName: p.Name, ProviderType: ProviderTypeAnthropic,
		FetchedAt: now, ExpiresAt: now.Add(5 * time.Minute)}
	u.AddWindow("five_hour", &UsageWindow{Type: WindowTypeSession, Kind: WindowKindLimit,
		Used: 95, Limit: 100, WindowMinutes: 300, Unit: UsageUnitPercent})
	return u, nil
}

func skipUnlessStaleRepro(t *testing.T) {
	t.Helper()
	if os.Getenv("TB_STALE_QUOTA_REPRO") == "" {
		t.Skip("repro for .design/quota-freshness.md; set TB_STALE_QUOTA_REPRO=1 (fails until the fix lands)")
	}
}

// NewStaleQuotaManager returns a manager whose only provider has a kept
// (permission-denied) reading: one good fetch at 95%, then a 403.
func newStaleQuotaManager(t *testing.T) (*Manager, string) {
	t.Helper()
	store, err := NewGormStore(filepath.Join(t.TempDir(), "quota.db"), logrus.New())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	p := &typ.Provider{UUID: "prov-0000-stale", Name: "work", Enabled: true, APIBase: "https://api.anthropic.com"}
	m := NewManager(DefaultConfig(), store, managerTestProviderManager{providers: []*typ.Provider{p}}, logrus.New())
	if err := m.RegisterFetcher(&flipFetcher{}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := m.RefreshProvider(ctx, p.UUID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RefreshProvider(ctx, p.UUID); err != nil {
		t.Fatal(err)
	}
	return m, p.UUID
}

// The relay endpoint (GET /tingly/:scenario/quota) hands a downstream
// tingly-box the kept reading with its error stripped: the edge stores it as a
// fresh, error-free snapshot and its routing, limits and status line then act
// on it as current.
func TestStaleQuotaRepro_RelayLaundersKeptReading(t *testing.T) {
	skipUnlessStaleRepro(t)
	m, uuid := newStaleQuotaManager(t)

	kept, err := m.GetQuota(context.Background(), uuid)
	if err != nil {
		t.Fatal(err)
	}
	if kept.LastError == "" || len(kept.Windows) == 0 {
		t.Fatalf("precondition: want the 95%% reading kept beside the 403, got error=%q windows=%d", kept.LastError, len(kept.Windows))
	}

	relayed := RelayUsage([]*ProviderUsage{kept})
	if pct, ok := relayed.Pct(WindowKindLimit); ok {
		t.Errorf("relay passed the kept reading on as current quota: %.0f%% used, last_error=%q — a downstream box stores and routes on it", pct, relayed.LastError)
	}
}
