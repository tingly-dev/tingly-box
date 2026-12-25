package quota

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// The SQLite store and its tests live in internal/db (QuotaStore); these
// cover the rules every store applies.

func TestProviderUsageMarshalsRawResponseAsJSON(t *testing.T) {
	t.Parallel()

	usage := ProviderUsage{
		ProviderUUID: "kimi-code-uuid",
		RawResponse:  json.RawMessage(`{"usage":{"limit":"100"},"limits":[]}`),
	}
	data, err := json.Marshal(usage)
	if err != nil {
		t.Fatalf("json.Marshal() error: %v", err)
	}

	var response map[string]json.RawMessage
	if err := json.Unmarshal(data, &response); err != nil {
		t.Fatalf("json.Unmarshal() error: %v", err)
	}
	if len(response["raw_response"]) == 0 || response["raw_response"][0] != '{' {
		t.Fatalf("raw_response = %s, want a JSON object", response["raw_response"])
	}
}

func TestLatestAfterSaveKeepsReadingOnFailure(t *testing.T) {
	good := time.Date(2026, 9, 22, 10, 0, 0, 0, time.UTC)
	prev := &ProviderUsage{ProviderUUID: "p", ProviderName: "old", FetchedAt: good}
	prev.AddWindow("session", &UsageWindow{Used: 40, Limit: 100, Unit: UsageUnitPercent})
	failedAt := good.Add(time.Minute)
	failed := &ProviderUsage{ProviderUUID: "p", ProviderName: "new", ProviderType: ProviderTypeAnthropic, LastError: "403", LastErrorAt: &failedAt}

	kept := LatestAfterSave(prev, failed)
	if kept == failed || kept == prev || len(kept.Windows) != 1 || !kept.FetchedAt.Equal(good) ||
		kept.LastError != "403" || kept.LastErrorAt != &failedAt || kept.ProviderName != "new" || kept.ProviderType != ProviderTypeAnthropic {
		t.Fatalf("kept = %+v; want prev's reading with failed's name, type and error", kept)
	}
	if prev.LastError != "" || prev.ProviderName != "old" {
		t.Fatalf("LatestAfterSave changed prev: %+v", prev)
	}

	ok := &ProviderUsage{ProviderUUID: "p", FetchedAt: failedAt}
	ok.AddWindow("session", &UsageWindow{Used: 50, Limit: 100, Unit: UsageUnitPercent})
	for name, tc := range map[string]struct{ prev, next *ProviderUsage }{
		"success replaces":         {prev, ok},
		"failure with no previous": {nil, failed},
		"failure over failure":     {&ProviderUsage{ProviderUUID: "p", LastError: "500"}, failed},
	} {
		if got := LatestAfterSave(tc.prev, tc.next); got != tc.next {
			t.Errorf("%s: got %+v, want next", name, got)
		}
	}
}

func TestDailyExtremeIDsKeepsWindowExtremesPerDay(t *testing.T) {
	day := time.Date(2026, 9, 21, 0, 0, 0, 0, time.UTC)
	sample := func(id uint, provider string, hour int, used float64) HistorySample {
		u := &ProviderUsage{ProviderUUID: provider, FetchedAt: day.Add(time.Duration(hour) * time.Hour)}
		u.AddWindow("session", &UsageWindow{Used: used, Limit: 100, Unit: UsageUnitPercent})
		return HistorySample{ID: id, Usage: u}
	}
	noWindows := func(id uint, hour int) HistorySample {
		return HistorySample{ID: id, Usage: &ProviderUsage{ProviderUUID: "three", FetchedAt: day.Add(time.Duration(hour) * time.Hour)}}
	}
	keep := DailyExtremeIDs([]HistorySample{
		sample(1, "one", 1, 10), sample(2, "one", 2, 90), sample(3, "one", 3, 50),
		sample(4, "two", 1, 20),
		noWindows(5, 1), noWindows(6, 2),
	}, time.UTC)
	want := map[uint]bool{1: true, 2: true, 4: true, 6: true}
	if len(keep) != len(want) {
		t.Fatalf("keep = %v, want %v", keep, want)
	}
	for id := range want {
		if !keep[id] {
			t.Fatalf("keep = %v, want %v", keep, want)
		}
	}
}

func TestMemoryStoreAppliesLatestAfterSaveAndCopies(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	good := &ProviderUsage{ProviderUUID: "p", FetchedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}
	good.AddWindow("session", &UsageWindow{Used: 40, Limit: 100, Unit: UsageUnitPercent})
	if err := store.Save(ctx, good); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := store.Save(ctx, &ProviderUsage{ProviderUUID: "p", LastError: "403", LastErrorAt: &now}); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(ctx, "p")
	if err != nil || len(got.Windows) != 1 || got.LastError != "403" {
		t.Fatalf("Get = %+v, %v; want the kept reading with the error", got, err)
	}
	got.Windows[0].Used = 99
	again, _ := store.Get(ctx, "p")
	if again.Windows[0].Used != 40 {
		t.Fatal("editing a returned usage changed the stored one")
	}
	if _, err := store.Get(ctx, "missing"); err != ErrUsageNotFound {
		t.Fatalf("Get(missing) error = %v, want ErrUsageNotFound", err)
	}
}
