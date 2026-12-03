package project

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// A project's composer commands live as files in the project's own data
// directory, .claude/commands/<name>.md, so they have the shape Claude Code
// uses and can later move to native execution without a data migration
// (.design/custom-composer-commands.md). Each file is a command: the file name
// is the command name, the body is the prompt, and the YAML frontmatter holds
// the one-line description the picker shows.

// ListProjectCommands reads a project's .claude/commands/*.md files. A missing
// directory is no commands.
func (l Layout) ListProjectCommands(projectID string) ([]CustomCommand, error) {
	dir := l.CommandsDir(projectID)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	out := make([]CustomCommand, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".md")
		if !customCommandNameRe.MatchString(name) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		description, body := parseCommandFile(string(data))
		out = append(out, CustomCommand{
			Name: name, Description: description, Prompt: body,
			Arguments: strings.Contains(body, CustomCommandArgumentsToken),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// SaveProjectCommands replaces the project's commands: one <name>.md per
// command, and .md files no longer in the set are removed. Names must be
// validated first (CheckCustomCommands).
func (l Layout) SaveProjectCommands(projectID string, cmds []CustomCommand) error {
	dir := l.CommandsDir(projectID)
	keep := make(map[string]bool, len(cmds))
	if len(cmds) > 0 {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	for _, c := range cmds {
		keep[c.Name] = true
		description, _ := json.Marshal(c.Description)
		content := "---\ndescription: " + string(description) + "\n---\n\n" + strings.TrimRight(c.Prompt, "\n") + "\n"
		if err := writeFileIfChanged(filepath.Join(dir, c.Name+".md"), []byte(content), 0o644); err != nil {
			return err
		}
	}
	return removeCommandFiles(dir, keep)
}

// removeCommandFiles removes .md files whose command name is not in keep.
func removeCommandFiles(dir string, keep map[string]bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		if keep[strings.TrimSuffix(e.Name(), ".md")] {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// parseCommandFile reads our frontmatter format: a leading "---" block with a
// description, then the prompt body. Without frontmatter the first line is the
// description and the whole text the prompt.
func parseCommandFile(content string) (description, body string) {
	text := strings.TrimPrefix(content, "\ufeff")
	if strings.HasPrefix(text, "---\n") || strings.HasPrefix(text, "---\r\n") {
		rest := text[strings.Index(text, "\n")+1:]
		if end := strings.Index(rest, "\n---"); end >= 0 {
			header, tail := rest[:end], rest[end+4:]
			body = strings.TrimLeft(strings.TrimPrefix(tail, "\r"), "\r\n")
			for _, line := range strings.Split(header, "\n") {
				line = strings.TrimSpace(line)
				if !strings.HasPrefix(strings.ToLower(line), "description:") {
					continue
				}
				value := strings.TrimSpace(line[len("description:"):])
				var quoted string
				if json.Unmarshal([]byte(value), &quoted) == nil {
					description = quoted
				} else {
					description = strings.Trim(value, `"'`)
				}
				break
			}
			if description == "" {
				description = commandFileFirstLine(body)
			}
			return description, strings.TrimSpace(body)
		}
	}
	body = strings.TrimSpace(text)
	return commandFileFirstLine(body), body
}

// commandFileFirstLine is a command prompt's first non-empty line, used as a description when the
// file has none.
func commandFileFirstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(strings.TrimLeft(line, "#"))
		if line != "" {
			return line
		}
	}
	return ""
}
