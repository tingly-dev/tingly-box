package infer

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
)

func TestLlamaBatch(t *testing.T) {
	r := llamaFixture(t, CPUOptions{Parallel: 2, Batch: true, Sessions: 1, Context: 1024})
	prompts := [][]Message{
		{{Role: "user", Content: "What is the capital of France?"}},
		{{Role: "user", Content: strings.Repeat("one two three ", 100) + "Count to ten in English."}},
	}
	opt := ChatOptions{MaxTokens: 10}
	var want [2]string
	for i, msgs := range prompts {
		cold, key, err := r.ChatSession(t.Context(), "ref", "", msgs, opt, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.ForgetSession("ref", key); err != nil {
			t.Fatal(err)
		}
		want[i] = cold.Text
	}
	for _, abort := range []bool{true, false} {
		var wg sync.WaitGroup
		for i, msgs := range prompts {
			wg.Go(func() {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var emit func(string) error
				if abort && i == 0 {
					emit = func(string) error { cancel(); return context.Canceled }
				}
				got, err := r.Chat(ctx, msgs, opt, emit)
				if emit != nil {
					if !errors.Is(err, context.Canceled) {
						t.Errorf("expected cancellation: %v", err)
					}
				} else if err != nil || got.Text != want[i] {
					t.Errorf("lane %d got %q want %q: %v", i, got.Text, want[i], err)
				}
			})
		}
		wg.Wait()
	}
	stats := r.Status().BatchStats
	t.Logf("steps %+v", stats)
	if stats.Combined == 0 || stats.Combined > stats.Calls {
		t.Fatal(stats)
	}
}

type recordingSteps struct {
	retired int
	closed  bool
}

func (f *recordingSteps) execute(steps []*decodeStep[int]) error {
	for _, s := range steps {
		if len(s.tokens) == 0 {
			f.retired++
			continue
		}
		s.logits = []float32{float32(s.tokens[0]), float32(s.pos)}
	}
	return nil
}
func (f *recordingSteps) close() { f.closed = true }

func TestBatcherIsolation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &recordingSteps{}
		b := newBatcher[int](2, f)
		first, second := b.acquire(), b.acquire()
		var wg sync.WaitGroup
		for i, lane := range []*decodeStep[int]{first, second} {
			wg.Go(func() {
				row, err := b.submit(t.Context(), lane, []int{i, 7})
				if err != nil || row[0] != float32(i) || row[1] != 0 {
					t.Errorf("lane %d %v %v", i, row, err)
				}
			})
		}
		wg.Wait()
		if b.stats().Combined != 1 {
			t.Fatal(b.stats())
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := b.submit(ctx, first, []int{3}); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		b.release(first)
		row, err := b.submit(t.Context(), second, []int{4})
		if err != nil || row[1] != 2 {
			t.Fatal(row, err)
		}
		b.release(second)
		b.close()
		if f.retired != 2 || !f.closed || b.stats().Calls != 2 {
			t.Fatal(f, b.stats())
		}
	})
}

func TestLlamaSequencePolicy(t *testing.T) {
	opts := CPUOptions{Backend: "llama", Parallel: 2, Batch: true, GPULayers: -1, Sessions: 1}
	for _, id := range []string{QwenID, Qwen4BitID, SmolID, Qwen3ID} {
		if _, err := opts.resolve(id); err != nil {
			t.Fatal(id, err)
		}
	}
	for _, id := range []string{Qwen35ID, InklingID, "unknown"} {
		if _, err := opts.resolve(id); err == nil {
			t.Fatal(id)
		}
	}
}
