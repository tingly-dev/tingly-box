package infer

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/townsendmerino/goinfer/chat"
	"github.com/townsendmerino/goinfer/constrain"
	"github.com/townsendmerino/goinfer/decoder"
)

type Tool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description,omitempty"`
		Parameters  json.RawMessage `json:"parameters,omitempty"`
		Strict      bool            `json:"strict,omitempty"`
	} `json:"function"`
}

type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

var functionName = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")

func object(raw []byte) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) > 0 && raw[0] == '{' && json.Valid(raw)
}

type toolPlan struct {
	tools    []chat.Tool
	allowed  map[string]bool
	strict   map[string]constrain.Grammar
	required bool
	single   bool
}

func planTools(opt ChatOptions) (toolPlan, error) {
	var p toolPlan
	if len(opt.Tools) > 64 {
		return p, errors.New("too many tools")
	}
	p.allowed = map[string]bool{}
	p.strict = map[string]constrain.Grammar{}
	for _, def := range opt.Tools {
		f := def.Function
		if def.Type != "function" || !functionName.MatchString(f.Name) || p.allowed[f.Name] {
			return p, errors.New("expected unique function tools")
		}
		if len(f.Parameters) == 0 {
			f.Parameters = json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)
		}
		var schema struct{ Type string }
		if !object(f.Parameters) || json.Unmarshal(f.Parameters, &schema) != nil || (schema.Type != "" && schema.Type != "object") {
			return p, errors.New("tool parameters must be an object schema")
		}
		if f.Strict {
			g, err := constrain.JSONSchema(f.Parameters)
			if err != nil {
				return p, fmt.Errorf("unsupported strict schema for %s: %w", f.Name, err)
			}
			p.strict[f.Name] = g
		}
		p.allowed[f.Name] = true
		p.tools = append(p.tools, chat.Tool{Name: f.Name, Description: f.Description, Parameters: f.Parameters})
	}
	p.single = opt.ParallelToolCalls != nil && !*opt.ParallelToolCalls
	choice := bytes.TrimSpace(opt.ToolChoice)
	if len(choice) == 0 || string(choice) == "null" {
		return p, nil
	}
	if choice[0] == '{' {
		var force struct {
			Type     string
			Function struct{ Name string }
		}
		if json.Unmarshal(choice, &force) != nil || force.Type != "function" || !p.allowed[force.Function.Name] {
			return p, errors.New("tool_choice must name a declared function")
		}
		p.allowed = map[string]bool{force.Function.Name: true}
		p.required = true
	} else {
		var mode string
		if json.Unmarshal(choice, &mode) != nil {
			return p, errors.New("invalid tool_choice")
		}
		switch mode {
		case "auto":
		case "none":
			p.tools = nil
			p.allowed = nil
		case "required":
			p.required = true
		default:
			return p, errors.New("unsupported tool_choice")
		}
	}
	if p.required && (len(p.tools) == 0 || opt.EnableThinking) {
		return p, errors.New("forced tool calls require tools and thinking disabled")
	}
	return p, nil
}

func (p toolPlan) constrain(m *CPU, t *chat.Template, s *decoder.SamplingParams) error {
	if !p.required {
		return nil
	}
	prefix, suffix, key, array, ok := t.ToolCallWrapper()
	if t.Name() == "inkling2" {
		// The native invocation channel header has already been prefetched.
		prefix, suffix, key, array, ok = "", "", "args", false, true
	}
	if !ok {
		return errors.New("template cannot constrain required tools")
	}
	var specs []constrain.ToolSpec
	for _, tool := range p.tools {
		if p.allowed[tool.Name] {
			specs = append(specs, constrain.ToolSpec{Name: tool.Name, Parameters: tool.Parameters})
		}
	}
	grammar, err := constrain.ToolCallsGrammar(prefix, suffix, key, array, specs)
	if err != nil {
		return fmt.Errorf("unsupported tool schema: %w", err)
	}
	m.vocabOnce.Do(func() { m.vocab = constrain.TokenBytes(m.model.Shape().Vocab, m.tok.TokenText) })
	s.LogitProcessor = constrain.NewMasker(grammar, m.vocab, s.StopIDs).StopWhenComplete().Process
	return nil
}

