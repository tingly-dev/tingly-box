package project

import (
	"context"
	"sync"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// limiter bounds how many turns run at once and queues the rest in arrival
// order. The limit can change while turns run: raising it starts waiting
// turns at once; lowering it never stops a running turn, new turns just wait
// until fewer than the limit are running.
type limiter struct {
	mu      sync.Mutex
	limit   int // 0 or less: unlimited
	running int
	waiters []*waiter
	// onFree, when set, is called (in its own goroutine) after a release or a
	// raised limit leaves a slot free with nobody waiting for it.
	onFree func()
}

type waiter struct {
	id      string // the thread waiting
	granted chan struct{}
	ok      bool // set under limiter.mu when the slot was handed over
}

func newLimiter(limit int) *limiter { return &limiter{limit: limit} }

func (l *limiter) hasRoomLocked() bool { return l.limit <= 0 || l.running < l.limit }

// wakeLocked hands free slots to waiting turns, oldest first.
func (l *limiter) wakeLocked() {
	for len(l.waiters) > 0 && l.hasRoomLocked() {
		w := l.waiters[0]
		l.waiters = l.waiters[1:]
		w.ok = true
		l.running++
		close(w.granted)
	}
}

// acquire takes a slot for id, waiting its turn behind earlier callers.
// onWait, if set, runs once and only when there was no free slot, before it
// blocks. It returns ctx's error, holding no slot, when ctx ends first.
func (l *limiter) acquire(ctx context.Context, id string, onWait func()) error {
	l.mu.Lock()
	if len(l.waiters) == 0 && l.hasRoomLocked() {
		l.running++
		l.mu.Unlock()
		return nil
	}
	w := &waiter{id: id, granted: make(chan struct{})}
	l.waiters = append(l.waiters, w)
	l.mu.Unlock()
	if onWait != nil {
		onWait()
	}
	select {
	case <-w.granted:
		return nil
	case <-ctx.Done():
	}
	l.mu.Lock()
	if w.ok {
		// Granted in the same instant: give the slot straight back.
		l.running--
		l.wakeLocked()
		l.mu.Unlock()
		return ctx.Err()
	}
	for i, x := range l.waiters {
		if x == w {
			l.waiters = append(l.waiters[:i], l.waiters[i+1:]...)
			break
		}
	}
	l.mu.Unlock()
	return ctx.Err()
}

// release frees a slot taken by acquire.
func (l *limiter) release() {
	l.mu.Lock()
	if l.running > 0 {
		l.running--
	}
	l.wakeLocked()
	l.notifyFreeLocked()
	l.mu.Unlock()
}

// notifyFreeLocked calls onFree when a slot is free and nobody waits.
func (l *limiter) notifyFreeLocked() {
	if l.onFree != nil && len(l.waiters) == 0 && l.hasRoomLocked() {
		go l.onFree()
	}
}

// setLimit changes the limit; 0 or less is unlimited.
func (l *limiter) setLimit(n int) {
	l.mu.Lock()
	l.limit = n
	l.wakeLocked()
	l.notifyFreeLocked()
	l.mu.Unlock()
}

// unlimitedSlots is what free reports without a limit.
const unlimitedSlots = 1 << 20

// free is how many more turns could start now without waiting: none while
// turns wait, unlimited (a large number) without a limit.
func (l *limiter) free() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.limit <= 0 {
		return unlimitedSlots
	}
	if len(l.waiters) > 0 || l.running >= l.limit {
		return 0
	}
	return l.limit - l.running
}

// counts reports the running and waiting turns.
func (l *limiter) counts() (running, waiting int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.running, len(l.waiters)
}

// Place is where a waiting turn stands: Position is 1 for the next to start.
type Place = db.ThreadQueue

// place reports where id waits, or false if it is not waiting.
func (l *limiter) place(id string) (Place, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, w := range l.waiters {
		if w.id == id {
			return Place{Position: i + 1, Waiting: len(l.waiters), Running: l.running, Limit: l.limit}, true
		}
	}
	return Place{}, false
}
