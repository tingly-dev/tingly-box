// Package agent is the public, standard-library-only description of the
// coding agents Tingly Box configures (Claude Code, Codex, OpenCode, ...):
// agent metadata (ListAgentInfo, GetAgentInfo), agent name resolution
// (ParseAgentType) and in-memory preparation of their configuration, such as
// merging an environment into Claude Code settings or providers into an
// OpenCode document. It reads and writes no files.
//
// Writing this app's configuration into the agents' own files (apply,
// restore, status) is done by Tingly Box's internal/agent package, which
// builds on this one.
package agent