func conversation(messages []Message) (string, []chat.Turn, error) {
	var system string
	if len(messages) > 0 && messages[0].Role == "system" {
		msg := messages[0]
		if msg.Content == "" || len(msg.ToolCalls) > 0 || msg.ToolCallID != "" {
			return "", nil, errors.New("invalid system message")
		}
		system = msg.Content
		messages = messages[1:]
	}
	pending := map[string]string{}
	seen := map[string]bool{}
	want := "user"
	var turns []chat.Turn
	for i, msg := range messages {
		if msg.Role != want || (msg.Role != "assistant" && len(msg.ToolCalls) > 0) || (msg.Role != "tool" && msg.ToolCallID != "") || (msg.Content == "" && len(msg.ToolCalls) == 0 && msg.Role != "tool") {
			return "", nil, fmt.Errorf("expected %s at turn %d", want, i+1)
		}
		tr := chat.Turn{Role: msg.Role, Content: msg.Content}
		switch msg.Role {
		case "user":
			want = "assistant"
		case "assistant":
			want = "user"
			for _, c := range msg.ToolCalls {
				if c.Type != "function" || c.ID == "" || seen[c.ID] || !functionName.MatchString(c.Function.Name) || !object([]byte(c.Function.Arguments)) {
					return "", nil, errors.New("invalid assistant tool call")
				}
				seen[c.ID] = true
				pending[c.ID] = c.Function.Name
				tr.ToolCalls = append(tr.ToolCalls, chat.ToolCall{ID: c.ID, Name: c.Function.Name, Arguments: []byte(c.Function.Arguments)})
				want = "tool"
			}
		case "tool":
			tr.ToolCallID = msg.ToolCallID
			tr.ToolName = pending[msg.ToolCallID]
			if tr.ToolName == "" {
				return "", nil, errors.New("unexpected tool_call_id")
			}
			delete(pending, msg.ToolCallID)
			if len(pending) == 0 {
				want = "assistant"
			}
		}
		turns = append(turns, tr)
	}
	if want != "assistant" {
		return "", nil, errors.New("expected user or all tool results before generation")
	}
	return system, turns, nil
}

// toolReply keeps tool syntax out of visible text. The template owns the
// language (Hermes JSON, Qwen XML or Inkling channels). A call becomes
// executable only after its entire envelope and arguments are available.
type toolReply struct {
	template *chat.Template
	plan     toolPlan
	prose    *chat.ProseStreamer
	raw      strings.Builder
	sent     int
	calls    []ToolCall
	text     func(string) error
	emit     func(int, ToolCall) error
}

func (r *toolReply) publish(c chat.ToolCall) error {
	if !r.plan.allowed[c.Name] || !object(c.Arguments) || (r.plan.single && len(r.calls) > 0) {
		return fmt.Errorf("%w: invalid tool invocation", errBackend)
	}
	if g := r.plan.strict[c.Name]; g != nil {
		g.Reset()
		if !g.TryBytes(c.Arguments) {
			return fmt.Errorf("%w: arguments violate tool schema", errBackend)
		}
		g.Commit(c.Arguments)
		if !g.CanEnd() {
			return errBackend
		}
	}
	call := ToolCall{ID: "call_" + rand.Text(), Type: "function"}
	call.Function.Name = c.Name
	call.Function.Arguments = string(c.Arguments)
	r.calls = append(r.calls, call)
	if r.emit != nil {
		return r.emit(len(r.calls)-1, call)
	}
	return nil
}

func (r *toolReply) push(piece string) error {
	if r.prose == nil {
		return r.text(piece)
	}
	r.raw.WriteString(piece)
	if lead := r.prose.Push(piece); lead != "" {
		r.sent += len(lead)
		if err := r.text(lead); err != nil {
			return err
		}
	}
	// Parse only complete envelopes. Re-scan at a close marker, never
	// on each argument token. Keep incomplete calls private on cancellation.
	if !strings.Contains(piece, ">") {
		return nil
	}
	return r.complete()
}

