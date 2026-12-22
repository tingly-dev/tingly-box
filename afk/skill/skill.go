// Package skill implements Agent Skills support for the AFK framework.
//
// A skill is a directory containing a SKILL.md file with YAML front-matter
// (name, description) and markdown instructions. Skills are discovered at
// session start via filesystem scan and loaded on demand.
package skill

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/agentskills"
)

var logger = logrus.WithField("package", "afk.skill")

// Skill represents a parsed agent skill.
type Skill struct {
	Name         string
	Description  string
	AllowedTools []string
	Agents       []string
	Tags         []string
	Metadata     map[string]string
	// Body is the markdown body after the frontmatter block
	Body string
	// Location is the relative path to the skill directory
	Location string

	// dir is the absolute path to the skill directory
	dir string
	// path is the absolute path to the SKILL.md file
	path string
	// resourceNames is a list of resource names in the skill directory
	resourceNames []string
	// resources is a map of resource names to their content
	resources map[string][]byte
}

type Skills []*Skill

func (s Skills) Names() []string {
	if len(s) == 0 {
		return nil
	}
	names := make([]string, 0, len(s))
	for _, skill := range s {
		names = append(names, skill.Name)
	}
	return names
}

// Filter returns a new Skills list filtered by the given name and tags.
// If name is empty, the skills are matched by tags only.
func (s Skills) Filter(name string, tags ...string) Skills {
	if name == "" && len(tags) == 0 {
		return s
	}
	filtered := make(Skills, 0, len(s))
	for _, skill := range s {
		if name != "" && skill.Name != name {
			continue
		}

		tagsFound := true
		for _, tag := range tags {
			if !slices.Contains(skill.Tags, tag) {
				tagsFound = false
				break
			}
		}
		if tagsFound {
			filtered = append(filtered, skill)
		}
	}
	return filtered
}

// ListResources returns relative paths to all non-SKILL.md files in the
// skill directory, including files in subdirectories (scripts/, references/, assets/).
func (s *Skill) ListResources() []string {
	if len(s.resourceNames) > 0 {
		return s.resourceNames
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil
	}

	var files []string
	for _, entry := range entries {
		if entry.IsDir() {
			subEntries, _ := os.ReadDir(filepath.Join(s.dir, entry.Name()))
			for _, sub := range subEntries {
				if !sub.IsDir() {
					files = append(files, filepath.Join(entry.Name(), sub.Name()))
				}
			}
		} else if entry.Name() != "SKILL.md" {
			files = append(files, entry.Name())
		}
	}
	s.resourceNames = files
	return files
}

// LoadResources loads all resource files into memory.
func (s *Skill) LoadResources() map[string][]byte {
	if s.resources != nil {
		return s.resources
	}
	resources := make(map[string][]byte)

	for _, resName := range s.ListResources() {
		content, err := os.ReadFile(filepath.Join(s.dir, resName))
		if err != nil {
			continue
		}
		resources[resName] = content
	}
	s.resources = resources
	return resources
}

// fromAgentSkill adapts a parsed agentskills.Skill. The afk-only fields
// (agents, tags) come from the frontmatter keys agentskills leaves in Extra.
func fromAgentSkill(a agentskills.Skill) *Skill {
	dir := filepath.Dir(a.Path)
	return &Skill{
		Name:         a.Name,
		Description:  a.Description,
		AllowedTools: splitBySpaceOrComma(a.AllowedTools),
		Agents:       splitBySpaceOrComma(a.Extra["agents"]),
		Tags:         splitBySpaceOrComma(a.Extra["tags"]),
		Metadata:     a.Metadata,
		Body:         a.Prompt,
		Location:     filepath.Base(dir), // the skill's folder, relative to the directory it was found in
		dir:          dir,
		path:         a.Path,
	}
}

func splitBySpaceOrComma(s string) []string {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' })
	if len(parts) == 0 {
		return nil
	}
	return parts
}
