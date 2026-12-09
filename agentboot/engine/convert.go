package engine

import (
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/claude"
)

// maxToolOutput caps a tool result stored in the transcript; the full
// output stays in Claude Code's own on-disk session file.
const maxToolOutput = 4 * 1024

// syntheticModel is the model Claude Code names on messages it writes itself
// (the text a local command prints), as opposed to ones the model produced.
const syntheticModel = "<synthetic>"

// maxSeenAssistant bounds the replay check: a compaction keeps the tail of the
// conversation, so only recent messages can come back.
const maxSeenAssistant = 2000

// converter turns agentboot's Claude messages into transcript entries. It
// dedupes tool_use blocks, which can arrive both inside an assistant
// message and as a standalone message depending on the CLI version.
//
// It also tallies the turn's token usage for the "usage" entry written when
// the turn ends (see TurnUsage).
type converter struct {
	seenTools map[string]bool
	// toolParent attributes a tool_result to the subagent whose tool_use it
	// answers: results don't carry parent_tool_use_id themselves.
	toolParent map[string]string
	// taskTool maps a background task to the tool call that started it, for
	// the events (task_updated) that name only the task.
	taskTool map[string]string
	// taskType remembers each task's type for its later events.
	taskType map[string]string

	// seenAssistant holds the uuids of the latest assistant messages recorded
	// (seenOrder, oldest first, bounds it): after a compaction the CLI emits
	// the messages it kept again, unchanged.
	seenAssistant map[string]bool
	seenOrder     []string
	// localText is set while the turn is a compaction the host asked for: the
	// text Claude Code writes itself for it ("Not enough messages to
	// compact.") is the compact entry's business, not a reply.
	localText bool

	model         string                     // requested model id, from the session init
	calls         map[string]anthropic.Usage // per API call (message id): one call arrives as several assistant events
	contextTokens int64                      // prompt size of the latest main-thread call
}

func newConverter() *converter {
	return &converter{seenTools: map[string]bool{}, toolParent: map[string]string{}, taskTool: map[string]string{}, taskType: map[string]string{}, calls: map[string]anthropic.Usage{}, seenAssistant: map[string]bool{}}
}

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

func (c *converter) messages(raw any) []Entry {
	switch m := raw.(type) {
	case *claude.AssistantMessage:
		return c.assistant(m)
	case *claude.ToolUseMessage:
		if c.seenTools[m.ToolUseID] {
			return nil
		}
		c.seenTools[m.ToolUseID] = true
		payload, _ := json.Marshal(m.Input)
		return []Entry{c.msg("tool_use", m.Name, m.ToolUseID, payload)}
	case *claude.ToolResultMessage:
		out := m.Output
		if out == "" && len(m.Content) > 0 {
			var parts []string
			for _, b := range m.Content {
				if tb, ok := b.(*claude.TextBlock); ok && tb.Text != "" {
					parts = append(parts, tb.Text)
				}
			}
			out = strings.Join(parts, "\n")
		}
		if len(out) > maxToolOutput {
			out = out[:maxToolOutput] + "\n… (truncated)"
		}
		payload, _ := json.Marshal(map[string]any{"is_error": m.IsError})
		entry := c.msg("tool_result", out, m.ToolUseID, payload)
		entry.Parent = c.toolParent[m.ToolUseID]
		entries := []Entry{entry}
		// A call that started a background task says where its output
		// goes ("Output is being written to: …", "output_file: …"); the
		// task's own events only name that file once it has finished.
		if match := taskOutputRe.FindStringSubmatch(out); match != nil {
			ev, _ := json.Marshal(TaskEvent{Event: "output_file", TaskID: match[2], OutputFile: match[1]})
			c.taskTool[match[2]] = m.ToolUseID
			entries = append(entries, c.msg("task", "", m.ToolUseID, ev))
		}
		return entries
	case agentboot.CompactEvent:
		return []Entry{compactEntry(m)}
	case *claude.PromptSuggestionMessage:
		return []Entry{c.msg(KindPromptSuggestion, m.Suggestion, "", nil)}
	case *claude.ResultMessage:
		var out []Entry
		if m.IsError {
			// Always recorded: a turn Claude starts itself relies on this line
			// being there (see Engine.endUnsolicitedTurn).
			out = append(out, c.msg("error", cmp.Or(m.Result, m.SubType, "the turn failed"), "", nil))
		}
		if u, ok := c.usage(m); ok {
			payload, _ := json.Marshal(u)
			out = append(out, c.msg("usage", "", "", payload))
		}
		return out
	case *claude.SystemMessage:
		if m.SubType == claude.SystemSubtypeInit {
			if model, ok := m.Raw["model"].(string); ok {
				c.model = model
			}
			return []Entry{c.msg("system", "claude code session "+m.SessionID, "", nil)}
		}
		if m.SubType == claude.SystemSubtypeAPIRetry {
			// The CLI's own in-process API retry: surface it so users see
			// the turn is alive and why it is pausing, instead of silence
			// until the attempt lands.
			text := fmt.Sprintf("api retry attempt %d", m.RetryAttempt())
			if reason := m.RetryReason(); reason != "" {
				text += " (" + reason + ")"
			}
			if delay := m.RetryDelayMS(); delay > 0 {
				text += fmt.Sprintf(", next in %.1fs", float64(delay)/1000)
			}
			return []Entry{c.msg("system", text, "", nil)}
		}
		if t, ok := c.task(m); ok {
			return []Entry{t}
		}
		return nil
	}
	return nil
}

