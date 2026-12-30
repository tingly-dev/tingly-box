package protocoltest

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func assertContentCorruptionRejected(t *testing.T, env *DuoEnv, mode string) {
	t.Helper()
	failed := false
	for _, c := range env.RunFunctionalChecks(DuoDefaultRoute, 1024) {
		if strings.HasPrefix(c.Name, mode+"/") && !c.Pass {
			failed = true
		}
	}
	if !failed {
		t.Fatalf("corrupt %s response passed functional validation", mode)
	}
	if mode == "stream" {
		if _, err := env.DrainStreaming(DuoDefaultRoute, BuildConversationBody(DuoDefaultRoute, 1024, true), 0); err == nil {
			t.Fatal("corrupt stream passed memory validation")
		}
		report, err := env.RunTrioLoad(DuoDefaultRoute, 1024, 2, 2, 1, 0)
		if err != nil {
			t.Fatal(err)
		}
		if report.Failures != 4 || report.RequestsPerSecond != 0 {
			t.Fatalf("corrupt stream counted as success: %+v", report)
		}
	}
}

func TestDuoRegressionExtraNonstreamText(t *testing.T) {
	env := newContentTestEnv(t, func(raw []byte) []byte {
		var response map[string]any
		if json.Unmarshal(raw, &response) != nil {
			return raw
		}
		content := response["content"].([]any)
		response["content"] = append([]any{map[string]any{"type": "text", "text": "UNEXPECTED TEXT "}}, content...)
		encoded, _ := json.Marshal(response)
		return encoded
	})
	assertContentCorruptionRejected(t, env, "nonstream")
}

func TestDuoRegressionContentBlockStartText(t *testing.T) {
	env := newContentTestEnv(t, func(raw []byte) []byte {
		lines := strings.Split(string(raw), "\n")
		for i, line := range lines {
			payload, ok := strings.CutPrefix(line, "data: ")
			if !ok {
				continue
			}
			var event map[string]any
			if json.Unmarshal([]byte(payload), &event) != nil {
				continue
			}
			if event["type"] == "content_block_start" {
				event["content_block"].(map[string]any)["text"] = "UNEXPECTED TEXT "
				encoded, _ := json.Marshal(event)
				lines[i] = "data: " + string(encoded)
			}
		}
		return []byte(strings.Join(lines, "\n"))
	})
	assertContentCorruptionRejected(t, env, "stream")
}

func TestDuoRegressionStreamError(t *testing.T) {
	env := newContentTestEnv(t, func(raw []byte) []byte {
		return bytes.Replace(raw, []byte("event: message_stop\n"), []byte("event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"upstream failed\"}}\n\nevent: message_stop\n"), 1)
	})
	assertContentCorruptionRejected(t, env, "stream")
}

func TestDuoRegressionLargeValidFrame(t *testing.T) {
	mock := newDuoUsageMock()
	defer mock.Close()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{"model":"x","stream":true}`))
	mock.messages(rec, req)
	expected := strings.Repeat("x", 70*1024)
	raw := bytes.ReplaceAll(rec.Body.Bytes(), []byte(duoUsageMockText), []byte(expected))
	result, _, err := readDuoStream(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if err := validateDuoStream(result, expected); err != nil {
		t.Errorf("valid 70KiB SSE text frame rejected: %v (parsed %d/%d bytes)", err, len(result.Content), len(expected))
	}
}

func TestDuoValidSplitText(t *testing.T) {
	env := newContentTestEnv(t, func(raw []byte) []byte {
		var response map[string]any
		if json.Unmarshal(raw, &response) == nil {
			response["content"] = []any{map[string]any{"type": "text", "text": duoUsageMockText[:5]}, map[string]any{"type": "text", "text": duoUsageMockText[5:]}}
			encoded, _ := json.Marshal(response)
			return encoded
		}
		raw = bytes.ReplaceAll(raw, []byte(`"text":"","type":"text"`), []byte(`"text":"`+duoUsageMockText[:5]+`","type":"text"`))
		return bytes.ReplaceAll(raw, []byte(duoUsageMockText), []byte(duoUsageMockText[5:]))
	})
	for _, check := range env.RunFunctionalChecks(DuoDefaultRoute, 1024) {
		if !check.Pass {
			t.Fatalf("valid split text: %s %s", check.Name, check.Detail)
		}
	}
	if _, err := env.DrainStreaming(DuoDefaultRoute, BuildConversationBody(DuoDefaultRoute, 1024, true), 0); err != nil {
		t.Fatal(err)
	}
	report, err := env.RunTrioLoad(DuoDefaultRoute, 1024, 2, 2, 1, 0)
	if err != nil || report.Failures != 0 {
		t.Fatalf("valid split load: %+v %v", report, err)
	}
}

func TestDuoStreamFrameFailures(t *testing.T) {
	mock := newDuoUsageMock()
	defer mock.Close()
	rec := httptest.NewRecorder()
	mock.messages(rec, httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{"model":"x","stream":true}`)))
	valid := rec.Body.String()
	stop := "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	for _, tc := range []struct{ name, raw string }{
		{"error-after-stop", valid + "event: error\ndata: {\"type\":\"error\"}\n\n"},
		{"malformed-json", valid + "event: ping\ndata: {broken\n\n"},
		{"early-stop", stop + valid},
		{"duplicate-stop", valid + stop},
		{"missing-blank-terminator", strings.TrimSuffix(valid, "\n")},
		{"event-payload-mismatch", strings.Replace(valid, "event: message_stop", "event: ping", 1)},
		{"unknown-block", strings.Replace(valid, `"index":0`, `"index":7`, 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := readDuoStream(strings.NewReader(tc.raw)); err == nil {
				t.Fatal("invalid stream accepted")
			}
		})
	}
	var multilineFrames []string
	for _, line := range strings.Split(valid, "\n") {
		if payload, ok := strings.CutPrefix(line, "data: "); ok {
			var formatted bytes.Buffer
			if err := json.Indent(&formatted, []byte(payload), "", "  "); err != nil {
				t.Fatal(err)
			}
			line = "data: " + strings.ReplaceAll(formatted.String(), "\n", "\ndata: ")
		}
		multilineFrames = append(multilineFrames, line)
	}
	multiline := strings.Join(multilineFrames, "\n")
	if result, _, err := readDuoStream(strings.NewReader(multiline)); err != nil {
		t.Fatal("valid multiline SSE JSON", err)
	} else if err := validateDuoStream(result, duoUsageMockText); err != nil {
		t.Fatal(err)
	}
}
