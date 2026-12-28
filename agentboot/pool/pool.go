// Package pool holds at most one [agentboot.PersistentSession] per
// caller-defined key, evicting by capacity (LRU) and by idle timeout.
//
// It lives apart from the agentboot root package because pooling is a
// distinct concern from the process/protocol lifecycle Runner and
// PersistentSession own: a Pool only ever calls the public
// PersistentSession interface (Status/Close), never anything about how the
// underlying process runs. See .design/agentboot-runtime.md §1.
package pool

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot"
)

// Sentinel errors returned by [Pool.Open].
var (
	// ErrKeyAlreadyOpen is returned when key already has a live
	// (non-terminated) session registered. Callers must Acquire first and
	// reuse it instead of calling Open again.
	ErrKeyAlreadyOpen = errors.New("agentboot/pool: key already open")

	// ErrFull is returned when the pool is at MaxSessions capacity and
	// every resident session is Running (mid-turn), so none can be safely
	// evicted to make room. The caller decides the fallback (e.g. run this
	// turn as a one-shot agentboot.Runner.Execute instead).
	ErrFull = errors.New("agentboot/pool: at capacity, no idle session to evict")
)

// DefaultIdleTimeout is the idle window a host can adopt when it has no
// better number: half an hour. Long enough that a person coming back to a
// thread in the same sitting still finds a warm process (and the hour-long
// prompt cache half warm), short enough that a desk full of finished threads
// does not keep a Claude Code process per thread for most of an hour. Pool
// itself applies no default: a zero IdleTimeout disables idle eviction.
const DefaultIdleTimeout = 30 * time.Minute

// Config controls a [Pool]'s capacity and idle-eviction policy.
type Config struct {
	// MaxSessions caps how many PersistentSessions the pool holds
	// concurrently. Open evicts the least-recently-touched Idle entry to
	// make room when at capacity. Zero or negative means unlimited.
	MaxSessions int

	// IdleTimeout closes and evicts a session that has been Idle (per
	// Status, not merely un-Touch-ed) for at least this long since its last
	// Touch. Zero or negative disables idle eviction.
	IdleTimeout time.Duration

	// Hold, if set, vets every entry the pool is about to close for being
	// idle or to make room: a session it reports true for is kept, and its
	// idle clock restarts (so it gets a whole IdleTimeout after Hold stops
	// reporting true). It is called with key only, never with the pool's lock
	// held, so it may be slow and may call back into the pool. It answers
	// "does something outside the session still depend on it?", which the
	// session's own Status cannot say: for example a coordinator that sits
	// Idle while the threads it started work.
	Hold func(key string) bool

	// SweepInterval is how often the idle sweep runs. Left zero with
	// IdleTimeout > 0, it defaults to IdleTimeout/4 (floored at 1s).
	SweepInterval time.Duration

	// CloseTimeout bounds how long a single eviction/close waits for the
	// session to shut down. The underlying process's own shutdown-grace/
	// Kill sequence still runs to completion independently of this
	// deadline. Defaults to 10s.
	CloseTimeout time.Duration
}

func normalizeConfig(cfg Config) Config {
	if cfg.CloseTimeout <= 0 {
		cfg.CloseTimeout = 10 * time.Second
	}
	if cfg.IdleTimeout > 0 && cfg.SweepInterval <= 0 {
		cfg.SweepInterval = cfg.IdleTimeout / 4
		if cfg.SweepInterval < time.Second {
			cfg.SweepInterval = time.Second
		}
	}
	return cfg
}

type entry struct {
	session      agentboot.PersistentSession
	lastActivity time.Time
	// held records that the idle sweep last saw Hold keep this entry. The
	// sweep then asks Hold on every pass, not only once the entry has
	// expired, so it sees the hold end within one SweepInterval and restarts
	// the idle clock from there.
	held bool
}

