package design

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/dop251/goja"
)

const MaxScriptBytes = 256 << 10

// EvaluateRequest runs Source as a synchronous function body with input and design
// arguments. design.writeback(value) stages one JSON replacement; return value
// becomes Output. It has no access to Store or agent execution.
type EvaluateRequest struct {
	Target       string          `json:"target" binding:"required"`
	BaseRevision uint64          `json:"base_revision"`
	Key          string          `json:"key" binding:"required"`
	Source       string          `json:"source" binding:"required"`
	Input        json.RawMessage `json:"input" binding:"required"`
}

type EvaluateResult struct {
	Output    json.RawMessage `json:"output"`
	Writeback *Writeback      `json:"writeback,omitempty"`
}

// Evaluate uses a fresh VM per call, with cancellation and a time limit.
// A successful evaluation only returns a proposal. Commit is a separate action.
func (a *App) Evaluate(ctx context.Context, req EvaluateRequest) (EvaluateResult, error) {
	if len(req.Source) == 0 || len(req.Source) > MaxScriptBytes || len(req.Input) > MaxPayloadBytes || !json.Valid(req.Input) {
		return EvaluateResult{}, fmt.Errorf("%w: source and JSON input are required", ErrInvalid)
	}
	if err := validateWriteback(Writeback{Target: req.Target, Key: req.Key, Payload: json.RawMessage("null")}); err != nil {
		return EvaluateResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, a.scriptTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return EvaluateResult{}, err
	}
	vm := goja.New()
	// Only Interrupt is called from another goroutine. Waiting for it to finish
	// ensures the VM is never accessed after this call returns.
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		select {
		case <-ctx.Done():
			vm.Interrupt(ctx.Err())
		case <-done:
		}
	}()
	defer func() { close(done); <-stopped }()
	// Capture JSON.stringify before user code can alter globals. JSON.parse also
	// ensures input is a plain JS value rather than a reflected Go object.
	stringifyValue, err := vm.RunString("(function(){ const stringify = JSON.stringify; return function(value){ return stringify(value); }; })()")
	if err != nil {
		return EvaluateResult{}, err
	}
	stringify, _ := goja.AssertFunction(stringifyValue)
	encode := func(value goja.Value) (json.RawMessage, error) {
		v, err := stringify(goja.Undefined(), value)
		if err != nil {
			return nil, err
		}
		if goja.IsUndefined(v) {
			return nil, fmt.Errorf("%w: value must be JSON serializable", ErrInvalid)
		}
		raw := json.RawMessage(v.String())
		if len(raw) > MaxPayloadBytes || !json.Valid(raw) {
			return nil, fmt.Errorf("%w: JSON value exceeds limit", ErrInvalid)
		}
		return raw, nil
	}
	var staged *Writeback
	api := vm.NewObject()
	_ = api.Set("writeback", func(call goja.FunctionCall) goja.Value {
		if staged != nil {
			panic(vm.NewTypeError("only one writeback per evaluation is supported"))
		}
		raw, err := encode(call.Argument(0))
		if err != nil {
			panic(vm.NewTypeError("%s", err))
		}
		staged = &Writeback{Target: req.Target, BaseRevision: req.BaseRevision, Key: req.Key, Payload: raw}
		return goja.Undefined()
	})
	// Discarded VMs keep no state between evaluations.
	input, err := vm.RunString("JSON.parse(" + quoted(string(req.Input)) + ")")
	if err != nil {
		return EvaluateResult{}, err
	}
	constructor, _ := goja.AssertFunction(vm.Get("Function"))
	fnValue, err := constructor(goja.Undefined(), vm.ToValue("input"), vm.ToValue("design"), vm.ToValue("\"use strict\";\n"+req.Source))
	if err != nil {
		return EvaluateResult{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	fn, _ := goja.AssertFunction(fnValue)
	value, err := fn(goja.Undefined(), input, api)
	if err != nil {
		return EvaluateResult{}, scriptError(ctx, err)
	}
	if object, ok := value.(*goja.Object); ok && object.ExportType() == reflect.TypeFor[*goja.Promise]() {
		return EvaluateResult{}, fmt.Errorf("%w: async scripts are not supported", ErrInvalid)
	}
	output := json.RawMessage("null")
	if !goja.IsUndefined(value) {
		output, err = encode(value)
		if err != nil {
			return EvaluateResult{}, scriptError(ctx, err)
		}
	}
	if err := ctx.Err(); err != nil {
		return EvaluateResult{}, err
	}
	return EvaluateResult{Output: output, Writeback: staged}, nil
}

func quoted(s string) string { raw, _ := json.Marshal(s); return string(raw) }
func scriptError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("%w: %v", ErrInvalid, err)
}
