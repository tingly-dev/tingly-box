package infer

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"sync"
	"time"

	"github.com/townsendmerino/goinfer/decoder"
)

const sessionHeader = "X-Tingly-Infer-Session"
const sessionTTL = 5 * time.Minute

var errStale = errors.New("session unknown or expired, retry with a new session")

// Session IDs are opaque capabilities, scoped to one loaded model and bearer.
// No cache lookup or retention happens without an explicit client request.
type sessionPool struct {
	mu      sync.Mutex
	limit   int
	entries map[string]*cacheEntry
	create  func() *decoder.Session
}

type cacheEntry struct {
	owner     [32]byte
	session   *decoder.Session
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
			return "", nil, errStale
		}
		if e.busy {
			return "", nil, errBusy
		}
		if time.Since(e.idleSince) >= sessionTTL {
			p.drop(key)
			return "", nil, errStale
		}
		e.timer.Stop()
		e.busy = true
		return key, e, nil
	}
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
	key = rand.Text()
	e := &cacheEntry{owner: owner, session: p.create(), busy: true}
	p.entries[key] = e
	return key, e, nil
}

func (p *sessionPool) release(key string, keep bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e := p.entries[key]
	if !keep {
		p.drop(key)
		return
	}
	e.busy = false
	e.idleSince = time.Now()
	e.timer = time.AfterFunc(sessionTTL, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.entries[key] == e && !e.busy && time.Since(e.idleSince) >= sessionTTL {
			p.drop(key)
		}
	})
}

func (p *sessionPool) drop(key string) {
	if t := p.entries[key].timer; t != nil {
		t.Stop()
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
