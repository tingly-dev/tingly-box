package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/transcript"
)

// A Claude Code session file is a tree, not a list: every line names the
// line it follows (parentUuid). Rewinding a conversation, or sending an edited
// message again, starts a new branch from an earlier line, and the file keeps
// both. --resume goes on from the branch ending at the newest message; a
// compaction starts a new root that names the line it summarised
// (logicalParentUuid).

// Conversation is a session's conversation as one branch of its file.
type Conversation struct {
	// Entries are the branch's messages, tool calls, command outputs and
	// compactions, oldest first, as neutral transcript entries.
	Entries []transcript.Entry
	// Title is the first thing the user wrote; empty when the session holds
	// only commands.
	Title string
	// At is the id of the branch's last message: --resume-session-at (and
	// agentboot.ExecutionOptions.ForkAt) cut there.
	At string
	// Started is the first line's time.
	Started time.Time
}

// ErrNoConversation is a session file with no message in it.
var ErrNoConversation = errors.New("session contains no readable messages")

// line is the part of a session line the readers use.
type line struct {
	Type              string    `json:"type"`
	Subtype           string    `json:"subtype"`
	UUID              string    `json:"uuid"`
	ParentUUID        string    `json:"parentUuid"`
	LogicalParentUUID string    `json:"logicalParentUuid"`
	Timestamp         time.Time `json:"timestamp"`
	IsSidechain       bool      `json:"isSidechain"`
	ParentToolUseID   string    `json:"parentToolUseID"`
	IsMeta            bool      `json:"isMeta"`
	IsCompactSummary  bool      `json:"isCompactSummary"`
	// Content is a system line's text (a local command).
	Content         string `json:"content"`
	CompactMetadata struct {
		Trigger    string `json:"trigger"`
		PreTokens  int64  `json:"preTokens"`
		PostTokens int64  `json:"postTokens"`
	} `json:"compactMetadata"`
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// block is one content block of a message.
type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
}

// message reports whether l is a message of the main conversation.
func (l line) message() bool {
	return (l.Type == "user" || l.Type == "assistant") && !l.IsSidechain && l.ParentToolUseID == ""
}

// readLines reads a session file's lines, leaving out one still being
// written (no newline yet) and lines that are not JSON.
func readLines(r io.Reader) ([]line, error) {
	var out []line
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		b, err := br.ReadBytes('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				return out, nil
			}
			return out, err
		}
		var l line
		if json.Unmarshal(bytes.TrimSpace(b), &l) == nil {
			out = append(out, l)
		}
	}
}

// ReadConversation reads the session file at path as Claude Code resumes it:
// the branch ending at message at (its newest message when at is empty),
// followed back through compactions. A file from a Claude Code that wrote no
// line ids is read whole, in order.
func ReadConversation(path, at string) (Conversation, error) {
	f, err := os.Open(path)
	if err != nil {
		return Conversation{}, err
	}
	defer f.Close()
	lines, err := readLines(f)
	if err != nil {
		return Conversation{}, err
	}
	var c Conversation
	for _, l := range lines {
		if !l.Timestamp.IsZero() {
			c.Started = l.Timestamp
			break
		}
	}
	if at == "" {
		at = newest(lines)
	}
	c.At = at
	keep := branch(lines, at)
	conv := converter{readName: map[string]string{}}
	for _, l := range lines {
		if keep != nil && !keep[l.UUID] {
			continue
		}
		conv.add(l)
	}
	c.Entries, c.Title = conv.entries, conv.title
	if len(c.Entries) == 0 {
		return Conversation{}, ErrNoConversation
	}
	return c, nil
}

// newest is the id of the newest message of the main conversation, the one
// --resume goes on from; "" when the file has no line ids.
func newest(lines []line) string {
	for i := len(lines) - 1; i >= 0; i-- {
		if lines[i].message() && lines[i].UUID != "" {
			return lines[i].UUID
		}
	}
	return ""
}

// branch is the set of line ids on the branch ending at at, or nil when the
// file has no line ids to follow.
func branch(lines []line, at string) map[string]bool {
	byID := map[string]line{}
	for _, l := range lines {
		if l.UUID != "" {
			byID[l.UUID] = l
		}
	}
	if len(byID) == 0 {
		return nil
	}
	keep := map[string]bool{}
	for id := at; id != "" && !keep[id]; {
		l, ok := byID[id]
		if !ok {
			break
		}
		keep[id] = true
		id = l.ParentUUID
		if id == "" {
			id = l.LogicalParentUUID
		}
	}
	return keep
}

// Summary is what a session list shows of a session file.
type Summary struct {
	// Title is the first thing the user wrote; empty when the start holds
	// only commands.
	Title   string
	Started time.Time
	// Updated is when the file was last written.
	Updated time.Time
}

// summaryLines bounds how far ReadSummary reads into a session.
const summaryLines = 400

