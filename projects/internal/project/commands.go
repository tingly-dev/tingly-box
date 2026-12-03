package project

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/sirupsen/logrus"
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
	// cmdCustom is a config-defined composer command
	// (.design/custom-composer-commands.md): its prompt is sent as the
	// message, with the typed arguments folded in.
	cmdCustom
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

// Custom composer commands (.design/custom-composer-commands.md): a
// config-defined name + description + prompt, typed as /name in the composer.
// The prompt is sent as the message; it never goes to the browser.

// CustomCommandArgumentsToken is the one placeholder a prompt may use for the
// text typed after the command.
const CustomCommandArgumentsToken = "$ARGUMENTS"

const (
	maxCustomCommandDescription = 120
	maxCustomCommandPrompt      = 50000
)

var customCommandNameRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// CustomCommand is a config-defined composer command. Prompt stays on the
// server; the composer only needs the name, the description and whether the
// prompt takes arguments.
type CustomCommand struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Prompt      string `json:"-"`
	Arguments   bool   `json:"arguments"`
}

// CommandSource lets an embedding host supply config-defined commands.
type CommandSource interface {
	CustomCommands(ctx context.Context) ([]CustomCommand, error)
}

// CustomCommandInfo is a custom command as the composer sees it. The prompt is
// included so the picker can show what a command will send on hover; the
// server still does the expansion.
type CustomCommandInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Arguments   bool   `json:"arguments"`
	Prompt      string `json:"prompt,omitempty"`
}

// builtInCommandNames are the commands Projects runs itself; a custom command
// may not take one of their names.
var builtInCommandNames = map[string]bool{"compact": true, "clear": true, "btw": true}

// ValidateCustomCommands drops entries a custom command may not use: a
// malformed or duplicate name, an empty prompt or description, or a name that
// shadows a built-in or a Claude Code command Projects refuses. It recomputes
// Arguments from the prompt.
func ValidateCustomCommands(cmds []CustomCommand) []CustomCommand {
	valid := make([]CustomCommand, 0, len(cmds))
	seen := make(map[string]bool, len(cmds))
	for _, c := range cmds {
		name := strings.ToLower(strings.TrimSpace(c.Name))
		description := strings.TrimSpace(c.Description)
		where := fmt.Sprintf("custom command %q", c.Name)
		switch {
		case !customCommandNameRe.MatchString(name):
			logrus.Warnf("Ignoring %s: name must match %s", where, customCommandNameRe)
			continue
		case builtInCommandNames[name] || unsupportedCommands[name]:
			logrus.Warnf("Ignoring %s: the name is reserved by Projects or Claude Code", where)
			continue
		case seen[name]:
			logrus.Warnf("Ignoring %s: duplicate name", where)
			continue
		case description == "" || utf8.RuneCountInString(description) > maxCustomCommandDescription:
			logrus.Warnf("Ignoring %s: description is required and at most %d characters", where, maxCustomCommandDescription)
			continue
		case strings.TrimSpace(c.Prompt) == "" || utf8.RuneCountInString(c.Prompt) > maxCustomCommandPrompt:
			logrus.Warnf("Ignoring %s: prompt is required and at most %d characters", where, maxCustomCommandPrompt)
			continue
		}
		seen[name] = true
		valid = append(valid, CustomCommand{
			Name: name, Description: description, Prompt: c.Prompt,
			Arguments: strings.Contains(c.Prompt, CustomCommandArgumentsToken),
		})
	}
	return valid
}

// expandCustomCommand builds the message a custom command sends: the prompt
// with every $ARGUMENTS replaced by args, or (no placeholder) the prompt with
// args appended after a blank line.
func expandCustomCommand(c CustomCommand, args string) string {
	args = strings.TrimSpace(args)
	if strings.Contains(c.Prompt, CustomCommandArgumentsToken) {
		return strings.TrimRight(strings.ReplaceAll(c.Prompt, CustomCommandArgumentsToken, args), " \t\n")
	}
	prompt := strings.TrimRight(c.Prompt, " \t\n")
	if args == "" {
		return prompt
	}
	return prompt + "\n\n" + args
}

// CustomCommands returns the config-defined composer commands as the composer
// sees them: names, descriptions, whether each takes arguments, and the prompt
// (for the picker's hover preview). The prompt still expands on the server.
func (s *Service) CustomCommands() []CustomCommandInfo {
	out := make([]CustomCommandInfo, 0, len(s.customCommands))
	for _, c := range s.customCommands {
		out = append(out, CustomCommandInfo{Name: c.Name, Description: c.Description, Arguments: c.Arguments, Prompt: c.Prompt})
	}
	return out
}

// customCommand finds a validated config-defined command by name.
func (s *Service) customCommand(name string) (CustomCommand, bool) {
	for _, c := range s.customCommands {
		if c.Name == name {
			return c, true
		}
	}
	return CustomCommand{}, false
}

// parseCommand reads text as a slash command the built-in set knows.
func parseCommand(text string) command { return parseCommandWith(text, nil) }

// parseCommandWith reads text as a slash command, also recognising the
// names in customs. Only the whole message counts:
// "/compact keep the API notes" is one, "please /compact" is not. The name is
// lower-cased, so /BTW, /Btw and /btw are the same command.
func parseCommandWith(text string, customs map[string]bool) command {
	m := commandRe.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return command{}
	}
	name, args := strings.ToLower(m[1]), strings.TrimSpace(m[2])
	switch {
	case name == "compact":
		return command{kind: cmdCompact, name: name, args: args}
	case name == "clear":
		return command{kind: cmdClear, name: name, args: args}
	case name == "btw":
		return command{kind: cmdBtw, name: name, args: args}
	// A Claude Code name Projects refuses stays refused even if config
	// somehow holds it; ValidateCustomCommands should have dropped it.
	case unsupportedCommands[name]:
		return command{kind: cmdUnsupported, name: name}
	case customs[name]:
		return command{kind: cmdCustom, name: name, args: args}
	}
	return command{}
}

// personCommand reads a message as a slash command. Only a person's text
// counts (see byPerson), and a message with files is never one.
func personCommand(text string, src Source, attachments int) (command, bool) {
	return personCommandWith(text, src, attachments, nil)
}

// personCommandWith is personCommand, also recognising custom command names.
func personCommandWith(text string, src Source, attachments int, customs map[string]bool) (command, bool) {
	if !byPerson(src) || attachments > 0 {
		return command{}, false
	}
	cmd := parseCommandWith(text, customs)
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
