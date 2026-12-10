package protocoltest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// The mock only accepts the already configured local test token and project.
// No real Antigravity credentials, network calls or external fixtures are used.
func runAntigravityResponses(t flagTB, env *TestEnv, streaming bool) {
	t.Helper()
	const first = `{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"id":"call_a","name":"lookup","args":{"n":1}}},{"functionCall":{"id":"call_b","name":"lookup","args":{"n":2}}}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":3,"thoughtsTokenCount":2}}`
	const final = `{"candidates":[{"content":{"role":"model","parts":[{"text":"Both results received"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":15,"candidatesTokenCount":4}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wantPath := "/v1internal:generateContent"
		if streaming {
			wantPath = "/v1internal:streamGenerateContent"
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil || r.URL.Path != wantPath || r.Header.Get("Authorization") != "Bearer local-antigravity-test" || gjson.GetBytes(raw, "project").String() != "local-project" {
			http.Error(w, "invalid local envelope", 400)
			return
		}
		var calls, results []gjson.Result
		for _, content := range gjson.GetBytes(raw, "request.contents").Array() {
			for _, part := range content.Get("parts").Array() {
				if call := part.Get("functionCall"); call.Exists() {
					calls = append(calls, call)
				}
				if result := part.Get("functionResponse"); result.Exists() {
					results = append(results, result)
				}
			}
		}
		body := first
		if len(results) != 0 {
			if len(calls) != 2 || len(results) != 2 {
				http.Error(w, "bad parallel history", 400)
				return
			}
			for i, id := range []string{"call_a", "call_b"} {
				if calls[i].Get("id").String() != id || results[i].Get("id").String() != id || results[i].Get("name").String() != "lookup" || results[i].Get("response.output").String() != fmt.Sprintf("result-%d", i+1) {
					http.Error(w, "bad tool correlation", 400)
					return
				}
			}
			body = final
		}
		if !streaming {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"response":%s}`, body)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		// Separate the actual parts, finish marker, and trailing usage.
		for _, part := range gjson.Get(body, "candidates.0.content.parts").Array() {
			fmt.Fprintf(w, "data: {\"response\":{\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[%s]}}]}}\n\n", part.Raw)
			w.(http.Flusher).Flush()
		}
		fmt.Fprint(w, "data: {\"response\":{\"candidates\":[{\"finishReason\":\"STOP\"}]}}\n\n")
		fmt.Fprintf(w, "data: {\"response\":{\"usageMetadata\":%s}}\n\n", gjson.Get(body, "usageMetadata").Raw)
		w.(http.Flusher).Flush()
	}))
	defer server.Close()
	s := Scenario{Name: "antigravity_parallel_roundtrip"}
	source, target := protocol.TypeOpenAIResponses, protocol.TypeGoogle
	env.setupRouteCore(source, target, s, nil, func(p *typ.Provider) {
		p.APIBase = server.URL
		p.Token = ""
		p.AuthType = typ.AuthTypeOAuth
		p.OAuthDetail = &typ.OAuthDetail{Issuer: ai.IssuerAntigravity, AccessToken: "local-antigravity-test", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339), ExtraFields: map[string]any{"project_id": "local-project"}}
	})
	model := env.findRouteModel(source, target, s.Name)
	path := "/tingly/openai/v1/responses"
	input := []any{map[string]any{"role": "user", "content": "look up both"}}
	send := func() gjson.Result {
		raw, _ := json.Marshal(map[string]any{"model": model, "input": input, "stream": streaming, "tools": []any{map[string]any{"type": "function", "name": "lookup", "parameters": map[string]any{"type": "object", "properties": map[string]any{"n": map[string]any{"type": "integer"}}}}}})
		status, body := sendRaw(t, env, path, raw)
		if status != 200 {
			t.Fatalf("HTTP %d: %s", status, body)
		}
		if !streaming {
			return gjson.Parse(body)
		}
		var completed gjson.Result
		count := 0
		argumentDeltas := map[string]string{}
		argumentDone := map[string]string{}
		lastSeq := int64(-1)
		for _, line := range strings.Split(body, "\n") {
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			v := gjson.Parse(strings.TrimPrefix(line, "data: "))
			if !v.Get("type").Exists() {
				continue
			}
			seq := v.Get("sequence_number").Int()
			if seq <= lastSeq {
				t.Fatalf("non-increasing sequence: %s", line)
			}
			lastSeq = seq
			switch v.Get("type").String() {
			case "response.function_call_arguments.delta":
				argumentDeltas[v.Get("item_id").String()] += v.Get("delta").String()
			case "response.function_call_arguments.done":
				argumentDone[v.Get("item_id").String()] = v.Get("arguments").String()
			case "response.completed":
				completed = v.Get("response")
				count++
			}
		}
		if count != 1 {
			t.Fatalf("expected one completed event, got %d: %s", count, body)
		}
		for _, item := range completed.Get("output").Array() {
			if item.Get("type").String() != "function_call" {
				continue
			}
			id, args := item.Get("id").String(), item.Get("arguments").String()
			if args == "" || argumentDeltas[id] != args || argumentDone[id] != args {
				t.Fatalf("argument lifecycle mismatch for %s: %q / %q / %q", id, argumentDeltas[id], argumentDone[id], args)
			}
		}
		return completed
	}
	reply := send()
	output := reply.Get("output").Array()
	if len(output) != 2 || reply.Get("usage.output_tokens").Int() != 5 {
		t.Fatalf("first round: %s", reply.Raw)
	}
	for i, item := range output {
		id := fmt.Sprintf("call_%c", 'a'+rune(i))
		if item.Get("call_id").String() != id || item.Get("name").String() != "lookup" || !strings.HasPrefix(item.Get("id").String(), "fc_") {
			t.Fatalf("bad call: %s", item.Raw)
		}
		input = append(input, json.RawMessage(item.Raw))
	}
	// Deliberately return results out of order; the converter must pair them.
	for i := 1; i >= 0; i-- {
		input = append(input, map[string]any{"type": "function_call_output", "call_id": output[i].Get("call_id").String(), "output": fmt.Sprintf("result-%d", i+1)})
	}
	reply = send()
	if reply.Get("output.0.content.0.text").String() != "Both results received" || reply.Get("usage.output_tokens").Int() != 4 {
		t.Fatalf("second round: %s", reply.Raw)
	}
}

func antigravityResponsesCases() []recorderCase {
	var cases []recorderCase
	for _, streaming := range []bool{false, true} {
		cases = append(cases, recorderCase{name: fmt.Sprintf("antigravity/parallel_roundtrip/stream=%t", streaming), scenario: "antigravity_parallel_roundtrip", source: protocol.TypeOpenAIResponses, target: protocol.TypeGoogle, streaming: streaming, run: func(t flagTB, env *TestEnv) { runAntigravityResponses(t, env, streaming) }})
	}
	return cases
}

func (m *Matrix) ExecuteAllAntigravity() []TestResult {
	return m.runRecorderCases(append(antigravityResponsesCases(), googleChatAuditCases()...))
}
