package db

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestRecordRequestOutcome_SavesBoth(t *testing.T) {
	sm, err := NewStoreManager(t.TempDir())
	require.NoError(t, err)
	defer sm.Close()

	service := &loadbalance.Service{Provider: "p1", Model: "m1", Active: true}
	usage := &UsageRecord{ProviderUUID: "p1", ProviderName: "p1", Model: "m1", Scenario: "openai"}

	require.NoError(t, RecordRequestOutcome(sm.Stats(), sm.Usage(), service, usage))

	_, found := sm.Stats().Get("p1", "m1")
	assert.True(t, found)

	records, total, err := sm.Usage().GetRecords(usage.Timestamp.Add(-1), usage.Timestamp.Add(1), nil, 10, 0)
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, records, 1)
	assert.Equal(t, "p1", records[0].ProviderUUID)
}

func TestRecordRequestOutcome_NilStatsStore(t *testing.T) {
	sm, err := NewStoreManager(t.TempDir())
	require.NoError(t, err)
	defer sm.Close()

	usage := &UsageRecord{ProviderUUID: "p1", ProviderName: "p1", Model: "m1", Scenario: "openai"}
	require.NoError(t, RecordRequestOutcome(nil, sm.Usage(), nil, usage))

	_, total, err := sm.Usage().GetRecords(usage.Timestamp.Add(-1), usage.Timestamp.Add(1), nil, 10, 0)
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
}

func TestRecordRequestOutcome_NilUsageStore(t *testing.T) {
	sm, err := NewStoreManager(t.TempDir())
	require.NoError(t, err)
	defer sm.Close()

	service := &loadbalance.Service{Provider: "p1", Model: "m1", Active: true}
	require.NoError(t, RecordRequestOutcome(sm.Stats(), nil, service, nil))

	_, found := sm.Stats().Get("p1", "m1")
	assert.True(t, found)
}

// TestRecordRequestOutcome_NilStatsStore_NilUsage: with usage nil too, this
// must short-circuit rather than call RecordUsage(nil), which errors.
func TestRecordRequestOutcome_NilStatsStore_NilUsage(t *testing.T) {
	sm, err := NewStoreManager(t.TempDir())
	require.NoError(t, err)
	defer sm.Close()

	assert.NoError(t, RecordRequestOutcome(nil, sm.Usage(), nil, nil))
}

// TestRecordRequestOutcome_AtomicRollback: a usage write that fails (a
// deliberate primary-key collision) must roll back the stats write too.
func TestRecordRequestOutcome_AtomicRollback(t *testing.T) {
	sm, err := NewStoreManager(t.TempDir())
	require.NoError(t, err)
	defer sm.Close()

	statsStore, usageStore := sm.Stats(), sm.Usage()
	require.NoError(t, usageStore.RecordUsage(&UsageRecord{ID: 999, ProviderUUID: "seed", ProviderName: "seed", Model: "seed", Scenario: "openai"}))

	service := &loadbalance.Service{Provider: "p1", Model: "m1", Active: true}
	conflicting := &UsageRecord{ID: 999, ProviderUUID: "p1", ProviderName: "p1", Model: "m1", Scenario: "openai"}

	err = RecordRequestOutcome(statsStore, usageStore, service, conflicting)
	assert.Error(t, err)

	_, found := statsStore.Get("p1", "m1")
	assert.False(t, found, "stats write from the same call must have rolled back with the failed usage write")
}

// RecordRequestOutcome does not take UsageStore.mu: a request's write must not
// wait for a dashboard read in flight. Holding the read lock here stands in
// for a slow read.
func TestRecordRequestOutcome_DoesNotWaitForUsageReaders(t *testing.T) {
	sm, err := NewStoreManager(t.TempDir())
	require.NoError(t, err)
	defer sm.Close()

	usageStore := sm.Usage()
	usageStore.mu.RLock()
	defer usageStore.mu.RUnlock()

	done := make(chan error, 1)
	go func() {
		done <- RecordRequestOutcome(sm.Stats(), usageStore,
			&loadbalance.Service{Provider: "p1", Model: "m1", Active: true},
			&UsageRecord{ProviderUUID: "p1", ProviderName: "p1", Model: "m1", Scenario: "openai"})
	}()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("RecordRequestOutcome blocked behind a UsageStore reader")
	}
}

