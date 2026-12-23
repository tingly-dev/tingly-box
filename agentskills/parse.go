package agentskills

import (
	"fmt"
	"strconv"
	"strings"
)

// ParseSkill parses a SKILL.md file. fallbackName (the parent directory name)
// is used when the frontmatter omits name. Missing frontmatter is tolerated:
// the whole file is the body and its first line the description, which is how
// hand-written and older skill files are read. A present but unreadable
// frontmatter, or a missing description, is an error so the file is skipped
// rather than shown half-parsed.
func ParseSkill(content, fallbackName string) (Skill, error) {
	return parseSkill(content, fallbackName, false)
}

// parseSkill is ParseSkill; lenient is for a file written for Claude Code,
// where the description is optional: without one, the body's first line stands
// in (what Claude Code itself does).
func parseSkill(content, fallbackName string, lenient bool) (Skill, error) {
	text := Normalize(content)
	fm, body, hasFrontmatter, err := SplitFrontmatter(text)
	if err != nil {
		return Skill{}, fmt.Errorf("skill %q: %w", fallbackName, err)
	}

	s := Skill{Prompt: strings.TrimSpace(body)}
	s.Name = strings.TrimSpace(fm.Name)
	if s.Name == "" {
		s.Name = fallbackName
	}
	s.Description = strings.TrimSpace(fm.Description)
	if s.Description == "" && (!hasFrontmatter || lenient) {
		s.Description = firstLine(s.Prompt)
	}
	if err := CheckName(s.Name); err != nil {
		return Skill{}, fmt.Errorf("skill %q: %w", fallbackName, err)
	}
	if err := CheckDescription(s.Description); err != nil {
		return Skill{}, fmt.Errorf("skill %q: %w", s.Name, err)
	}
	s.License = strings.TrimSpace(fm.License)
	s.Compatibility = strings.TrimSpace(fm.Compatibility)
	s.AllowedTools = strings.TrimSpace(fm.AllowedTools)
	s.Metadata = fm.Metadata
	s.Extra = fm.Extra
	s.Arguments = TakesArguments(s.Prompt)
	return s, nil
}

// ParseCommandFile parses a flat command file (the legacy .claude/commands
// layout): a YAML frontmatter with a description, then the body. The file stem
// (fallbackName) is the name. A file without readable frontmatter is read
// leniently: the first non-empty line is its description and the whole file
// its body, so hand-written commands keep working.
func ParseCommandFile(content, fallbackName string) (Skill, error) {
	if err := CheckName(fallbackName); err != nil {
		return Skill{}, err
	}
	text := Normalize(content)
	fm, body, hasFrontmatter, err := SplitFrontmatter(text)
	if err != nil {
		hasFrontmatter = false // tolerate an unreadable header
	}
	s := Skill{Name: fallbackName}
	if hasFrontmatter {
		s.Prompt = strings.TrimSpace(body)
		s.Description = strings.TrimSpace(fm.Description)
		s.License = strings.TrimSpace(fm.License)
		s.Compatibility = strings.TrimSpace(fm.Compatibility)
		s.AllowedTools = strings.TrimSpace(fm.AllowedTools)
		s.Metadata = fm.Metadata
	} else {
		s.Prompt = strings.TrimSpace(text)
	}
	if s.Description == "" {
		s.Description = firstLine(s.Prompt)
	}
	if err := CheckDescription(s.Description); err != nil {
		return Skill{}, fmt.Errorf("command %q: %w", fallbackName, err)
	}
	s.Arguments = TakesArguments(s.Prompt)
	return s, nil
}

// Normalize strips a UTF-8 BOM and turns CRLF line endings into LF.
func Normalize(content string) string {
	content = strings.TrimPrefix(content, "\ufeff")
	return strings.ReplaceAll(content, "\r\n", "\n")
}

// SplitFrontmatter separates a leading "---" YAML block from the body. A file
// with no leading delimiter, or with no closing one, has no frontmatter (the
// whole text is the body). It reads the subset of YAML a SKILL.md uses: the
// scalar fields name, description, license, compatibility and allowed-tools
// (plain, quoted or block scalars) and a flat metadata map. Unknown keys are
// skipped, so a file written by another tool still loads.
func SplitFrontmatter(text string) (fm Frontmatter, body string, has bool, err error) {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return Frontmatter{}, text, false, nil
	}
	close := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			close = i
			break
		}
	}
	if close < 0 {
		return Frontmatter{}, text, false, nil
	}
	header := strings.Join(lines[1:close], "\n")
	body = strings.Join(lines[close+1:], "\n")
	fm, err = parseFrontmatter(header)
	return fm, body, true, err
}

