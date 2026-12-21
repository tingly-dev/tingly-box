package quota

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	typ "github.com/tingly-dev/tingly-box/ai"
)

// .design/quota-freshness.md: a fetch refused for lack of permission keeps the
// last good reading for people to look at, and that kept reading must not
// reach anything an agent or an automated decision reads as current quota.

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

// newStaleQuotaManager returns a manager whose only provider has a kept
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

func TestCurrentQuotaRefusesReadingKeptPastARefusal(t *testing.T) {
	m, uuid := newStaleQuotaManager(t)
	ctx := context.Background()

	kept, err := m.GetQuota(ctx, uuid)
	if err != nil {
		t.Fatal(err)
	}
	if len(kept.Windows) == 0 || kept.Freshness != FreshnessUnauthorized || kept.FreshnessReason == "" {
		t.Fatalf("display read: want the 95%% reading kept, marked unauthorized with a reason; got windows=%d freshness=%q reason=%q",
			len(kept.Windows), kept.Freshness, kept.FreshnessReason)
	}

	usage, err := m.CurrentQuota(ctx, uuid)
	var nc *NotCurrentError
	if usage != nil || !errors.Is(err, ErrQuotaNotCurrent) || !errors.As(err, &nc) || nc.Freshness != FreshnessUnauthorized {
		t.Fatalf("decision read of a kept reading = %+v, %v; want ErrQuotaNotCurrent (unauthorized)", usage, err)
	}
}

// The relay endpoint (GET /tingly/:scenario/quota) passes the kept reading on
// with its error and freshness, so the downstream box stores it as last-known
// and its routing, limits and status line leave it alone.
func TestRelayKeepsErrorAndFreshnessOfKeptReading(t *testing.T) {
	m, uuid := newStaleQuotaManager(t)

	kept, err := m.GetQuota(context.Background(), uuid)
	if err != nil {
		t.Fatal(err)
	}
	relayed := RelayUsage([]*ProviderUsage{kept})
	if len(relayed.Windows) != 1 {
		t.Fatalf("relay should still show the last-known window, got %d", len(relayed.Windows))
	}
	if relayed.Freshness != FreshnessUnauthorized || relayed.LastError == "" || relayed.LastErrorAt == nil {
		t.Fatalf("relay dropped the error: freshness=%q last_error=%q", relayed.Freshness, relayed.LastError)
	}
	// What the downstream box judges on read, from the wire fields alone.
	relayed.Freshness = ""
	if f, _ := relayed.FreshnessAt(time.Now(), 0); f != FreshnessUnauthorized {
		t.Errorf("downstream judges the relayed reading %q, want unauthorized", f)
	}
	for _, leak := range []string{"403", "quota scope"} {
		if strings.Contains(relayed.LastError, leak) {
			t.Errorf("relayed error carries upstream text %q: %q", leak, relayed.LastError)
		}
	}
}

// A fresh upstream is relayed as current, and a non-fresh one beside it is
// left out rather than making the whole relay last-known.
func TestRelayDropsNotCurrentUpstreamBesideAFreshOne(t *testing.T) {
	now := time.Now()
	failedAt := now
	win := func() []*UsageWindow {
		return []*UsageWindow{{Key: "5h", Type: WindowTypeSession, Kind: WindowKindLimit, Used: 50, Limit: 100}}
	}
	got := RelayUsage([]*ProviderUsage{
		{ProviderUUID: "a-fresh", FetchedAt: now, Windows: win()},
		{ProviderUUID: "b-kept", FetchedAt: now.Add(-time.Hour), LastError: "unexpected status code: 401", LastErrorAt: &failedAt, Windows: win()},
		{ProviderUUID: "c-old", FetchedAt: now.Add(-48 * time.Hour), Windows: win()},
	})
	if len(got.Windows) != 1 || !strings.Contains(got.Windows[0].Key, "fresh") || got.LastError != "" || got.Freshness != FreshnessFresh {
		t.Fatalf("relay = windows %+v last_error=%q freshness=%q; want only the fresh upstream, current", got.Windows, got.LastError, got.Freshness)
	}
}

func TestFreshnessAt(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	before, after := now.Add(-2*time.Hour), now.Add(-time.Minute)
	for name, tc := range map[string]struct {
		usage ProviderUsage
		want  Freshness
	}{
		"fresh":                  {ProviderUsage{FetchedAt: now.Add(-23 * time.Hour)}, FreshnessFresh},
		"older than a day":       {ProviderUsage{FetchedAt: now.Add(-25 * time.Hour)}, FreshnessStale},
		"never read":             {ProviderUsage{}, FreshnessStale},
		"failed after success":   {ProviderUsage{FetchedAt: now.Add(-time.Hour), LastError: "request failed: timeout", LastErrorAt: &after}, FreshnessFailed},
		"refused after success":  {ProviderUsage{FetchedAt: now.Add(-time.Hour), LastError: "unexpected status code: 403", LastErrorAt: &after}, FreshnessUnauthorized},
		"refused, other wording": {ProviderUsage{FetchedAt: now.Add(-time.Hour), LastError: "upstream tingly-box does not share quota with this key", LastErrorAt: &after}, FreshnessUnauthorized},
		"error without time":     {ProviderUsage{FetchedAt: now.Add(-time.Minute), LastError: "boom"}, FreshnessFailed},
		"refused, short status":  {ProviderUsage{FetchedAt: now.Add(-time.Hour), LastError: "status 401", LastErrorAt: &after}, FreshnessUnauthorized},
		"local permission error": {ProviderUsage{FetchedAt: now.Add(-time.Hour), LastError: "open /var/db/403/cache: permission denied", LastErrorAt: &after}, FreshnessFailed},
		"error older than read":  {ProviderUsage{FetchedAt: now.Add(-time.Minute), LastError: "boom", LastErrorAt: &before}, FreshnessFresh},
	} {
		if got, _ := tc.usage.FreshnessAt(now, 0); got != tc.want {
			t.Errorf("%s: FreshnessAt = %q, want %q", name, got, tc.want)
		}
	}
	if got, _ := (&ProviderUsage{FetchedAt: now.Add(-2 * time.Hour)}).FreshnessAt(now, time.Hour); got != FreshnessStale {
		t.Errorf("custom FreshFor: got %q, want stale", got)
	}
}
