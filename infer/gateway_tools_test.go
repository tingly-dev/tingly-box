package infer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestBoxToolBridge exercises the existing Box protocol adapters. Point it
// only at the isolated local-chat fixture documented in README.
func TestBoxToolBridge(t *testing.T) {
	port := os.Getenv("TINGLY_TOOL_BOX_PORT")
	if port == "" {
		t.Skip("requires a loopback Box fixture")
	}
	n, err := strconv.Atoi(port)
	key := os.Getenv("TINGLY_TOOL_BOX_TOKEN")
	if err != nil || n < 1 || n > 65535 || key == "" {
		t.Fatal("expected a loopback port and Box model token")
	}
	client := &http.Client{Timeout: 90 * time.Second, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	for _, api := range []string{"openai/v1/chat/completions", "anthropic/v1/messages"} {
		t.Run(api, func(t *testing.T) {
			oa := strings.HasPrefix(api, "openai")
			history := []any{map[string]string{"role": "user", "content": "Call get_weather with city Paris. Use the tool."}}
			body := map[string]any{"model": "local-chat", "max_tokens": 80, "tool_choice": "required", "tools": json.RawMessage(weather)}
			if !oa {
				var defs []Tool
				if err := json.Unmarshal([]byte(weather), &defs); err != nil {
					t.Fatal(err)
				}
				f := defs[0].Function
				body["tools"] = []any{map[string]any{"name": f.Name, "description": f.Description, "input_schema": f.Parameters}}
				body["tool_choice"] = map[string]string{"type": "any"}
			}
			request := func(stream bool) string {
				t.Helper()
				body["messages"] = history
				body["stream"] = stream
				if oa && stream {
					body["stream_options"] = map[string]bool{"include_usage": true}
				} else {
					delete(body, "stream_options")
				}
				data, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}
				req, err := http.NewRequestWithContext(t.Context(), "POST", fmt.Sprintf("http://127.0.0.1:%d/tingly/%s", n, api), bytes.NewReader(data))
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+key)
				if !oa {
					req.Header.Set("anthropic-version", "2023-06-01")
				}
				resp, err := client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
				if err != nil || resp.StatusCode != 200 {
					t.Fatalf("%d %v %s", resp.StatusCode, err, b)
				}
				return string(b)
			}
			full := request(false)
			frames := request(true)
			if strings.Contains(frames, "<tool_call>") || strings.Contains(frames, "server_error") {
				t.Fatal(frames)
			}
			const result = "Paris: 25 degrees Celsius."
			if oa {
				var out struct {
					Choices []struct {
						Message json.RawMessage
						Finish  string `json:"finish_reason"`
					}
				}
				if json.Unmarshal([]byte(full), &out) != nil || len(out.Choices) != 1 || out.Choices[0].Finish != "tool_calls" {
					t.Fatal(full)
				}
				raw := out.Choices[0].Message
				var msg Message
				if json.Unmarshal(raw, &msg) != nil || len(msg.ToolCalls) != 1 || msg.ToolCalls[0].Function.Name != "get_weather" || !strings.Contains(msg.ToolCalls[0].Function.Arguments, "Paris") {
					t.Fatal(full)
				}
				if !strings.Contains(frames, `"finish_reason":"tool_calls"`) || !strings.Contains(frames, "[DONE]") || !strings.Contains(frames, "get_weather") || !strings.Contains(frames, "Paris") {
					t.Fatal(frames)
				}
				history = append(history, raw, map[string]string{"role": "tool", "tool_call_id": msg.ToolCalls[0].ID, "content": result})
			} else {
				var out struct {
					Content []struct {
						ID, Name, Type string
						Input          map[string]string
					}
					Stop string `json:"stop_reason"`
				}
				if json.Unmarshal([]byte(full), &out) != nil || len(out.Content) != 1 || out.Stop != "tool_use" {
					t.Fatal(full)
				}
				call := out.Content[0]
				if call.Type != "tool_use" || call.ID == "" || call.Name != "get_weather" || call.Input["city"] != "Paris" {
					t.Fatal(full)
				}
				rest := frames
				for _, marker := range []string{"message_start", "content_block_start", "tool_use", "input_json_delta", "Paris", "content_block_stop", "message_delta", `"stop_reason":"tool_use"`, "message_stop"} {
					var ok bool
					_, rest, ok = strings.Cut(rest, marker)
					if !ok {
						t.Fatalf("missing or misplaced %q in %s", marker, frames)
					}
				}
				history = append(history, map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": call.ID, "name": call.Name, "input": call.Input}}}, map[string]any{"role": "user", "content": []any{map[string]string{"type": "tool_result", "tool_use_id": call.ID, "content": result}}})
			}
			delete(body, "tool_choice")
			answer := request(false)
			var out struct {
				Content []struct{ Text string }
				Choices []struct{ Message Message }
			}
			if json.Unmarshal([]byte(answer), &out) != nil {
				t.Fatal(answer)
			}
			if oa {
				if len(out.Choices) != 1 || !strings.Contains(out.Choices[0].Message.Content, "25") {
					t.Fatal(answer)
				}
			} else if len(out.Content) != 1 || !strings.Contains(out.Content[0].Text, "25") {
				t.Fatal(answer)
			}
		})
	}
}