// usage totals the turn's API calls. It reports nothing for a turn that made
// no call (one that failed before reaching the model).
//
// The result's own usage is the turn's total: the per-call figures on assistant
// events are the message_start snapshot, so their output counts are not final.
// The per-call tally is the fallback for a result without usage. The tally and
// the context size are reset here, so a resident process's next turn counts
// from zero; the result's modelUsage must not be summed, it is the process's
// running total.
func (c *converter) usage(res *claude.ResultMessage) (TurnUsage, bool) {
	calls, contextTokens := c.calls, c.contextTokens
	c.calls, c.contextTokens = map[string]anthropic.Usage{}, 0

	total := res.Usage
	reported := total.InputTokens+total.OutputTokens+total.CacheReadInputTokens+total.CacheCreationInputTokens > 0
	if !reported {
		spent := false
		for _, call := range calls {
			spent = spent || call.InputTokens+call.OutputTokens+call.CacheReadInputTokens+call.CacheCreationInputTokens > 0
		}
		if !spent {
			return TurnUsage{}, false
		}
	}
	u := TurnUsage{Model: c.model, ContextTokens: contextTokens, DurationMS: res.DurationMS}
	if reported {
		u.InputTokens, u.OutputTokens = int64(total.InputTokens), int64(total.OutputTokens)
		u.CacheReadTokens, u.CacheWriteTokens = int64(total.CacheReadInputTokens), int64(total.CacheCreationInputTokens)
	} else {
		// No usage on the result (an error result): the per-call figures are
		// message_start snapshots, so input, cache and context are right but
		// output is an undercount.
		for _, call := range calls {
			u.InputTokens += call.InputTokens
			u.OutputTokens += call.OutputTokens
			u.CacheReadTokens += call.CacheReadInputTokens
			u.CacheWriteTokens += call.CacheCreationInputTokens
		}
	}
	// A resident process sends its init once, so later turns name the main
	// model only through modelUsage: take the one that did the most work,
	// ties broken by id so the pick doesn't follow map order.
	if u.Model == "" {
		most := -1
		for id, mu := range res.ModelUsage {
			if mu.OutputTokens > most || (mu.OutputTokens == most && id < u.Model) {
				u.Model, most = id, mu.OutputTokens
			}
		}
	}
	u.ContextWindow = res.ModelUsage[u.Model].ContextWindow
	return u, true
}

func (c *converter) assistant(m *claude.AssistantMessage) []Entry {
	if m.UUID != "" {
		if c.seenAssistant[m.UUID] {
			return nil
		}
		c.seenAssistant[m.UUID] = true
		if c.seenOrder = append(c.seenOrder, m.UUID); len(c.seenOrder) > maxSeenAssistant {
			delete(c.seenAssistant, c.seenOrder[0])
			c.seenOrder = c.seenOrder[1:]
		}
	}
	if c.localText && string(m.Message.Model) == syntheticModel {
		return nil
	}
	if id := m.Message.ID; id != "" {
		c.calls[id] = m.Message.Usage
	}
	parent := ""
	if m.ParentToolUseID != nil {
		parent = *m.ParentToolUseID
	}
	if parent == "" {
		usage := m.Message.Usage
		if n := usage.InputTokens + usage.CacheReadInputTokens + usage.CacheCreationInputTokens; n > 0 {
			c.contextTokens = n
		}
	}
	var out []Entry
	var text strings.Builder
	flush := func() {
		if t := strings.TrimSpace(text.String()); t != "" {
			out = append(out, Entry{Role: "assistant", Content: t, Parent: parent, Timestamp: time.Now()})
		}
		text.Reset()
	}
	for _, block := range m.Message.Content {
		switch block.Type {
		case claude.ContentBlockTypeThinking:
			flush()
			if t := strings.TrimSpace(block.Thinking); t != "" {
				entry := c.msg("thinking", t, "", nil)
				entry.Parent = parent
				out = append(out, entry)
			}
		case claude.ContentBlockTypeText:
			if text.Len() > 0 {
				text.WriteString("\n")
			}
			text.WriteString(block.Text)
		case claude.ContentBlockTypeToolUse, claude.ContentBlockTypeServerToolUse:
			flush()
			if c.seenTools[block.ID] {
				continue
			}
			c.seenTools[block.ID] = true
			c.toolParent[block.ID] = parent
			entry := c.msg("tool_use", block.Name, block.ID, json.RawMessage(block.Input))
			entry.Parent = parent
			out = append(out, entry)
		}
	}
	flush()
	if m.Error != "" {
		entry := c.msg("error", m.Error, "", nil)
		entry.Parent = parent
		out = append(out, entry)
	}
	return out
}

