package infer

import (
	"errors"
	"sync"
	"testing"
)

func TestVRAMBudget(t *testing.T) {
	b, err := NewVRAMBudget(1024, 128)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (CPUOptions{VRAM: b}).normalized(); err == nil {
		t.Fatal("accepted CPU budget")
	}
	free := uint64(2048)
	a := &deviceAccount{b, "0", func() uint64 { return free << 20 }}
	other := &deviceAccount{b, "1", a.freeBytes}
	if _, err := a.reserve(900, 128); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	weights, err := a.reserve(768, 128)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	leases := make(chan *reservation, 8)
	for range 8 {
		wg.Go(func() {
			l, err := a.contexts(1)
			if err == nil {
				leases <- l
			} else if !errors.Is(err, ErrBusy) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	close(leases)
	if len(leases) != 2 || a.status().Reserved != 1024 || other.status().Reserved != 0 {
		t.Fatal(a.status())
	}
	for l := range leases {
		l.release()
	}
	weights.release()
	if a.status().Reserved != 0 {
		t.Fatal(a.status())
	}
	for _, free = range []uint64{0, 127} {
		if _, err := a.contexts(1); !errors.Is(err, ErrBusy) {
			t.Fatal(err)
		}
	}
}

func TestSessionReservationLifetime(t *testing.T) {
	b, _ := NewVRAMBudget(1024, 128)
	a := &deviceAccount{b, "gpu", func() uint64 { return 1024 << 20 }}
	pool := &sessionPool{limit: 1, entries: map[string]*cacheEntry{}, create: func() cacheState {
		lease, err := a.contexts(1)
		if err != nil {
			t.Fatal(err)
		}
		return &llamaKV{lease: lease}
	}}
	for _, keep := range []bool{true, false, true} {
		key, _, err := pool.take("new", "alice")
		if err != nil {
			t.Fatal(err)
		}
		if a.status().Reserved != 128 {
			t.Fatal(a.status())
		}
		pool.release(key, keep)
		if (a.status().Reserved == 128) != keep {
			t.Fatal(a.status())
		}
	}
	pool.close()
	if a.status().Reserved != 0 {
		t.Fatal(a.status())
	}
}
