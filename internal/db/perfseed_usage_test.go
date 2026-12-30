package db

import (
	"os"
	"testing"
)

// TestSeedPerfUsage fills the config dir at $PERF_SEED_USAGE_DIR (the
// --config-dir of an isolated server; its DB is <dir>/db/tingly.db) with
// realistically shaped usage records, so the dashboard/usage pages can be
// measured against real payload sizes and query timings instead of an empty
// database. Shape and row count come from the dashboard benchmark
// (TB_DASH_ROWS, default 300000). Skipped unless set, and must run with the
// server stopped: it writes the DB directly.
//
//	cd <repo> && PERF_SEED_USAGE_DIR=$ISO/cfgA \
//	  GOWORK=… go test ./internal/db -run TestSeedPerfUsage -v
func TestSeedPerfUsage(t *testing.T) {
	dir := os.Getenv("PERF_SEED_USAGE_DIR")
	if dir == "" {
		t.Skip("PERF_SEED_USAGE_DIR not set")
	}
	store, err := NewUsageStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()

	// Derived rollup tables are rebuilt lazily from usage_records; a server
	// that ran before the seed may have marked days with pre-seed data, so
	// start them empty as well.
	for _, table := range []string{"usage_records", "usage_daily", "usage_daily_scenario", "usage_hourly", "usage_hourly_scenario"} {
		if err := store.db.Exec("DELETE FROM " + table).Error; err != nil {
			t.Fatal(err)
		}
	}
	seedDashboardUsage(t, store, dashboardRows())
	var n int64
	if err := store.db.Model(&UsageRecord{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	t.Logf("seeded %d usage records into %s", n, dir)
}
