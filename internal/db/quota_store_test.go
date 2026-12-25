package db

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/ai/quota"
)

// These tests moved here from ai/quota with the SQLite store itself
// (.design/sqlite-open.md).

func TestQuotaStorePreservesSuccessfulRawResponse(t *testing.T) {
	t.Parallel()

	store, err := NewQuotaStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewQuotaStore() error: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("Close() error: %v", err)
		}
	})

	const rawResponse = `{
  "usage": {"limit": "100", "used": "6", "remaining": "94"},
  "unknownFutureField": {"nested": [1, 2, 3]}
}`
	now := time.Now().UTC().Truncate(time.Millisecond)
	want := &quota.ProviderUsage{
		ProviderUUID: "kimi-code-uuid",
		ProviderName: "Kimi Code",
		ProviderType: quota.ProviderTypeKimiCode,
		FetchedAt:    now,
		ExpiresAt:    now.Add(5 * time.Minute),
		RawResponse:  json.RawMessage(rawResponse),
	}

	if err := store.Save(context.Background(), want); err != nil {
		t.Fatalf("Save() error: %v", err)
	}
	got, err := store.Get(context.Background(), want.ProviderUUID)
	if err != nil {
		t.Fatalf("Get() error: %v", err)
	}
	if string(got.RawResponse) != rawResponse {
		t.Errorf("RawResponse changed during database round trip:\ngot:  %q\nwant: %q", got.RawResponse, rawResponse)
	}
}

