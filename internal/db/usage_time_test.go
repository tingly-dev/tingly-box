package db

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestUsageTimeLegacyOffsets(t *testing.T) {
	dir := t.TempDir()
	old, err := NewUsageStore(dir)
	require.NoError(t, err)
	require.NoError(t, old.db.Exec("DROP TABLE usage_migrations").Error)
	require.NoError(t, old.db.Exec("DROP INDEX idx_timestamp_utc").Error)
	require.NoError(t, old.db.Exec("CREATE INDEX idx_timestamp ON usage_records(timestamp)").Error)
	// Old databases kept the writer's wall time. Seed the stored bytes directly
	// so this fixture cannot silently start using the new writer.
	stamps := []string{
		"2026-01-02 07:59:59.999999999+08:00",
		"2026-01-01 16:00:00-08:00",
		"2026-01-02T00:00:00.1200Z",
		"2026-01-02 00:00:00.120000001",
		"2026-01-02 05:45:00.120000002+05:45",
	}
	for i, ts := range stamps {
		r := UsageRecord{ProviderUUID: "p", UserID: "alice", TeamID: "team", InputTokens: i + 1}
		require.NoError(t, old.RecordUsage(&r))
		require.NoError(t, old.db.Exec("UPDATE usage_records SET timestamp=? WHERE id=?", ts, r.ID).Error)
	}
	start := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	_, err = old.AggregateToDaily(start)
	require.NoError(t, err)
	require.NoError(t, old.Close())

	store, err := NewUsageStore(dir)
	require.NoError(t, err)
	defer store.Close()
	var stored []string
	require.NoError(t, store.db.Raw("SELECT CAST(timestamp AS TEXT) FROM usage_records ORDER BY id").Scan(&stored).Error)
	require.Equal(t, stamps, stored)
	var days int64
	require.NoError(t, store.db.Model(&UsageDailyRecord{}).Count(&days).Error)
	require.Zero(t, days)
	west := time.FixedZone("west", -7*3600)
	east := time.FixedZone("east", 8*3600)
	end := start.Add(120000001 * time.Nanosecond)
	rows, total, err := store.GetRecords(start.In(east), end.In(west), nil, 3, 0)
	require.NoError(t, err)
	require.Equal(t, int64(3), total)
	require.Len(t, rows, 3)
	require.Equal(t, []int{4, 3, 2}, []int{rows[0].InputTokens, rows[1].InputTokens, rows[2].InputTokens})
	for _, loc := range []*time.Location{west, east, time.UTC, time.Local} {
		mins, err := store.UsageMinutesByUser("team", start.In(loc))
		require.NoError(t, err)
		require.Len(t, mins["alice"], 1)
		require.EqualValues(t, 14, mins["alice"][0].Tokens)
	}
	_, err = store.AggregateToDaily(start.In(west))
	require.NoError(t, err)
	var tokens int64
	require.NoError(t, store.db.Raw("SELECT SUM(total_tokens) FROM usage_daily").Scan(&tokens).Error)
	require.EqualValues(t, 14, tokens)
	deleted, err := store.DeleteOlderThan(end.In(west))
	require.NoError(t, err)
	require.EqualValues(t, 3, deleted)
	rows, _, err = store.GetRecords(time.Time{}, time.Time{}, nil, 10, 0)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.True(t, rows[1].Timestamp.Equal(end))
}

func TestUsageTimeUTCWrite(t *testing.T) {
	store := newUsageStoreForTest(t)
	at := time.Date(2026, 1, 1, 8, 0, 0, 0, time.FixedZone("east", 8*3600))
	require.NoError(t, store.RecordUsage(&UsageRecord{Timestamp: at}))
	var stamp string
	require.NoError(t, store.db.Raw("SELECT CAST(timestamp AS TEXT) FROM usage_records").Scan(&stamp).Error)
	require.Equal(t, "2026-01-01 00:00:00+00:00", stamp)
}

// The same wall-clock time occurs twice when daylight saving ends.
func TestUsageTimeRepeatedHour(t *testing.T) {
	store := newUsageStoreForTest(t)
	for i, offset := range []int{-4, -5} {
		at := time.Date(2026, 11, 1, 1, 30, 0, 0, time.FixedZone("local", offset*3600))
		r := UsageRecord{Timestamp: at, TotalTokens: i + 1}
		require.NoError(t, store.db.Create(&r).Error)
	}
	since := time.Date(2026, 11, 1, 6, 0, 0, 0, time.UTC)
	mins, err := store.UsageMinutesWhere(nil, since)
	require.NoError(t, err)
	require.Len(t, mins, 1)
	require.EqualValues(t, 2, mins[0].Tokens)
}

