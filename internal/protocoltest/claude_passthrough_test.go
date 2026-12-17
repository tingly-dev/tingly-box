package protocoltest

import "testing"

// TestClaudePassthrough is the go-test entry point of the Claude Code
// pass-through contract suite (claude_passthrough.go): every case runs as a
// parallel subtest against its own gateway env and asserts on the body the
// mock upstream received.
func TestClaudePassthrough(t *testing.T) {
	for _, c := range claudePassthroughCases() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := runRecorderCase(c)
			if r.Failed() {
				for _, e := range r.Errors {
					t.Errorf("%s: %s", e.Assertion, e.Error)
				}
			}
		})
	}
}
