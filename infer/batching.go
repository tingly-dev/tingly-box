package infer

import (
	"context"
	"sync/atomic"
	"time"
)

// stepExecutor runs serially. Each returned row must remain valid while the
// caller samples independently of subsequent steps. Empty inputs retire a lane.
type stepExecutor[T any] interface {
	execute([]*decodeStep[T]) error
	close()
}

type decodeStep[T any] struct {
	lane, pos int
	tokens    []T
	logits    []float32
	done      chan error
}

type BatchStats struct {
	Calls    uint64 `json:"calls"`
	Combined uint64 `json:"combined"`
}

type batcher[T any] struct {
	executor        stepExecutor[T]
	lanes           chan int
	pending         chan *decodeStep[T]
	stopped         chan struct{}
	calls, combined atomic.Uint64
}

func newBatcher[T any](n int, executor stepExecutor[T]) *batcher[T] {
	b := &batcher[T]{executor: executor, lanes: make(chan int, n), pending: make(chan *decodeStep[T], n), stopped: make(chan struct{})}
	for i := range n {
		b.lanes <- i
	}
	go b.run()
	return b
}

func (b *batcher[T]) stats() *BatchStats {
	combined := b.combined.Load()
	return &BatchStats{Calls: b.calls.Load(), Combined: combined}
}

// Admission bounds active requests to the number of lanes. Never return a
// lane while native code could still be reading the request's input.
func (b *batcher[T]) acquire() *decodeStep[T] {
	return &decodeStep[T]{lane: <-b.lanes, done: make(chan error, 1)}
}

func (b *batcher[T]) submit(ctx context.Context, s *decodeStep[T], ids []T) ([]float32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.tokens = ids
	b.pending <- s
	err := <-s.done
	s.pos += len(ids)
	return s.logits, err
}

func (b *batcher[T]) release(s *decodeStep[T]) {
	b.submit(context.Background(), s, nil)
	b.lanes <- s.lane
}

func (b *batcher[T]) run() {
	defer close(b.stopped)
	defer b.executor.close()
	for first := range b.pending {
		steps := []*decodeStep[T]{first}
		active := cap(b.lanes) - len(b.lanes)
		if active > 1 && len(first.tokens) > 0 {
			timer := time.NewTimer(250 * time.Microsecond)
		collect:
			for len(steps) < active {
				select {
				case next := <-b.pending:
					steps = append(steps, next)
				case <-timer.C:
					break collect
				}
			}
			timer.Stop()
		}
		width := 0
		for _, s := range steps {
			if len(s.tokens) > 0 {
				width++
			}
		}
		err := b.executor.execute(steps)
		if width > 0 && err == nil {
			b.calls.Add(1)
			if width > 1 {
				b.combined.Add(1)
			}
		}
		for _, s := range steps {
			s.done <- err
		}
	}
}

// The endpoint drains all request callbacks before shutdown.
func (b *batcher[T]) close() { close(b.pending); <-b.stopped }
