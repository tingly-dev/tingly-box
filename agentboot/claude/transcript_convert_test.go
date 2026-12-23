package claude

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	anthropic "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/protocol"
	"github.com/tingly-dev/tingly-box/agentboot/transcript"
)

func assistantCall(id string, parent *string, in, cacheRead, out int64) *AssistantMessage {
	return &AssistantMessage{
		Message:         anthropic.Message{ID: id, Usage: anthropic.Usage{InputTokens: in, CacheReadInputTokens: cacheRead, OutputTokens: out}},
		ParentToolUseID: parent,
	}
}

func usageOf(t *testing.T, msgs []transcript.Entry) transcript.TurnUsage {
	t.Helper()
	for _, m := range msgs {
		if m.Kind == "usage" {
			var u transcript.TurnUsage
			if err := json.Unmarshal(m.Payload, &u); err != nil {
				t.Fatalf("usage payload: %v", err)
			}
			return u
		}
	}
	t.Fatalf("no usage entry in %+v", msgs)
	return transcript.TurnUsage{}
}

func TestConverter_TurnUsage(t *testing.T) {
	c := newEntryConverter()
	c.messages(&SystemMessage{SubType: SystemSubtypeInit, SessionID: "s", Raw: map[string]interface{}{"model": "tingly/cc"}})
	// One API call arrives as several assistant events carrying the same usage.
	c.messages(assistantCall("m1", nil, 100, 1000, 20))
	c.messages(assistantCall("m1", nil, 100, 1000, 20))
	// A subagent's call costs tokens but isn't the main context.
	parent := "tool-1"
	c.messages(assistantCall("m2", &parent, 50, 0, 5))
	c.messages(assistantCall("m3", nil, 30, 1500, 40))

	u := usageOf(t, c.messages(&ResultMessage{
		DurationMS: 4200,
		ModelUsage: map[string]ModelUsage{"tingly/cc": {OutputTokens: 60, ContextWindow: 200000}},
	}))
	want := transcript.TurnUsage{
		Model: "tingly/cc", InputTokens: 180, OutputTokens: 65, CacheReadTokens: 2500,
		ContextTokens: 1530, ContextWindow: 200000, DurationMS: 4200,
	}
	if u != want {
		t.Fatalf("usage = %+v\nwant    %+v", u, want)
	}
}

func TestConverter_TurnUsageWithoutInitFallsBackToModelUsage(t *testing.T) {
	// A resident process's later turns have no init message.
	c := newEntryConverter()
	c.messages(assistantCall("m1", nil, 10, 0, 5))
	u := usageOf(t, c.messages(&ResultMessage{ModelUsage: map[string]ModelUsage{
		"tingly/cc-haiku": {OutputTokens: 2, ContextWindow: 200000},
		"tingly/cc":       {OutputTokens: 900, ContextWindow: 1000000},
	}}))
	if u.Model != "tingly/cc" || u.ContextWindow != 1000000 {
		t.Fatalf("model/window = %q/%d, want the model that did the most work", u.Model, u.ContextWindow)
	}
}

func TestConverter_ModelUsageTieIsStable(t *testing.T) {
	for range 20 {
		c := newEntryConverter()
		c.messages(assistantCall("m1", nil, 10, 0, 5))
		u := usageOf(t, c.messages(&ResultMessage{ModelUsage: map[string]ModelUsage{
			"tingly/cc-haiku": {}, "tingly/cc": {}, "tingly/cc-opus": {},
		}}))
		if u.Model != "tingly/cc" {
			t.Fatalf("tied pick = %q, want the smallest id every time", u.Model)
		}
	}
}

func TestConverter_NoUsageForATurnWithoutCalls(t *testing.T) {
	c := newEntryConverter()
	for _, m := range c.messages(&ResultMessage{IsError: true, Result: "boom"}) {
		if m.Kind == "usage" {
			t.Fatalf("usage entry for a turn that never reached the model: %+v", m)
		}
	}
}

// replayFixture feeds a captured Claude Code stream-json run through the
// real agentboot accumulator and the converter, the way a live process's
// output reaches the transcript.
func replayFixture(t *testing.T, name string) []transcript.Entry {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tr := NewTransport()
	conv := newEntryConverter()
	var out []transcript.Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var data map[string]any
		if err := json.Unmarshal(sc.Bytes(), &data); err != nil {
			t.Fatalf("fixture line: %v", err)
		}
		typ, _ := data["type"].(string)
		for _, m := range tr.AccumulateMessage(protocol.Event{Type: typ, Data: data, Raw: sc.Text()}) {
			out = append(out, conv.messages(m)...)
		}
	}
	return out
}

