package infer

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"sync"
	"time"
)

const sessionHeader = "X-Tingly-Infer-Session"
const sessionTTL = 5 * time.Minute

var ErrStale = errors.New("session unknown or expired, retry with a new session")

// Session IDs are opaque capabilities, scoped to one loaded model and bearer.
// Automatic prefix entries use a separate pool and never publish a handle.
type sessionPool struct {
	minTokens             int
	hits, reused, written uint64
	ttl                   time.Duration
	mu                    sync.Mutex
	limit                 int
	entries               map[string]*cacheEntry
	create                func() cacheState
}

type cacheState interface {
	dispose()
	match([]int) int
	retained() int
}

type cacheEntry struct {
	hint      [32]byte
	discard   bool
	owner     [32]byte
	session   cacheState
	busy      bool
	idleSince time.Time
	timer     *time.Timer
}

func (p *sessionPool) take(key, auth string) (string, *cacheEntry, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	owner := sha256.Sum256([]byte(auth))
	if key != "new" {
		e := p.entries[key]
		if e == nil || e.owner != owner {
			return "", nil, ErrStale
		}
		if e.busy {
			return "", nil, errBusy
		}
		if time.Since(e.idleSince) >= p.idleTTL() {
			p.drop(key)
			return "", nil, ErrStale
		}
		e.timer.Stop()
		e.busy = true
		return key, e, nil
	}
	return p.createLocked(owner)
}

func (p *sessionPool) createLocked(owner [32]byte) (string, *cacheEntry, error) {
	if len(p.entries) >= p.limit {
		var oldest string
		for k, e := range p.entries {
			if !e.busy && (oldest == "" || e.idleSince.Before(p.entries[oldest].idleSince)) {
				oldest = k
			}
		}
		if oldest == "" {
			return "", nil, errBusy
		}
		p.drop(oldest)
	}
	key := rand.Text()
	e := &cacheEntry{owner: owner, session: p.create(), busy: true}
	p.entries[key] = e
	return key, e, nil
}

func (p *sessionPool) release(key string, keep bool) {
	p.finish(key, keep, nil)
}

func (p *sessionPool) finish(key string, keep bool, result *Result) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e := p.entries[key]
	if keep && result != nil {
		if result.CachedTokens > 0 {
			p.hits++
			p.reused += uint64(result.CachedTokens)
		}
		// Count only newly computed prompt positions retained by this lease.
		// Generated tokens never count as prompt writes, even if retained.
		if !e.discard && e.session != nil {
			result.CacheWriteTokens = max(0, min(result.PromptTokens, e.session.retained())-result.CachedTokens)
			p.written += uint64(result.CacheWriteTokens)
		}
	}
	if !keep || e.discard {
		p.drop(key)
		return
	}
	e.busy = false
	e.idleSince = time.Now()
	e.timer = time.AfterFunc(p.idleTTL(), func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.entries[key] == e && !e.busy && time.Since(e.idleSince) >= p.idleTTL() {
			p.drop(key)
		}
	})
}

func (p *sessionPool) drop(key string) {
	if t := p.entries[key].timer; t != nil {
		t.Stop()
	}
	if state := p.entries[key].session; state != nil {
		state.dispose()
	}
	delete(p.entries, key)
}

func (p *sessionPool) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for key := range p.entries {
		p.drop(key)
	}
}

func (p *sessionPool) idleTTL() time.Duration {
	if p.ttl == 0 {
		return sessionTTL
	}
	return p.ttl
}

func (p *sessionPool) forget(owner, key string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	e := p.entries[key]
	if e == nil || e.owner != sha256.Sum256([]byte(owner)) {
		return ErrStale
	}
	if e.busy {
		return ErrBusy
	}
	p.drop(key)
	if time.Since(e.idleSince) >= p.idleTTL() {
		return ErrStale
	}
	return nil
}
