package project

import (
	"os"
	"path/filepath"

	"github.com/tingly-dev/tingly-box/agentskills"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// A project's composer skills are written to its own data directory as Agent
// Skills: <project>/.agents/skills/<name>/SKILL.md
// (repo root .design/custom-composer-commands.md). That is the neutral standard layout,
// so another agent tool can read them as-is. Claude Code's
// .claude/commands/*.md and .claude/skills are still read for compatibility
// (agentskills.Loader), but the editor never writes there.

// SaveProjectSkills replaces the project's own skills: one
// <name>/SKILL.md directory per skill, and skill directories no longer in the
// set are removed. Names must be validated first (CheckCustomCommands). Only
// directories that actually contain a SKILL.md are removed, so an unrelated
// file or directory in the skills folder is left alone.
func (l Layout) SaveProjectSkills(projectID string, list []agentskills.Skill) error {
	dir := l.SkillsDir(projectID)
	if len(list) > 0 {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	keep := make(map[string]bool, len(list))
	for _, s := range list {
		keep[s.Name] = true
		sub := filepath.Join(dir, s.Name)
		if err := os.MkdirAll(sub, 0o755); err != nil {
			return err
		}
		if err := utils.WriteFileIfChanged(filepath.Join(sub, agentskills.SkillFile), []byte(s.Markdown()), 0o644); err != nil {
			return err
		}
	}
	return removeSkillDirs(dir, keep)
}

// removeSkillDirs removes <dir>/<name>/SKILL.md directories whose name is not
// in keep. A directory with no SKILL.md is not ours and is left alone.
func removeSkillDirs(dir string, keep map[string]bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		if !e.IsDir() || keep[e.Name()] {
			continue
		}
		sub := filepath.Join(dir, e.Name())
		if _, statErr := os.Stat(filepath.Join(sub, agentskills.SkillFile)); statErr != nil {
			continue
		}
		if err := os.RemoveAll(sub); err != nil {
			return err
		}
	}
	return nil
}
