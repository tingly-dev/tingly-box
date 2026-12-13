package infer

import (
	"crypto/sha256"
	"strings"
	"time"
)

// PrefixKey is supplied by a trusted caller. Scope defines the entire sharing
// boundary. SessionID is an optional affinity hint, never an authorization key.
// Callers requiring session isolation must include it in their opaque Scope.
type PrefixKey struct {
	Scope     string
	SessionID string
}

type PrefixStats struct {
	Slots         int    `json:"slots"`
	Entries       int    `json:"entries"`
	MinTokens     int    `json:"min_tokens"`
	Hits          uint64 `json:"hits"`
	WrittenTokens uint64 `json:"written_tokens"`
	ReusedTokens  uint64 `json:"reused_tokens"`
}

// Reuse the explicit session lifecycle in a separate pool so that automatic
// admissions cannot evict client-held handles.
func (e *endpoint) initCaches(o CPUOptions, create func() cacheState) {
	pool := func(limit int) *sessionPool {
		if limit == 0 {
			return nil
		}
		return &sessionPool{limit: limit, ttl: o.SessionTTL, entries: make(map[string]*cacheEntry), create: create}
	}
	e.sessions = pool(o.Sessions)
	e.prefixes = pool(o.PrefixSlots)
	if e.prefixes != nil {
		e.prefixes.minTokens = o.MinPrefixTokens
	}
}

func (e *endpoint) closeCaches() {
	if e.sessions != nil {
		e.sessions.close()
	}
	if e.prefixes != nil {
		e.prefixes.close()
	}
}

// Always recompute the last input position to obtain logits.
func reusablePrefix[A, B ~int | ~int32](cached []A, prompt []B) int {
	n := 0
	for n < len(cached) && n < len(prompt)-1 && int(cached[n]) == int(prompt[n]) {
		n++
	}
	return n
}

func (p *sessionPool) takePrefix(key PrefixKey, ids []int) (string, cacheState) {
	if strings.TrimSpace(key.Scope) == "" || len(ids) <= p.minTokens {
		return "", nil
	}
	owner := sha256.Sum256([]byte(key.Scope))
	hint := sha256.Sum256([]byte(key.SessionID))
	p.mu.Lock()
	defer p.mu.Unlock()
	var best string
	var matched int
	var affinity bool
	for k, e := range p.entries {
		if e.busy {
			continue
		}
		if time.Since(e.idleSince) >= p.idleTTL() {
			p.drop(k)
			continue
		}
		if e.owner != owner {
			continue
		}
		n := e.session.match(ids)
		same := key.SessionID != "" && hint == e.hint
		if n >= p.minTokens && (n > matched || n == matched && same && !affinity) {
			best, matched, affinity = k, n, same
		}
	}
	if best != "" {
		e := p.entries[best]
		e.timer.Stop()
		e.busy = true
		e.hint = hint
		return best, e.session
	}
	k, e, err := p.createLocked(owner)
	if err != nil {
		// All entries are busy. Use the ordinary decode path.
		return "", nil
	}
	e.hint = hint
	return k, e.session
}

// ForgetPrefixes invalidates automatic entries for one caller-defined scope.
// Leased entries are disposed when their current generation finishes.
func (r *Runtime) ForgetPrefixes(scope string) error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return ErrClosed
	}
	p := r.ep.prefixes
	if p == nil {
		return ErrUnsupported
	}
	owner := sha256.Sum256([]byte(scope))
	p.mu.Lock()
	defer p.mu.Unlock()
	for k, e := range p.entries {
		if e.owner != owner {
			continue
		}
		if e.busy {
			e.discard = true
		} else {
			p.drop(k)
		}
	}
	return nil
}
