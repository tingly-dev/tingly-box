package design

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
)

var (
	ErrInvalid          = errors.New("design: invalid request")
	ErrNotFound         = errors.New("design: document not found")
	ErrConflict         = errors.New("design: revision or idempotency conflict")
	ErrAgentUnavailable = errors.New("design: agent is not configured")
)

const MaxPayloadBytes = 1 << 20

// Document is a host-neutral JSON snapshot, not a Tingly Design file format.
type Document struct {
	Target   string          `json:"target" binding:"required"`
	Revision uint64          `json:"revision"`
	Payload  json.RawMessage `json:"payload" binding:"required"`
}

// Writeback replaces one snapshot only if BaseRevision is still current.
// Key identifies a retry within Target; reusing it with different content fails.
type Writeback struct {
	Target       string          `json:"target" binding:"required"`
	BaseRevision uint64          `json:"base_revision"`
	Key          string          `json:"key" binding:"required"`
	Payload      json.RawMessage `json:"payload" binding:"required"`
}

// Store is the persistence boundary. Commit MUST atomically check revision,
// deduplicate the key and save both the document and receipt. An identical
// retry returns its original receipt, even after later revisions. Errors must
// leave both unchanged. A durable host must persist receipts across restarts.
// Targets are opaque IDs, never filesystem paths. Hosts own target authorization.
type Store interface {
	Read(context.Context, string) (Document, error)
	Commit(context.Context, Writeback) (Document, error)
}

func validTarget(target string) bool {
	return strings.TrimSpace(target) != "" && len(target) <= 256
}

func validateWriteback(w Writeback) error {
	if w.BaseRevision >= math.MaxInt64 || !validTarget(w.Target) || strings.TrimSpace(w.Key) == "" || len(w.Key) > 256 || len(w.Payload) > MaxPayloadBytes || !json.Valid(w.Payload) {
		return fmt.Errorf("%w: target, key and JSON payload (at most 1 MiB) are required", ErrInvalid)
	}
	return nil
}

func compactJSON(raw json.RawMessage) json.RawMessage {
	var b bytes.Buffer
	_ = json.Compact(&b, raw) // validated before use
	return b.Bytes()
}

func cloneDocument(d Document) Document {
	d.Payload = bytes.Clone(d.Payload)
	return d
}

type receipt struct {
	request  Writeback
	document Document
}

// MemoryStore is an ephemeral reference implementation for tests and embedding.
// It retains receipts for its lifetime. Production hosts should supply a durable
// Store with a retention policy appropriate for their retry window.
type MemoryStore struct {
	mu        sync.Mutex
	documents map[string]Document
	receipts  map[string]map[string]receipt
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{documents: make(map[string]Document), receipts: make(map[string]map[string]receipt)}
}

func (s *MemoryStore) Read(ctx context.Context, target string) (Document, error) {
	if err := ctx.Err(); err != nil {
		return Document{}, err
	}
	if !validTarget(target) {
		return Document{}, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.documents[target]
	if !ok {
		return Document{}, ErrNotFound
	}
	return cloneDocument(d), nil
}

func (s *MemoryStore) Commit(ctx context.Context, w Writeback) (Document, error) {
	if err := validateWriteback(w); err != nil {
		return Document{}, err
	}
	w.Payload = compactJSON(w.Payload)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Document{}, err
	}
	if r, ok := s.receipts[w.Target][w.Key]; ok {
		if r.request.BaseRevision != w.BaseRevision || !bytes.Equal(r.request.Payload, w.Payload) {
			return Document{}, ErrConflict
		}
		return cloneDocument(r.document), nil
	}
	if s.documents[w.Target].Revision != w.BaseRevision {
		return Document{}, ErrConflict
	}
	d := Document{Target: w.Target, Revision: w.BaseRevision + 1, Payload: w.Payload}
	if s.receipts[w.Target] == nil {
		s.receipts[w.Target] = make(map[string]receipt)
	}
	s.documents[w.Target] = d
	s.receipts[w.Target][w.Key] = receipt{request: w, document: d}
	return cloneDocument(d), nil
}
