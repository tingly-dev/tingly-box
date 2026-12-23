package protocoltest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	anthropic "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/ssestream"
)

func consumeSDKFrames[T any](raw []byte, accumulate func(T) error) (int, error) {
	response := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(bytes.NewReader(raw))}
	stream := ssestream.NewStream[T](ssestream.NewDecoder(response), nil)
	defer stream.Close()
	count := 0
	for stream.Next() {
		count++
		if err := accumulate(stream.Current()); err != nil {
			return count, err
		}
	}
	return count, stream.Err()
}

func sdkStreamText(raw []byte, beta bool) (int, string, error) {
	var text strings.Builder
	if beta {
		var message anthropic.BetaMessage
		count, err := consumeSDKFrames(raw, message.Accumulate)
		for _, block := range message.Content {
			if block.Type == "text" {
				text.WriteString(block.Text)
			}
		}
		return count, text.String(), err
	}
	var message anthropic.Message
	count, err := consumeSDKFrames(raw, message.Accumulate)
	for _, block := range message.Content {
		if block.Type == "text" {
			text.WriteString(block.Text)
		}
	}
	return count, text.String(), err
}

// Construct two text blocks with deliberately interleaved deltas and stops.
// The SDK accumulator, independently of the harness, defines their final text.
func interleavedSDKFixture(raw []byte, firstIndex, secondIndex int) []byte {
	// Nonstream control response stays valid.
	if json.Valid(raw) {
		return raw
	}
	// Keep all content split points explicit and distinct from event order.
	a, b := "duo usage ", strings.TrimPrefix(duoUsageMockText, "duo usage ")
	var frames strings.Builder
	emit := func(kind string, fields map[string]any) {
		fields["type"] = kind
		encoded, err := json.Marshal(fields)
		if err != nil {
			panic(err)
		}
		fmt.Fprintf(&frames, "event: %s\ndata: %s\n\n", kind, encoded)
	}
	emit("content_block_start", map[string]any{"index": firstIndex, "content_block": map[string]any{"type": "text", "text": a[:3]}})
	emit("content_block_start", map[string]any{"index": secondIndex, "content_block": map[string]any{"type": "text", "text": b[:3]}})
	emit("content_block_delta", map[string]any{"index": secondIndex, "delta": map[string]any{"type": "text_delta", "text": b[3:]}})
	emit("content_block_delta", map[string]any{"index": firstIndex, "delta": map[string]any{"type": "text_delta", "text": a[3:]}})
	emit("content_block_stop", map[string]any{"index": secondIndex})
	emit("content_block_stop", map[string]any{"index": firstIndex})
	start := bytes.Index(raw, []byte("event: content_block_start\n"))
	end := bytes.Index(raw, []byte("event: message_delta\n"))
	if start < 0 || end < start {
		panic("missing fixture content frames")
	}
	out := append([]byte(nil), raw[:start]...)
	out = append(out, frames.String()...)
	return append(out, raw[end:]...)
}

