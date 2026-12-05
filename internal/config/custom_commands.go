package config

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Custom composer commands (.design/custom-composer-commands.md): a user
// defines a name, a one-line description and a prompt in config; typing
// /name in a Projects composer sends the prompt with any arguments folded
// in. Structural validation lives here; name collisions with built-ins and
// Claude Code commands are refused by Projects, which knows those names.

const (
	// MaxCustomCommandDescription bounds a command's menu description.
	MaxCustomCommandDescription = 120
	// MaxCustomCommandPrompt bounds a command's prompt, in characters.
	MaxCustomCommandPrompt = 50000
	// CustomCommandArgumentsToken is the placeholder a prompt may use for
	// the text typed after the command. It is the one placeholder.
	CustomCommandArgumentsToken = "$ARGUMENTS"
)

// customCommandNameRe is the shape of a command name: lowercase, starts with
// a letter, letters digits and dashes, at most 32 characters.
var customCommandNameRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// CustomCommand is one user-defined composer command from config
// ("custom_commands" in config.json).
type CustomCommand struct {
	Name        string `json:"name" yaml:"name"`
	Description string `json:"description" yaml:"description"`
	Prompt      string `json:"prompt" yaml:"prompt"`
}

// Arguments reports whether the prompt takes the text typed after the
// command.
func (c CustomCommand) Arguments() bool {
	return strings.Contains(c.Prompt, CustomCommandArgumentsToken)
}

// ValidateCustomCommands returns the entries that are well-formed, in config
// order, and one problem line per dropped entry. It does not know built-in
// command names; Projects filters those.
func ValidateCustomCommands(cmds []CustomCommand) (valid []CustomCommand, problems []string) {
	seen := make(map[string]bool, len(cmds))
	for i, c := range cmds {
		name := strings.ToLower(strings.TrimSpace(c.Name))
		description := strings.TrimSpace(c.Description)
		where := fmt.Sprintf("custom_commands[%d] (%q)", i, c.Name)
		switch {
		case !customCommandNameRe.MatchString(name):
			problems = append(problems, fmt.Sprintf("%s: name must match %s", where, customCommandNameRe))
			continue
		case seen[name]:
			problems = append(problems, fmt.Sprintf("%s: duplicate name %q", where, name))
			continue
		case description == "":
			problems = append(problems, fmt.Sprintf("%s: description is required", where))
			continue
		case utf8.RuneCountInString(description) > MaxCustomCommandDescription:
			problems = append(problems, fmt.Sprintf("%s: description is longer than %d characters", where, MaxCustomCommandDescription))
			continue
		case strings.TrimSpace(c.Prompt) == "":
			problems = append(problems, fmt.Sprintf("%s: prompt is required", where))
			continue
		case utf8.RuneCountInString(c.Prompt) > MaxCustomCommandPrompt:
			problems = append(problems, fmt.Sprintf("%s: prompt is longer than %d characters", where, MaxCustomCommandPrompt))
			continue
		}
		seen[name] = true
		valid = append(valid, CustomCommand{Name: name, Description: description, Prompt: c.Prompt})
	}
	return valid, problems
}

// GetCustomCommands returns the well-formed custom commands. An entry that
// fails validation is left out of this list but kept in the file, so a typo
// is reported and fixed rather than silently rewritten. These are the global
// fallback: a project's own .claude/commands files override them by name.
func (c *Config) GetCustomCommands() []CustomCommand {
	c.mu.RLock()
	cmds := append([]CustomCommand(nil), c.CustomCommands...)
	c.mu.RUnlock()
	valid, _ := ValidateCustomCommands(cmds)
	return valid
}