func TestUsageTimeMigrationWithoutLegacyIndex(t *testing.T) {
	s := newUsageStoreForTest(t)
	at := time.Date(2026, 1, 2, 10, 15, 0, 0, time.UTC)
	s.clock = func() time.Time { return at.Add(72 * time.Hour) }
	// Model an old empty rollup that missed a raw record, followed by a
	// table rebuild that lost the old index before the upgrade.
	_, err := s.AggregateToDaily(at)
	require.NoError(t, err)
	require.NoError(t, s.RecordUsage(&UsageRecord{Timestamp: at, InputTokens: 10}))
	require.NoError(t, s.db.Exec("DROP TABLE usage_migrations").Error)
	require.NoError(t, s.db.Exec("DROP INDEX idx_timestamp_utc").Error)
	require.NoError(t, migrateUsageTables(s.db))
	q := UsageStatsQuery{GroupBy: "model", StartTime: at.Add(-time.Hour), EndTime: at.Add(time.Hour)}
	stats, err := s.GetAggregatedStats(q)
	require.NoError(t, err)
	require.Len(t, stats, 1)
	require.EqualValues(t, 10, stats[0].TotalTokens)

	// Repairing an index after the migration must leave valid rollups alone.
	_, err = s.AggregateToDaily(at)
	require.NoError(t, err)
	require.NoError(t, s.db.Exec("DROP INDEX idx_timestamp_utc").Error)
	require.NoError(t, migrateUsageTables(s.db))
	require.True(t, s.db.Migrator().HasIndex(&UsageRecord{}, "idx_timestamp_utc"))
	for _, table := range []string{"usage_hourly", "usage_hourly_scenario", "usage_daily", "usage_daily_scenario"} {
		var total int64
		require.NoError(t, s.db.Table(table).Select("COALESCE(SUM(total_tokens),0)").Scan(&total).Error)
		require.EqualValues(t, 10, total, table)
	}
}

func TestUsageTimeMigrationRollback(t *testing.T) {
	s := newUsageStoreForTest(t)
	at := time.Date(2026, 1, 2, 10, 15, 0, 0, time.UTC)
	require.NoError(t, s.RecordUsage(&UsageRecord{Timestamp: at, InputTokens: 10}))
	_, err := s.AggregateToDaily(at)
	require.NoError(t, err)
	for _, stmt := range []string{
		"DELETE FROM usage_migrations",
		"DROP INDEX idx_timestamp_utc",
		"CREATE INDEX idx_timestamp ON usage_records(timestamp)",
		"CREATE TRIGGER interrupt_upgrade BEFORE DELETE ON usage_daily BEGIN SELECT RAISE(ABORT,'interrupted'); END",
	} {
		require.NoError(t, s.db.Exec(stmt).Error)
	}
	require.ErrorContains(t, migrateUsageTables(s.db), "interrupted")
	require.True(t, s.db.Migrator().HasIndex(&UsageRecord{}, "idx_timestamp"))
	require.False(t, s.db.Migrator().HasIndex(&UsageRecord{}, "idx_timestamp_utc"))
	var n int64
	require.NoError(t, s.db.Table("usage_migrations").Count(&n).Error)
	require.Zero(t, n)
	require.NoError(t, s.db.Table("usage_hourly").Count(&n).Error)
	require.NotZero(t, n)
	require.NoError(t, s.db.Exec("DROP TRIGGER interrupt_upgrade").Error)
	require.NoError(t, migrateUsageTables(s.db))
	require.NoError(t, s.db.Table("usage_migrations").Where("version = ?", usageTimeVersion).Count(&n).Error)
	require.EqualValues(t, 1, n)
	require.NoError(t, s.db.Table("usage_hourly").Count(&n).Error)
	require.Zero(t, n)
}

func TestUsageTimeInclusiveRollupEnd(t *testing.T) {
	s := newUsageStoreForTest(t)
	end := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)
	s.clock = func() time.Time { return end.Add(48 * time.Hour) }
	for i, offset := range []time.Duration{-time.Nanosecond, 0, time.Nanosecond} {
		require.NoError(t, s.RecordUsage(&UsageRecord{Model: "m", Timestamp: end.Add(offset), InputTokens: 1 << i}))
	}
	for _, interval := range []string{"hour", "day"} {
		t.Run(interval, func(t *testing.T) {
			start := end.Add(-time.Hour)
			if interval == "day" {
				start = end.Add(-48 * time.Hour)
			}
			stop := end.In(time.FixedZone("east", 8*3600))
			records, total, err := s.GetRecords(start, stop, nil, 10, 0)
			require.NoError(t, err)
			require.EqualValues(t, 2, total)
			require.True(t, records[0].Timestamp.Equal(end))
			stats, err := s.GetAggregatedStats(UsageStatsQuery{GroupBy: "model", StartTime: start, EndTime: stop})
			require.NoError(t, err)
			require.Len(t, stats, 1)
			require.EqualValues(t, 2, stats[0].RequestCount)
			require.EqualValues(t, 3, stats[0].TotalTokens)
			series, err := s.GetTimeSeries(interval, start, stop, nil)
			require.NoError(t, err)
			require.Len(t, series, 2)
			require.EqualValues(t, 1, series[0].TotalTokens)
			require.EqualValues(t, 2, series[1].TotalTokens)
		})
	}
}

func TestTeamActivityIndexUpgrade(t *testing.T) {
	store, err := NewUsageStore(t.TempDir())
	require.NoError(t, err)
	defer store.Close()
	db := store.db
	require.NoError(t, db.Exec("DROP INDEX idx_team_timestamp_utc").Error)
	require.NoError(t, db.Exec("CREATE INDEX idx_team ON usage_records(team_id)").Error)
	require.NoError(t, migrateUsageTime(db))
	require.False(t, db.Migrator().HasIndex(&UsageRecord{}, "idx_team"))
	var plan []struct{ Detail string }
	require.NoError(t, db.Raw("EXPLAIN QUERY PLAN SELECT timestamp FROM usage_records WHERE team_id=? AND "+usageTimeSQL+" <= ? ORDER BY "+usageTimeSQL+" DESC, id DESC LIMIT 1", "t", "2030-01-01").Scan(&plan).Error)
	require.Len(t, plan, 1)
	require.Contains(t, plan[0].Detail, "idx_team_timestamp_utc")
}
