package infer

import (
	"errors"
	"fmt"
	"slices"

	"github.com/townsendmerino/goinfer/decoder"
)

// CompiledBackends reports linked implementations, not hardware availability.
func CompiledBackends() []string { return decoder.CompiledBackends() }

func (o CPUOptions) validateDevice(id string) error {
	if o.Backend == "cpu" {
		return nil
	}
	if id == InklingID {
		return errors.New("native Inkling experts are currently CPU-only in tingly-infer")
	}
	if o.Backend != "cuda" && o.Backend != "metal" {
		return fmt.Errorf("unknown backend %q", o.Backend)
	}
	if o.Parallel != 1 || o.Sessions != 0 || o.Batch {
		return errors.New("GPU requires parallel=1, sessions=0 and batch disabled")
	}
	if o.Backend == "metal" && o.Quant == "w8a8" {
		return errors.New("Metal requires 4-bit projections")
	}
	if !slices.Contains(CompiledBackends(), o.Backend) {
		return fmt.Errorf("%s unavailable in this build (compiled %v)", o.Backend, CompiledBackends())
	}
	return nil
}

func checkDevice(request string, window int, effective string, resident bool, capacity int) error {
	if request != effective || (request != "cpu" && !resident) {
		return fmt.Errorf("requested %s, got %s (resident=%t), refusing fallback", request, effective, resident)
	}
	if request != "cpu" && capacity > 0 && capacity < window {
		return fmt.Errorf("device capacity %d below requested context %d", capacity, window)
	}
	return nil
}
