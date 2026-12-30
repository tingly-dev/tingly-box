// Package inproctools holds what Tingly Box's in-process built-in MCP sources
// (Images, Advisor) share: the rule-model list they offer an agent and the
// error results the agent sees.
package inproctools

import (
	"encoding/json"
	"fmt"
	"strings"

	coretool "github.com/tingly-dev/tingly-box/internal/tool"
)

// RuleModel is a request model of an active rule a built-in tool can use.
type RuleModel struct {
	Name      string   `json:"name"`
	Providers []string `json:"providers,omitempty"`
}

// Errorf returns an error tool result with a formatted message.
func Errorf(format string, a ...any) coretool.ToolResult {
	return coretool.ErrorToolResult(fmt.Sprintf(format, a...))
}

// ModelListError is the error an agent gets for a missing or unknown model:
// the lead, then the models it can call again with (also as structured content).
func ModelListError(lead string, models []RuleModel) coretool.ToolResult {
	var b strings.Builder
	b.WriteString(lead)
	b.WriteString(" Call again with one of these models:\n")
	for _, m := range models {
		b.WriteString("- ")
		b.WriteString(m.Name)
		if len(m.Providers) > 0 {
			b.WriteString(" (")
			b.WriteString(strings.Join(m.Providers, ", "))
			b.WriteString(")")
		}
		b.WriteString("\n")
	}
	r := coretool.ErrorToolResult(strings.TrimRight(b.String(), "\n"))
	r.StructuredContent = map[string]any{"models": models}
	return r
}

// UpstreamMessage extracts an OpenAI-style error message from a gateway
// response body, or a trimmed copy of the body.
func UpstreamMessage(body []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &e) == nil && e.Error.Message != "" {
		return e.Error.Message
	}
	msg := strings.TrimSpace(string(body))
	if len(msg) > 500 {
		msg = msg[:500] + "…"
	}
	if msg == "" {
		msg = "no details"
	}
	return msg
}
