package toolengine

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// fakeClock is read by the sweeper goroutine, so it is atomic.
type fakeClock struct{ t atomic.Int64 }

func newFakeClock() *fakeClock {
	c := &fakeClock{}
	c.t.Store(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).UnixNano())
	return c
}

func (c *fakeClock) now() time.Time          { return time.Unix(0, c.t.Load()) }
func (c *fakeClock) advance(d time.Duration) { c.t.Add(int64(d)) }

func newTestContinuationStore(clock *fakeClock, maxEntries int) *continuationStore {
	store := newContinuationStore()
	store.now = clock.now
	store.maxEntries = maxEntries
	// Tests drive sweep() themselves; keep the background ticker out of the way.
	store.sweepInterval = time.Hour
	return store
}

// A round whose follow-up never arrives is dropped by the sweep once its TTL
// passes, without anyone touching its key again.
func TestContinuationStoreSweepDropsExpired(t *testing.T) {
	clock := newFakeClock()
	store := newTestContinuationStore(clock, 10)

	store.put("old", "segment")
	clock.advance(continuationTTL / 2)
	store.put("fresh", "segment")

	clock.advance(continuationTTL/2 + time.Second)
	require.True(t, store.sweep(), "a live entry keeps the sweeper running")
	require.Equal(t, 1, store.len())
	_, ok := store.pop("old")
	require.False(t, ok)
	_, ok = store.pop("fresh")
	require.True(t, ok)

	require.False(t, store.sweep(), "an empty store stops the sweeper")
}

func TestContinuationStoreExpiredEntryIsNotResumed(t *testing.T) {
	clock := newFakeClock()
	store := newTestContinuationStore(clock, 10)

	store.put("key", "segment")
	clock.advance(continuationTTL + time.Second)
	_, ok := store.popAnswered("key", nil)
	require.False(t, ok)
	require.Equal(t, 0, store.len(), "the expired entry is removed on access")
}

func TestContinuationStoreCapEvictsOldest(t *testing.T) {
	clock := newFakeClock()
	store := newTestContinuationStore(clock, 3)

	for i := range 3 {
		store.put(fmt.Sprintf("k%d", i), i)
		clock.advance(time.Second)
	}
	store.put("k3", 3)
	require.Equal(t, 3, store.len())
	_, ok := store.pop("k0")
	require.False(t, ok, "the oldest entry is evicted at the cap")
	for _, key := range []string{"k1", "k2", "k3"} {
		_, ok := store.pop(key)
		require.True(t, ok, key)
	}
}

// At the cap, expired entries go first, so no live round is evicted while a
// dead one still holds a slot.
func TestContinuationStoreCapPrefersExpired(t *testing.T) {
	clock := newFakeClock()
	store := newTestContinuationStore(clock, 2)

	store.put("expired", "segment")
	clock.advance(continuationTTL)
	store.put("live", "segment")
	clock.advance(time.Second)
	store.put("new", "segment")

	require.Equal(t, 2, store.len())
	_, ok := store.pop("live")
	require.True(t, ok)
	_, ok = store.pop("new")
	require.True(t, ok)
}

// Replacing an existing key at the cap evicts nothing.
func TestContinuationStoreCapReplaceKeepsOthers(t *testing.T) {
	clock := newFakeClock()
	store := newTestContinuationStore(clock, 2)

	store.put("a", 1)
	store.put("b", 2)
	store.put("a", 3)
	require.Equal(t, 2, store.len())
	seg, ok := store.pop("a")
	require.True(t, ok)
	require.Equal(t, 3, seg)
	_, ok = store.pop("b")
	require.True(t, ok)
}

// The background sweeper empties an abandoned store on its own and exits;
// the next put starts it again.
func TestContinuationStoreBackgroundSweeper(t *testing.T) {
	clock := newFakeClock()
	store := newTestContinuationStore(clock, 10)
	store.sweepInterval = 5 * time.Millisecond

	sweeping := func() bool {
		store.mu.Lock()
		defer store.mu.Unlock()
		return store.sweeping
	}

	for round := range 2 {
		store.put("abandoned", "segment")
		require.True(t, sweeping(), "round %d: put starts the sweeper", round)
		clock.advance(continuationTTL + time.Second)
		require.Eventually(t, func() bool { return store.len() == 0 && !sweeping() },
			time.Second, time.Millisecond, "round %d: sweeper drops the entry and exits", round)
	}
}
