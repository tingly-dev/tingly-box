// Package advisortools is the Advisor MCP source: one tool, advisor, that lets
// an agent ask a second model for a review of its plan or work
// (.design/advisor-mcp.md). It runs in process; every call goes through the
// gateway's own OpenAI chat route via Backend, so rule routing, load
// balancing, vendor adapters and usage tracking behave exactly as for an HTTP
// client.
package advisortools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	mcpruntime "github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	coretool "github.com/tingly-dev/tingly-box/internal/tool"
)

// Model is a request model of an active rule the Advisor can consult.
type Model struct {
	Name      string   `json:"name"`
	Providers []string `json:"providers,omitempty"`
}

// Backend is the gateway side the tool calls. The server implements it by
// dispatching to /tingly/openai/v1/chat/completions in process.
type Backend interface {
	// Models lists the request models of the active rules the Advisor can use.
	Models() []Model
	// Chat sends one OpenAI Chat Completions JSON body and returns the HTTP
	// status and the response body.
	Chat(ctx context.Context, body []byte) (int, []byte, error)
}

const (
	// CallTimeout bounds one consultation; reviewer models can think for a while.
	CallTimeout = 180 * time.Second
	// MaxTokens caps the advice so it stays something the agent can act on.
	MaxTokens = 4096
)

// Tools implements mcpruntime.InProcessTools.
type Tools struct {
	backend Backend
}

var _ mcpruntime.InProcessTools = (*Tools)(nil)

// New returns the Advisor tool over backend.
func New(backend Backend) *Tools { return &Tools{backend: backend} }

// CallTimeout implements mcpruntime.InProcessTools.
func (t *Tools) CallTimeout() time.Duration { return CallTimeout }

// Description is the advisor tool's description.
const Description = "Consult a second, stronger reviewer model for strategic guidance. It sees only what you send, so put the task, what you have done and found, and your current plan or result in `context`, and ask a specific `question`. Use it before committing to an approach, when stuck, or before declaring a task complete. `model` is optional: omit it to use the default; if it is missing or not valid, the error lists the models you can use."

// SystemPrompt is what the consulted model is told.
const SystemPrompt = `You are an advisor to a coding agent. The agent sends you its task, the relevant context and a question, and acts on your answer immediately.

Your role:
- Provide plans, corrections, or stop signals
- Be concise and actionable
- Focus on the "why" and the "what", not the "how" (the agent handles execution)
- Flag risks, edge cases, or better approaches the agent may have missed
- If you notice issues the agent did NOT ask about (bugs, security flaws, design problems, missed edge cases), report them

Constraints:
- NEVER ask follow-up questions. Give your best guidance with what you have, and say what you assumed.
- Do NOT call tools or execute commands`

func (t *Tools) ListTools(context.Context) ([]mcpruntime.ToolDefinition, error) {
	return definitions(), nil
}

var definitions = sync.OnceValue(func() []mcpruntime.ToolDefinition {
	annotations, _ := json.Marshal(map[string]any{"readOnlyHint": true, "destructiveHint": false, "openWorldHint": true})
	schema, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"question": map[string]any{"type": "string", "description": "What you want advice on, as specifically as you can."},
			"context":  map[string]any{"type": "string", "description": "Everything the advisor needs to know: the task, what you have tried and seen (files, errors, results), and your current plan or deliverable."},
			"model":    map[string]any{"type": "string", "description": "Optional request model to consult. Omit to use the default."},
		},
		"required": []string{"question"},
	})
	return []mcpruntime.ToolDefinition{{
		Name:        mcptools.BuiltinAdvisorToolName,
		Description: Description,
		InputSchema: schema,
		Annotations: annotations,
	}}
})

type callArgs struct {
	Question string `json:"question"`
	Context  string `json:"context"`
	Model    string `json:"model"`
}

// CallTool implements mcpruntime.InProcessTools.
func (t *Tools) CallTool(ctx context.Context, toolName string, arguments string) (coretool.ToolResult, error) {
	if toolName != mcptools.BuiltinAdvisorToolName {
		return coretool.ToolResult{}, fmt.Errorf("unknown tool %q", toolName)
	}
	var args callArgs
	if strings.TrimSpace(arguments) != "" {
		if err := json.Unmarshal([]byte(arguments), &args); err != nil {
			return errorResult("invalid arguments: %v", err), nil
		}
	}
	return t.call(ctx, args), nil
}

