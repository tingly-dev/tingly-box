package design

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

func TestStoreContract(t *testing.T) {
	for _, kind := range []string{"memory", "sqlite"} {
		t.Run(kind, func(t *testing.T) {
			var store Store = NewMemoryStore()
			if kind == "sqlite" {
				s, err := OpenSQLiteStore(filepath.Join(t.TempDir(), "design.db"))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = s.Close() })
				store = s
			}
			ctx := context.Background()
			w := Writeback{Target: "canvas-1", Key: "change-1", Payload: json.RawMessage(`{"name":"first"}`)}
			if _, err := store.Read(ctx, w.Target); !errors.Is(err, ErrNotFound) {
				t.Fatalf("missing: %v", err)
			}
			first, err := store.Commit(ctx, w)
			if err != nil || first.Revision != 1 {
				t.Fatalf("first: %+v, %v", first, err)
			}
			first.Payload[0] = '!' // returned buffers must not alias stored data
			d, err := store.Read(ctx, w.Target)
			if err != nil || !json.Valid(d.Payload) {
				t.Fatalf("read aliased: %s, %v", d.Payload, err)
			}
			d.Payload[0] = '!'
			next := Writeback{Target: w.Target, Key: "change-2", BaseRevision: 1, Payload: json.RawMessage(`{"name":"second"}`)}
			if _, err := store.Commit(ctx, next); err != nil {
				t.Fatal(err)
			}
			w.Payload = json.RawMessage(`{ "name": "first" }`)
			retry, err := store.Commit(ctx, w)
			if err != nil || retry.Revision != 1 {
				t.Fatalf("old retry: %+v, %v", retry, err)
			}
			conflict := w
			conflict.Payload = json.RawMessage(`{"name":"different"}`)
			if _, err := store.Commit(ctx, conflict); !errors.Is(err, ErrConflict) {
				t.Fatalf("key collision: %v", err)
			}
			conflict = w
			conflict.Key = "stale"
			if _, err := store.Commit(ctx, conflict); !errors.Is(err, ErrConflict) {
				t.Fatalf("stale: %v", err)
			}
			invalid := next
			invalid.Key = "bad"
			invalid.Payload = json.RawMessage(`{`)
			if _, err := store.Commit(ctx, invalid); !errors.Is(err, ErrInvalid) {
				t.Fatalf("invalid: %v", err)
			}
			canceled, cancel := context.WithCancel(ctx)
			cancel()
			if _, err := store.Commit(canceled, next); !errors.Is(err, context.Canceled) {
				t.Fatalf("cancellation: %v", err)
			}
			final, err := store.Read(ctx, w.Target)
			if err != nil || final.Revision != 2 || string(final.Payload) != string(next.Payload) {
				t.Fatalf("changed on failure: %+v %v", final, err)
			}
			other := w
			other.Target = "canvas-2"
			if _, err := store.Commit(ctx, other); err != nil {
				t.Fatalf("key must be scoped to target: %v", err)
			}
		})
	}
}

func TestConcurrentWriteback(t *testing.T) {
	for _, kind := range []string{"memory", "sqlite"} {
		t.Run(kind, func(t *testing.T) {
			stores := []Store{NewMemoryStore()}
			if kind == "sqlite" {
				stores = nil
				path := filepath.Join(t.TempDir(), "design.db")
				for range 2 {
					s, err := OpenSQLiteStore(path)
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { _ = s.Close() })
					stores = append(stores, s)
				}
			}
			var wins atomic.Int32
			var wg sync.WaitGroup
			for i := range 12 {
				wg.Go(func() {
					_, err := stores[i%len(stores)].Commit(context.Background(), Writeback{Target: "shared", Key: fmt.Sprint(i), Payload: json.RawMessage(`{}`)})
					if err == nil {
						wins.Add(1)
					} else if !errors.Is(err, ErrConflict) {
						t.Errorf("commit: %v", err)
					}
				})
			}
			wg.Wait()
			if wins.Load() != 1 {
				t.Fatalf("got %d successful writers", wins.Load())
			}
		})
	}
}

func TestDurableWritebackAndReceipt(t *testing.T) {
	opts := Options{DataDir: filepath.Join(t.TempDir(), "state")}
	app, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	w := Writeback{Target: "canvas", Key: "first", Payload: json.RawMessage(`{"x":1}`)}
	if _, err := app.Commit(ctx, w); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Commit(ctx, Writeback{Target: "canvas", Key: "second", BaseRevision: 1, Payload: json.RawMessage(`{"x":2}`)}); err != nil {
		t.Fatal(err)
	}
	if err := app.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	d, err := reopened.Read(ctx, "canvas")
	if err != nil || d.Revision != 2 {
		t.Fatalf("restart lost document: %+v %v", d, err)
	}
	receipt, err := reopened.Commit(ctx, w)
	if err != nil || receipt.Revision != 1 {
		t.Fatalf("restart lost receipt: %+v %v", receipt, err)
	}
}

func TestSQLiteReceiptFailureRollsBackDocument(t *testing.T) {
	s, err := OpenSQLiteStore(filepath.Join(t.TempDir(), "design.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	w := Writeback{Target: "canvas", Key: "first", Payload: json.RawMessage(`{}`)}
	if _, err := s.Commit(ctx, w); err != nil {
		t.Fatal(err)
	}
	_, err = s.db.Exec(`CREATE TRIGGER fail_receipt BEFORE INSERT ON design_receipts BEGIN SELECT RAISE(ABORT, 'receipt failed'); END;`)
	if err != nil {
		t.Fatal(err)
	}
	w.Key, w.BaseRevision, w.Payload = "second", 1, json.RawMessage(`{"changed":true}`)
	if _, err := s.Commit(ctx, w); err == nil {
		t.Fatal("expected receipt failure")
	}
	d, err := s.Read(ctx, "canvas")
	if err != nil || d.Revision != 1 || string(d.Payload) != `{}` {
		t.Fatalf("partial commit: %+v %v", d, err)
	}
	if _, err := s.db.Exec("DROP TRIGGER fail_receipt"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Commit(ctx, w); err != nil {
		t.Fatalf("retry after rollback: %v", err)
	}
}
