package claude

import (
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	anthropic "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/transcript"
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

// entryConverter turns agentboot's Claude messages into transcript entries. It
// dedupes tool_use blocks, which can arrive both inside an assistant
// message and as a standalone message depending on the CLI version.
//
// It also tallies the turn's token usage for the "usage" entry written when
// the turn ends (see transcript.TurnUsage).
type entryConverter struct {
	seenTools map[string]bool
	// toolParent attributes a tool_result to the subagent whose tool_use it
	// answers: results don't carry parent_tool_use_id themselves.
	toolParent map[string]string
	// taskTool maps a background task to the tool call that started it, for
	// the events (task_updated) that name only the task.
	taskTool map[string]string
	// taskType remembers each task's type for its later events.
	taskType map[string]string
	// readName holds the file each tool call in flight names (Read's
	// file_path), so the images of its result carry the file's name.
	readName map[string]string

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

func newEntryConverter() *entryConverter {
	return &entryConverter{seenTools: map[string]bool{}, toolParent: map[string]string{}, taskTool: map[string]string{}, taskType: map[string]string{}, readName: map[string]string{}, calls: map[string]anthropic.Usage{}, seenAssistant: map[string]bool{}}
}

func (c *entryConverter) messages(raw any) []transcript.Entry {
	switch m := raw.(type) {
	case *AssistantMessage:
		return c.assistant(m)
	case *ToolUseMessage:
		if c.seenTools[m.ToolUseID] {
			return nil
		}
		c.seenTools[m.ToolUseID] = true
		payload, _ := json.Marshal(m.Input)
		if name := transcript.ReadName(payload); name != "" {
			c.readName[m.ToolUseID] = name
		}
		return []transcript.Entry{c.msg("tool_use", m.Name, m.ToolUseID, payload)}
	case *ToolResultMessage:
		// The images are what the tool showed the model (Read on an image
		// file, a screenshot), kept whether or not a flat Output came too;
		// the text marks each as the session import does.
		var parts []string
		var images []*ImageBlock
		for _, b := range m.Content {
			switch b := b.(type) {
			case *TextBlock:
				if b.Text != "" {
					parts = append(parts, b.Text)
				}
			case *ImageBlock:
				parts = append(parts, "[image]")
				images = append(images, b)
			}
		}
		out := m.Output
		if out == "" {
			out = strings.Join(parts, "\n")
		}
		if len(out) > maxToolOutput {
			out = out[:maxToolOutput] + "\n… (truncated)"
		}
		payload, _ := json.Marshal(map[string]any{"is_error": m.IsError})
		entry := c.msg("tool_result", out, m.ToolUseID, payload)
		name := c.readName[m.ToolUseID]
		delete(c.readName, m.ToolUseID)
		for _, img := range images {
			if img.Source.Type == "base64" {
				transcript.AddImage(&entry, img.Source.MediaType, img.Source.Data, name)
			}
		}
		entry.Parent = c.toolParent[m.ToolUseID]
		entries := []transcript.Entry{entry}
		// A call that started a background task says where its output
		// goes ("Output is being written to: …", "output_file: …"); the
		// task's own events only name that file once it has finished.
		if match := taskOutputRe.FindStringSubmatch(out); match != nil {
			ev, _ := json.Marshal(transcript.TaskEvent{Event: "output_file", TaskID: match[2], OutputFile: match[1]})
			c.taskTool[match[2]] = m.ToolUseID
			entries = append(entries, c.msg("task", "", m.ToolUseID, ev))
		}
		return entries
	case *UserMessage:
		// The CLI's echo of a user message as it takes it up: where an
		// inserted message was actually read. Its own messages (tool results,
		// the interrupt note) are not echoes and stay out, as before.
		// A local command's output comes back as a replay too; it is no
		// message.
		if !m.IsReplay || m.Message == "" || strings.HasPrefix(m.Message, "<local-command-") || (m.ParentToolUseID != nil && *m.ParentToolUseID != "") {
			return nil
		}
		return []transcript.Entry{c.msg(transcript.KindInputRead, m.Message, "", nil)}
	case agentboot.CompactEvent:
		return []transcript.Entry{agentboot.CompactEntry(m)}
	case *PromptSuggestionMessage:
		return []transcript.Entry{c.msg(transcript.KindPromptSuggestion, m.Suggestion, "", nil)}
	case *ResultMessage:
		var out []transcript.Entry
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
	case *SystemMessage:
		if m.SubType == SystemSubtypeInit {
			if model, ok := m.Raw["model"].(string); ok {
				c.model = model
			}
			return []transcript.Entry{c.msg("system", "claude code session "+m.SessionID, "", nil)}
		}
		if m.SubType == SystemSubtypeAPIRetry {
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
			return []transcript.Entry{c.msg("system", text, "", nil)}
		}
		if t, ok := c.task(m); ok {
			return []transcript.Entry{t}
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
func (c *entryConverter) usage(res *ResultMessage) (transcript.TurnUsage, bool) {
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
			return transcript.TurnUsage{}, false
		}
	}
	u := transcript.TurnUsage{Model: c.model, ContextTokens: contextTokens, DurationMS: res.DurationMS}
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

func (c *entryConverter) assistant(m *AssistantMessage) []transcript.Entry {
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
	var out []transcript.Entry
	var text strings.Builder
	flush := func() {
		if t := strings.TrimSpace(text.String()); t != "" {
			out = append(out, transcript.Entry{Role: "assistant", Content: t, Parent: parent, Timestamp: time.Now()})
		}
		text.Reset()
	}
	for _, block := range m.Message.Content {
		switch block.Type {
		case ContentBlockTypeThinking:
			flush()
			if t := strings.TrimSpace(block.Thinking); t != "" {
				entry := c.msg("thinking", t, "", nil)
				entry.Parent = parent
				out = append(out, entry)
			}
		case ContentBlockTypeText:
			if text.Len() > 0 {
				text.WriteString("\n")
			}
			text.WriteString(block.Text)
		case ContentBlockTypeToolUse, ContentBlockTypeServerToolUse:
			flush()
			if c.seenTools[block.ID] {
				continue
			}
			c.seenTools[block.ID] = true
			c.toolParent[block.ID] = parent
			if name := transcript.ReadName(json.RawMessage(block.Input)); name != "" {
				c.readName[block.ID] = name
			}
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

// task turns a task lifecycle system message into a "task" entry.
func (c *entryConverter) task(m *SystemMessage) (transcript.Entry, bool) {
	raw := m.Raw
	ev := transcript.TaskEvent{Event: m.SubType, TaskID: m.TaskID, TaskType: m.TaskType, Description: m.Description}
	switch m.SubType {
	case SystemSubtypeTaskStarted:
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
	case SystemSubtypeTaskProgress:
		ev.LastTool, _ = raw["last_tool_name"].(string)
		ev.Usage = taskUsageOf(raw["usage"])
	case SystemSubtypeTaskUpdated:
		if patch, ok := raw["patch"].(map[string]any); ok {
			ev.Status, _ = patch["status"].(string)
		}
	case SystemSubtypeTaskNotification, SystemSubtypeTaskCompleted:
		ev.Status, _ = raw["status"].(string)
		ev.Summary, _ = raw["summary"].(string)
		ev.OutputFile, _ = raw["output_file"].(string)
		ev.Usage = taskUsageOf(raw["usage"])
		if ev.TaskType == "" {
			ev.TaskType = c.taskType[m.TaskID]
		}
	case SystemSubtypeBackgroundTasksChanged:
		ev.Tasks = []transcript.TaskRef{}
		if list, ok := raw["tasks"].([]any); ok {
			for _, item := range list {
				if t, ok := item.(map[string]any); ok {
					b := transcript.TaskRef{}
					b.TaskID, _ = t["task_id"].(string)
					b.TaskType, _ = t["task_type"].(string)
					b.Description, _ = t["description"].(string)
					ev.Tasks = append(ev.Tasks, b)
				}
			}
		}
	default:
		return transcript.Entry{}, false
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

func taskUsageOf(v any) *transcript.TaskUsage {
	u, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	num := func(k string) int64 {
		f, _ := u[k].(float64)
		return int64(f)
	}
	return &transcript.TaskUsage{TotalTokens: num("total_tokens"), ToolUses: num("tool_uses"), DurationMS: num("duration_ms")}
}

func (c *entryConverter) msg(kind, text, reqID string, payload json.RawMessage) transcript.Entry {
	if len(payload) == 0 || string(payload) == "null" {
		payload = nil
	}
	return transcript.Entry{Kind: kind, Content: text, RequestID: reqID, Payload: payload, Timestamp: time.Now()}
}

// NewTranscript implements [agentboot.Transcriber]: the transcript of one
// Claude Code process, kept for the process's life (its dedupe state spans
// turns; its usage tally resets at each turn's result).
func (a *Agent) NewTranscript() agentboot.Transcript { return NewTranscript() }

// NewTranscript returns a fresh transcript for one Claude Code process; see
// [Agent.NewTranscript]. Test agents that emit Claude messages use it too.
func NewTranscript() agentboot.Transcript { return &claudeTranscript{c: newEntryConverter()} }

type claudeTranscript struct{ c *entryConverter }

func (t *claudeTranscript) Entries(raw any, hostCompaction bool) []transcript.Entry {
	t.c.localText = hostCompaction
	return t.c.messages(raw)
}

// InitMode reports the permission mode a session's init message says the
// process runs in.
func (t *claudeTranscript) InitMode(raw any) (string, bool) {
	m, ok := raw.(*SystemMessage)
	if !ok || m.SubType != SystemSubtypeInit {
		return "", false
	}
	mode, _ := m.Raw["permissionMode"].(string)
	return mode, true
}
