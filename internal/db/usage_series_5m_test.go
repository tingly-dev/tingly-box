package db

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestTimeSeriesFiveMinuteBuckets checks the 5m interval the dashboard's
// "today" chart uses: records inside one five-minute window merge into that
// window's start, and adjacent windows stay separate, with the same totals as
// the per-minute series.
func TestTimeSeriesFiveMinuteBuckets(t *testing.T) {
	store, err := NewUsageStore(t.TempDir())
	require.NoError(t, err)

	// A fixed UTC window on a five-minute boundary, so the expected keys do not
	// depend on where "now" is.
	start := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	at := func(min, sec int) time.Time { return start.Add(time.Duration(min)*time.Minute + time.Duration(sec)*time.Second) }
	for _, r := range []*UsageRecord{
		{ProviderUUID: "p", ProviderName: "p", Model: "m", Scenario: "s", Timestamp: at(0, 3), InputTokens: 10, TotalTokens: 10, Status: "success", LatencyMs: 100},
		{ProviderUUID: "p", ProviderName: "p", Model: "m", Scenario: "s", Timestamp: at(4, 59), InputTokens: 20, TotalTokens: 20, Status: "success", LatencyMs: 300},
		{ProviderUUID: "p", ProviderName: "p", Model: "m", Scenario: "s", Timestamp: at(5, 0), InputTokens: 7, TotalTokens: 7, Status: "error", LatencyMs: 50},
		{ProviderUUID: "p", ProviderName: "p", Model: "m", Scenario: "s", Timestamp: at(12, 30), InputTokens: 5, TotalTokens: 5, Status: "success", LatencyMs: 50},
	} {
		require.NoError(t, store.RecordUsage(r))
	}

	got, err := store.GetTimeSeries("5m", start, start.Add(time.Hour), nil)
	require.NoError(t, err)
	require.Len(t, got, 3)

	keyOf := func(i int) int64 {
		n, err := strconv.ParseInt(got[i].Timestamp, 10, 64)
		require.NoError(t, err)
		return n
	}
	// Buckets start at 10:00, 10:05 and 10:10 (UTC seconds).
	base := start.Unix()
	require.Equal(t, base, keyOf(0))
	require.Equal(t, base+300, keyOf(1))
	require.Equal(t, base+600, keyOf(2))

	require.Equal(t, int64(2), got[0].RequestCount)
	require.Equal(t, int64(30), got[0].InputTokens)
	require.Equal(t, float64(200), got[0].AvgLatencyMs) // (100+300)/2
	require.Equal(t, int64(1), got[1].RequestCount)
	require.Equal(t, int64(1), got[1].ErrorCount)
	require.Equal(t, int64(1), got[2].RequestCount)

	// The same records as a minute series must add up to the same totals.
	minute, err := store.GetTimeSeries("minute", start, start.Add(time.Hour), nil)
	require.NoError(t, err)
	var minuteTokens, fiveTokens int64
	for _, p := range minute {
		minuteTokens += p.InputTokens
	}
	for _, p := range got {
		fiveTokens += p.InputTokens
	}
	require.Equal(t, minuteTokens, fiveTokens)
}