func TestDuoSDKStreamCompatibility(t *testing.T) {
	mock := newDuoUsageMock()
	defer mock.Close()
	rec := httptest.NewRecorder()
	mock.messages(rec, httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{"model":"x","stream":true}`)))
	valid := rec.Body.Bytes()
	cases := []struct {
		name      string
		transform func([]byte) []byte
		valid     bool
	}{
		{"named-events", func(raw []byte) []byte { return raw }, true},
		{"interleaved-blocks", func(raw []byte) []byte { return interleavedSDKFixture(raw, 0, 1) }, true},
		{"arrival-order-hides-corruption", func(raw []byte) []byte {
			// Arrival text is the baseline, but the SDK's indexed text differs.
			raw = interleavedSDKFixture(raw, 0, 1)
			raw = bytes.ReplaceAll(raw, []byte(`"text":"cha"`), []byte(`"text":" us"`))
			raw = bytes.ReplaceAll(raw, []byte(`"text":"in reply"`), []byte(`"text":""`))
			return bytes.ReplaceAll(raw, []byte(`"text":" usage "`), []byte(`"text":"age chain reply"`))
		}, false},
		{"CRLF", func(raw []byte) []byte { return bytes.ReplaceAll(raw, []byte("\n"), []byte("\r\n")) }, true},
		{"comments-and-ping", func(raw []byte) []byte {
			if json.Valid(raw) {
				return raw
			}
			return append([]byte(": comment\n\nevent: ping\ndata: {\"type\":\"ping\"}\n\n"), raw...)
		}, true},
		{"missing-all-event-names", func(raw []byte) []byte {
			var lines []string
			for _, line := range strings.Split(string(raw), "\n") {
				if !strings.HasPrefix(line, "event:") {
					lines = append(lines, line)
				}
			}
			return []byte(strings.Join(lines, "\n"))
		}, false},
		{"empty-event-name", func(raw []byte) []byte {
			return bytes.ReplaceAll(raw, []byte("event: content_block_delta\n"), []byte("event:\n"))
		}, false},
		{"missing-one-event-name", func(raw []byte) []byte { return bytes.ReplaceAll(raw, []byte("event: content_block_delta\n"), nil) }, false},
		{"prepopulated-message-content", func(raw []byte) []byte {
			if json.Valid(raw) {
				return raw
			}
			var lines []string
			for _, line := range strings.Split(string(raw), "\n") {
				if payload, ok := strings.CutPrefix(line, "data: "); ok {
					var event map[string]any
					if err := json.Unmarshal([]byte(payload), &event); err != nil {
						panic(err)
					}
					if event["type"] == "message_start" {
						event["message"].(map[string]any)["content"] = []any{map[string]any{"type": "text", "text": "unexpected prefix"}}
						encoded, err := json.Marshal(event)
						if err != nil {
							panic(err)
						}
						line = "data: " + string(encoded)
					}
				}
				lines = append(lines, line)
			}
			return []byte(strings.Join(lines, "\n"))
		}, false},
		{"first-index-seven", func(raw []byte) []byte { return bytes.ReplaceAll(raw, []byte(`"index":0`), []byte(`"index":7`)) }, false},
		{"gap-between-blocks", func(raw []byte) []byte { return interleavedSDKFixture(raw, 0, 2) }, false},
		{"duplicate-block", func(raw []byte) []byte { return interleavedSDKFixture(raw, 0, 0) }, false},
		{"reversed-starts", func(raw []byte) []byte { return interleavedSDKFixture(raw, 1, 0) }, false},
	}
	for _, beta := range []bool{false, true} {
		for _, trio := range []bool{false, true} {
			for _, tc := range cases {
				t.Run(fmt.Sprintf("beta=%t/trio=%t/%s", beta, trio, tc.name), func(t *testing.T) {
					count, text, err := sdkStreamText(tc.transform(valid), beta)
					sdkOK := err == nil && count > 0 && text == duoUsageMockText
					if sdkOK != tc.valid {
						t.Fatalf("SDK oracle: events=%d text=%q err=%v; want valid=%t", count, text, err, tc.valid)
					}
					env := newContentTestEnv(t, tc.transform)
					if trio {
						env.TB3 = env.TB2
					}
					route := DuoDefaultRoute
					route.Beta = beta
					streamFailed := false
					for _, check := range env.RunFunctionalChecks(route, 1024) {
						if strings.HasPrefix(check.Name, "stream/") && !check.Pass {
							streamFailed = true
						}
						if strings.HasPrefix(check.Name, "nonstream/") && !check.Pass {
							t.Fatalf("nonstream control: %+v", check)
						}
					}
					if streamFailed == tc.valid {
						t.Fatalf("functional result disagrees with SDK: failed=%t", streamFailed)
					}
					if _, err := env.DrainStreaming(route, BuildConversationBody(route, 1024, true), 0); (err == nil) != tc.valid {
						t.Fatalf("memory drain disagrees with SDK: %v", err)
					}
					report, err := env.RunTrioLoad(route, 1024, 2, 2, 1, 0)
					if err != nil {
						t.Fatal(err)
					}
					expectedFailures := 4
					if tc.valid {
						expectedFailures = 0
					}
					if report.Failures != expectedFailures || (!tc.valid && report.RequestsPerSecond != 0) {
						t.Fatalf("load disagrees with SDK: %+v", report)
					}
				})
			}
		}
	}
}
