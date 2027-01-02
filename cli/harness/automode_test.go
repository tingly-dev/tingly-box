package main

import "testing"

func TestFirstToolResult(t *testing.T) {
	out := []byte(`{"type":"system"}
{"type":"user","message":{"role":"user","content":"plain string"}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":"hello-from-vmodel"}]}}
`)
	if got := firstToolResult(out); got != "hello-from-vmodel" {
		t.Fatalf("got %q", got)
	}
	if got := firstToolResult([]byte("garbage\n")); got != "" {
		t.Fatalf("got %q", got)
	}
}
