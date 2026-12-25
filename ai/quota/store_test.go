package quota

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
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

// cloneUsage must not share anything mutable with its source: every pointer,
// slice and map reachable from the copy is a different one. Walking the value
// with reflect keeps this true when fields are added.
func TestCloneUsageSharesNothingMutable(t *testing.T) {
	now := time.Now()
	f, b := 1.0, true
	usage := &ProviderUsage{
		ProviderUUID: "p", UpstreamFetchedAt: &now, LastErrorAt: &now,
		Backoff:     &UsageBackoff{Failures: 1},
		Cost:        &UsageCost{ResetsAt: &now},
		Account:     &UsageAccount{ID: "a"},
		RawResponse: json.RawMessage(`{}`),
		Windows:     []*UsageWindow{{Available: &f, ResetsAt: &now, Allowed: &b, LimitReached: &b}},
		Breakdowns: []*UsageBreakdown{{
			Redeem:  &UsageRedeem{ID: "r"},
			Windows: []*UsageWindow{{Available: &f, ResetsAt: &now, Allowed: &b, LimitReached: &b}},
		}},
	}
	assertNoSharedRefs(t, "usage", reflect.ValueOf(usage), reflect.ValueOf(cloneUsage(usage)))
}

func assertNoSharedRefs(t *testing.T, path string, a, b reflect.Value) {
	t.Helper()
	switch a.Kind() {
	case reflect.Pointer:
		if a.IsNil() {
			return
		}
		if b.IsNil() {
			t.Errorf("%s: copy is nil", path)
			return
		}
		if a.Pointer() == b.Pointer() {
			t.Errorf("%s: pointer shared with the original", path)
			return
		}
		assertNoSharedRefs(t, path, a.Elem(), b.Elem())
	case reflect.Slice:
		if a.IsNil() || a.Len() == 0 {
			return
		}
		if a.Pointer() == b.Pointer() {
			t.Errorf("%s: slice backing array shared with the original", path)
			return
		}
		for i := 0; i < a.Len(); i++ {
			assertNoSharedRefs(t, fmt.Sprintf("%s[%d]", path, i), a.Index(i), b.Index(i))
		}
	case reflect.Map:
		if a.Len() > 0 && a.Pointer() == b.Pointer() {
			t.Errorf("%s: map shared with the original", path)
		}
	case reflect.Struct:
		if a.Type() == reflect.TypeOf(time.Time{}) {
			return
		}
		for i := 0; i < a.NumField(); i++ {
			assertNoSharedRefs(t, path+"."+a.Type().Field(i).Name, a.Field(i), b.Field(i))
		}
	}
}

// A Daily history read leaves out RawResponse and Breakdowns in MemoryStore
// as it does in internal/db.QuotaStore.
func TestMemoryStoreDailyHistoryOmitsBulkyFields(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	day := time.Date(2026, 9, 22, 0, 0, 0, 0, time.Local)
	for hour, used := range []float64{10, 90, 50} {
		u := &ProviderUsage{
			ProviderUUID: "p", FetchedAt: day.Add(time.Duration(hour+1) * time.Hour),
			RawResponse: json.RawMessage(`{"large":"payload"}`),
			Breakdowns:  []*UsageBreakdown{{Key: "model"}},
		}
		u.AddWindow("session", &UsageWindow{Used: used, Limit: 100, Unit: UsageUnitPercent})
		if err := store.Save(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	daily, err := store.History(ctx, HistoryQuery{ProviderUUID: "p", Daily: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(daily) != 2 {
		t.Fatalf("daily history has %d snapshots, want the two extremes", len(daily))
	}
	for _, u := range daily {
		if len(u.RawResponse) != 0 || len(u.Breakdowns) != 0 {
			t.Fatalf("daily history kept bulky fields: %+v", u)
		}
	}
	raw, err := store.History(ctx, HistoryQuery{ProviderUUID: "p", Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) != 1 || len(raw[0].RawResponse) == 0 || len(raw[0].Breakdowns) != 1 {
		t.Fatalf("raw history lost the full snapshot: %+v", raw)
	}
	if err := store.Save(ctx, nil); err == nil {
		t.Fatal("Save(nil) should fail, not panic")
	}
}