// Pool holds at most one [agentboot.PersistentSession] per caller-defined
// key. The caller decides what a key means (the engine keys it by session
// id).
//
// Pool never evicts a Running session (a turn in flight): capacity eviction
// only considers Idle entries, and the idle sweep only ever inspects Idle
// entries by construction. A pool at capacity with every entry Running
// returns ErrFull from Open rather than force-closing an active turn.
//
// Pool does not itself watch a session's Events() or drive Touch — callers
// call Touch when a turn completes (TurnCompleteEvent), and should
// Acquire/CloseAndRemove/Remove in response to a SessionStateEvent so the
// pool's bookkeeping never gets out of sync with a session that terminated
// on its own (e.g. a crash).
type Pool struct {
	cfg Config

	mu      sync.Mutex
	entries map[string]*entry
	// reserved is room claimed by Reserve for a session not yet opened; it
	// counts toward MaxSessions.
	reserved map[string]struct{}

	stopOnce sync.Once
	stopCh   chan struct{}
	wg       sync.WaitGroup
}

// New creates a Pool and, if cfg.IdleTimeout > 0, starts its background
// idle sweep. Call Shutdown to stop the sweep and close every resident
// session.
func New(cfg Config) *Pool {
	cfg = normalizeConfig(cfg)
	p := &Pool{
		cfg:      cfg,
		entries:  make(map[string]*entry),
		reserved: make(map[string]struct{}),
		stopCh:   make(chan struct{}),
	}
	if cfg.IdleTimeout > 0 {
		p.wg.Add(1)
		go p.sweepLoop()
	}
	return p
}

// Acquire returns the live session registered for key, if any. A session
// observed to have reached SessionStateTerminated is treated as absent (and
// its bookkeeping dropped) — the caller should Open a fresh one.
func (p *Pool) Acquire(key string) (agentboot.PersistentSession, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e, ok := p.entries[key]
	if !ok {
		return nil, false
	}
	if e.session.Status() == agentboot.SessionStateTerminated {
		delete(p.entries, key)
		return nil, false
	}
	return e.session, true
}

// Touch refreshes key's last-activity time for LRU/idle-timeout purposes.
// Callers call this when a turn completes (a TurnCompleteEvent), not on
// every Send — idle time is measured from when a session actually went
// idle, not from when it was last asked to do something.
func (p *Pool) Touch(key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if e, ok := p.entries[key]; ok {
		e.lastActivity = time.Now()
	}
}

// Open registers session under key. Returns ErrKeyAlreadyOpen if key
// already has a live session. A key with room reserved (Reserve) takes it.
// Otherwise, if the pool is at MaxSessions capacity, the
// least-recently-touched Idle entry (excluding key) is closed and evicted
// first to make room; if no entry is safely evictable (every resident
// session is Running), Open returns ErrFull and session is not registered.
func (p *Pool) Open(ctx context.Context, key string, session agentboot.PersistentSession) error {
	p.mu.Lock()
	if _, ok := p.reserved[key]; ok {
		delete(p.reserved, key)
		if existing, ok := p.entries[key]; ok && existing.session.Status() != agentboot.SessionStateTerminated {
			p.mu.Unlock()
			return ErrKeyAlreadyOpen
		}
		p.entries[key] = &entry{session: session, lastActivity: time.Now()}
		p.mu.Unlock()
		return nil
	}
	p.mu.Unlock()
	return p.makeRoom(ctx, key, func() { p.entries[key] = &entry{session: session, lastActivity: time.Now()} })
}

// Reserve claims room for key before its session exists, so a caller can
// learn the pool is full before it launches a process, rather than after the
// process has already taken the work (and an agent session id) it was given.
// The next Open of key fills the reservation; Unreserve gives it back. It
// evicts like Open and returns ErrFull or ErrKeyAlreadyOpen as Open does.
func (p *Pool) Reserve(ctx context.Context, key string) error {
	return p.makeRoom(ctx, key, func() { p.reserved[key] = struct{}{} })
}

