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

// Older versions indexed local wall time and could cache incomplete hours
// when the writer and reader used different offsets. Replace only the index
// and invalidate the derived buckets once. Never rewrite the source records.
func ensureUsageTimeIndex(db *gorm.DB, legacy bool) error {
	if !legacy && db.Migrator().HasIndex(&UsageRecord{}, "idx_timestamp_utc") {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_timestamp_utc ON usage_records(" + usageTimeSQL + ")").Error; err != nil {
			return err
		}
		if !legacy {
			return nil
		}
		if err := tx.Exec("DROP INDEX IF EXISTS idx_timestamp").Error; err != nil {
			return err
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
