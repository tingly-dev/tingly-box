package project

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// Slash commands in a person's message (.design/slash-commands.md). The text
// a user types is parsed here; what a command does goes through the agent
// session API, never as the command's own text to the agent.

// ErrCommandUnsupported is a slash command the chat knows by name but
// Projects does not run.
type ErrCommandUnsupported struct{ Name string }

func (e *ErrCommandUnsupported) Error() string {
	return fmt.Sprintf("/%s isn't available here", e.Name)
}

// ErrNothingToCompact is /compact on a thread that has not run yet.
var ErrNothingToCompact = errors.New("nothing to compact yet: this conversation has not started")

// commandKind says what a message beginning with "/" is.
type commandKind int

const (
	// notCommand is ordinary text, however it starts.
	notCommand commandKind = iota
	cmdCompact
	cmdClear
	// cmdBtw is /btw: a side question answered beside the conversation,
	// never sent on as a message.
	cmdBtw
	// cmdUnsupported is the name of a command people know from Claude Code
	// that Projects does not run: it is refused, not sent on as text.
	cmdUnsupported
)

type command struct {
	kind commandKind
	name string
	args string
}

// commandRe matches a whole-message slash command. The name is matched
// case-insensitively, like IM's slash commands: "/BTW why?" is /btw.
var commandRe = regexp.MustCompile(`(?i)^/([a-z][a-z0-9-]*)(?:\s+([\s\S]*))?$`)

// unsupportedCommands are the commands people know from Claude Code (and the
// ones Projects has its own control for) that are refused with a one-line
// reason. Any other "/word" is ordinary text, so a path or a command-like
// word in a sentence still reaches the agent.
var unsupportedCommands = map[string]bool{
	"new": true, "reset": true, "resume": true, "rewind": true,
	"model": true, "effort": true, "fast": true, "config": true, "settings": true,
	"mcp": true, "memory": true, "permissions": true, "add-dir": true, "agents": true,
	"init": true, "login": true, "logout": true, "doctor": true, "color": true,
	"context": true, "usage": true, "cost": true, "stats": true, "autocompact": true,
	"loop": true, "goal": true, "batch": true, "rename": true, "help": true,
	"status": true, "recap": true, "insights": true, "security-review": true,
}

// parseCommand reads text as a slash command. Only the whole message counts:
// "/compact keep the API notes" is one, "please /compact" is not. The name is
// lower-cased, so /BTW, /Btw and /btw are the same command.
func parseCommand(text string) command {
	m := commandRe.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return command{}
	}
	switch name := strings.ToLower(m[1]); {
	case name == "compact":
		return command{kind: cmdCompact, name: name, args: strings.TrimSpace(m[2])}
	case name == "clear":
		return command{kind: cmdClear, name: name, args: strings.TrimSpace(m[2])}
	case name == "btw":
		return command{kind: cmdBtw, name: name, args: strings.TrimSpace(m[2])}
	case unsupportedCommands[name]:
		return command{kind: cmdUnsupported, name: name}
	}
	return command{}
}

// personCommand reads a message as a slash command. Only a person's text
// counts (see byPerson), and a message with files is never one.
func personCommand(text string, src Source, attachments int) (command, bool) {
	if !byPerson(src) || attachments > 0 {
		return command{}, false
	}
	cmd := parseCommand(text)
	return cmd, cmd.kind != notCommand
}

// byPerson reports whether a message was typed by a person on the web or in
// a chat. Only such text is a command: a thread's report, the coordinator's
// relay and system notes are never parsed.
func byPerson(src Source) bool {
	return src.Kind == "" || src.Kind == db.SourceIM
}

// literalPrompt is the text that goes to an agent for a message that is not a
// command: a leading slash would make the agent run the first word as its own
// command (or swallow it as unknown), so it gets a leading space, which makes
// it ordinary text.
func literalPrompt(text string) string {
	if strings.HasPrefix(text, "/") {
		return " " + text
	}
	return text
}

// compactText is the message a person sends to compact: the one place the
// command is spelled, for the web, a chat and the coordinator alike.
func compactText(instructions string) string {
	if instructions = strings.TrimSpace(instructions); instructions != "" {
		return "/compact " + instructions
	}
	return "/compact"
}

// /btw: a question answered beside the conversation, by one model call that
// shares the session's context and prompt cache. It is never a message: it is
// not queued, does not interrupt a turn and leaves no transcript entry.

// MaxBtwQuestion caps a side question, in characters.
const MaxBtwQuestion = 8000

// SideAnswer is the answer to a /btw question.
type SideAnswer struct {
	Answer string `json:"answer"`
	// Synthetic is set when the agent could not answer directly (it tried to
	// call a tool, say) and Answer is the CLI's placeholder instead.
	Synthetic bool `json:"synthetic,omitempty"`
}

var (
	// ErrBtwEmpty is /btw with no question.
	ErrBtwEmpty = errors.New("type a question after /btw")
	// ErrBtwTooLong is a question over MaxBtwQuestion.
	ErrBtwTooLong = fmt.Errorf("a side question is at most %d characters", MaxBtwQuestion)
	// ErrBtwNoSession is /btw on a thread with no live agent process yet:
	// there is no context to ask beside.
	ErrBtwNoSession = errors.New("no live session to ask beside yet; send a message first")
	// ErrBtwUnsupported is /btw on an agent without a side question.
	ErrBtwUnsupported = errors.New("this agent cannot answer a side question")
	// ErrBtwNotMessage is /btw typed as a message to the thread. It is not a
	// message: the btw box asks it outside the conversation.
	ErrBtwNotMessage = errors.New("/btw is answered beside the conversation, not sent as a message; ask it in the btw box")
)

// ParseBtw reads a whole message "/btw <question>". ok is false for text that
// is not a btw command; question may be empty.
func ParseBtw(text string) (question string, ok bool) {
	cmd := parseCommand(text)
	return cmd.args, cmd.kind == cmdBtw
}

// checkBtwQuestion validates a side question.
func checkBtwQuestion(question string) (string, error) {
	question = strings.TrimSpace(question)
	if question == "" {
		return "", ErrBtwEmpty
	}
	if utf8.RuneCountInString(question) > MaxBtwQuestion {
		return "", ErrBtwTooLong
	}
	return question, nil
}
