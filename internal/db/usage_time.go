package db

import (
	"time"

	"gorm.io/gorm"
)

// SQLite's datetime() resolves offsets to UTC but drops fractional seconds.
// Append the original fraction without its zone or trailing zeros to match
// usageTimeKey, including the nanosecond before a rollup boundary. Legacy
// timestamps may have an explicit ±HH:MM offset, a Z, or no zone (UTC).
// Keep the expression identical in the index and every range query.
const usageTimeSQL = `(datetime(timestamp) || CASE WHEN substr(timestamp,20,1) = '.' THEN
    rtrim(rtrim(CASE WHEN substr(timestamp,-6,1) IN ('+', '-')
        THEN substr(timestamp,20,length(timestamp)-25)
        ELSE rtrim(substr(timestamp,20),'Z') END, '0'), '.')
    ELSE '' END)`

func usageTimeKey(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05.999999999")
}

const usageTimeVersion = "utc-rollups-v1"

// Older versions could cache incomplete hours when writers and readers used
// different offsets. Indexes can disappear during a SQLite table rebuild, so
// track the one-time invalidation independently from index maintenance.
func migrateUsageTime(db *gorm.DB) error {
	// Normal startup should not contend with usage writes for a writer lock.
	m := db.Migrator()
	if m.HasIndex(&UsageRecord{}, "idx_timestamp_utc") && m.HasIndex(&UsageRecord{}, "idx_team_timestamp_utc") && m.HasTable("usage_migrations") {
		var done bool
		if err := db.Raw("SELECT EXISTS (SELECT 1 FROM usage_migrations WHERE version = ?)", usageTimeVersion).Scan(&done).Error; err != nil {
			return err
		}
		if done {
			return nil
		}
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_timestamp_utc ON usage_records(" + usageTimeSQL + ")").Error; err != nil {
			return err
		}
		// One team range index replaces the old team-only index. Use the
		// same expression for legacy timestamps with non-UTC offsets.
		if err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_team_timestamp_utc ON usage_records(team_id, " + usageTimeSQL + ")").Error; err != nil {
			return err
		}
		if err := tx.Exec("DROP INDEX IF EXISTS idx_team").Error; err != nil {
			return err
		}
		if err := tx.Exec("DROP INDEX IF EXISTS idx_timestamp").Error; err != nil {
			return err
		}
		if err := tx.Exec("CREATE TABLE IF NOT EXISTS usage_migrations (version TEXT PRIMARY KEY NOT NULL)").Error; err != nil {
			return err
		}
		// The marker rolls back with the index and all four deletes on failure.
		mark := tx.Exec("INSERT INTO usage_migrations(version) VALUES (?) ON CONFLICT(version) DO NOTHING", usageTimeVersion)
		if mark.Error != nil || mark.RowsAffected == 0 {
			return mark.Error
		}
		for _, tier := range []*rollupTier{hourTier, dayTier} {
			for _, table := range []string{tier.table, tier.scenarioTable} {
				if err := tx.Exec("DELETE FROM " + table).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}
