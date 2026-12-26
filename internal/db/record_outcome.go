package db

import (
	"fmt"

	"gorm.io/gorm"

	"github.com/tingly-dev/tingly-box/internal/loadbalance"
)

// RecordRequestOutcome persists a service's updated stats (StatsStore) and a
// usage audit row (UsageStore) together in one SQLite transaction, instead
// of each store committing independently. Assumes both stores share the
// same *gorm.DB, true of every production call site (StoreManager wires
// every store to one shared connection). See .design/db.md.
//
// service and/or usage may be nil (only one side has something to persist);
// statsStore and/or usageStore may be nil (store not initialized).
func RecordRequestOutcome(statsStore *StatsStore, usageStore *UsageStore, service *loadbalance.Service, usage *UsageRecord) error {
	if statsStore == nil {
		if usageStore == nil || usage == nil {
			return nil
		}
		return usageStore.RecordUsage(usage)
	}
	if usageStore == nil {
		return statsStore.UpdateFromService(service)
	}

	// Build both records before taking any lock -- neither builder touches
	// store state, only its own argument.
	statsRecord := buildStatsRecordFromService(service)
	if usage != nil {
		prepareUsageRecord(usage)
	}

	// StatsStore.mu stays: HydrateRules reads service_stats and then inserts
	// the rows it did not find, outside a transaction, so a stats Save landing
	// in between would make its insert fail on the primary key. It also keeps
	// concurrent request writes queueing on a Go mutex: without it they all
	// poll SQLite's busy handler instead, which is unfair and put p99 near a
	// second at 32 concurrent writers (BenchmarkRecordRequestOutcome_Concurrent).
	//
	// UsageStore.mu is not taken. It guards no in-memory state this write
	// touches (the perf cache has its own lock and inserts never reset it),
	// and every other usage write that has to exclude this insert runs in a
	// transaction, which begins IMMEDIATE (SQLiteDSN) and so already excludes
	// it at the database. Taking its write lock only made each request wait
	// for every dashboard read in flight (they hold its RLock) and, while
	// waiting, block every new one, although WAL readers never block a writer.
	// See TestRecordRequestOutcome_ConcurrentWithStoreOps.
	statsStore.mu.Lock()
	defer statsStore.mu.Unlock()

	return statsStore.db.Transaction(func(tx *gorm.DB) error {
		if statsRecord != nil {
			if err := tx.Save(statsRecord).Error; err != nil {
				return fmt.Errorf("failed to save service stats: %w", err)
			}
		}
		if usage != nil {
			if err := tx.Create(usage).Error; err != nil {
				return fmt.Errorf("failed to create usage record: %w", err)
			}
		}
		return nil
	})
}