// Captured from Claude Code 2.1.282: one turn starts a background subagent,
// a background shell command and a foreground subagent that runs a command
// of its own.
func TestConverter_AttributesSubagentsAndRecordsTasks(t *testing.T) {
	msgs := replayFixture(t, "claude-2.1.282-agents-and-background.jsonl")

	find := func(pred func(transcript.Entry) bool) (transcript.Entry, bool) {
		for _, m := range msgs {
			if pred(m) {
				return m, true
			}
		}
		return transcript.Entry{}, false
	}

	// The subagents' own output is attributed to the Agent call that ran them…
	if m, ok := find(func(m transcript.Entry) bool { return m.Content == "sub bg done" && m.Role == "assistant" }); !ok || m.Parent != "toolu_agent_bg" {
		t.Fatalf("background subagent text = %+v, want parent toolu_agent_bg", m)
	}
	if m, ok := find(func(m transcript.Entry) bool { return m.Kind == "tool_use" && m.RequestID == "toolu_subfg_bash" }); !ok || m.Parent != "toolu_agent_fg" {
		t.Fatalf("subagent's tool call = %+v, want parent toolu_agent_fg", m)
	}
	if m, ok := find(func(m transcript.Entry) bool { return m.Kind == "tool_result" && m.RequestID == "toolu_subfg_bash" }); !ok || m.Parent != "toolu_agent_fg" {
		t.Fatalf("subagent's tool result = %+v, want parent toolu_agent_fg (inherited from its call)", m)
	}
	// …and the main conversation's is not.
	if m, ok := find(func(m transcript.Entry) bool { return m.Kind == "tool_use" && m.RequestID == "toolu_agent_fg" }); !ok || m.Parent != "" {
		t.Fatalf("main Agent call = %+v, want no parent", m)
	}

	task := func(event, toolUseID string) (transcript.TaskEvent, bool) {
		for _, m := range msgs {
			if m.Kind != "task" || m.RequestID != toolUseID {
				continue
			}
			var ev transcript.TaskEvent
			_ = json.Unmarshal(m.Payload, &ev)
			if ev.Event == event {
				return ev, true
			}
		}
		return transcript.TaskEvent{}, false
	}
	started, ok := task("task_started", "toolu_agent_bg")
	if !ok || started.SubagentType != "general-purpose" || started.Background == nil || !*started.Background || started.TaskType != "local_agent" {
		t.Fatalf("background agent start = %+v", started)
	}
	if done, ok := task("task_notification", "toolu_agent_fg"); !ok || done.Status != "completed" || done.Usage == nil || done.Usage.ToolUses != 1 {
		t.Fatalf("foreground agent end = %+v", done)
	}
	if progress, ok := task("task_progress", "toolu_agent_fg"); !ok || progress.LastTool != "Bash" {
		t.Fatalf("foreground agent progress = %+v", progress)
	}
	// task_updated names only the task; it is still put on the call that started it.
	if updated, ok := task("task_updated", "toolu_bash_bg"); !ok || updated.Status != "completed" {
		t.Fatalf("background shell update = %+v", updated)
	}
}

func TestConverter_RecordsWhereABackgroundTaskWritesItsOutput(t *testing.T) {
	msgs := replayFixture(t, "claude-2.1.282-agents-and-background.jsonl")
	outputs := map[string]transcript.TaskEvent{}
	for _, m := range msgs {
		var ev transcript.TaskEvent
		if m.Kind == "task" && json.Unmarshal(m.Payload, &ev) == nil && ev.Event == "output_file" {
			outputs[m.RequestID] = ev
		}
	}
	for call, id := range map[string]string{"toolu_bash_bg": "bjtpax2er", "toolu_agent_bg": "ac07a7160a001cde7"} {
		ev, ok := outputs[call]
		if !ok || ev.TaskID != id || filepath.Base(ev.OutputFile) != id+".output" {
			t.Fatalf("output of %s = %+v, want task %s's .output file", call, ev, id)
		}
	}
}

func TestConverter_ResultUsageIsTheTurnsTotalAndEachTurnCountsFromZero(t *testing.T) {
	c := newEntryConverter()
	c.messages(assistantCall("m1", nil, 100, 1000, 1)) // message_start snapshot: output not final
	first := usageOf(t, c.messages(&ResultMessage{Usage: UsageInfo{InputTokens: 100, CacheReadInputTokens: 1000, OutputTokens: 55}}))
	if first.OutputTokens != 55 || first.InputTokens != 100 || first.CacheReadTokens != 1000 {
		t.Fatalf("first turn = %+v, want the result's own totals", first)
	}
	// The next turn of the same process: nothing of the first may carry over.
	c.messages(assistantCall("m2", nil, 10, 2000, 1))
	second := usageOf(t, c.messages(&ResultMessage{Usage: UsageInfo{InputTokens: 10, CacheReadInputTokens: 2000, OutputTokens: 7}}))
	if second.InputTokens != 10 || second.OutputTokens != 7 || second.CacheReadTokens != 2000 || second.ContextTokens != 2010 {
		t.Fatalf("second turn = %+v, want its own numbers only", second)
	}
}

