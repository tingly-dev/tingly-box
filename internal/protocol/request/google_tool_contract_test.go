package request

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/openai/openai-go/v4"
	"google.golang.org/genai"
)

func TestGoogleToolContractOpenAI(t *testing.T) {
	var req openai.ChatCompletionNewParams
	if err := json.Unmarshal([]byte(`{"model":"test","messages":[{"role":"user","content":[{"type":"text","text":"describe"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AQID"}}]},{"role":"assistant","tool_calls":[{"id":"id_a","type":"function","function":{"name":"lookup","arguments":"{\"n\":9007199254740993}"}},{"id":"id_b","type":"function","function":{"name":"other","arguments":"{}"}}]},{"role":"tool","tool_call_id":"id_b","content":"done"},{"role":"tool","tool_call_id":"id_a","content":"{\"n\":9007199254740993}"}]}`), &req); err != nil {
		t.Fatal(err)
	}
	_, contents, _ := ConvertOpenAIToGoogleRequest(&req, 100)
	if len(contents) != 4 || len(contents[0].Parts) != 2 {
		t.Fatalf("lost content: %#v", contents)
	}
	blob := contents[0].Parts[1].InlineData
	if blob == nil || string(blob.Data) != "\x01\x02\x03" || blob.MIMEType != "image/png" {
		t.Fatalf("image = %#v", blob)
	}
	call := contents[1].Parts[0].FunctionCall
	if call.ID != "id_a" || call.Name != "lookup" || call.Args["n"] != json.Number("9007199254740993") {
		t.Fatalf("call = %#v", call)
	}
	for i, want := range []struct{ id, name string }{{"id_b", "other"}, {"id_a", "lookup"}} {
		result := contents[i+2].Parts[0].FunctionResponse
		if result.ID != want.id || result.Name != want.name || len(result.Parts) != 0 {
			t.Fatalf("result = %#v", result)
		}
		wire, err := json.Marshal(result.Response)
		if err != nil || (i == 0 && string(wire) != `{"output":"done"}`) || (i == 1 && !strings.Contains(string(wire), "9007199254740993")) {
			t.Fatalf("response = %s, err = %v", wire, err)
		}
	}
}

func TestGoogleToolContractAnthropic(t *testing.T) {
	var req anthropic.MessageNewParams
	if err := json.Unmarshal([]byte(`{"model":"test","max_tokens":100,"messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AQID"}}]},{"role":"assistant","content":[{"type":"tool_use","id":"tool_a","name":"lookup","input":{"n":9007199254740993}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"tool_a","content":"{\"n\":9007199254740993}"}]}]}`), &req); err != nil {
		t.Fatal(err)
	}
	_, contents, _ := ConvertAnthropicToGoogleRequest(&req, 100)
	if len(contents) != 3 {
		t.Fatalf("contents = %#v", contents)
	}
	blob := contents[0].Parts[0].InlineData
	if blob == nil || string(blob.Data) != "\x01\x02\x03" {
		t.Fatalf("image = %#v", blob)
	}
	call := contents[1].Parts[0].FunctionCall
	result := contents[2].Parts[0].FunctionResponse
	if call.ID != "tool_a" || call.Name != "lookup" || call.Args["n"] == nil ||
		result.ID != call.ID || result.Name != call.Name || result.Response["n"] != json.Number("9007199254740993") {
		t.Fatalf("call = %#v, result = %#v", call, result)
	}
}

func TestGoogleToolChoiceContract(t *testing.T) {
	for choice, want := range map[string]genai.FunctionCallingConfigMode{
		"auto":     genai.FunctionCallingConfigModeAuto,
		"none":     genai.FunctionCallingConfigModeNone,
		"required": genai.FunctionCallingConfigModeAny,
	} {
		var req openai.ChatCompletionNewParams
		if err := json.Unmarshal([]byte(`{"tool_choice":"`+choice+`"}`), &req); err != nil {
			t.Fatal(err)
		}
		if got := ConvertOpenAIToGoogleToolChoice(&req.ToolChoice).FunctionCallingConfig.Mode; got != want {
			t.Errorf("%s: got %s, want %s", choice, got, want)
		}
	}
}

func TestGoogleAnthropicToolResultMediaAndError(t *testing.T) {
	const input = `{"model":"test","max_tokens":100,"tool_choice":{"type":"none"},"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"tool_a","name":"lookup","input":{}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"tool_a","is_error":true,"content":[{"type":"text","text":"failed"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AQID"}}]}]}]}`
	var req anthropic.MessageNewParams
	if err := json.Unmarshal([]byte(input), &req); err != nil {
		t.Fatal(err)
	}
	var beta anthropic.BetaMessageNewParams
	if err := json.Unmarshal([]byte(input), &beta); err != nil {
		t.Fatal(err)
	}
	_, v1Contents, v1Config := ConvertAnthropicToGoogleRequest(&req, 100)
	_, betaContents, betaConfig := ConvertAnthropicBetaToGoogleRequest(&beta, 100)
	for i, contents := range [][]*genai.Content{v1Contents, betaContents} {
		result := contents[1].Parts[0].FunctionResponse
		if result.ID != "tool_a" || result.Name != "lookup" || result.Response["error"] != "failed" || len(result.Parts) != 1 || string(result.Parts[0].InlineData.Data) != "\x01\x02\x03" {
			t.Fatalf("variant %d: %#v", i, result)
		}
	}
	for _, config := range []*genai.GenerateContentConfig{v1Config, betaConfig} {
		if config.ToolConfig == nil || config.ToolConfig.FunctionCallingConfig.Mode != genai.FunctionCallingConfigModeNone {
			t.Fatalf("tool choice = %#v", config.ToolConfig)
		}
	}
}