func TestQuotaStoreSaveAppendsHistoryWhileUpdatingLatest(t *testing.T) {
	store, err := NewQuotaStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	base := time.Date(2026, 9, 22, 10, 0, 0, 0, time.UTC)
	for i, used := range []float64{20, 35} {
		u := &quota.ProviderUsage{
			ProviderUUID: "provider-1",
			ProviderName: "Provider",
			FetchedAt:    base.Add(time.Duration(i) * time.Hour),
			ExpiresAt:    base.Add(2 * time.Hour),
			RawResponse:  json.RawMessage(`{"source":"upstream"}`),
		}
		u.AddWindow("session", &quota.UsageWindow{Used: used, Limit: 100, Label: "Session"})
		if err := store.Save(context.Background(), u); err != nil {
			t.Fatal(err)
		}
	}
	latest, err := store.Get(context.Background(), "provider-1")
	if err != nil {
		t.Fatal(err)
	}
	if got := latest.Windows[0].Used; got != 35 {
		t.Fatalf("latest used = %v, want 35", got)
	}
	history, err := store.History(context.Background(), quota.HistoryQuery{ProviderUUID: "provider-1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 {
		t.Fatalf("history len = %d, want 2", len(history))
	}
	if history[0].Windows[0].Used != 35 || history[1].Windows[0].Used != 20 {
		t.Fatalf("history not newest first: %#v", history)
	}
	if got := string(history[0].RawResponse); got != `{"source":"upstream"}` {
		t.Fatalf("history raw response = %s", got)
	}
}

func TestQuotaStoreHistoryUsesCurrentQuotaColumnMapping(t *testing.T) {
	store, err := NewQuotaStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	currentColumns, err := store.db.Migrator().ColumnTypes(&ProviderUsageRecord{})
	if err != nil {
		t.Fatal(err)
	}
	historyColumns, err := store.db.Migrator().ColumnTypes(&ProviderUsageHistoryRecord{})
	if err != nil {
		t.Fatal(err)
	}
	historyNames := make(map[string]bool, len(historyColumns))
	historyTypes := make(map[string]string, len(historyColumns))
	for _, column := range historyColumns {
		historyNames[column.Name()] = true
		historyTypes[column.Name()] = column.DatabaseTypeName()
	}
	for _, column := range currentColumns {
		if !historyNames[column.Name()] {
			t.Errorf("history table missing current quota column %q", column.Name())
			continue
		}
		if historyTypes[column.Name()] != column.DatabaseTypeName() {
			t.Errorf("history column %q type = %q, current type = %q", column.Name(), historyTypes[column.Name()], column.DatabaseTypeName())
		}
	}
	if historyNames["snapshot"] {
		t.Error("history table should map quota columns directly, not store a snapshot JSON blob")
	}
}

func TestQuotaStoreHistoryFiltersTimeAndProvider(t *testing.T) {
	store, err := NewQuotaStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	base := time.Date(2026, 9, 22, 10, 0, 0, 0, time.UTC)
	for i, provider := range []string{"one", "two", "one"} {
		u := &quota.ProviderUsage{ProviderUUID: provider, FetchedAt: base.Add(time.Duration(i) * time.Hour), ExpiresAt: base.Add(3 * time.Hour)}
		if err := store.Save(context.Background(), u); err != nil {
			t.Fatal(err)
		}
	}
	start, end := base.Add(30*time.Minute), base.Add(3*time.Hour)
	got, err := store.History(context.Background(), quota.HistoryQuery{ProviderUUID: "one", StartTime: &start, EndTime: &end, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !got[0].FetchedAt.Equal(base.Add(2*time.Hour)) {
		t.Fatalf("filtered history = %#v", got)
	}
}

func TestQuotaStoreCompactsCompletedDaysToQuotaExtremes(t *testing.T) {
	store, err := NewQuotaStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	zone := time.FixedZone("UTC+8", 8*60*60)
	now := time.Date(2026, 9, 22, 12, 30, 0, 0, zone)
	at := func(day, hour int) time.Time {
		return time.Date(2026, 9, day, hour, 0, 0, 0, zone)
	}
	save := func(provider string, when time.Time, short, weekly float64) {
		t.Helper()
		usage := &quota.ProviderUsage{ProviderUUID: provider, FetchedAt: when, ExpiresAt: when.Add(time.Hour)}
		usage.AddWindow("short", &quota.UsageWindow{Used: short, Limit: 100, Label: "5h"})
		usage.AddWindow("weekly", &quota.UsageWindow{Used: weekly, Limit: 100, Label: "7d"})
		if err := store.Save(context.Background(), usage); err != nil {
			t.Fatal(err)
		}
	}
	save("one", now.Add(-31*24*time.Hour), 1, 1)
	save("one", at(21, 9), 10, 80)  // short minimum, weekly maximum
	save("one", at(21, 10), 90, 60) // short maximum
	save("one", at(21, 11), 50, 10) // weekly minimum
	save("one", at(21, 12), 55, 55) // redundant
	save("two", at(21, 9), 15, 15)
	save("two", at(21, 10), 85, 85)
	save("one", at(22, 9), 25, 25)
	save("one", at(22, 10), 30, 30)

	for range 2 {
		if err := store.CompactHistory(context.Background(), now); err != nil {
			t.Fatal(err)
		}
	}
	one, err := store.History(context.Background(), quota.HistoryQuery{ProviderUUID: "one"})
	if err != nil {
		t.Fatal(err)
	}
	if len(one) != 5 {
		t.Fatalf("provider one has %d history records, want 3 daily extremes + 2 today", len(one))
	}
	for _, sample := range one {
		if sample.FetchedAt.Equal(at(21, 12)) || sample.FetchedAt.Before(now.Add(-30*24*time.Hour)) {
			t.Fatalf("redundant or expired sample retained at %s", sample.FetchedAt)
		}
	}
	two, err := store.History(context.Background(), quota.HistoryQuery{ProviderUUID: "two"})
	if err != nil || len(two) != 2 {
		t.Fatalf("provider two history = %d records, error %v", len(two), err)
	}
	latest, err := store.Get(context.Background(), "one")
	if err != nil || latest.Windows[0].Used != 30 {
		t.Fatalf("latest quota changed by history compaction: usage=%#v error=%v", latest, err)
	}
}

func TestQuotaStoreCompactsUsingReportedAvailable(t *testing.T) {
	store, err := NewQuotaStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	day := time.Date(2026, 9, 21, 0, 0, 0, 0, time.UTC)
	for hour, sample := range []struct{ used, available float64 }{
		{10, 40}, {50, 90}, {90, 20}, {95, -1},
	} {
		var available *float64
		if sample.available >= 0 {
			value := sample.available
			available = &value
		}
		usage := &quota.ProviderUsage{ProviderUUID: "one", FetchedAt: day.Add(time.Duration(hour) * time.Hour)}
		usage.AddWindow("session", &quota.UsageWindow{Used: sample.used, Limit: 100, Available: available, Unit: quota.UsageUnitRequests})
		if err := store.Save(context.Background(), usage); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.CompactHistory(context.Background(), day.Add(36*time.Hour)); err != nil {
		t.Fatal(err)
	}
	history, err := store.History(context.Background(), quota.HistoryQuery{ProviderUUID: "one"})
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || history[0].Windows[0].Used != 95 || *history[1].Windows[0].Available != 90 {
		t.Fatalf("daily remaining extrema = %#v; want 5 and 90", history)
	}
}

func TestQuotaStoreHistoryDailyAppliesLimitAfterSelectingExtrema(t *testing.T) {
	store, err := NewQuotaStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	day := time.Date(2026, 9, 22, 0, 0, 0, 0, time.Local)
	for _, sample := range []struct {
		provider string
		hour     int
		used     float64
	}{
		{"one", 1, 10}, {"one", 2, 90}, {"one", 3, 50},
		{"two", 1, 20}, {"two", 2, 80}, {"two", 3, 50},
	} {
		usage := &quota.ProviderUsage{
			ProviderUUID: sample.provider,
			FetchedAt:    day.Add(time.Duration(sample.hour) * time.Hour),
			RawResponse:  json.RawMessage(`{"large":"payload"}`),
			Breakdowns:   []*quota.UsageBreakdown{{Key: "model", Label: "Model", Group: "model"}},
		}
		usage.AddWindow("session", &quota.UsageWindow{Used: sample.used, Limit: 100, Unit: quota.UsageUnitPercent})
		if err := store.Save(context.Background(), usage); err != nil {
			t.Fatal(err)
		}
	}

	all, err := store.History(context.Background(), quota.HistoryQuery{Daily: true, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 4 {
		t.Fatalf("daily history has %d snapshots, want two extrema for each provider", len(all))
	}
	for _, sample := range all {
		if sample.FetchedAt.Equal(day.Add(3 * time.Hour)) {
			t.Fatalf("non-extreme sample returned: %#v", sample)
		}
		if len(sample.RawResponse) != 0 || len(sample.Breakdowns) != 0 {
			t.Fatalf("daily history loaded raw payload or breakdowns: %#v", sample)
		}
	}
	one, err := store.History(context.Background(), quota.HistoryQuery{ProviderUUID: "one", Daily: true, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(one) != 1 || one[0].Windows[0].Used != 90 {
		t.Fatalf("limited daily history = %#v, want latest extreme (90)", one)
	}
	raw, err := store.History(context.Background(), quota.HistoryQuery{ProviderUUID: "one", Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) != 1 || raw[0].Windows[0].Used != 50 {
		t.Fatalf("raw history = %#v, want latest sample (50)", raw)
	}
	if len(raw[0].RawResponse) == 0 || len(raw[0].Breakdowns) != 1 {
		t.Fatalf("raw history lost full snapshot: %#v", raw[0])
	}
}

func TestStoredRelayKeepsReadingAgeAcrossPulls(t *testing.T) {
	store, err := NewQuotaStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	source := now.Add(-time.Hour)
	usage := &quota.ProviderUsage{
		ProviderUUID: "edge", ProviderType: quota.ProviderTypeTinglyBox,
		FetchedAt: now, UpstreamFetchedAt: &source,
		Windows: []*quota.UsageWindow{{Type: quota.WindowTypeWeekly, Used: 30, Limit: 100, Unit: quota.UsageUnitPercent}},
	}
	if err := store.Save(ctx, usage); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(ctx, usage.ProviderUUID)
	if err != nil {
		t.Fatal(err)
	}
	start := now.Add(-time.Minute)
	history, err := store.History(ctx, quota.HistoryQuery{ProviderUUID: usage.ProviderUUID, StartTime: &start})
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0].UpstreamFetchedAt == nil || !history[0].UpstreamFetchedAt.Equal(source) {
		t.Fatalf("expected a recent pull with the original reading time, got %v", history)
	}
	if !got.FetchedAt.Equal(now) || got.UpstreamFetchedAt == nil || !got.UpstreamFetchedAt.Equal(source) {
		t.Fatalf("local = %v, source = %v", got.FetchedAt, got.UpstreamFetchedAt)
	}
	if f, _ := got.FreshnessAt(now, 30*time.Minute); f != quota.FreshnessStale {
		t.Errorf("freshness = %s, want stale", f)
	}
	if next := quota.RelayUsage([]*quota.ProviderUsage{got}); !next.FetchedAt.Equal(source) {
		t.Errorf("next relay dated %v, want %v", next.FetchedAt, source)
	}
}

// A failed read keeps the stored reading as the latest value (quota.LatestAfterSave)
// while history records the failure as it happened.
func TestQuotaStoreFailedReadKeepsLastReading(t *testing.T) {
	store, err := NewQuotaStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ctx := context.Background()
	good := time.Date(2026, 9, 22, 10, 0, 0, 0, time.UTC)
	ok := &quota.ProviderUsage{ProviderUUID: "p", ProviderName: "old", FetchedAt: good, ExpiresAt: good.Add(time.Hour)}
	ok.AddWindow("session", &quota.UsageWindow{Used: 40, Limit: 100, Unit: quota.UsageUnitPercent})
	if err := store.Save(ctx, ok); err != nil {
		t.Fatal(err)
	}
	failedAt := good.Add(5 * time.Minute)
	failed := &quota.ProviderUsage{ProviderUUID: "p", ProviderName: "new", FetchedAt: failedAt, LastError: "403", LastErrorAt: &failedAt}
	if err := store.Save(ctx, failed); err != nil {
		t.Fatal(err)
	}
	latest, err := store.Get(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	if len(latest.Windows) != 1 || latest.Windows[0].Used != 40 || !latest.FetchedAt.Equal(good) ||
		latest.LastError != "403" || latest.LastErrorAt == nil || !latest.LastErrorAt.Equal(failedAt) || latest.ProviderName != "new" {
		t.Fatalf("latest after a failed read = %+v; want the 40%% reading from %v with the 403 error", latest, good)
	}
	history, err := store.History(ctx, quota.HistoryQuery{ProviderUUID: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || history[0].LastError != "403" || len(history[0].Windows) != 0 {
		t.Fatalf("history = %+v; want the failure recorded as it happened", history)
	}
}

func TestStoreManagerOwnsQuotaStore(t *testing.T) {
	sm, err := NewStoreManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if sm.Quota() == nil {
		t.Fatal("StoreManager.Quota() is nil")
	}
	if err := sm.Close(); err != nil {
		t.Fatal(err)
	}
	if sm.Quota() != nil {
		t.Fatal("StoreManager.Quota() should be nil after Close")
	}
}
