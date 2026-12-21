package claude

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/tingly-dev/tingly-box/agentboot"
)

// Claude Code's own tools the host's session config names.
const (
	toolSendMessage = "SendMessage"
	toolListAgents  = "ListAgents"
)

// RenderSessionConfig implements [agentboot.ConfigRenderer]: a Claude Code
// settings file (--settings) carrying c, on top of c.Base's own entries.
func (a *Agent) RenderSessionConfig(c agentboot.SessionConfig) ([]byte, error) {
	doc := map[string]any{}
	if c.Base != "" {
		b, err := os.ReadFile(c.Base)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &doc); err != nil {
			return nil, fmt.Errorf("%s: %w", c.Base, err)
		}
	}
	if c.MemoryDir != "" {
		// Claude Code's own memory goes where the host keeps the session's.
		doc["autoMemoryDirectory"] = c.MemoryDir
	}
	perms := settingsPermissions(doc)
	if len(c.Directories) > 0 {
		list, _ := perms["additionalDirectories"].([]any)
		perms["additionalDirectories"] = appendUnique(list, c.Directories...)
	}
	for _, d := range c.Shared {
		// additionalDirectories only widens what the file tools reach in
		// acceptEdits mode; explicit rules make Read/Edit work in every mode,
		// and the autoMode entries tell the auto-mode classifier the
		// directory is a sanctioned destination.
		pattern := rulePath(d.Path) + "/**"
		addSettingsRules(perms, "allow", "Read("+pattern+")", "Edit("+pattern+")")
		auto, _ := doc["autoMode"].(map[string]any)
		if auto == nil {
			auto = map[string]any{}
		}
		env, _ := auto["environment"].([]any)
		auto["environment"] = appendClassifierRule(env, d.About)
		allow, _ := auto["allow"].([]any)
		auto["allow"] = appendClassifierRule(allow, d.Writes)
		doc["autoMode"] = auto
	}
	if len(c.Readable) > 0 {
		rules := make([]string, 0, len(c.Readable))
		for _, root := range c.Readable {
			rules = append(rules, "Read("+rulePath(filepath.Clean(root))+"/**)")
		}
		addSettingsRules(perms, "allow", rules...)
	}
	if len(c.Allow) > 0 {
		addSettingsRules(perms, "allow", c.Allow...)
	}
	if len(c.Ask) > 0 {
		addSettingsRules(perms, "ask", c.Ask...)
	}
	if len(c.Deny) > 0 {
		addSettingsRules(perms, "deny", c.Deny...)
	}
	if c.Isolated {
		// Nothing can start a hidden turn here, no other session is listed,
		// and SendMessage reaches the approval prompt, which lets the model
		// continue only its own subagents.
		doc["crossSessionInbound"] = "refuse"
		addSettingsRules(perms, "deny", toolListAgents)
		addSettingsRules(perms, "ask", toolSendMessage)
	}
	for _, server := range c.HostTools {
		// The rule that names every tool of the server, later ones included.
		addSettingsRules(perms, "allow", "mcp__"+server)
	}
	var granted []string
	for _, g := range c.Granted {
		switch {
		case g.Command != "":
			granted = append(granted, commandRules(g.Command)...)
		case g.Rule != "":
			granted = append(granted, g.Rule)
		}
	}
	if len(granted) > 0 {
		addSettingsRules(perms, "allow", granted...)
	}
	return json.Marshal(doc)
}

func settingsPermissions(doc map[string]any) map[string]any {
	perms, _ := doc["permissions"].(map[string]any)
	if perms == nil {
		perms = map[string]any{}
		doc["permissions"] = perms
	}
	return perms
}

func addSettingsRules(perms map[string]any, key string, rules ...string) {
	list, _ := perms[key].([]any)
	perms[key] = appendUnique(list, rules...)
}

func appendUnique(list []any, vals ...string) []any {
	for _, v := range vals {
		found := false
		for _, e := range list {
			if s, ok := e.(string); ok && s == v {
				found = true
				break
			}
		}
		if !found {
			list = append(list, v)
		}
	}
	return list
}

// appendClassifierRule adds a rule to an autoMode list. An empty list would
// replace the classifier's built-in rules, so it starts with "$defaults".
func appendClassifierRule(list []any, rule string) []any {
	if len(list) == 0 {
		list = []any{"$defaults"}
	}
	return appendUnique(list, rule)
}

// rulePath is an absolute path in permission-rule syntax: "//" + path from the
// filesystem root.
func rulePath(p string) string {
	p = filepath.ToSlash(p)
	if strings.HasPrefix(p, "/") {
		return "/" + p
	}
	return p
}

// commandSeparators split a command line into the simple commands Claude Code
// checks one by one.
var commandSeparators = regexp.MustCompile(`&&|\|\||[;|\n]`)

// commandRules are the Bash rules that allow exactly cmd: the line itself and
// each simple command in it, since Claude Code checks a pipeline part by part
// (an exact rule for "a | b" alone is not enough).
func commandRules(cmd string) []string {
	rules := []string{"Bash(" + cmd + ")"}
	for _, part := range commandSeparators.Split(cmd, -1) {
		part = strings.TrimSpace(part)
		if r := "Bash(" + part + ")"; part != "" && !slices.Contains(rules, r) {
			rules = append(rules, r)
		}
	}
	return rules
}
