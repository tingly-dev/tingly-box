// Package transcript holds the agent-neutral transcript vocabulary: one Entry
// per thing a session's agent says or does, with a Kind and a kind-specific
// payload. An agent adapter turns its own wire messages into entries (the
// Claude adapter does it for Claude Code's stream-json); a host stores and
// shows them without knowing which agent produced them.
//
// See .design/agentboot-primitives.md (§4, "Event"). The engine re-exports
// these names, so hosts of agentboot/engine keep using engine.Entry and
// engine.Kind*.
package transcript

import (
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"strings"
	"time"
)

// Entry is one transcript entry. Kind "" is a plain chat message (Role
// "user" or "assistant"); the other kinds are listed below.
type Entry struct {
	Role    string
	Content string
	// Kind is one of the Kind* constants, or "" for a chat message.
	Kind string
	// RequestID correlates a request with its response, and a tool call
	// with its result and its task events.
	RequestID string
	// Payload is kind-specific structured data.
	Payload json.RawMessage
	// Parent is the Agent tool call whose subagent produced this entry, ""
	// for the main conversation.
	Parent string
	// Images are the pictures a tool result showed the agent (Read on an
	// image file, a screenshot tool), decoded; Content marks each with
	// "[image]". A host that keeps them stores the bytes apart from the
	// entry: they can be megabytes.
	Images    []Image
	Timestamp time.Time
}

// Image is one picture of a tool result.
type Image struct {
	// MediaType is the MIME type the agent reported ("image/png").
	MediaType string
	Data      []byte
	// Name is the base name of the file the tool read, when the call named
	// one (Read's file_path); "" for a screenshot and the like.
	Name string
}

// MaxImageBytes caps one image an adapter decodes into an entry; a larger
// one is left out (its "[image]" mark stays in Content).
const MaxImageBytes = 10 << 20

// MaxImages caps the images one entry carries.
const MaxImages = 8

// Transcript entry kinds.
const (
	KindThinking         = "thinking"
	KindToolUse          = "tool_use"
	KindToolResult       = "tool_result"
	KindApprovalRequest  = "approval_request"
	KindApprovalResponse = "approval_response"
	KindAskRequest       = "ask_request"
	KindAskResponse      = "ask_response"
	KindTask             = "task"    // payload: TaskEvent
	KindUsage            = "usage"   // payload: TurnUsage
	KindCompact          = "compact" // payload: agentboot.CompactEvent
	KindSystem           = "system"
	KindError            = "error"
	// KindPromptSuggestion is the next prompt the agent predicts the user
	// will type (Content), written after a turn ended. It is not part of the
	// conversation: a host shows it until the next turn starts and keeps no
	// record of it. One that arrives once another turn is under way answers a
	// turn that is over and is never recorded.
	KindPromptSuggestion = "prompt_suggestion"
	// KindInputRead marks the moment the agent took up a user message
	// (Content, as it was written to the agent): a turn's own message, or one
	// written into a running turn, which the agent may read at a later step
	// or only in a turn after it. It is not a new message; a host that shows
	// inserted messages uses it to place them where they were actually read.
	KindInputRead = "input_read"
)

// TurnUsage is the payload of a "usage" transcript entry: one per turn.
// Token counts are summed over the turn's API calls as the gateway returned
// them. Claude Code's own cost figure is left out: it prices every call at
// Anthropic list prices, which is wrong whenever a profile routes elsewhere.
type TurnUsage struct {
	Model            string `json:"model,omitempty"`
	InputTokens      int64  `json:"input_tokens"`
	OutputTokens     int64  `json:"output_tokens"`
	CacheReadTokens  int64  `json:"cache_read_tokens"`
	CacheWriteTokens int64  `json:"cache_write_tokens"`
	// ContextTokens is how full the context was on the turn's last
	// main-thread call; ContextWindow is the model's window, when known.
	ContextTokens int64 `json:"context_tokens"`
	ContextWindow int   `json:"context_window,omitempty"`
	DurationMS    int64 `json:"duration_ms,omitempty"`
}

// TaskEvent is the payload of a "task" transcript entry: one lifecycle event
// of a subagent or background shell command, as the agent reports it (Claude
// Code: task_started, task_progress, task_updated, task_notification,
// background_tasks_changed). The entry's RequestID is the tool call that
// started the task, so the page can put its state on that call. Only the
// fields that event carries are set.
type TaskEvent struct {
	Event        string     `json:"event"`
	TaskID       string     `json:"task_id,omitempty"`
	TaskType     string     `json:"task_type,omitempty"` // local_agent, local_bash
	Description  string     `json:"description,omitempty"`
	SubagentType string     `json:"subagent_type,omitempty"`
	Background   *bool      `json:"background,omitempty"`
	Status       string     `json:"status,omitempty"` // completed, stopped, failed…
	Summary      string     `json:"summary,omitempty"`
	LastTool     string     `json:"last_tool,omitempty"`
	OutputFile   string     `json:"output_file,omitempty"`
	Usage        *TaskUsage `json:"usage,omitempty"`
	Tasks        []TaskRef  `json:"tasks,omitempty"` // background_tasks_changed: the full live set
	// output_snapshot: the end of a finished command's output, kept in the
	// transcript because the file it came from is temporary.
	Output    string `json:"output,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

// TaskUsage is what a task reports it spent.
type TaskUsage struct {
	TotalTokens int64 `json:"total_tokens"`
	ToolUses    int64 `json:"tool_uses"`
	DurationMS  int64 `json:"duration_ms"`
}

// TaskRef is one task of a background_tasks_changed live set.
type TaskRef struct {
	TaskID      string `json:"task_id"`
	TaskType    string `json:"task_type,omitempty"`
	Description string `json:"description,omitempty"`
}

// AddImage decodes a base64 image onto e.Images, within MaxImages and
// MaxImageBytes; it reports whether the image was kept. Only image/* types
// are kept.
func AddImage(e *Entry, mediaType, data, name string) bool {
	if len(e.Images) >= MaxImages || !strings.HasPrefix(mediaType, "image/") || base64.StdEncoding.DecodedLen(len(data)) > MaxImageBytes+2 {
		return false
	}
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil || len(b) == 0 || len(b) > MaxImageBytes {
		return false
	}
	e.Images = append(e.Images, Image{MediaType: mediaType, Data: b, Name: name})
	return true
}

// ReadName is the base name of the file a tool call's input names
// (file_path, as Claude Code's Read takes it), "" when it names none.
func ReadName(input json.RawMessage) string {
	var in struct {
		FilePath string `json:"file_path"`
	}
	if json.Unmarshal(input, &in) != nil || in.FilePath == "" {
		return ""
	}
	p := in.FilePath
	return filepath.Base(filepath.FromSlash(p))
}