func TestConverter_ResultWithUsageButNoCallsKeepsNoContext(t *testing.T) {
	// A turn Claude ran on its own may report spending with no main-thread call seen.
	c := newEntryConverter()
	u := usageOf(t, c.messages(&ResultMessage{Usage: UsageInfo{InputTokens: 5, OutputTokens: 2}}))
	if u.InputTokens != 5 || u.ContextTokens != 0 {
		t.Fatalf("usage = %+v", u)
	}
}

// After a compaction Claude Code emits the messages it kept again, with the
// same uuid; the transcript must not repeat them.
func TestConverter_DropsReplayedAssistantMessages(t *testing.T) {
	c := newEntryConverter()
	reply := func(uuid, text string) *AssistantMessage {
		return &AssistantMessage{UUID: uuid, Message: anthropic.Message{ID: "m-" + uuid, Content: []anthropic.ContentBlockUnion{{Type: "text", Text: text}}}}
	}
	if got := c.messages(reply("u1", "first")); len(got) != 1 {
		t.Fatalf("first emission = %+v", got)
	}
	if got := c.messages(reply("u1", "first")); len(got) != 0 {
		t.Errorf("replay recorded again: %+v", got)
	}
	if got := c.messages(reply("u2", "second")); len(got) != 1 {
		t.Errorf("a new uuid was dropped: %+v", got)
	}
	if got := c.messages(reply("", "no uuid")); len(got) != 1 {
		t.Errorf("a message without a uuid was dropped: %+v", got)
	}
	if got := c.messages(reply("", "no uuid")); len(got) != 1 {
		t.Errorf("messages without a uuid are never duplicates: %+v", got)
	}
}

// A synthetic message (an API error notice) in an ordinary turn is kept, even
// after an automatic compaction; only a compaction the host asked for hides
// the text Claude Code writes for it.
func TestConverter_SyntheticTextOnlyHiddenForARequestedCompaction(t *testing.T) {
	notice := func() *AssistantMessage {
		return &AssistantMessage{UUID: "n", Message: anthropic.Message{ID: "m", Model: "<synthetic>", Content: []anthropic.ContentBlockUnion{{Type: "text", Text: "API Error: 529"}}}}
	}
	c := newEntryConverter()
	c.messages(agentboot.CompactEvent{Phase: agentboot.CompactStarted})
	c.messages(agentboot.CompactEvent{Phase: agentboot.CompactDone})
	if got := c.messages(notice()); len(got) != 1 {
		t.Errorf("an error notice after an automatic compaction was dropped: %+v", got)
	}

	c = newEntryConverter()
	c.localText = true
	if got := c.messages(notice()); len(got) != 0 {
		t.Errorf("the text of a requested compaction became a reply: %+v", got)
	}
}

func TestConverter_ReplayCheckIsBounded(t *testing.T) {
	c := newEntryConverter()
	reply := func(uuid string) *AssistantMessage {
		return &AssistantMessage{UUID: uuid, Message: anthropic.Message{ID: "m-" + uuid, Content: []anthropic.ContentBlockUnion{{Type: "text", Text: uuid}}}}
	}
	for i := 0; i < maxSeenAssistant+50; i++ {
		c.messages(reply(fmt.Sprint("u", i)))
	}
	if len(c.seenAssistant) != maxSeenAssistant || len(c.seenOrder) != maxSeenAssistant {
		t.Fatalf("remembers %d/%d uuids, want %d", len(c.seenAssistant), len(c.seenOrder), maxSeenAssistant)
	}
	if got := c.messages(reply(fmt.Sprint("u", maxSeenAssistant+49))); len(got) != 0 {
		t.Error("a recent replay was not dropped")
	}
}

// The CLI's echo of a user message (--replay-user-messages) marks where it was
// read; a user message that is not an echo, and a local command's output that
// comes back as one, mark nothing.
func TestConverter_ReplayedUserMessageIsInputRead(t *testing.T) {
	a := NewMessageAccumulator()
	msgs, _, _ := a.AddEvent(protocol.Event{Type: SDKUserMessage,
		Raw: `{"type":"user","isReplay":true,"parent_tool_use_id":null,"message":{"role":"user","content":"queued msg"}}`})
	c := newEntryConverter()
	var got []transcript.Entry
	for _, m := range msgs {
		got = append(got, c.messages(m)...)
	}
	if len(got) != 1 || got[0].Kind != transcript.KindInputRead || got[0].Content != "queued msg" {
		t.Fatalf("replay = %+v, want one input_read of the message", got)
	}
	for _, m := range []*UserMessage{
		{Message: "[Request interrupted by user]"},
		{Message: "<local-command-stdout>Compacted </local-command-stdout>", IsReplay: true},
	} {
		if out := c.messages(m); len(out) != 0 {
			t.Fatalf("%q gave %+v, want nothing", m.Message, out)
		}
	}
}
