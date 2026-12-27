package project

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/github"
)

// Tool is one MCP tool: what the model sees, who is offered it, and what it does.
type Tool struct {
	Name        string
	Description string
	// Properties is the JSON Schema "properties" object of the input.
	Properties map[string]any
	Required   []string
	// CoordinatorOnly offers the tool to a project's main thread only. Every
	// other thread gets the tools without it.
	CoordinatorOnly bool
	// ThreadOnly keeps the tool from a project's main thread: it acts on the
	// session's own checkout, which the coordinator does not have.
	ThreadOnly bool
	// Strict refuses input properties the schema does not list.
	Strict bool
	// ReadOnly marks a tool that changes nothing (MCP readOnlyHint). Claude
	// Code runs read-only tools of one response in parallel; every other MCP
	// tool runs one at a time.
	ReadOnly bool
	// Output is the JSON Schema of the structured result, for a tool whose
	// handler returns one (StructuredContent).
	Output map[string]any
	// EditsProject is set on a coordinator tool that changes the project's
	// settings: the turn adopts the result as its own (see coordinatorToolTurn.run).
	EditsProject bool
	// Handle runs the tool.
	Handle func(ctx context.Context, call ToolCall) (*mcp.CallToolResult, error)
}

// threadTool adapts a handler that acts on the calling thread: it takes the
// thread and typed input and answers with text.
func threadTool[T any](f *sessionToolsMCP, fn func(ctx context.Context, t *db.Thread, in T) (string, error)) func(context.Context, ToolCall) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, call ToolCall) (*mcp.CallToolResult, error) {
		var in T
		if err := json.Unmarshal(call.Input, &in); err != nil {
			return textResult("invalid input: "+err.Error(), true), nil
		}
		t, err := f.service.Store.GetThread(call.ThreadID)
		if err != nil {
			return textResult(err.Error(), true), nil
		}
		out, err := fn(ctx, t, in)
		if err != nil {
			return textResult(github.Redact(err.Error()), true), nil
		}
		return textResult(github.Redact(out), false), nil
	}
}

// ToolCall is what a handler gets. Identity comes from the capability URL the
// session called, never from the model's input.
type ToolCall struct {
	// ThreadID is the thread whose session made the call.
	ThreadID string
	// Project is the project as it is now. Set for the coordinator only.
	Project *db.Project
	// Input is the validated JSON arguments.
	Input json.RawMessage
	// Origin is where the coordinator turn making the call came from. It is
	// audit and permission input (an IM group's sender), never model input.
	Origin ToolOrigin
}

// ToolOrigin is the source of a coordinator turn: the event that started it.
// Its zero value is the local web, the owner of the app.
type ToolOrigin struct {
	// Kind is the event source (db.SourceIM, empty for the web).
	Kind string
	// Platform, ChatID, Actor and Group name the IM sender when Kind is im.
	Platform string
	ChatID   string
	Actor    string
	Group    bool
	// Role is the sender's role at delivery (db.SourceRole*). RoleUnknown
	// means it could not be determined.
	Role string
	// EventKind is the triggering event's kind (db.EvUser for a person's
	// message). A turn started by a thread report, a system notice or any
	// other automated event can read schedules but not write them.
	EventKind string
	// EventID is the conversation event that started the turn, and SessionID
	// the coordinator session that answers it.
	EventID   string
	SessionID string
}

// IMGroup reports whether this is an IM group chat, where writes that change
// the project for everyone need a privileged sender.
func (o ToolOrigin) IMGroup() bool { return o.Kind == db.SourceIM && o.Group }

func textResult(text string, isErr bool) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: isErr, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

// strProp is the schema of a string property.
func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}