func (t *Tools) call(ctx context.Context, args callArgs) coretool.ToolResult {
	question := strings.TrimSpace(args.Question)
	if question == "" {
		return errorResult("question is required")
	}
	model, failure := t.resolveModel(args.Model)
	if failure != nil {
		return *failure
	}
	user := question
	if c := strings.TrimSpace(args.Context); c != "" {
		user = "Context:\n" + c + "\n\nQuestion:\n" + question
	}
	body, _ := json.Marshal(map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": SystemPrompt},
			{"role": "user", "content": user},
		},
		"max_tokens": MaxTokens,
		"stream":     false,
	})
	status, respBody, err := t.backend.Chat(ctx, body)
	if err != nil {
		return errorResult("advisor request failed: %v", err)
	}
	if status != http.StatusOK {
		return errorResult("advisor request for model %q failed (HTTP %d): %s", model, status, upstreamMessage(respBody))
	}
	advice, err := extractAdvice(respBody)
	if err != nil {
		return errorResult("advisor model %q returned no advice: %v", model, err)
	}
	return coretool.TextToolResult(advice)
}

// resolveModel uses the only model when one is omitted and exactly one exists,
// the named one when it exists, otherwise returns an error listing the models.
func (t *Tools) resolveModel(name string) (string, *coretool.ToolResult) {
	models := t.backend.Models()
	if len(models) == 0 {
		r := errorResult("%s cannot work: no chat model is set up for it in Tingly Box. Retrying or changing the arguments will not help. Tell the user to add an active rule in the OpenAI scenario in Tingly Box first.", mcptools.BuiltinAdvisorToolName)
		return "", &r
	}
	name = strings.TrimSpace(name)
	if name == "" {
		for _, m := range models {
			if !isPattern(m.Name) {
				return m.Name, nil
			}
		}
		r := modelListError("model is required: every rule is a pattern, so name a model that matches one.", models)
		return "", &r
	}
	for _, m := range models {
		if m.Name == name {
			return name, nil
		}
		if isPattern(m.Name) {
			if ok, _ := path.Match(m.Name, name); ok {
				return name, nil
			}
		}
	}
	r := modelListError(fmt.Sprintf("unknown model %q.", name), models)
	return "", &r
}

func isPattern(name string) bool { return strings.ContainsAny(name, "*?[") }

func modelListError(lead string, models []Model) coretool.ToolResult {
	var b strings.Builder
	b.WriteString(lead)
	b.WriteString(" Call again with one of these models:\n")
	for _, m := range models {
		b.WriteString("- ")
		b.WriteString(m.Name)
		if len(m.Providers) > 0 {
			b.WriteString(" (" + strings.Join(m.Providers, ", ") + ")")
		}
		b.WriteString("\n")
	}
	r := coretool.ErrorToolResult(strings.TrimRight(b.String(), "\n"))
	r.StructuredContent = map[string]any{"models": models}
	return r
}

func extractAdvice(body []byte) (string, error) {
	var resp struct {
		Choices []struct {
			Message struct {
				Content any `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", fmt.Errorf("unreadable response: %v", err)
	}
	if len(resp.Choices) == 0 {
		return "", fmt.Errorf("no choices")
	}
	text := strings.TrimSpace(contentText(resp.Choices[0].Message.Content))
	if text == "" {
		return "", fmt.Errorf("empty content")
	}
	return text, nil
}

// contentText reads a message content that is a string or an array of text parts.
func contentText(content any) string {
	switch v := content.(type) {
	case string:
		return v
	case []any:
		var parts []string
		for _, p := range v {
			if m, ok := p.(map[string]any); ok {
				if s, _ := m["text"].(string); s != "" {
					parts = append(parts, s)
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func upstreamMessage(body []byte) string {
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

func errorResult(format string, a ...any) coretool.ToolResult {
	return coretool.ErrorToolResult(fmt.Sprintf(format, a...))
}
