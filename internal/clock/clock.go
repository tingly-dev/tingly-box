package clock

import (
	"sync/atomic"
	"time"
)

// nowFn is the time source for all time-based logic in tingly-box that needs
// deterministic control in tests/simulation. Production uses time.Now.
// This includes: circuit breaker timing, health monitor recovery windows,
// and affinity TTL bookkeeping. A single shared source ensures all three
// advance together in the simulator.
//
// It is atomic because background goroutines (e.g. the limits registry
// sweeper started by NewServer) read it while a later test swaps it; a plain
// variable made `go test -race` fail depending on test order.
var nowFn atomic.Pointer[func() time.Time]

func init() {
	fn := time.Now
	nowFn.Store(&fn)
}

// Now returns the current time. In production this is time.Now; in tests
// and the LB harness simulator it can be overridden via SetClock.
func Now() time.Time {
	return (*nowFn.Load())()
}

// SetClock installs fn as the time source and returns a restore function
// that reinstates the previous source. Intended for tests and the LB harness
// simulator only; callers must defer the returned restore to avoid leaking
// the fake clock into production paths. Safe to call while other goroutines
// call Now.
//
// Usage in lbsim:
//
//	restore := clock.SetClock(fakeClock.Now)
//	defer restore()
func SetClock(fn func() time.Time) (restore func()) {
	prev := nowFn.Swap(&fn)
	return func() { nowFn.Store(prev) }
}
