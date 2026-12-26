package db

import (
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/internal/loadbalance"
)

// BenchmarkRecordRequestOutcome_Concurrent measures the per-request write
// every proxied request ends in (ProtocolHandler.persistRequestOutcome) with
// 1, 8 and 32 requests finishing at once, on StoreManager's shared
// connection as in production. Each writer has its own service, as distinct
// provider:model pairs would; ns/op is wall time per write across all
// writers, p50/p99 are one write's latency.
//
// The "+reader" variants run a dashboard read loop (GetRecords, which holds
// UsageStore.mu.RLock) beside the writers, the case where a write that takes
// UsageStore.mu waits for readers.
//
// Run: go test ./internal/db/ -run '^$' -bench RecordRequestOutcome_Concurrent -benchtime 2000x
func BenchmarkRecordRequestOutcome_Concurrent(b *testing.B) {
	for _, reader := range []bool{false, true} {
		for _, writers := range []int{1, 8, 32} {
			name := fmt.Sprintf("writers=%d", writers)
			if reader {
				name += "+reader"
			}
			b.Run(name, func(b *testing.B) { benchRecordOutcome(b, writers, reader) })
		}
	}
}

func benchRecordOutcome(b *testing.B, writers int, reader bool) {
	sm, err := NewStoreManager(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = sm.Close() })
	stats, usage := sm.Stats(), sm.Usage()

	services := make([]*loadbalance.Service, writers)
	for w := range services {
		services[w] = &loadbalance.Service{Provider: fmt.Sprintf("bench-provider-%d", w), Model: "bench-model", Weight: 1, Active: true}
	}
	// Seed enough rows that the reader's page and count do real work.
	for i := 0; i < 2000; i++ {
		if err := RecordRequestOutcome(stats, usage, services[i%writers], benchUsageRecord(i%writers)); err != nil {
			b.Fatal(err)
		}
	}

	stop := make(chan struct{})
	var readerDone sync.WaitGroup
	if reader {
		readerDone.Add(1)
		go func() {
			defer readerDone.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if _, _, err := usage.GetRecords(time.Time{}, time.Now().Add(time.Hour), nil, 500, 0); err != nil {
					b.Error(err)
					return
				}
			}
		}()
	}

	var next atomic.Int64
	latencies := make([][]time.Duration, writers)
	var wg sync.WaitGroup
	b.ResetTimer()
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for next.Add(1) <= int64(b.N) {
				services[w].RecordUsage(10, 20)
				start := time.Now()
				if err := RecordRequestOutcome(stats, usage, services[w], benchUsageRecord(w)); err != nil {
					b.Error(err)
					return
				}
				latencies[w] = append(latencies[w], time.Since(start))
			}
		}(w)
	}
	wg.Wait()
	b.StopTimer()
	close(stop)
	readerDone.Wait()

	all := slices.Concat(latencies...)
	if len(all) == 0 {
		return
	}
	slices.Sort(all)
	b.ReportMetric(float64(all[len(all)/2].Microseconds()), "p50-µs")
	b.ReportMetric(float64(all[len(all)*99/100].Microseconds()), "p99-µs")
}

func benchUsageRecord(w int) *UsageRecord {
	return &UsageRecord{
		ProviderUUID: fmt.Sprintf("bench-provider-%d", w),
		ProviderName: "bench-provider",
		Model:        "bench-model",
		Scenario:     "openai",
		RuleUUID:     "bench-rule",
		UserID:       DefaultAdminUserID,
		RequestModel: "bench-model",
		Timestamp:    time.Now(),
		InputTokens:  10,
		OutputTokens: 20,
		Status:       "success",
		LatencyMs:    120,
	}
}
