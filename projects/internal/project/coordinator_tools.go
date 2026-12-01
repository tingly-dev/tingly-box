package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// textTool adapts a handler that takes typed input and answers with text. A
// returned error becomes a failed tool result the model reads.
func textTool[T any](fn func(ctx context.Context, p *db.Project, in T) (string, error)) func(context.Context, ToolCall) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, call ToolCall) (*mcp.CallToolResult, error) {
		var in T
		if err := json.Unmarshal(call.Input, &in); err != nil {
			return textResult("invalid input: "+err.Error(), true), nil
		}
		out, err := fn(ctx, call.Project, in)
		if err != nil {
			return textResult(err.Error(), true), nil
		}
		return textResult(out, false), nil
	}
}

// coordinatorTools are the coordinator's tools: each with its schema, who may
// call it, and the method that runs it.
func (c *Coordinator) coordinatorTools() []Tool {
	threadSpec := map[string]any{
		"title":  strProp("Thread card title: starts with a verb that names the goal, three to six words, no ids or paths (for example \"Fix Safari export button\")."),
		"task":   strProp("Self-contained instructions for the thread: goal, context, acceptance criteria, how to verify."),
		"repo":   strProp("Optional. Full path of a project directory; omitted uses the primary directory, \"none\" uses scratch."),
		"base":   strProp("Optional. Existing local branch the thread's branch starts from, and that its work is merged back into. Default: the directory's base branch. Worktree-mode Git directories only. Use it for work that builds on a release or feature branch."),
		"branch": strProp("Optional. Name for the thread's new branch; it must not exist yet. Default: generated from the title."),
	}
	return []Tool{
		{Name: "start_thread", CoordinatorOnly: true, Description: "Start a new thread (a Claude Code session) for one task, using the selected directory's workspace mode.", Properties: threadSpec, Required: []string{"title", "task"}, Output: startThreadOutput, Handle: c.startThreadTool},
		{Name: "propose_threads", CoordinatorOnly: true, Description: "Propose threads for the user to start, instead of starting them. Use when the user wants to review a plan first.",
			Properties: map[string]any{"threads": map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": threadSpec, "required": []string{"title", "task"}}}},
			Required:   []string{"threads"}, Handle: textTool(c.proposeThreads)},
		{Name: "request_decision", CoordinatorOnly: true, Description: "Ask the user to pick one option on a card, when a choice changes their goal or a step cannot be undone. Ask once: two to four options, one recommended; do not repeat the question in text. Meanwhile keep working on the recommended option unless that step cannot be undone.",
			Properties: map[string]any{
				"question": strProp("The question, verb first, in about twelve words."),
				"context":  strProp("Background the user needs to choose. Optional."),
				"options": map[string]any{"type": "array", "minItems": 2, "maxItems": 4, "items": map[string]any{"type": "object", "properties": map[string]any{
					"label":       strProp("The option, a few words."),
					"consequence": strProp("What happens if chosen, one sentence."),
				}, "required": []string{"label"}}},
				"recommended": map[string]any{"type": "integer", "description": "Index of the recommended option, from 0."},
				"reason":      strProp("Why you recommend it, one sentence."),
				"thread_id":   strProp("The thread (#3 or id)."),
				"number":      map[string]any{"type": "integer", "description": "The PR or issue number."},
			},
			Required: []string{"question", "options", "recommended"}, Handle: textTool(c.requestDecision)},
		{Name: "message_thread", CoordinatorOnly: true, Description: "Send a message to an existing thread (follow-up work, an answer to its question). While the thread works, it is added to the running turn and read at the thread's next step (so it can change course); an idle thread starts a turn on it.",
			Properties: map[string]any{"thread_id": strProp("The thread: its number (#3) or its id (the 8-character prefix is enough)."), "message": strProp("What to tell the thread."),
				"cite": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Ids (the msg attribute of the user's event) of the user's own messages that approve or decide what you are telling the thread. The system quotes them to the thread word for word; without a citation the thread treats your message as not approved."}},
			Required: []string{"thread_id", "message"}, Handle: textTool(c.messageThread)},
		{Name: "stop_thread", CoordinatorOnly: true, Strict: true, Description: "Stop a thread's running turn and drop its queued messages, only because the user asked. Its session and history stay; message_thread continues it. A pending approval or question of the thread expires.",
			Properties: map[string]any{"thread_id": strProp("The thread: its number (#3), or its id or 8-character prefix."),
				"cite": map[string]any{"type": "array", "minItems": 1, "items": map[string]any{"type": "string"}, "description": "Ids (the msg attribute of the user's event) of the user's own messages that ask to stop this thread."}},
			Required: []string{"thread_id", "cite"}, Handle: textTool(c.stopThread)},
		{Name: "get_thread", CoordinatorOnly: true, Description: "Read a thread's status, branch, last report and transcript. Long entries point to their whole; read one whole, paged, with entry and offset.",
			Properties: map[string]any{"thread_id": strProp("The thread: #3, its id, or 8-character prefix."),
				"before": strProp("Optional. Entry id to page back from."),
				"limit":  map[string]any{"type": "integer", "description": "How many, up to 40. Default 15."},
				"full":   map[string]any{"type": "boolean", "description": "Each entry up to 4000 characters."},
				"entry":  strProp("Optional. An entry's 8-character id to read whole; a long one pages with offset."),
				"offset": map[string]any{"type": "integer", "description": "Optional. With entry: start character."}}, Required: []string{"thread_id"}, Handle: textTool(c.getThread)},
		{Name: "read_conversation", CoordinatorOnly: true, Description: "Read earlier messages no longer shown to you: the user's words, your replies and thread reports. Newest first, or search by text. Capped like grep: long messages point to their whole; the oldest entries are hidden with how to reach them. Read one whole, paged, with id and offset. Use it when the user refers to something you cannot see; do not ask them to repeat.",
			Properties: map[string]any{"before": strProp("Optional. Message id to page back from; default the oldest you see."),
				"contains": strProp("Optional. Only messages containing this text."),
				"id":       strProp("Optional. Read this one message whole (use a cut-short entry's id); a long one pages with offset."),
				"offset":   map[string]any{"type": "integer", "description": "Optional. With id: start character."},
				"limit":    map[string]any{"type": "integer", "description": "How many, up to 40. Default 20."},
				"full":     map[string]any{"type": "boolean", "description": "Each message up to 4000 characters (fewer fit)."}}, Handle: textTool(c.readConversationTool)},
		{Name: "list_threads", CoordinatorOnly: true, Description: "List the project's threads, including old and archived ones the thread table in your prompt leaves out. Capped like ls output: when too many match, the oldest are hidden and you are told to narrow it.",
			Properties: map[string]any{"status": strProp("Optional. Only threads with this status, e.g. working, waiting, ready, resolved."),
				"contains": strProp("Optional. Only threads whose title, task or last report contains this text."),
				"limit":    map[string]any{"type": "integer", "description": "How many threads, up to 40. Default 20."}}, Handle: textTool(c.listThreadsTool)},
		{Name: "resolve_thread", CoordinatorOnly: true, Description: "Mark a thread resolved (done). Only when the user asks for it: a merged PR alone does not mean the thread is done.",
			Properties: map[string]any{"thread_id": strProp("The thread: its number (#3), or its id or prefix.")}, Required: []string{"thread_id"}, Handle: textTool(c.resolveThread)},
		{Name: "rename_thread", CoordinatorOnly: true, Description: "Change a thread's card title when its goal has changed. Does not touch its branch or history. Same title rules as start_thread.",
			Properties: map[string]any{"thread_id": strProp("The thread: its number (#3), or its id or 8-character prefix."), "title": strProp("New title: starts with a verb that names the goal, three to six words, no ids or paths.")}, Required: []string{"thread_id", "title"}, Handle: textTool(c.renameThread)},
		{Name: "no_update", CoordinatorOnly: true, Description: "End this turn without posting anything to the user. Use it when a thread update or settings change needs no message. Call it instead of replying with text.",
			Properties: map[string]any{"reason": strProp("Optional. Why nothing needs saying.")}, Handle: textTool(c.noUpdate)},
		{Name: "remember", CoordinatorOnly: true, Description: "Save a requirement, decision, pitfall or coordination preference to project memory. Every new thread and coordinator turn sees the memory index. Reuse the topic of an existing file to update it instead of adding a duplicate; one fact per file; skip what the repository already shows.",
			Properties: map[string]any{"topic": strProp("Short topic; becomes the file name."), "content": strProp("The note."), "summary": strProp("One line for the MEMORY.md index.")}, Required: []string{"topic", "content", "summary"}, Handle: textTool(c.remember)},
		{Name: "forget", CoordinatorOnly: true, Description: "Delete a memory file.", Properties: map[string]any{"file": strProp("Memory file name, e.g. release-date.md.")}, Required: []string{"file"}, Handle: textTool(c.forget)},
		{Name: "update_instructions", CoordinatorOnly: true, EditsProject: true, Description: "Replace the project instructions (only when the user asks).",
			Properties: map[string]any{"instructions": strProp("The full new instructions (max 16000 characters).")}, Required: []string{"instructions"}, Handle: textTool(c.updateInstructions)},
		c.sharedFileTool("read_shared_file", "Read a UTF-8 text file or image in this project's library or memory. Accepts the absolute path shown for an attachment, or a path beginning library/ or memory/.", false),
		c.sharedFileTool("list_shared_files", "List a directory in this project's library or memory. Use library or memory as the root path.", true),
	}
}

// sharedFileTool is read_shared_file or list_shared_files: they answer with
// content blocks (text or an image) rather than a line of text.
func (c *Coordinator) sharedFileTool(name, description string, list bool) Tool {
	return Tool{Name: name, Description: description, CoordinatorOnly: true,
		Properties: map[string]any{"path": strProp("Path in the project's library or memory")}, Required: []string{"path"},
		Handle: func(_ context.Context, call ToolCall) (*mcp.CallToolResult, error) {
			var in struct{ Path string }
			if err := json.Unmarshal(call.Input, &in); err != nil {
				return nil, err
			}
			content, err := c.sharedFile(call.Project.ID, in.Path, list)
			if err != nil {
				return nil, err
			}
			return &mcp.CallToolResult{Content: content}, nil
		}}
}

// startThreadInput is start_thread's arguments.
type startThreadInput struct {
	Title, Task, Repo, Base, Branch string
}

// startThreadResult is start_thread's structured result: the new thread's id
// and the number its project assigned it, so a client reads seq instead of
// parsing the text.
type startThreadResult struct {
	ThreadID string `json:"thread_id"`
	Seq      int    `json:"seq"`
}

// startThreadOutput is the JSON Schema of startThreadResult.
var startThreadOutput = map[string]any{
	"type": "object", "additionalProperties": false, "required": []string{"thread_id", "seq"},
	"properties": map[string]any{
		"thread_id": map[string]any{"type": "string"},
		"seq":       map[string]any{"type": "integer"},
	},
}

// startThreadTool runs start_thread, answering with the started thread's number
// both in the text (#N) and in structured content (seq).
func (c *Coordinator) startThreadTool(ctx context.Context, call ToolCall) (*mcp.CallToolResult, error) {
	var in startThreadInput
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return textResult("invalid input: "+err.Error(), true), nil
	}
	t, err := c.startThread(ctx, call.Project, in)
	if err != nil {
		return textResult(err.Error(), true), nil
	}
	out := textResult(fmt.Sprintf("started thread %s %q (branch %s, base %s)", threadName(t), t.Title, orNone(t.Branch), orNone(t.BaseBranch)), false)
	out.StructuredContent = startThreadResult{ThreadID: t.ID, Seq: t.Seq}
	return out, nil
}

func (c *Coordinator) startThread(ctx context.Context, p *db.Project, in startThreadInput) (*db.Thread, error) {
	if strings.TrimSpace(in.Task) == "" {
		return nil, errors.New("task is required")
	}
	t, err := c.threads.Start(ctx, p, StartSpec{Title: in.Title, Task: in.Task, Repo: in.Repo, Base: in.Base, Branch: in.Branch, Origin: "coordinator"})
	if err != nil {
		return nil, err
	}
	c.addEvent(p.ID, &db.ThreadEvent{Kind: db.EvThreadStarted, Payload: jsonString(map[string]any{"thread_ids": []string{t.ID}})})
	return t, nil
}

func (c *Coordinator) proposeThreads(ctx context.Context, p *db.Project, in struct{ Threads []Suggestion }) (string, error) {
	if len(in.Threads) == 0 {
		return "", errors.New("threads is empty")
	}
	if _, err := c.ProposeCard(ctx, p, ProposalCard{Suggestions: in.Threads}); err != nil {
		return "", err
	}
	return fmt.Sprintf("proposed %d threads; the user can start them from the card", len(in.Threads)), nil
}

func (c *Coordinator) requestDecision(_ context.Context, p *db.Project, d Decision) (string, error) {
	if err := d.validate(); err != nil {
		return "", err
	}
	if err := c.resolveSource(p, &d); err != nil {
		return "", err
	}
	return c.ask(p.ID, d), nil
}

func (c *Coordinator) messageThread(ctx context.Context, p *db.Project, in struct {
	ThreadID string `json:"thread_id"`
	Message  string
	Cite     []string
}) (string, error) {
	t, err := c.findThread(p.ID, in.ThreadID)
	if err != nil {
		return "", err
	}
	busy := c.threads.Running(t.ID)
	msg := in.Message
	if strings.Contains(strings.ToLower(msg), quoteMarker) {
		return "", fmt.Errorf("the message may not contain %q: only the system writes the user's quoted words, pass the user's message ids in cite", quoteMarker)
	}
	if len(in.Cite) > 0 {
		quote, err := c.quoteUser(p, in.Cite)
		if err != nil {
			return "", err
		}
		msg += quote
	}
	_, joined, err := c.threads.sendWith(ctx, t.ID, msg, nil, fromThread(p.MainThreadID), SendInsert)
	if err != nil {
		return "", err
	}
	switch {
	case joined:
		return "sent into the thread's running turn; it reads it at its next step", nil
	case busy:
		return "queued; the thread will read it after its current turn", nil
	}
	return "sent; the thread is working on it", nil
}

// stopSettleMax bounds how long stop_thread waits for the stopped turn to end,
// so a turn that does not exit cannot hold the coordinator's own turn.
const stopSettleMax = 10 * time.Second

func (c *Coordinator) stopThread(ctx context.Context, p *db.Project, in struct {
	ThreadID string `json:"thread_id"`
	Cite     []string
}) (string, error) {
	t, err := c.findThread(p.ID, in.ThreadID)
	if err != nil {
		return "", err
	}
	if len(in.Cite) == 0 {
		return "", errors.New("cite is required: pass the ids of the user's messages that ask to stop this thread")
	}
	if _, err := c.quoteUser(p, in.Cite); err != nil {
		return "", err
	}
	if !c.threads.Running(t.ID) {
		return "not running; nothing to stop", nil
	}
	if done := c.threads.stop(t.ID, fromThread(p.MainThreadID)); done != nil {
		select {
		case <-done:
		case <-ctx.Done():
			return "stop requested; the thread is still ending its turn", nil
		case <-time.After(stopSettleMax):
			return "stop requested; the thread is still ending its turn", nil
		}
	}
	// The stopped turn settles the thread after it exits; wait for that, so the
	// status below is the new one.
	for i := 0; i < 200 && c.threads.Running(t.ID); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	now, err := c.store.GetThread(t.ID)
	if err != nil {
		return "", err
	}
	return "stopped; the thread is now " + string(now.Status), nil
}

func (c *Coordinator) getThread(_ context.Context, p *db.Project, in struct {
	ThreadID string `json:"thread_id"`
	Before   string
	Limit    int
	Full     bool
	Entry    string
	Offset   int
}) (string, error) {
	t, err := c.findThread(p.ID, in.ThreadID)
	if err != nil {
		return "", err
	}
	// One entry whole, paged: the explicit way to read a report or a turn that
	// the transcript (or the last-report line) showed cut.
	if entry := strings.TrimSpace(in.Entry); entry != "" {
		e, err := c.store.FindThreadEvent(t.ID, entry)
		if err != nil {
			return "", fmt.Errorf("no transcript entry %q in this thread", entry)
		}
		start := wholeAt(e.Content, in.Offset)
		chunk, next, total, more := wholeEntry(e.Content, start)
		body := fmt.Sprintf("entry %s (%s):\n%s", short(e.ID), e.Kind, chunk)
		switch {
		case more:
			body += fmt.Sprintf("\n… [characters %d–%d of %d; get_thread entry=%s offset=%d for the rest]", start, next, total, short(e.ID), next)
		case start > 0:
			body += fmt.Sprintf("\n… [characters %d–%d of %d; end of entry]", start, next, total)
		}
		return envelope(trustRelay, body, "source", "thread", "kind", "get_thread"), nil
	}
	// The thread's own conversation: a subagent's steps stay out.
	page := db.EventPage{Limit: 15}
	if in.Limit > 0 {
		page.Limit = in.Limit
		if page.Limit > readItemsMax {
			page.Limit = readItemsMax
		}
	}
	if in.Before != "" {
		e, err := c.store.FindThreadEvent(t.ID, in.Before)
		if err != nil {
			return "", fmt.Errorf("no transcript entry %q in this thread", in.Before)
		}
		page.Before = e.ID
	}
	events, more, _ := c.store.PageThreadEvents(t.ID, page)
	var entries []readEntry
	for _, e := range events {
		if e.Kind == db.EvUsage || e.Kind == db.EvTask {
			continue
		}
		entries = append(entries, readEntry{short(e.ID), e.Kind, e.Content})
	}
	lines, oldest, hidden := fit(entries, in.Full, func(id string) string { return "get_thread entry=" + id + " for the whole" })
	lines += footer(hidden, more, oldest, "get_thread")
	t.RunningTasks = c.threads.RunningTasks(t.ID)
	links := ""
	if len(t.Links) > 0 {
		links = "issues and PRs (read from GitHub by the thread's tools):\n" + linksDetail(t.Links, time.Now())
	}
	lastReport := clip(t.LastReport, 2000)
	if e, ok, err := c.store.LastThreadEventOfKind(t.ID, db.EvReport); err == nil && ok {
		lastReport = clipNote(t.LastReport, 2000, "get_thread entry="+short(e.ID))
	}
	return envelope(trustRelay, fmt.Sprintf("thread %s %q status=%s%s branch=%s base=%s commits_ahead=%d files_changed=%d waiting_on=%q\ntask: %s\nlast report: %s\n%srecent transcript:\n%s",
		threadName(t), t.Title, t.Status, tasksNote(t.RunningTasks), orNone(t.Branch), orNone(t.BaseBranch), t.CommitsAhead, t.FilesChanged, t.WaitReason,
		clip(t.Task, 1500), lastReport, links, lines), "source", "thread", "kind", "get_thread"), nil
}

func (c *Coordinator) readConversationTool(_ context.Context, p *db.Project, in struct {
	Before, Contains, ID string
	Limit                int
	Offset               int
	Full                 bool
}) (string, error) {
	return c.readConversation(p, readArgs{Before: in.Before, Contains: in.Contains, ID: in.ID, Limit: in.Limit, Offset: in.Offset, Full: in.Full})
}

func (c *Coordinator) listThreadsTool(_ context.Context, p *db.Project, in struct {
	Status, Contains string
	Limit            int
}) (string, error) {
	return c.listThreads(p, in.Status, in.Contains, in.Limit)
}

func (c *Coordinator) renameThread(_ context.Context, p *db.Project, in struct {
	ThreadID string `json:"thread_id"`
	Title    string
}) (string, error) {
	t, err := c.findThread(p.ID, in.ThreadID)
	if err != nil {
		return "", err
	}
	if _, err := c.threads.SetTitle(t.ID, in.Title); err != nil {
		return "", err
	}
	return "renamed to " + strings.TrimSpace(in.Title), nil
}

func (c *Coordinator) resolveThread(_ context.Context, p *db.Project, in struct {
	ThreadID string `json:"thread_id"`
}) (string, error) {
	t, err := c.findThread(p.ID, in.ThreadID)
	if err != nil {
		return "", err
	}
	if _, err := c.threads.Resolve(t.ID); err != nil {
		return "", err
	}
	return "resolved", nil
}

// noUpdate ends the turn; the gate (coordinatorToolTurn.run) does the rest.
func (c *Coordinator) noUpdate(context.Context, *db.Project, struct{ Reason string }) (string, error) {
	return "ok", nil
}

func (c *Coordinator) remember(_ context.Context, p *db.Project, in struct{ Topic, Content, Summary string }) (string, error) {
	name, err := c.layout.Remember(p.ID, in.Topic, in.Content, in.Summary)
	if err != nil {
		return "", err
	}
	c.hub.Publish(Event{Type: EventProject, ProjectID: p.ID, Data: map[string]string{"memory": name}})
	return "saved to memory as " + name, nil
}

func (c *Coordinator) forget(_ context.Context, p *db.Project, in struct{ File string }) (string, error) {
	if err := c.layout.DeleteMemory(p.ID, in.File); err != nil {
		return "", err
	}
	c.hub.Publish(Event{Type: EventProject, ProjectID: p.ID, Data: map[string]string{"memory": in.File}})
	return "deleted " + in.File, nil
}

func (c *Coordinator) updateInstructions(_ context.Context, p *db.Project, in struct{ Instructions string }) (string, error) {
	if len([]rune(in.Instructions)) > MaxInstructions {
		return "", fmt.Errorf("instructions exceed %d characters", MaxInstructions)
	}
	p.Instructions = in.Instructions
	// Only the instructions column: this tool's p was read before the call, and
	// a settings save that landed meanwhile must keep its own fields (the
	// running limit included).
	if err := c.store.SetProjectInstructions(p.ID, in.Instructions); err != nil {
		return "", err
	}
	// Publish the row as stored: p itself may be older than a settings save
	// that landed while this call ran.
	view := p
	if fresh, err := c.store.GetProject(p.ID); err == nil {
		view = fresh
	}
	c.hub.Publish(Event{Type: EventProject, ProjectID: p.ID, Data: view})
	return "instructions updated", nil
}
