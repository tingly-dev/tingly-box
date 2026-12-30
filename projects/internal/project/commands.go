package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/agentskills"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/remote/agent"
)

// Slash commands in a person's message (projects/.design/session-commands.md). The text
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
	// (repo root .design/custom-composer-commands.md): its prompt is sent as the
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
// case-insensitively, like IM's slash commands: "/BTW why?" is /btw. A skill
// name may start with a digit (the Agent Skills rule), so the name does too.
var commandRe = regexp.MustCompile(`(?i)^/([a-z0-9][a-z0-9-]*)(?:\s+([\s\S]*))?$`)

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

// Custom composer commands (repo root .design/custom-composer-commands.md): a name +
// description + prompt, typed as /name in the composer. A project's entries
// are its .claude/commands files; config.json supplies global fallbacks. The
// prompt is sent as the message; it also goes to the browser so the picker can
// preview it on hover and the editor can edit it.

// CustomCommandArgumentsToken is the one placeholder a skill body may use for
// the text typed after the command. It is the activation convention this
// project adds on top of the Agent Skills standard (which leaves activation to
// the client).
const CustomCommandArgumentsToken = agentskills.ArgumentsToken

// CustomCommand is a composer command as the API carries it. A project's
// skill files (SKILL.md) and config.json's global commands are both read into
// this shape. Prompt is included in the API so the picker can preview it and
// the editor can edit it.
type CustomCommand struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Prompt      string `json:"prompt"`
	Arguments   bool   `json:"arguments"`
}

// CommandInvalidError is a save with a problem the editor must correct.
type CommandInvalidError struct{ Problem string }

func (e *CommandInvalidError) Error() string { return e.Problem }

// CheckCustomCommands returns why a set of commands cannot be saved, or nil.
// It is the strict counterpart of ValidateCustomCommands: the editor shows the
// problem instead of silently dropping the entry. Naming follows the Agent
// Skills spec (agentskills.CheckName); the reserved-name policy is Project's.
func CheckCustomCommands(cmds []CustomCommand) error {
	seen := make(map[string]bool, len(cmds))
	for _, c := range cmds {
		name := strings.ToLower(strings.TrimSpace(c.Name))
		if err := agentskills.CheckName(name); err != nil {
			return &CommandInvalidError{Problem: fmt.Sprintf("name %q: %v", c.Name, err)}
		}
		if builtInCommandNames[name] || unsupportedCommands[name] {
			return &CommandInvalidError{Problem: fmt.Sprintf("the name %q is reserved by Projects or Claude Code", name)}
		}
		if seen[name] {
			return &CommandInvalidError{Problem: fmt.Sprintf("the name %q is used twice", name)}
		}
		if err := agentskills.CheckDescription(strings.TrimSpace(c.Description)); err != nil {
			return &CommandInvalidError{Problem: fmt.Sprintf("command %q: %v", name, err)}
		}
		if strings.TrimSpace(c.Prompt) == "" {
			return &CommandInvalidError{Problem: fmt.Sprintf("command %q needs instructions", name)}
		}
		if utf8.RuneCountInString(c.Prompt) > agentskills.MaxPrompt {
			return &CommandInvalidError{Problem: fmt.Sprintf("command %q's instructions are longer than %d characters", name, agentskills.MaxPrompt)}
		}
		seen[name] = true
	}
	return nil
}

// CommandSource lets an embedding host supply config-defined commands.
type CommandSource interface {
	CustomCommands(ctx context.Context) ([]CustomCommand, error)
}

// CustomCommandInfo is a custom command as the composer sees it. The prompt is
// included so the picker can show what a command will send on hover; the
// server still does the expansion. Source says where it came from:
// "skill" (the project's .agents/skills, editable), "claude-skill" or
// "claude-command" (Claude Code's own files, read for compatibility), or
// "global" (config.json, a read-only fallback).
type CustomCommandInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Arguments   bool   `json:"arguments"`
	Prompt      string `json:"prompt,omitempty"`
	Source      string `json:"source"`
	// Scope is where the skill lives: project (the project's own files, the
	// only scope the editor writes), repo (the thread's working directory),
	// user (the home directory's skills) or global (config.json).
	Scope string `json:"scope,omitempty"`
}

// builtInCommandNames are the commands Projects runs itself; a custom command
// may not take one of their names. They are the web commands of the command
// table IM uses too (remote/agent), so the two never drift apart.
var builtInCommandNames = func() map[string]bool {
	names := map[string]bool{}
	for _, n := range agent.WebCommandNames() {
		names[n] = true
	}
	return names
}()

