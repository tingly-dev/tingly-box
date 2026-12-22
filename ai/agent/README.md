# ai/agent

Agent types and their metadata.

## What is here

```
ai/agent/
├── types.go      # AgentType, apply/restore request and result types
├── info.go       # AgentInfo: name, scenario and config files per agent
└── parse.go      # ParseAgentType with alias support
```

## Applying and restoring configs

Config files are not written or restored here. tingly-box builds and writes
every agent's config itself, one apply per agent shared by the Web UI, the CLI
(`agent apply`) and the config status check:

| Agent       | Apply (internal/agent)          |
|-------------|---------------------------------|
| Claude Code | `ApplyMainClaudeCodeSettings`   |
| Codex       | `ApplyCodex`                    |
| OpenCode    | `ApplyOpenCode`                 |
| dsh         | `ApplyDsh`                      |

Each write backs the previous file up next to it
(`<dir>/backup/<name>.bak-<timestamp>[-<n>]<ext>`, internal/config), and
`internal/agent.RestoreAgent` restores every file listed in the agent's
`AgentInfo.ConfigFiles` from its newest backup. See
`.design/agent-config-ssot.md` §8.