// ReadSummary reads a session file's title and start without reading it
// whole; ok is false for a file with no message (a session left before its
// first one). The title comes from the first lines of the file, which every
// branch shares.
func ReadSummary(path string) (Summary, bool) {
	var s Summary
	f, err := os.Open(path)
	if err != nil {
		return s, false
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil {
		s.Updated = info.ModTime()
	}
	seen := false
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 4096), 32<<20)
	for n := 0; n < summaryLines && sc.Scan(); n++ {
		var l line
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		if s.Started.IsZero() && !l.Timestamp.IsZero() {
			s.Started = l.Timestamp
		}
		if !l.message() {
			continue
		}
		seen = true
		if l.Type == "user" && !l.IsMeta && !l.IsCompactSummary {
			if title := firstTyped(l.Message.Content); title != "" {
				s.Title = title
				break
			}
		}
	}
	return s, seen
}

// toolOutputMax is as much of a tool's output as an entry keeps, as for a
// turn run by agentboot's converter.
const toolOutputMax = 4 * 1024

// converter turns the lines of one branch into transcript entries.
type converter struct {
	entries []transcript.Entry
	title   string
	// compact is the index of the last compaction entry, whose summary the
	// line after its boundary carries.
	compact int
	started bool
	// readName holds the file each tool call names (Read's file_path), for
	// the images of its result.
	readName map[string]string
}

func (c *converter) emit(e transcript.Entry) {
	c.entries = append(c.entries, e)
}

// user adds a user text: the user's own message, a slash command or ! line as
// typed, or (as a note) a command's output or an interruption; Claude Code's
// own notes are left out.
func (c *converter) user(text string, at time.Time) {
	kind, out := userLine(text)
	switch kind {
	case "":
		return
	case "note":
		c.emit(transcript.Entry{Kind: transcript.KindSystem, Content: out, Timestamp: at})
		return
	}
	c.emit(transcript.Entry{Role: "user", Content: out, Timestamp: at})
	if c.title == "" && !strings.HasPrefix(out, "/") && !strings.HasPrefix(out, "!") {
		c.title = strings.TrimSpace(strings.ReplaceAll(out, "[image]", ""))
	}
}

func (c *converter) compaction(ce agentboot.CompactEvent, at time.Time) {
	payload, _ := json.Marshal(ce)
	c.compact = len(c.entries)
	c.started = true
	c.emit(transcript.Entry{Kind: transcript.KindCompact, Payload: payload, Timestamp: at})
}

func (c *converter) add(l line) {
	switch l.Type {
	case "system":
		switch l.Subtype {
		case "compact_boundary":
			m := l.CompactMetadata
			r := agentboot.CompactResult{Trigger: agentboot.CompactTrigger(m.Trigger), TokensBefore: m.PreTokens, TokensAfter: m.PostTokens}
			// Figures are shown only as a pair: a session that recorded the
			// size before alone keeps them unshown.
			r.Reported.Tokens = m.PreTokens > 0 && m.PostTokens > 0
			c.compaction(agentboot.CompactEvent{Phase: agentboot.CompactDone, Result: r}, l.Timestamp)
		case "local_command":
			c.user(l.Content, l.Timestamp)
		}
		return
	case "user", "assistant":
	default:
		return
	}
	if !l.message() || l.IsMeta {
		return
	}
	if l.IsCompactSummary {
		summary := strings.TrimSpace(contentText(l.Message.Content))
		if !c.started {
			c.compaction(agentboot.CompactEvent{Phase: agentboot.CompactDone}, l.Timestamp)
		}
		var ce agentboot.CompactEvent
		e := &c.entries[c.compact]
		if json.Unmarshal(e.Payload, &ce) == nil && ce.Result.Summary == "" {
			ce.Result.Summary, ce.Result.Reported.Summary = summary, summary != ""
			e.Payload, _ = json.Marshal(ce)
		}
		return
	}
	var plain string
	if json.Unmarshal(l.Message.Content, &plain) == nil {
		if l.Type == "user" {
			c.user(plain, l.Timestamp)
		} else if plain != "" {
			c.emit(transcript.Entry{Role: "assistant", Content: plain, Timestamp: l.Timestamp})
		}
		return
	}
	var blocks []block
	if json.Unmarshal(l.Message.Content, &blocks) != nil {
		return
	}
	// The user's text and images of one message are one message.
	var said []string
	flush := func() {
		if len(said) > 0 {
			c.user(strings.Join(said, "\n"), l.Timestamp)
			said = nil
		}
	}
	for _, b := range blocks {
		switch b.Type {
		case "text":
			if l.Type == "assistant" {
				if b.Text != "" {
					c.emit(transcript.Entry{Role: "assistant", Content: b.Text, Timestamp: l.Timestamp})
				}
			} else if kind, out := userLine(b.Text); kind == "user" && out == b.Text {
				said = append(said, b.Text)
			} else {
				flush()
				c.user(b.Text, l.Timestamp)
			}
		case "image":
			if l.Type == "user" {
				said = append(said, "[image]")
			}
		case "tool_use":
			if name := transcript.ReadName(b.Input); name != "" {
				c.readName[b.ID] = name
			}
			c.emit(transcript.Entry{Kind: transcript.KindToolUse, Content: b.Name, Payload: b.Input, RequestID: b.ID, Timestamp: l.Timestamp})
		case "tool_result":
			flush()
			out := contentText(b.Content)
			if len(out) > toolOutputMax {
				out = out[:toolOutputMax] + "\n… (truncated)"
			}
			payload, _ := json.Marshal(map[string]bool{"is_error": b.IsError})
			e := transcript.Entry{Kind: transcript.KindToolResult, Content: out, Payload: payload, RequestID: b.ToolUseID, Timestamp: l.Timestamp}
			addImages(&e, b.Content, c.readName[b.ToolUseID])
			delete(c.readName, b.ToolUseID)
			c.emit(e)
		}
	}
	flush()
}

