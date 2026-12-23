package request

import (
	"encoding/json"
	"testing"

	"github.com/openai/openai-go/v4/responses"
	"github.com/tingly-dev/tingly-box/internal/protocol"
)

func TestResponsesToGoogleParallelMultiTurn(t *testing.T) {
	var req responses.ResponseNewParams
	raw := `{"model":"test","instructions":"Be concise","input":[{"role":"user","content":"lookup"},{"type":"function_call","call_id":"a","name":"lookup","arguments":"{\"x\":1}"},{"type":"function_call","call_id":"b","name":"lookup","arguments":"{\"x\":2}"},{"type":"function_call_output","call_id":"b","output":"second"},{"type":"function_call_output","call_id":"a","output":"first"},{"role":"assistant","content":"done"},{"role":"user","content":"again"},{"type":"function_call","call_id":"c","name":"lookup","arguments":"{}"},{"type":"function_call_output","call_id":"c","output":"third"}]}`
	processed, err := protocol.PreprocessInputData([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(processed, &req); err != nil {
		t.Fatal(err)
	}
	_, contents, config, err := ConvertResponsesToGoogleRequest(&req, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(contents) != 7 || config.SystemInstruction == nil {
		t.Fatalf("contents=%#v config=%#v", contents, config)
	}
	if len(contents[1].Parts) != 2 || len(contents[2].Parts) != 2 {
		t.Fatal("parallel calls/results not grouped")
	}
	for i, id := range []string{"a", "b"} {
		call := contents[1].Parts[i].FunctionCall
		result := contents[2].Parts[i].FunctionResponse
		if call.ID != id || result.ID != id || result.Name != "lookup" {
			t.Fatalf("wrong association: %#v %#v", call, result)
		}
	}
	if call := contents[5].Parts[0].FunctionCall; call.ID != "c" {
		t.Fatalf("second turn: %#v", call)
	}
	if result := contents[6].Parts[0].FunctionResponse; result.ID != "c" || result.Response["output"] != "third" {
		t.Fatalf("second turn result: %#v", result)
	}
}

func TestResponsesToGoogleRejectPreviousID(t *testing.T) {
	var req responses.ResponseNewParams
	if err := json.Unmarshal([]byte(`{"model":"test","previous_response_id":"resp_unknown","input":"hello"}`), &req); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ConvertResponsesToGoogleRequest(&req, 100); err == nil {
		t.Fatal("server-side history silently ignored")
	}
}
