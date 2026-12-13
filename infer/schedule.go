package infer

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// CPUOptions bounds in-flight work per model, independently of directory size.
// Zero values preserve single-request, non-queued operation.
type CPUOptions struct {
	VRAM            *VRAMBudget
	Policy          Policy
	SessionTTL      time.Duration
	GPULayers       int    // llama: zero CPU, -1 all, positive number of layers
	GPUDevice       string // exact GGML device name, empty selects first GPU
	Library         string // trusted llama.cpp directory for Backend="llama"
	Backend         string
	Quant           string // auto, w8a8, w4a8, or w4a8-head4
	Parallel        int
	Sessions        int
	PrefixSlots     int // independent caller-scoped automatic KV entries, disabled at zero
	MinPrefixTokens int // zero selects 16 when enabled
	Queue           int
	QueueTimeout    time.Duration
	Context         int
	Batch           bool
}

func (o CPUOptions) normalized() (CPUOptions, error) {
	if o.Backend == "" {
		o.Backend = "cpu"
	}
	if err := o.validateOffload(); err != nil {
		return o, err
	}
	switch o.Quant {
	case "", "auto", "w8a8", "w4a8", "w4a8-head4":
	default:
		return o, fmt.Errorf("unsupported quantization %q", o.Quant)
	}
	if o.Parallel == 0 {
		o.Parallel = 1
	}
	if o.Context == 0 {
		o.Context = qwenContext
	}
	if o.QueueTimeout == 0 {
		o.QueueTimeout = 10 * time.Second
	}
	if o.PrefixSlots > 0 && o.MinPrefixTokens == 0 {
		o.MinPrefixTokens = 16
	}
	switch {
	case o.PrefixSlots < 0 || o.PrefixSlots > 8 || o.MinPrefixTokens < 0 || o.MinPrefixTokens >= o.Context || o.PrefixSlots == 0 && o.MinPrefixTokens != 0:
		return o, errors.New("prefix cache requires 1..8 slots and a minimum below the context window")
	case o.Parallel < 1 || o.Parallel > 4:
		return o, errors.New("parallel must be 1..4")
	case o.Context < 128 || o.Context > 8192:
		return o, errors.New("context must be 128..8192")
	case o.Queue < 0 || o.Queue > 128 || o.QueueTimeout < 0 || o.QueueTimeout > time.Minute:
		return o, errors.New("queue must be 0..128 and timeout at most 1m")
	case o.Batch && o.Parallel < 2:
		return o, errors.New("batching requires parallel >= 2")
	case o.Sessions < 0 || o.Sessions > 8:
		return o, errors.New("sessions must be 0..8")
	case (o.Parallel+o.Sessions+o.PrefixSlots)*o.Context > 8192:
		return o, fmt.Errorf("per-model capacity %d exceeds 8192 token positions", (o.Parallel+o.Sessions+o.PrefixSlots)*o.Context)
	}
	return o, nil
}

var errBusy = errors.New("inference busy")

// acquire blocks only after reserving a bounded queue position. A canceled
// waiter never occupies a worker, even when the slot and cancellation race.
func (e *endpoint) acquire(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case e.slots <- struct{}{}:
	default:
		select {
		case e.pending <- struct{}{}:
			defer func() { <-e.pending }()
		default:
			return errBusy
		}
		timer := time.NewTimer(e.wait)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return errBusy
		case e.slots <- struct{}{}:
		}
	}
	if err := ctx.Err(); err != nil {
		<-e.slots
		return err
	}
	return nil
}