// RecordRequestOutcome runs concurrently with every other store operation
// that touches the same tables or locks, without errors (run under -race) and
// without losing or double-counting anything: every write ends up as one raw
// row, the rollup rebuilt afterwards agrees with the raw rows, and each
// service has its stats row. HydrateRules inserts the stats rows it does not
// find, for the same services the writers save, which is why the stats write
// still holds StatsStore.mu.
func TestRecordRequestOutcome_ConcurrentWithStoreOps(t *testing.T) {
	sm, err := NewStoreManager(t.TempDir())
	require.NoError(t, err)
	defer sm.Close()
	statsStore, usageStore := sm.Stats(), sm.Usage()

	const writers, perWriter = 8, 40
	now := time.Now().UTC()
	from, to := now.Add(-48*time.Hour), now.Add(time.Hour)

	var writes, ops sync.WaitGroup
	errs := make(chan error, writers*perWriter+64)
	for w := 0; w < writers; w++ {
		writes.Add(1)
		go func(w int) {
			defer writes.Done()
			for i := 0; i < perWriter; i++ {
				// A fresh service per write, so HydrateRules below keeps
				// finding stats rows missing that a writer is about to save.
				provider := fmt.Sprintf("p-%d-%d", w, i)
				service := &loadbalance.Service{Provider: provider, Model: "m", Active: true}
				service.RecordUsage(10, 20)
				usage := &UsageRecord{ProviderUUID: provider, ProviderName: provider, Model: "m", Scenario: "openai",
					RuleUUID: "rule-old", InputTokens: 10, OutputTokens: 20}
				if err := RecordRequestOutcome(statsStore, usageStore, service, usage); err != nil {
					errs <- fmt.Errorf("record %s: %w", provider, err)
				}
			}
		}(w)
	}

	stop := make(chan struct{})
	loop := func(name string, op func() error) {
		ops.Add(1)
		go func() {
			defer ops.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if err := op(); err != nil {
					errs <- fmt.Errorf("%s: %w", name, err)
					return
				}
			}
		}()
	}
	loop("HydrateRules", func() error {
		rule := typ.Rule{}
		for w := 0; w < writers; w++ {
			for i := 0; i < perWriter; i++ {
				rule.Services = append(rule.Services, &loadbalance.Service{Provider: fmt.Sprintf("p-%d-%d", w, i), Model: "m"})
			}
		}
		return statsStore.HydrateRules([]typ.Rule{rule})
	})
	loop("GetRecords", func() error {
		_, _, err := usageStore.GetRecords(from, to, nil, 50, 0)
		return err
	})
	loop("GetAggregatedStats", func() error {
		_, err := usageStore.GetAggregatedStats(UsageStatsQuery{GroupBy: "daily", StartTime: from, EndTime: to})
		return err
	})
	loop("GetPerformanceSummary", func() error {
		_, err := usageStore.GetPerformanceSummary(from, to, nil)
		return err
	})
	loop("AggregateToDaily", func() error {
		_, err := usageStore.AggregateToDaily(now)
		return err
	})
	loop("DeleteOlderThan", func() error {
		_, err := usageStore.DeleteOlderThan(now.Add(-30 * 24 * time.Hour))
		return err
	})
	loop("RenameRuleUUID", func() error {
		return usageStore.RenameRuleUUID("rule-old", "rule-new")
	})

	writes.Wait()
	close(stop)
	ops.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	var raw int64
	require.NoError(t, usageStore.db.Model(&UsageRecord{}).Count(&raw).Error)
	assert.EqualValues(t, writers*perWriter, raw)

	if _, err := usageStore.AggregateToDaily(now); err != nil {
		t.Fatal(err)
	}
	var hourly int64
	require.NoError(t, usageStore.db.Model(&UsageHourlyRecord{}).Select("COALESCE(SUM(request_count), 0)").Scan(&hourly).Error)
	assert.EqualValues(t, raw, hourly, "rollup rebuilt after the writes must count every raw row once")

	var statsRows int64
	require.NoError(t, statsStore.db.Model(&ServiceStatsRecord{}).Count(&statsRows).Error)
	assert.EqualValues(t, writers*perWriter, statsRows)
}
