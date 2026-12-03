package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unsafe"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/tingly-dev/tingly-box/internal/typ"
)

// The SDK's API-call span copies gen_ai.request.model and friends from the
// params. Params decoded from a body alias that body, so the span must get a
// copy of those few fields, or every kept span pins a whole conversation
// (.research/oom-stress-2026-12.md). Checked through the real SDK call.
func TestMessagesSpanDoesNotPinRequestBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg_1","type":"message","role":"assistant","model":"claude-test","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`))
	}))
	defer srv.Close()

	exporter := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() { otel.SetTracerProvider(prev); _ = tp.Shutdown(context.Background()) })

	provider := &typ.Provider{Name: "p", APIBase: srv.URL, Token: "k", Enabled: true, AuthType: typ.AuthTypeAPIKey}
	c, err := NewAnthropicClient(provider, "claude-test", typ.SessionID{})
	require.NoError(t, err)
	defer c.Close()

	body := `{"model":"claude-test","max_tokens":16,"service_tier":"auto","output_config":{"effort":"high"},` +
		`"messages":[{"role":"user","content":"` + strings.Repeat("x", 1<<20) + `"}]}`
	cases := map[string]func() (aliased map[string]string){
		"v1": func() map[string]string {
			var req anthropic.MessageNewParams
			require.NoError(t, json.Unmarshal([]byte(body), &req))
			before := map[string]string{"gen_ai.request.model": string(req.Model), "anthropic.request.service_tier": string(req.ServiceTier)}
			_, err := c.MessagesNew(context.Background(), &req)
			require.NoError(t, err)
			return before
		},
		"beta": func() map[string]string {
			var req anthropic.BetaMessageNewParams
			require.NoError(t, json.Unmarshal([]byte(body), &req))
			before := map[string]string{"gen_ai.request.model": string(req.Model), "anthropic.request.service_tier": string(req.ServiceTier)}
			_, err := c.BetaMessagesNew(context.Background(), &req)
			require.NoError(t, err)
			return before
		},
	}
	for name, call := range cases {
		t.Run(name, func(t *testing.T) {
			exporter.Reset()
			decoded := call()
			spans := exporter.GetSpans()
			require.NotEmpty(t, spans, "the SDK records no span: the guard would be vacuous")
			checked := 0
			for _, kv := range spans[len(spans)-1].Attributes {
				orig, ok := decoded[string(kv.Key)]
				if !ok {
					continue
				}
				checked++
				got := kv.Value.AsString()
				require.Equal(t, orig, got)
				// Addresses, not require.NotEqual: that DeepEquals the pointees.
				require.False(t, unsafe.StringData(orig) == unsafe.StringData(got),
					"%s on the SDK span shares storage with the decoded request: each kept span pins the whole body", kv.Key)
			}
			require.Positive(t, checked, "span has none of %v", decoded)
		})
	}
}
