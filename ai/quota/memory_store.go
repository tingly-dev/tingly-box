package quota

import (
	"context"
	"sort"
	"sync"
	"time"
)

// MemoryStore is an in-process Store and HistoryStore, for tests and callers
// that have no database. It applies LatestAfterSave and the history rules
// like a persistent store and hands out copies, so callers cannot change what
// it holds. History is never compacted.
type MemoryStore struct {
	mu      sync.RWMutex
	latest  map[string]*ProviderUsage
	history []HistorySample
}

var (
	_ Store        = (*MemoryStore)(nil)
	_ HistoryStore = (*MemoryStore)(nil)
)

// NewMemoryStore returns an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{latest: make(map[string]*ProviderUsage)}
}

func (s *MemoryStore) Save(_ context.Context, usage *ProviderUsage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := cloneUsage(usage)
	next.NormalizeWindows()
	s.latest[usage.ProviderUUID] = LatestAfterSave(s.latest[usage.ProviderUUID], next)
	s.history = append(s.history, HistorySample{ID: uint(len(s.history) + 1), Usage: cloneUsage(next)})
	return nil
}

// History returns saved snapshots newest first, filtered and limited as
// HistoryQuery describes.
func (s *MemoryStore) History(_ context.Context, query HistoryQuery) ([]*ProviderUsage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var matched []HistorySample
	for _, sample := range s.history {
		u := sample.Usage
		if query.ProviderUUID != "" && u.ProviderUUID != query.ProviderUUID {
			continue
		}
		if query.StartTime != nil && u.FetchedAt.Unix() < query.StartTime.Unix() {
			continue
		}
		if query.EndTime != nil && u.FetchedAt.Unix() >= query.EndTime.Unix() {
			continue
		}
		matched = append(matched, sample)
	}
	sort.SliceStable(matched, func(i, j int) bool {
		a, b := matched[i].Usage.FetchedAt.Unix(), matched[j].Usage.FetchedAt.Unix()
		return a < b || (a == b && matched[i].ID < matched[j].ID)
	})
	var keep map[uint]bool
	if query.Daily {
		keep = DailyExtremeIDs(matched, time.Local)
	}
	limit := query.EffectiveLimit()
	usages := make([]*ProviderUsage, 0, min(limit, len(matched)))
	for i := len(matched) - 1; i >= 0 && len(usages) < limit; i-- {
		if keep == nil || keep[matched[i].ID] {
			usages = append(usages, cloneUsage(matched[i].Usage))
		}
	}
	return usages, nil
}

func (s *MemoryStore) Get(_ context.Context, providerUUID string) (*ProviderUsage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	usage, ok := s.latest[providerUUID]
	if !ok {
		return nil, ErrUsageNotFound
	}
	return cloneUsage(usage), nil
}

func (s *MemoryStore) List(context.Context) ([]*ProviderUsage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	usages := make([]*ProviderUsage, 0, len(s.latest))
	for _, usage := range s.latest {
		usages = append(usages, cloneUsage(usage))
	}
	return usages, nil
}

func (s *MemoryStore) Delete(_ context.Context, providerUUID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.latest, providerUUID)
	return nil
}

func (s *MemoryStore) CleanupExpired(context.Context) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	var removed int64
	for uuid, usage := range s.latest {
		if usage.ExpiresAt.Before(now) {
			delete(s.latest, uuid)
			removed++
		}
	}
	return removed, nil
}

func (s *MemoryStore) Close() error { return nil }

// cloneUsage copies usage deep enough that annotating or editing the copy
// (Manager sets Freshness and Backoff on what it reads) leaves the original
// alone.
func cloneUsage(usage *ProviderUsage) *ProviderUsage {
	c := *usage
	if usage.Windows != nil {
		c.Windows = make([]*UsageWindow, len(usage.Windows))
		for i, w := range usage.Windows {
			if w != nil {
				wc := *w
				c.Windows[i] = &wc
			}
		}
	}
	if usage.Breakdowns != nil {
		c.Breakdowns = make([]*UsageBreakdown, len(usage.Breakdowns))
		for i, b := range usage.Breakdowns {
			if b != nil {
				bc := *b
				c.Breakdowns[i] = &bc
			}
		}
	}
	if usage.Cost != nil {
		cc := *usage.Cost
		c.Cost = &cc
	}
	if usage.Account != nil {
		ac := *usage.Account
		c.Account = &ac
	}
	return &c
}