// TaskEvent is the payload of a "task" transcript entry: one lifecycle event
// of a subagent or background shell command, as Claude Code reports it in
// its system messages (task_started, task_progress, task_updated,
// task_notification, background_tasks_changed). The entry's RequestID is the
// tool call that started the task, so the page can put its state on that
// call. Only the fields that event carries are set.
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

type TaskUsage struct {
	TotalTokens int64 `json:"total_tokens"`
	ToolUses    int64 `json:"tool_uses"`
	DurationMS  int64 `json:"duration_ms"`
}

type TaskRef struct {
	TaskID      string `json:"task_id"`
	TaskType    string `json:"task_type,omitempty"`
	Description string `json:"description,omitempty"`
}

// task turns a task lifecycle system message into a "task" entry.
func (c *converter) task(m *claude.SystemMessage) (Entry, bool) {
	raw := m.Raw
	ev := TaskEvent{Event: m.SubType, TaskID: m.TaskID, TaskType: m.TaskType, Description: m.Description}
	switch m.SubType {
	case claude.SystemSubtypeTaskStarted:
		ev.SubagentType, _ = raw["subagent_type"].(string)
		if bg, ok := raw["is_backgrounded"].(bool); ok {
			ev.Background = &bg
		}
		if m.ToolUseID != "" {
			c.taskTool[m.TaskID] = m.ToolUseID
		}
		if m.TaskType != "" {
			c.taskType[m.TaskID] = m.TaskType
		}
	case claude.SystemSubtypeTaskProgress:
		ev.LastTool, _ = raw["last_tool_name"].(string)
		ev.Usage = taskUsageOf(raw["usage"])
	case claude.SystemSubtypeTaskUpdated:
		if patch, ok := raw["patch"].(map[string]any); ok {
			ev.Status, _ = patch["status"].(string)
		}
	case claude.SystemSubtypeTaskNotification, claude.SystemSubtypeTaskCompleted:
		ev.Status, _ = raw["status"].(string)
		ev.Summary, _ = raw["summary"].(string)
		ev.OutputFile, _ = raw["output_file"].(string)
		ev.Usage = taskUsageOf(raw["usage"])
		if ev.TaskType == "" {
			ev.TaskType = c.taskType[m.TaskID]
		}
	case claude.SystemSubtypeBackgroundTasksChanged:
		ev.Tasks = []TaskRef{}
		if list, ok := raw["tasks"].([]any); ok {
			for _, item := range list {
				if t, ok := item.(map[string]any); ok {
					b := TaskRef{}
					b.TaskID, _ = t["task_id"].(string)
					b.TaskType, _ = t["task_type"].(string)
					b.Description, _ = t["description"].(string)
					ev.Tasks = append(ev.Tasks, b)
				}
			}
		}
	default:
		return Entry{}, false
	}
	toolUseID := m.ToolUseID
	if toolUseID == "" {
		toolUseID = c.taskTool[m.TaskID]
	}
	payload, _ := json.Marshal(ev)
	content := ev.Summary
	if content == "" {
		content = ev.Description
	}
	return c.msg("task", content, toolUseID, payload), true
}

// taskOutputRe finds a background task's output file in the result of the
// call that started it: /…/tasks/<task_id>.output.
var taskOutputRe = regexp.MustCompile(`(/\S*/tasks/([A-Za-z0-9_-]+)\.output)`)

func taskUsageOf(v any) *TaskUsage {
	u, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	num := func(k string) int64 {
		f, _ := u[k].(float64)
		return int64(f)
	}
	return &TaskUsage{TotalTokens: num("total_tokens"), ToolUses: num("tool_uses"), DurationMS: num("duration_ms")}
}

func (c *converter) msg(kind, text, reqID string, payload json.RawMessage) Entry {
	if len(payload) == 0 || string(payload) == "null" {
		payload = nil
	}
	return Entry{Kind: kind, Content: text, RequestID: reqID, Payload: payload, Timestamp: time.Now()}
}
