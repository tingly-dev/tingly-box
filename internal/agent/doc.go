// Package agent writes Tingly Box's configuration into external tools' own
// files (Claude Code, Codex, OpenCode, ...): apply selects models from the
// routing rules, resolves gateway addresses and writes the files with
// backups; restore puts the backed-up files back; status compares a tool's
// files with what apply would write now (applied, outdated, not applied).
//
// Agent metadata, agent name resolution and in-memory configuration
// preparation live in the public, standard-library-only package
// github.com/tingly-dev/tingly-box/ai/agent, which this package builds on.
package agent
