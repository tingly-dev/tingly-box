package infer

import (
	"context"
	"errors"
	"net/http"
	"sync"
)

// Backend is the native, transport-independent chat contract. Chat returns
// the complete result even when text and validated tool callbacks are used.
type Backend interface {
	ID() string
	Chat(context.Context, []Message, ChatOptions, func(string) error) (Result, error)
	Close() error
}

// Runtime shares admission between native and worker requests. Close drains
// callbacks before releasing model state. Call it outside a Chat callback.
type Runtime struct {
	id     string
	ep     *endpoint
	mu     sync.RWMutex
	closed bool
}

var _ Backend = (*Runtime)(nil)
var ErrClosed = errors.New("inference runtime closed")
var ErrBusy = errBusy

func (r *Runtime) ID() string { return r.id }
func (r *Runtime) Chat(ctx context.Context, msgs []Message, opt ChatOptions, emit func(string) error) (Result, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return Result{}, ErrClosed
	}
	if err := r.ep.acquire(ctx); err != nil {
		return Result{}, err
	}
	defer func() { <-r.ep.slots }()
	return r.ep.generate(ctx, msgs, opt, emit)
}

func (r *Runtime) Handler() http.Handler {
	h := modelHandler(map[string]*endpoint{r.id: r.ep})
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.RLock()
		defer r.mu.RUnlock()
		if r.closed {
			http.Error(w, ErrClosed.Error(), 503)
			return
		}
		h.ServeHTTP(w, req)
	})
}
func (r *Runtime) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil
	}
	r.closed = true
	return r.ep.close()
}

func Open(path string, opts CPUOptions) (*Runtime, error) {
	id, err := identifyCheckpoint(path, opts.Backend)
	if err != nil {
		return nil, err
	}
	ep, err := loadEndpoint(path, id, opts)
	if err != nil {
		return nil, err
	}
	return &Runtime{id: id, ep: ep}, nil
}

func loadEndpoint(path, id string, opts CPUOptions) (*endpoint, error) {
	if opts.Backend == "llama" {
		return loadLlama(path, id, opts)
	}
	if opts.Library != "" {
		return nil, errors.New("library requires llama backend")
	}
	m, err := loadCPU(path, id, opts)
	if err != nil {
		return nil, err
	}
	return m.endpoint, nil
}

// GPUOffload reports the selected llama device and requested layer budget.
// It does not measure per-tensor placement or physical memory residency.
func (r *Runtime) GPUOffload() (device string, layers int) {
	return r.ep.gpuDevice, r.ep.gpuLayers
}