// Unreserve gives back room Reserve claimed for key and Open did not take.
func (p *Pool) Unreserve(key string) {
	p.mu.Lock()
	delete(p.reserved, key)
	p.mu.Unlock()
}

// makeRoom runs place under p.mu once the pool has room for key, evicting the
// least-recently-touched Idle entry Hold does not keep if it must.
func (p *Pool) makeRoom(ctx context.Context, key string, place func()) error {
	for {
		p.mu.Lock()
		if p.takenLocked(key) {
			p.mu.Unlock()
			return ErrKeyAlreadyOpen
		}
		if p.cfg.MaxSessions <= 0 || len(p.entries)+len(p.reserved) < p.cfg.MaxSessions {
			place()
			p.mu.Unlock()
			return nil
		}
		candidates := p.idleByAgeLocked(key)
		p.mu.Unlock()

		victim := p.firstUnheld(candidates)
		if victim == nil {
			return ErrFull
		}

		p.mu.Lock()
		// The pool moved while Hold ran: look again rather than evict a
		// session that has since started a turn or gone.
		if p.entries[victim.key] != victim.e || victim.e.session.Status() != agentboot.SessionStateIdle {
			p.mu.Unlock()
			continue
		}
		if p.takenLocked(key) {
			p.mu.Unlock()
			return ErrKeyAlreadyOpen
		}
		delete(p.entries, victim.key)
		place()
		p.mu.Unlock()

		_ = p.closeEntry(ctx, victim.e)
		return nil
	}
}

// takenLocked reports whether key has a live session or reserved room.
// Caller holds p.mu.
func (p *Pool) takenLocked(key string) bool {
	if _, ok := p.reserved[key]; ok {
		return true
	}
	existing, ok := p.entries[key]
	return ok && existing.session.Status() != agentboot.SessionStateTerminated
}

type candidate struct {
	key string
	e   *entry
	// wasHeld is e.held read under p.mu, for use after the lock is dropped.
	wasHeld bool
}

// idleByAgeLocked lists the Idle entries other than excludeKey, least
// recently touched first. Caller holds p.mu.
func (p *Pool) idleByAgeLocked(excludeKey string) []candidate {
	var out []candidate
	for k, e := range p.entries {
		if k != excludeKey && e.session.Status() == agentboot.SessionStateIdle {
			out = append(out, candidate{key: k, e: e})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].e.lastActivity.Before(out[j].e.lastActivity) })
	return out
}

// firstUnheld returns the first candidate Hold does not keep, or nil. Call
// it without p.mu.
func (p *Pool) firstUnheld(candidates []candidate) *candidate {
	for i := range candidates {
		if p.cfg.Hold == nil || !p.cfg.Hold(candidates[i].key) {
			return &candidates[i]
		}
	}
	return nil
}

// CloseAndRemove closes key's session (if any) and removes it from the
// pool. A no-op if key isn't registered.
func (p *Pool) CloseAndRemove(ctx context.Context, key string) error {
	p.mu.Lock()
	e, ok := p.entries[key]
	if ok {
		delete(p.entries, key)
	}
	p.mu.Unlock()
	if !ok {
		return nil
	}
	if err := p.closeEntry(ctx, e); err != nil {
		// Retain a handle to a process whose termination could not be confirmed.
		p.mu.Lock()
		if _, exists := p.entries[key]; !exists {
			p.entries[key] = e
		}
		p.mu.Unlock()
		return err
	}
	return nil
}

// Remove drops key's bookkeeping without calling Close — for a session the
// caller already knows has terminated on its own (e.g. it observed
// SessionStateEvent{Terminated} from a crash) and does not want re-closed.
func (p *Pool) Remove(key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.entries, key)
}

// Len reports how many sessions are currently resident.
func (p *Pool) Len() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.entries)
}

func (p *Pool) closeEntry(ctx context.Context, e *entry) error {
	closeCtx, cancel := context.WithTimeout(ctx, p.cfg.CloseTimeout)
	defer cancel()
	return e.session.Close(closeCtx)
}

