package otel

import (
	"context"
	"strings"
	"testing"
	"unsafe"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// TestStartRequestSpan_DetachesModelString guards the trace-side variant of
// the #1255 OOM: the model string handed to StartRequestSpan typically
// aliases the gjson-parsed request body (a substring sharing the multi-MB
// backing array). A span sits in the batch export queue after End, so an
// aliased attribute would pin that whole buffer. The retained attribute
// value must live in fresh storage — verified at the pointer level.
func TestStartRequestSpan_DetachesModelString(t *testing.T) {
	// Simulate a model name carved out of a large request body buffer.
	body := strings.Repeat("x", 1<<20) + "claude-sonnet-4-6"
	model := body[len(body)-17:] // substring aliasing the 1MB buffer

	exporter := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	defer tp.Shutdown(context.Background())

	tracer := NewTracer(tp)
	_, span := tracer.StartRequestSpan(context.Background(), "chat", "anthropic", model, "claude_code")
	span.End()

	spans := exporter.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("expected 1 span, got %d", len(spans))
	}

	found := false
	for _, kv := range spans[0].Attributes {
		if string(kv.Key) != "gen_ai.request.model" {
			continue
		}
		found = true
		got := kv.Value.AsString()
		if got != "claude-sonnet-4-6" {
			t.Fatalf("gen_ai.request.model = %q, want claude-sonnet-4-6", got)
		}
		if unsafe.StringData(got) == unsafe.StringData(model) {
			t.Error("span attribute aliases the request-body buffer — it would pin the whole buffer while queued for export (#1255 trace variant)")
		}
	}
	if !found {
		t.Error("span missing gen_ai.request.model attribute")
	}
}

// TestSpanStore_DetachesSpanStrings guards the store side of the same class.
// Spans that tingly-box does not start itself — the Anthropic SDK's API-call
// spans on the global provider — set request- and response-derived values
// (gen_ai.request.model, gen_ai.response.id, ...) straight from a parsed body,
// and the store keeps the last traces long after the request. Every string it
// keeps must live in fresh storage, or each stored trace pins a whole body.
func TestSpanStore_DetachesSpanStrings(t *testing.T) {
	body := strings.Repeat("x", 1<<20) + "claude-sonnet-4-6" + "upstream failed"
	model := body[1<<20 : 1<<20+17]
	status := body[1<<20+17:]

	store, tr := newStoreWithProvider(t)
	_, span := tr.Start(context.Background(), "chat "+model)
	span.SetName(model) // the SDK names its span from request fields too
	span.SetAttributes(attribute.String("gen_ai.request.model", model))
	span.SetStatus(codes.Error, status)
	span.End()

	spans, _, ok := store.GetTrace(span.SpanContext().TraceID().String())
	if !ok || len(spans) != 1 {
		t.Fatalf("GetTrace: ok=%v spans=%d", ok, len(spans))
	}
	got := spans[0]
	if got.Name != model || got.Attributes["gen_ai.request.model"] != model || got.StatusMsg != status {
		t.Fatalf("stored span lost values: %+v", got)
	}
	within := func(s string) bool {
		p := uintptr(unsafe.Pointer(unsafe.StringData(s)))
		start := uintptr(unsafe.Pointer(unsafe.StringData(body)))
		return p >= start && p < start+uintptr(len(body))
	}
	for field, s := range map[string]string{
		"name": got.Name, "status": got.StatusMsg, "attribute": got.Attributes["gen_ai.request.model"],
	} {
		if within(s) {
			t.Errorf("stored span %s aliases the request-body buffer: the store would pin the whole body per trace", field)
		}
	}
}
