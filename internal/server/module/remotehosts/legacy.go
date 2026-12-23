package remotehosts

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"
)

// A remote tingly-box from before every Projects route moved under
// /api/v1/projects serves threads at /api/v1/threads…. The gateway always
// speaks the current paths to the page and, for such a host, sends thread
// requests to the old ones. Whether a host is old is probed and remembered
// for a while: a host can be upgraded behind a live tunnel.

const (
	threadsPrefix       = "/api/v1/projects/threads"
	legacyThreadsPrefix = "/api/v1/threads"
	legacyProbeTTL      = time.Minute
)

type legacyState struct {
	old bool
	at  time.Time
}

type legacyHosts struct {
	mu    sync.Mutex
	hosts map[string]legacyState
}

// remotePath is p as host serves it.
func (h *Handler) remotePath(ctx context.Context, host, p string) string {
	if p != threadsPrefix && !strings.HasPrefix(p, threadsPrefix+"/") {
		return p
	}
	if h.isLegacy(ctx, host) {
		return legacyThreadsPrefix + strings.TrimPrefix(p, threadsPrefix)
	}
	return p
}

// isLegacy asks host for a thread route only the current layout has: a 404
// means the old one. Anything else (an error, a 5xx) is not an answer and is
// not remembered; the current layout is assumed.
func (h *Handler) isLegacy(ctx context.Context, host string) bool {
	h.legacy.mu.Lock()
	st, ok := h.legacy.hosts[host]
	h.legacy.mu.Unlock()
	if ok && time.Since(st.at) < legacyProbeTTL {
		return st.old
	}
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	resp, err := h.mgr.RoundTrip(pctx, host, http.MethodGet, threadsPrefix+"/permission-modes", "", http.Header{"Accept": {"application/json"}}, nil, 0)
	if err != nil {
		return false
	}
	resp.Body.Close()
	var old bool
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		old = true
	default:
		return false
	}
	h.legacy.mu.Lock()
	if h.legacy.hosts == nil {
		h.legacy.hosts = map[string]legacyState{}
	}
	h.legacy.hosts[host] = legacyState{old: old, at: time.Now()}
	h.legacy.mu.Unlock()
	return old
}