// addImages puts the images of a tool result's content on e: what the tool
// showed the model.
func addImages(e *transcript.Entry, raw json.RawMessage, name string) {
	var blocks []struct {
		Type   string `json:"type"`
		Source struct {
			Type      string `json:"type"`
			MediaType string `json:"media_type"`
			Data      string `json:"data"`
		} `json:"source"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		if b.Type == "image" && b.Source.Type == "base64" {
			transcript.AddImage(e, b.Source.MediaType, b.Source.Data, name)
		}
	}
}

// contentText is a message content's text: the string, or its text blocks
// joined, with a mark for each image.
func contentText(raw json.RawMessage) string {
	var plain string
	if json.Unmarshal(raw, &plain) == nil {
		return plain
	}
	var blocks []block
	if json.Unmarshal(raw, &blocks) != nil {
		return string(raw)
	}
	var parts []string
	for _, b := range blocks {
		switch b.Type {
		case "text":
			parts = append(parts, b.Text)
		case "image":
			parts = append(parts, "[image]")
		}
	}
	return strings.Join(parts, "\n")
}

// firstTyped is the first text of a user message the user typed themselves
// (not a command, its output or a note), or "".
func firstTyped(raw json.RawMessage) string {
	var plain string
	if json.Unmarshal(raw, &plain) == nil {
		if kind, out := userLine(plain); kind == "user" && !strings.HasPrefix(out, "/") && !strings.HasPrefix(out, "!") {
			return out
		}
		return ""
	}
	var blocks []block
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	for _, b := range blocks {
		if b.Type != "text" {
			continue
		}
		if kind, out := userLine(b.Text); kind == "user" && !strings.HasPrefix(out, "/") && !strings.HasPrefix(out, "!") {
			return out
		}
	}
	return ""
}

var (
	commandNameRe = regexp.MustCompile(`(?s)<command-name>(.*?)</command-name>`)
	commandArgsRe = regexp.MustCompile(`(?s)<command-args>(.*?)</command-args>`)
	outputTagRe   = regexp.MustCompile(`</?(?:local-command-stdout|local-command-stderr|bash-stdout|bash-stderr)>`)
	bashInputRe   = regexp.MustCompile(`(?s)<bash-input>(.*?)</bash-input>`)
)

// userLine says what a user text of a session is: the user's own message
// (kind "user"), a slash command or ! shell line as typed (kind "user",
// "/model opus", "!ls"), a command's output or an interruption (kind "note"),
// or nothing (kind "") for Claude Code's own notes.
func userLine(text string) (kind, out string) {
	s := strings.TrimSpace(text)
	switch {
	case s == "":
		return "", ""
	case strings.HasPrefix(s, "<local-command-caveat>"), strings.HasPrefix(s, "<system-reminder>"), strings.HasPrefix(s, "<task-notification>"):
		return "", ""
	case strings.Contains(s, "<command-name>"):
		name := ""
		if m := commandNameRe.FindStringSubmatch(s); m != nil {
			name = strings.TrimSpace(m[1])
		}
		if name != "" && !strings.HasPrefix(name, "/") {
			name = "/" + name
		}
		if m := commandArgsRe.FindStringSubmatch(s); m != nil && strings.TrimSpace(m[1]) != "" {
			name += " " + strings.TrimSpace(m[1])
		}
		if name == "" {
			return "", ""
		}
		return "user", name
	case strings.HasPrefix(s, "<bash-input>"):
		if m := bashInputRe.FindStringSubmatch(s); m != nil {
			return "user", "!" + strings.TrimSpace(m[1])
		}
		return "", ""
	case strings.HasPrefix(s, "<local-command-std"), strings.HasPrefix(s, "<bash-std"):
		out := strings.TrimSpace(outputTagRe.ReplaceAllString(s, ""))
		if out == "" {
			return "", ""
		}
		return "note", out
	case strings.HasPrefix(s, "[Request interrupted by user"):
		return "note", "Interrupted by the user"
	}
	return "user", text
}