// ValidateCustomCommands drops entries a custom command may not use: a
// malformed or duplicate name, an empty prompt or description, or a name that
// shadows a built-in or a Claude Code command Projects refuses. It recomputes
// Arguments from the prompt. This is the lenient pass over config.json
// commands; a file-based skill is already validated by agentskills.ParseSkill.
func ValidateCustomCommands(cmds []CustomCommand) []CustomCommand {
	valid := make([]CustomCommand, 0, len(cmds))
	seen := make(map[string]bool, len(cmds))
	for _, c := range cmds {
		name := strings.ToLower(strings.TrimSpace(c.Name))
		description := strings.TrimSpace(c.Description)
		where := fmt.Sprintf("custom command %q", c.Name)
		if err := agentskills.CheckName(name); err != nil {
			logrus.Warnf("Ignoring %s: %v", where, err)
			continue
		}
		if builtInCommandNames[name] || unsupportedCommands[name] {
			logrus.Warnf("Ignoring %s: the name is reserved by Projects or Claude Code", where)
			continue
		}
		if seen[name] {
			logrus.Warnf("Ignoring %s: duplicate name", where)
			continue
		}
		if err := agentskills.CheckDescription(description); err != nil {
			logrus.Warnf("Ignoring %s: %v", where, err)
			continue
		}
		if strings.TrimSpace(c.Prompt) == "" || utf8.RuneCountInString(c.Prompt) > agentskills.MaxPrompt {
			logrus.Warnf("Ignoring %s: instructions are required and at most %d characters", where, agentskills.MaxPrompt)
			continue
		}
		seen[name] = true
		valid = append(valid, CustomCommand{
			Name: name, Description: description, Prompt: c.Prompt,
			Arguments: agentskills.TakesArguments(c.Prompt),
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

// skillLoader returns the project's loader. The order is the precedence: the
// neutral .agents/skills first, then Claude Code's own files for compatibility.
func (s *Service) skillLoader(projectID string) *agentskills.Loader {
	if v, ok := s.skillLoaders.Load(projectID); ok {
		return v.(*agentskills.Loader)
	}
	l := agentskills.NewLoader(
		agentskills.Dir{Path: s.Layout.SkillsDir(projectID), Source: agentskills.SourceSkill},
		agentskills.Dir{Path: s.Layout.ClaudeSkillsDir(projectID), Source: agentskills.SourceClaudeSkill},
		agentskills.Dir{Path: s.Layout.CommandsDir(projectID), Source: agentskills.SourceClaudeCommand, Flat: true},
	)
	actual, _ := s.skillLoaders.LoadOrStore(projectID, l)
	return actual.(*agentskills.Loader)
}

// commandSet returns the commands in effect for thread t. The sources, highest
// precedence first, are: the project's canonical .agents/skills, its Claude
// Code .claude/skills, its legacy .claude/commands files, and finally the
// global config.json commands (the lowest). A higher source overrides a lower
// one by name; the Loader also deduplicates within the file sources.
// info is what the composer shows (sorted by name); byName is for the parser.
func (s *Service) commandSet(t *db.Thread) (info []CustomCommandInfo, byName map[string]CustomCommand) {
	merged := make(map[string]CustomCommand)
	source := make(map[string]string)
	scope := make(map[string]string)
	for _, c := range s.globalCommands {
		merged[c.Name] = c
		source[c.Name] = "global"
		scope[c.Name] = "global"
	}
	// Lowest precedence first, so a later (nearer) source overwrites.
	var tiers []skillTier
	var off struct{ repo, home bool }
	if p, err := s.Store.GetProject(t.ProjectID); err == nil {
		off.repo, off.home = p.SkillsRepoOff, p.SkillsHomeOff
	}
	if home := s.userHome(); home != "" && !off.home {
		tiers = append(tiers, skillTier{"user", s.dirSkills(agentskills.StandardDirs(home, ""))})
	}
	if t.Cwd != "" && t.Cwd != s.Layout.Dir(t.ProjectID) && !off.repo {
		tiers = append(tiers, skillTier{"repo", s.dirSkills(agentskills.StandardDirs("", t.Cwd))})
	}
	own, problems := s.skillLoader(t.ProjectID).List()
	for _, p := range problems {
		logrus.WithError(p).Warn("read project skills")
	}
	tiers = append(tiers, skillTier{"project", own})
	for _, tier := range tiers {
		for _, sk := range tier.skills {
			if builtInCommandNames[sk.Name] || unsupportedCommands[sk.Name] {
				logrus.Warnf("Ignoring skill %q: the name is reserved by Projects or Claude Code", sk.Name)
				continue
			}
			if !sk.UserInvocable() {
				// Not offered, and a lower source's same-named skill stays hidden too.
				delete(merged, sk.Name)
				delete(source, sk.Name)
				delete(scope, sk.Name)
				continue
			}
			merged[sk.Name] = CustomCommand{Name: sk.Name, Description: sk.Description, Prompt: sk.Prompt, Arguments: sk.Arguments}
			source[sk.Name] = string(sk.Source)
			scope[sk.Name] = tier.scope
		}
	}
	names := make([]string, 0, len(merged))
	for name := range merged {
		names = append(names, name)
	}
	sort.Strings(names)
	info = make([]CustomCommandInfo, 0, len(names))
	for _, name := range names {
		c := merged[name]
		info = append(info, CustomCommandInfo{Name: c.Name, Description: c.Description, Arguments: c.Arguments, Prompt: c.Prompt, Source: source[name], Scope: scope[name]})
	}
	return info, merged
}

// skillTier is the skills one scope contributes to commandSet.
type skillTier struct {
	scope  string
	skills []agentskills.Skill
}

// userHome is the home directory whose skills the composer offers.
func (s *Service) userHome() string {
	if s.UserHome != "" {
		return s.UserHome
	}
	home, _ := os.UserHomeDir()
	return home
}

// dirSkills lists the skills of a set of directories (the loader keeps the
// first of a name). A skill shadowed by a nearer one in the same set is not an error
// worth a warning here.
func (s *Service) dirSkills(dirs []agentskills.Dir) []agentskills.Skill {
	list, problems := agentskills.NewLoader(dirs...).List()
	for _, p := range problems {
		logrus.WithError(p).Debug("read skills")
	}
	return list
}

// SkillSource is one place the composer reads skills from, for the project's
// settings: whether it is switched on and how many skills it holds.
type SkillSource struct {
	// Scope is project, repo or user, as on CustomCommandInfo.
	Scope string `json:"scope"`
	// Kind is skills (a SKILL.md per folder) or commands (flat .md files).
	Kind    string `json:"kind"`
	Path    string `json:"path"`
	Enabled bool   `json:"enabled"`
	Count   int    `json:"count"`
}

// SkillSources lists every place skills are read from for project p: its own
// folders, its primary repository (threads read their own working directory,
// which is the repository or a worktree of it) and the user's home. A switched
// off source is still listed, with what it holds.
func (s *Service) SkillSources(p *db.Project) []SkillSource {
	var out []SkillSource
	add := func(scope string, enabled bool, dirs []agentskills.Dir) {
		for _, d := range dirs {
			list, _ := agentskills.NewLoader(d).List()
			kind := "skills"
			if d.Flat {
				kind = "commands"
			}
			out = append(out, SkillSource{Scope: scope, Kind: kind, Path: d.Path, Enabled: enabled, Count: len(list)})
		}
	}
	own := []agentskills.Dir{
		{Path: s.Layout.SkillsDir(p.ID), Source: agentskills.SourceSkill},
		{Path: s.Layout.ClaudeSkillsDir(p.ID), Source: agentskills.SourceClaudeSkill},
		{Path: s.Layout.CommandsDir(p.ID), Source: agentskills.SourceClaudeCommand, Flat: true},
	}
	add("project", true, own)
	if p.PrimaryRepoPath != "" {
		add("repo", !p.SkillsRepoOff, agentskills.StandardDirs("", p.PrimaryRepoPath))
	}
	if home := s.userHome(); home != "" {
		add("user", !p.SkillsHomeOff, agentskills.StandardDirs(home, ""))
	}
	return out
}

// CommandsForThread returns the composer commands for thread t.
func (s *Service) CommandsForThread(t *db.Thread) []CustomCommandInfo {
	info, _ := s.commandSet(t)
	return info
}

// SetProjectCommands replaces the project's own skills (the editable scope),
// writing <project>/.agents/skills/<name>/SKILL.md, and returns the thread's
// effective list. It returns why a set cannot be saved as a
// *CommandInvalidError. Optional frontmatter fields (license, compatibility,
// allowed-tools, metadata) of a skill being edited are kept, since the editor
// only changes name, description and instructions.
func (s *Service) SetProjectCommands(t *db.Thread, cmds []CustomCommand) ([]CustomCommandInfo, error) {
	normalized := make([]CustomCommand, 0, len(cmds))
	for _, c := range cmds {
		c.Name = strings.ToLower(strings.TrimSpace(c.Name))
		c.Description = strings.TrimSpace(c.Description)
		c.Arguments = agentskills.TakesArguments(c.Prompt)
		normalized = append(normalized, c)
	}
	if err := CheckCustomCommands(normalized); err != nil {
		return nil, err
	}
	existing := make(map[string]agentskills.Skill)
	if current, _ := agentskills.NewLoader(agentskills.Dir{Path: s.Layout.SkillsDir(t.ProjectID), Source: agentskills.SourceSkill}).List(); len(current) > 0 {
		for _, sk := range current {
			existing[sk.Name] = sk
		}
	}
	toWrite := make([]agentskills.Skill, 0, len(normalized))
	for _, c := range normalized {
		sk := agentskills.Skill{Name: c.Name, Description: c.Description, Prompt: c.Prompt, Source: agentskills.SourceSkill}
		if prev, ok := existing[c.Name]; ok {
			sk.License, sk.Compatibility, sk.AllowedTools, sk.Metadata = prev.License, prev.Compatibility, prev.AllowedTools, prev.Metadata
		}
		toWrite = append(toWrite, sk)
	}
	if err := s.Layout.SaveProjectSkills(t.ProjectID, toWrite); err != nil {
		return nil, err
	}
	return s.CommandsForThread(t), nil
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
	QuestionID string `json:"question_id"`
	AnswerID   string `json:"answer_id"`
	Answer     string `json:"answer"`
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