func (r *toolReply) complete() error {
	const closeTag = "</tool_call>"
	for {
		data := r.raw.String()
		start, ok := r.template.ToolCallOpener()
		if !ok {
			return nil
		}
		before, rest, found := strings.Cut(data, start)
		if !found {
			return nil
		}
		body, tail, closed := strings.Cut(rest, closeTag)
		if !closed {
			return nil
		}
		if len(r.calls) > 0 && strings.TrimSpace(before) != "" {
			return errBackend
		}
		body = strings.TrimSpace(body)
		if strings.HasPrefix(body, "<function=") {
			if !strings.HasSuffix(body, "</function>") || strings.Count(body, "<function=") != 1 {
				return errBackend
			}
		} else if !object([]byte(body)) {
			return errBackend
		}
		calls, lead := r.template.ParseToolCallsFor(data[:len(data)-len(tail)], r.plan.tools)
		if len(calls) != 1 || len(lead) < r.sent {
			return errBackend
		}
		if err := r.text(lead[r.sent:]); err != nil {
			return err
		}
		if err := r.publish(calls[0]); err != nil {
			return err
		}
		r.raw.Reset()
		r.raw.WriteString(tail)
		r.sent = 0
	}
}

func (r *toolReply) finish(truncated bool, channel []chat.ToolCall) error {
	if r.prose == nil {
		if !truncated && r.plan.required && len(channel) == 0 {
			return errBackend
		}
		if !truncated {
			for _, call := range channel {
				if err := r.publish(call); err != nil {
					return err
				}
			}
		}
		return nil
	}
	data := r.raw.String()
	opener, _ := r.template.ToolCallOpener()
	if strings.Contains(data, opener) || (truncated && chat.StreamableLen(data, opener) < len(data)) {
		if truncated {
			return nil
		}
		return errBackend
	}
	if len(r.calls) > 0 {
		if strings.TrimSpace(data) != "" {
			return errBackend
		}
		return nil
	}
	if !truncated {
		calls, _ := r.template.ParseToolCallsFor(data, r.plan.tools)
		if len(calls) == 1 && r.sent == 0 && object([]byte(data)) {
			return r.publish(calls[0])
		}
		if r.plan.required {
			return errBackend
		}
	}
	if truncated && (r.plan.required || strings.HasPrefix(strings.TrimSpace(data), "{")) {
		return nil
	}
	// The upstream prose gate trims leading whitespace and holds trailing
	// whitespace. Match that prefix for the non-streaming response too.
	data = strings.TrimLeft(data, " \t\r\n")
	if len(data) < r.sent {
		return errBackend
	}
	return r.text(data[r.sent:])
}

// Box's OpenAI SDK can round-trip zero-valued fields on an assistant
// message. Accept only their empty shapes, keeping strict request decoding.
func (m *Message) UnmarshalJSON(data []byte) error {
	type plain Message
	var wire struct {
		plain
		Name        string            `json:"name"`
		Refusal     string            `json:"refusal"`
		Annotations []json.RawMessage `json:"annotations"`
		Audio       struct {
			Data, ID, Transcript string
			Expires              int64 `json:"expires_at"`
		} `json:"audio"`
		Legacy struct{ Name, Arguments string } `json:"function_call"`
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&wire); err != nil {
		return err
	}
	if wire.Refusal != "" || len(wire.Annotations) > 0 || wire.Audio.Data != "" || wire.Audio.ID != "" || wire.Audio.Transcript != "" || wire.Audio.Expires != 0 || wire.Legacy.Name != "" || wire.Legacy.Arguments != "" || (wire.Name != "" && wire.Role != "tool") {
		return errors.New("unsupported message metadata")
	}
	*m = Message(wire.plain)
	return nil
}

func (c *ToolCall) UnmarshalJSON(data []byte) error {
	type plain ToolCall
	var wire struct {
		plain
		Custom struct{ Name, Input string } `json:"custom"`
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&wire); err != nil {
		return err
	}
	if wire.Custom.Name != "" || wire.Custom.Input != "" {
		return errors.New("custom tools unsupported")
	}
	*c = ToolCall(wire.plain)
	return nil
}