// parseFrontmatter reads the small YAML subset documented on SplitFrontmatter.
func parseFrontmatter(header string) (Frontmatter, error) {
	var fm Frontmatter
	lines := strings.Split(header, "\n")
	for i := 0; i < len(lines); {
		line := strings.TrimRight(lines[i], " \t")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			i++
			continue
		}
		if line != trimmed {
			return fm, fmt.Errorf("line %d: unexpected indentation", i+1)
		}
		key, rest, ok := strings.Cut(trimmed, ":")
		if !ok {
			return fm, fmt.Errorf("line %d: expected \"key: value\"", i+1)
		}
		key, rest = strings.TrimSpace(key), strings.TrimSpace(rest)
		switch key {
		case "allowed-tools":
			value, next := toolList(rest, lines, i)
			fm.AllowedTools = value
			i = next
		case "name", "description", "license", "compatibility":
			value, next, err := blockScalar(rest, lines, i)
			if err != nil {
				return fm, err
			}
			switch key {
			case "name":
				fm.Name = value
			case "description":
				fm.Description = value
			case "license":
				fm.License = value
			case "compatibility":
				fm.Compatibility = value
			}
			i = next
		case "metadata":
			m, next, err := metadataMap(lines, i+1)
			if err != nil {
				return fm, err
			}
			fm.Metadata = m
			i = next
		default:
			// Unknown key: keep a one-line scalar in Extra, skip any
			// indented block it opens.
			if rest != "" && rest[0] != '|' && rest[0] != '>' {
				if fm.Extra == nil {
					fm.Extra = make(map[string]string)
				}
				fm.Extra[key] = flowScalar(rest)
			}
			i++
			for i < len(lines) && (strings.TrimSpace(lines[i]) == "" || strings.HasPrefix(lines[i], " ") || strings.HasPrefix(lines[i], "\t")) {
				i++
			}
		}
	}
	return fm, nil
}

// blockScalar reads the value of a "key: ..." line: a plain or quoted scalar
// on the same line, or a "|" / ">" block on the following indented lines.
func blockScalar(rest string, lines []string, i int) (string, int, error) {
	if rest != "" && (rest[0] == '|' || rest[0] == '>') {
		style := rest[0]
		var content []string
		j := i + 1
		for j < len(lines) {
			l := lines[j]
			if strings.TrimSpace(l) == "" {
				content = append(content, "")
				j++
				continue
			}
			if !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "\t") {
				break
			}
			content = append(content, l)
			j++
		}
		indent := -1
		for _, l := range content {
			if strings.TrimSpace(l) == "" {
				continue
			}
			n := 0
			for n < len(l) && (l[n] == ' ' || l[n] == '\t') {
				n++
			}
			if indent < 0 || n < indent {
				indent = n
			}
		}
		if indent < 0 {
			indent = 0
		}
		for k, l := range content {
			if len(l) >= indent {
				content[k] = l[indent:]
			}
		}
		for len(content) > 0 && content[len(content)-1] == "" {
			content = content[:len(content)-1]
		}
		if style == '|' {
			return strings.Join(content, "\n"), j, nil
		}
		return foldLines(content), j, nil
	}
	return flowScalar(rest), i + 1, nil
}

// foldLines folds a ">" block: adjacent non-empty lines become one line.
func foldLines(content []string) string {
	var b strings.Builder
	for _, l := range content {
		if l == "" {
			b.WriteByte('\n')
			continue
		}
		if b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") {
			b.WriteByte(' ')
		}
		b.WriteString(l)
	}
	return b.String()
}

// metadataMap reads a flat map under "metadata:" (indented key: value lines).
func metadataMap(lines []string, start int) (map[string]string, int, error) {
	m := make(map[string]string)
	j := start
	for j < len(lines) {
		line := lines[j]
		if strings.TrimSpace(line) == "" {
			j++
			continue
		}
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			break
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			j++
			continue
		}
		key, value, ok := strings.Cut(trimmed, ":")
		if !ok {
			return m, j, fmt.Errorf("metadata: line %d: expected \"key: value\"", j+1)
		}
		m[strings.TrimSpace(key)] = flowScalar(strings.TrimSpace(value))
		j++
	}
	if len(m) == 0 {
		return nil, j, nil
	}
	return m, j, nil
}

// flowScalar reads a value written on one line, quoted or plain. It is
// deliberately not a YAML parser: a value keeps its text, including a colon
// (so "description: Use when: ..." reads), and surrounding quotes are removed.
func flowScalar(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}
	if len(s) >= 2 && s[0] == '"' {
		if v, err := strconv.Unquote(s); err == nil {
			return v
		}
		return s[1 : len(s)-1]
	}
	return s
}

// firstLine is a body's first non-empty line, used as a description when the
// file has none.
func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(strings.TrimLeft(line, "#"))
		if line != "" {
			return line
		}
	}
	return ""
}

// toolList reads allowed-tools in the forms Claude Code accepts: a scalar
// ("Read Grep" or "Read, Grep"), a flow list ("[Read, Grep]") or a block list
// ("- Read" lines). A scalar and a flow list are kept as written, because a tool
// pattern may hold spaces ("Bash(git add:*)"); a block list is joined with ", ".
func toolList(rest string, lines []string, i int) (string, int) {
	if rest != "" {
		v := flowScalar(rest)
		if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
			v = strings.TrimSpace(v[1 : len(v)-1])
		}
		return v, i + 1
	}
	var tools []string
	j := i + 1
	for ; j < len(lines); j++ {
		t := strings.TrimSpace(lines[j])
		if t == "" {
			continue
		}
		if !strings.HasPrefix(t, "- ") && t != "-" {
			break
		}
		tools = append(tools, flowScalar(strings.TrimSpace(strings.TrimPrefix(t, "-"))))
	}
	return strings.Join(tools, ", "), j
}
