package check

import "testing"

func TestAssertContentContains(t *testing.T) {
	r := &RoundTripResult{Content: "The weather in Paris is sunny."}
	if err := AssertContentContains("Paris").Check(r); err != nil {
		t.Fatalf("expected pass, got %v", err)
	}
	if err := AssertContentContains("Tokyo").Check(r); err == nil {
		t.Fatal("expected failure for missing substring")
	}
}

func TestAssertHasToolCallsAndArgs(t *testing.T) {
	r := &RoundTripResult{
		ToolCalls: []ToolCallResult{
			{ID: "call_1", Name: "get_weather", Arguments: `{"location":"Paris","unit":"celsius"}`},
		},
	}
	if err := AssertHasToolCalls(1).Check(r); err != nil {
		t.Fatalf("has_tool_calls: %v", err)
	}
	if err := AssertToolCallName(0, "get_weather").Check(r); err != nil {
		t.Fatalf("tool_call_name: %v", err)
	}
	if err := AssertToolCallArgs(0, "location", "Paris").Check(r); err != nil {
		t.Fatalf("tool_call_args: %v", err)
	}
	if err := AssertToolCallArgs(0, "location", "Tokyo").Check(r); err == nil {
		t.Fatal("expected failure for wrong arg value")
	}
	// Out-of-range index must error, not panic.
	if err := AssertToolCallName(1, "get_weather").Check(r); err == nil {
		t.Fatal("expected out-of-range failure")
	}
}

func TestAssertUsageNonZero(t *testing.T) {
	if err := AssertUsageNonZero().Check(&RoundTripResult{Usage: &TokenUsage{InputTokens: 10}}); err != nil {
		t.Fatalf("expected pass: %v", err)
	}
	if err := AssertUsageNonZero().Check(&RoundTripResult{Usage: &TokenUsage{}}); err == nil {
		t.Fatal("expected failure for zero usage")
	}
	if err := AssertUsageNonZero().Check(&RoundTripResult{Usage: nil}); err == nil {
		t.Fatal("expected failure for nil usage")
	}
	// Streaming skips the check.
	if err := AssertUsageNonZero().Check(&RoundTripResult{IsStreaming: true}); err != nil {
		t.Fatalf("streaming should skip usage check: %v", err)
	}
}

func TestAssertHTTPStatusVariants(t *testing.T) {
	r := &RoundTripResult{HTTPStatus: 429}
	if err := AssertHTTPStatus(429).Check(r); err != nil {
		t.Fatalf("http_status: %v", err)
	}
	if err := AssertHTTPStatusAtLeast(400).Check(r); err != nil {
		t.Fatalf("http_status_at_least: %v", err)
	}
	if err := AssertHTTPStatus(200).Check(r); err == nil {
		t.Fatal("expected mismatch failure")
	}
}

func TestAssertFinishReasonOneOf(t *testing.T) {
	r := &RoundTripResult{FinishReason: "max_tokens"}
	if err := AssertFinishReasonOneOf("length", "max_tokens", "incomplete").Check(r); err != nil {
		t.Fatalf("finish_reason_one_of: %v", err)
	}
	if err := AssertFinishReasonOneOf("stop").Check(r); err == nil {
		t.Fatal("expected failure for unaccepted finish reason")
	}
}

func TestAssertStreamFailure(t *testing.T) {
	truncated := &RoundTripResult{IsStreaming: true, StreamError: "upstream truncated"}
	if err := AssertStreamError().Check(truncated); err != nil {
		t.Fatalf("stream_error: %v", err)
	}
	if err := AssertStreamNotCompleted().Check(truncated); err != nil {
		t.Fatalf("stream_not_completed: %v", err)
	}

	completed := &RoundTripResult{IsStreaming: true, StreamCompleted: true}
	if err := AssertStreamError().Check(completed); err == nil {
		t.Fatal("expected missing stream error to fail")
	}
	if err := AssertStreamNotCompleted().Check(completed); err == nil {
		t.Fatal("expected completed stream to fail")
	}
}

func TestToolCallArgsStructured(t *testing.T) {
	r := &RoundTripResult{ToolCalls: []ToolCallResult{{Arguments: `{"location" : "Paris"}`}}}
	if err := AssertToolCallArgs(0, "location", "Paris").Check(r); err != nil {
		t.Fatal(err)
	}
	r.ToolCalls[0].Arguments = `{"nested":{"location":"Paris"}}`
	if err := AssertToolCallArgs(0, "location", "Paris").Check(r); err == nil {
		t.Fatal("nested field matched top-level expectation")
	}
}

func TestAssertStreamEventTypes(t *testing.T) {
	assertion := AssertStreamEventTypes("message_start", "message_stop")
	for _, tc := range []struct {
		name   string
		events []string
		pass   bool
	}{
		{"wire and SDK", []string{`event: message_start`, `data:{"type":"message_start"}`, `{"type":"content_block_delta"}`, `data: {"type":"message_stop"}`}, true},
		{"content marker", []string{`data: {"type":"message_start"}`, `data: {"type":"content_block_delta","text":"message_stop"}`}, false},
		{"metadata only", []string{`event: message_start`, `event: message_stop`}, false},
		{"wrong order", []string{`{"type":"message_stop"}`, `{"type":"message_start"}`}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := assertion.Check(&RoundTripResult{StreamEvents: tc.events})
			if (err == nil) != tc.pass {
				t.Fatalf("pass=%v: %v", tc.pass, err)
			}
		})
	}
}

func TestFinalResponsesBodyCompactSSE(t *testing.T) {
	r := &RoundTripResult{IsStreaming: true, StreamEvents: []string{`data:{"type":"response.completed","response":{"id":"resp_example"}}`}}
	body, err := FinalResponsesBody(r)
	if err != nil || body["id"] != "resp_example" {
		t.Fatalf("body=%v err=%v", body, err)
	}
}

func TestCanonicalJSON(t *testing.T) {
	got, err := CanonicalJSON([]byte(`{"z":9007199254740993,"a":["New York",1.0]}`))
	if err != nil || string(got) != `{"a":["New York",1.0],"z":9007199254740993}` {
		t.Fatalf("%s: %v", got, err)
	}
	if EqualJSON([]byte(`{"id":1,"id":2}`), []byte(`{"id":2}`)) {
		t.Fatal("duplicate member ignored")
	}
	if EqualJSON([]byte(`{"id":9007199254740993}`), []byte(`{"id":9007199254740992}`)) {
		t.Fatal("number precision lost")
	}
}
