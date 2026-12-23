package clock

import (
	"sync"
	"testing"
	"time"
)

// A background reader (e.g. a sweeper goroutine left by an earlier test) must
// not race with a test swapping the clock; run with -race.
func TestSetClockWhileReading(t *testing.T) {
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				_ = Now()
			}
		}
	}()

	fixed := time.Unix(42, 0)
	for i := 0; i < 1000; i++ {
		restore := SetClock(func() time.Time { return fixed })
		if got := Now(); !got.Equal(fixed) {
			t.Fatalf("Now() = %v, want %v", got, fixed)
		}
		restore()
	}
	close(stop)
	wg.Wait()

	if got := Now(); got.Equal(fixed) {
		t.Fatal("restore did not reinstate the real clock")
	}
}
