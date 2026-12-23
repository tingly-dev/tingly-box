package protocoltest

import (
	"fmt"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tingly-dev/tingly-box/internal/protocol"
)

// runGoogleChatAudit exercises the real gateway and Google SDK with synthetic responses.
func runGoogleChatAudit(t flagTB, env *TestEnv, streaming bool) {
	const response = `{"candidates":[{"content":{"role":"model","parts":[{"thought":true,"text":"hidden-thought"},{"text":"visible-answer"},{"functionCall":{"name":"first","args":{"n":1}}},{"functionCall":{"name":"second","args":{"n":2}}}]},"finishReason":"STOP"}]}`
	scenario := Scenario{Name: "google_chat_audit", MockResponses: map[ResponseFormat]MockResponseBuilder{FormatGoogle: {
		NonStream: func() (int, []byte) { return 200, []byte(response) },
		Stream:    func() []string { return []string{"data: " + response} },
	}}}
	env.SetupRoute(protocol.TypeOpenAIChat, protocol.TypeGoogle, scenario)
	model := env.findRouteModel(protocol.TypeOpenAIChat, protocol.TypeGoogle, scenario.Name)
	path, body := buildRequest(protocol.TypeOpenAIChat, model, streaming)
	status, raw := sendRaw(t, env, path, body)
	if status != 200 || strings.Contains(raw, "hidden-thought") || !strings.Contains(raw, "visible-answer") {
		t.Fatalf("HTTP %d: %s", status, raw)
	}
	var calls []gjson.Result
	if streaming {
		for _, line := range strings.Split(raw, "\n") {
			if strings.HasPrefix(line, "data: {") {
				calls = append(calls, gjson.Parse(strings.TrimPrefix(line, "data: ")).Get("choices.0.delta.tool_calls").Array()...)
			}
		}
	} else {
		calls = gjson.Get(raw, "choices.0.message.tool_calls").Array()
	}
	if len(calls) != 2 {
		t.Fatalf("expected 2 tool calls: %s", raw)
	}
	if calls[0].Get("id").String() == "" || calls[1].Get("id").String() == "" || calls[0].Get("id").String() == calls[1].Get("id").String() {
		t.Fatalf("invalid tool IDs: %s", raw)
	}
	if streaming && (calls[0].Get("index").Int() != 0 || calls[1].Get("index").Int() != 1 || !calls[0].Get("index").Exists() || !calls[1].Get("index").Exists()) {
		t.Fatalf("invalid tool indices: %s", raw)
	}
}

func googleChatAuditCases() []recorderCase {
	var out []recorderCase
	for _, streaming := range []bool{false, true} {
		out = append(out, recorderCase{name: fmt.Sprintf("google_chat/thought_parallel/stream=%t", streaming), scenario: "google_chat_audit", source: protocol.TypeOpenAIChat, target: protocol.TypeGoogle, streaming: streaming, run: func(t flagTB, env *TestEnv) { runGoogleChatAudit(t, env, streaming) }})
	}
	return out
}
