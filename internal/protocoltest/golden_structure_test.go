package protocoltest

import (
	"regexp"
	"strings"
	"testing"

	"github.com/tingly-dev/tingly-box/internal/protocol/sse"
	"github.com/tingly-dev/tingly-box/vmodel/benchmark/check"
)

// The existing snapshot format renders normalized timestamps as bare <TS>.
// Restore a numeric value for JSON decoding, not a string (which could hide
// a change of type). Only fields already normalized by normalizeGolden qualify.
var goldenTimePlaceholder = regexp.MustCompile(`"(created|created_at|completed_at)"\s*:\s*<TS>`)

func canonicalGoldenJSON(raw string) (string, bool) {
	fixed := goldenTimePlaceholder.ReplaceAllString(raw, `"$1":0`)
	canonical, err := check.CanonicalJSON([]byte(fixed))
	if err != nil {
		return raw, false
	}
	return string(canonical), true
}

// structuralGolden keeps the existing text fixture format. Each case is
// independent: sort JSON object fields before numbering IDs again so key
// order cannot change ID equality across the request and response.
func structuralGolden(doc string) string {
	cases := strings.Split(doc, "\n=== ")
	for i, c := range cases {
		cases[i] = structuralGoldenCase(c)
	}
	return strings.Join(cases, "\n=== ")
}

func structuralGoldenCase(c string) string {
	heading, rest, ok := strings.Cut(c, "\n--- upstream request\n")
	if !ok {
		return c
	}
	upstream, rest, ok := strings.Cut(rest, "\n--- client response (status ")
	if !ok {
		return c
	}
	status, response, ok := strings.Cut(rest, "\n")
	if !ok {
		return c
	}
	if method, body, ok := strings.Cut(upstream, "\n"); ok {
		canonical, _ := canonicalGoldenJSON(body)
		upstream = method + "\n" + canonical
	}
	// A streaming request can fail with a regular JSON error body. Try a
	// complete JSON response before interpreting the response as SSE lines.
	body := strings.TrimRight(response, "\n")
	trailing := response[len(body):]
	if canonical, ok := canonicalGoldenJSON(body); ok {
		response = canonical + trailing
	} else {
		// Keep field prefixes, headers, blank lines, event order, and non-JSON
		// payloads byte-for-byte. Only individual JSON data payloads are relaxed.
		lines := strings.Split(response, "\n")
		for i, line := range lines {
			if payload, ok := sse.ParseSSEDataPayload(line); ok {
				if canonical, ok := canonicalGoldenJSON(payload); ok {
					lines[i] = line[:len(line)-len(payload)] + canonical
				}
			}
		}
		response = strings.Join(lines, "\n")
	}
	return normalizeGolden(heading + "\n--- upstream request\n" + upstream + "\n--- client response (status " + status + "\n" + response)
}

func TestStructuralGolden(t *testing.T) {
	snapshot := func(req, response string) string {
		return "=== case stream=true\n--- upstream request\nPOST /v1/messages\n" + req + "\n--- client response (status 200)\n" + response + "\n\n"
	}
	want := snapshot(`{"id":"<ID1>","item_id":"<ID2>","created":<TS>}`, "event: message_start\ndata: {\"type\":\"message_start\",\"id\":\"<ID1>\",\"item_id\":\"<ID2>\",\"text\":\"New York\"}\n\ndata: [DONE]")
	same := snapshot(`{ "item_id": "<ID1>", "created":<TS>, "id":"<ID2>" }`, "event: message_start\ndata: {\"text\":\"New York\",\"item_id\":\"<ID1>\",\"id\":\"<ID2>\",\"type\":\"message_start\"}\n\ndata: [DONE]")
	if want == same || structuralGolden(want) != structuralGolden(same) {
		t.Fatalf("equivalent snapshots differ:\n%s\n%s", structuralGolden(want), structuralGolden(same))
	}
	for name, changed := range map[string]string{
		"reference":      strings.Replace(same, `"id":"<ID2>","type"`, `"id":"<ID1>","type"`, 1),
		"text":           strings.Replace(same, "New York", "NewYork", 1),
		"frame":          strings.Replace(same, "\n\ndata: [DONE]", "\ndata: [DONE]", 1),
		"status":         strings.Replace(same, "status 200", "status 201", 1),
		"method":         strings.Replace(same, "POST /v1/messages", "GET /v1/messages", 1),
		"timestamp type": strings.Replace(same, `"created":<TS>`, `"created":"<TS>"`, 1),
		"terminal":       strings.Replace(same, "data: [DONE]", "", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if structuralGolden(want) == structuralGolden(changed) {
				t.Fatal("regression accepted")
			}
		})
	}
}

func TestStructuralGoldenJSONAndOpaque(t *testing.T) {
	snapshot := func(response string) string {
		return "=== error stream=true\n--- upstream request\n(no upstream request)\n--- client response (status 429)\n" + response + "\n\n"
	}
	want := snapshot(`{"error":{"type":"rate_limit_error","message":"literal <TS>"}}`)
	reordered := snapshot(`{ "error": { "message": "literal <TS>", "type": "rate_limit_error" } }`)
	if structuralGolden(want) != structuralGolden(reordered) {
		t.Fatal("JSON error response should compare structurally")
	}
	for _, different := range []string{snapshot(`{"error":{"type":"rate_limit_error","message":"literal 0"}}`), snapshot(`{"error":{"type":"ignored","type":"rate_limit_error","message":"literal <TS>"}}`), snapshot(`opaque  error`), snapshot(`opaque error`)} {
		if structuralGolden(want) == structuralGolden(different) {
			t.Fatal("different body accepted")
		}
	}
	if structuralGolden(snapshot(`opaque  error`)) == structuralGolden(snapshot(`opaque error`)) {
		t.Fatal("opaque response whitespace ignored")
	}
}