func (p *Pool) sweepLoop() {
	defer p.wg.Done()
	ticker := time.NewTicker(p.cfg.SweepInterval)
	defer ticker.Stop()
	for {
		select {
		case <-p.stopCh:
			return
		case <-ticker.C:
			p.sweepIdle()
		}
	}
}

func (p *Pool) sweepIdle() {
	cutoff := time.Now().Add(-p.cfg.IdleTimeout)

	p.mu.Lock()
	// Expired entries, plus entries a previous sweep saw held: those are
	// asked again every pass so the end of a hold is noticed promptly.
	var due []candidate
	for k, e := range p.entries {
		if e.session.Status() == agentboot.SessionStateIdle && (e.held || e.lastActivity.Before(cutoff)) {
			due = append(due, candidate{key: k, e: e, wasHeld: e.held})
		}
	}
	p.mu.Unlock()

	// Hold runs outside the lock; the entry is checked again before it goes.
	var held, released, victims []candidate
	for _, c := range due {
		switch {
		case p.cfg.Hold != nil && p.cfg.Hold(c.key):
			held = append(held, c)
		case c.wasHeld:
			released = append(released, c)
		default:
			victims = append(victims, c)
		}
	}

	p.mu.Lock()
	// A held session counts as active, and the end of a hold starts a whole
	// idle window: both restart the clock, timed after Hold answered.
	now := time.Now()
	for _, c := range held {
		if p.entries[c.key] == c.e {
			c.e.lastActivity, c.e.held = now, true
		}
	}
	for _, c := range released {
		if p.entries[c.key] == c.e {
			c.e.lastActivity, c.e.held = now, false
		}
	}
	var closing []candidate
	for _, c := range victims {
		if p.entries[c.key] == c.e && c.e.session.Status() == agentboot.SessionStateIdle && c.e.lastActivity.Before(cutoff) {
			delete(p.entries, c.key)
			closing = append(closing, c)
		}
	}
	p.mu.Unlock()

	for _, c := range closing {
		_ = p.closeEntry(context.Background(), c.e)
	}
}

// CloseAllWhere closes and removes every session whose key satisfies match,
// concurrently, waiting for them all to finish or ctx to be canceled.
// Returns the number of sessions matched (closing itself is best-effort,
// like CloseAndRemove/Shutdown — an error from one session's Close does not
// stop the others or get reported here).
//
// This is the caller's tool for invalidating every session tied to some
// piece of the key it constructed — e.g. every session for one bot, when
// that bot's persistent-session setting is turned off or the bot stops.
// Pool has no notion of what a key means, so it cannot do this on its own.
func (p *Pool) CloseAllWhere(ctx context.Context, match func(key string) bool) int {
	p.mu.Lock()
	var matched []*entry
	for k, e := range p.entries {
		if match(k) {
			matched = append(matched, e)
			delete(p.entries, k)
		}
	}
	p.mu.Unlock()

	var wg sync.WaitGroup
	for _, e := range matched {
		wg.Add(1)
		go func(e *entry) {
			defer wg.Done()
			_ = p.closeEntry(ctx, e)
		}(e)
	}
	wg.Wait()
	return len(matched)
}

// Shutdown stops the idle sweep and closes every resident session,
// concurrently, waiting for all of them to finish or ctx to be canceled.
func (p *Pool) Shutdown(ctx context.Context) {
	p.stopOnce.Do(func() { close(p.stopCh) })
	p.wg.Wait()

	p.mu.Lock()
	entries := p.entries
	p.entries = make(map[string]*entry)
	p.mu.Unlock()

	var wg sync.WaitGroup
	for _, e := range entries {
		wg.Add(1)
		go func(e *entry) {
			defer wg.Done()
			_ = p.closeEntry(ctx, e)
		}(e)
	}
	wg.Wait()
}
