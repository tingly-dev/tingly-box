# ai/agent

Agent types, their metadata, and restoring their config files from backup.

## What is here

```
ai/agent/
├── types.go      # AgentType, apply/restore request and result types
├── info.go       # AgentInfo: name, scenario and config files per agent
├── parse.go      # ParseAgentType with alias support
├── restore.go    # RestoreAgent: restore every config file of an agent
├── backup.go     # backup layout, ListBackups, RestoreLatestBackup
└── utils.go      # ~ and $DSH_HOME path expansion
```

## Applying configs

Config files are not written here. tingly-box builds and writes every agent's
config itself, one apply per agent shared by the Web UI, the CLI
(`agent apply`) and the config status check:

| Agent       | Apply (internal/agent)          |
|-------------|---------------------------------|
| Claude Code | `ApplyMainClaudeCodeSettings`   |
| Codex       | `ApplyCodex`                    |
| OpenCode    | `ApplyOpenCode`                 |
| dsh         | `ApplyDsh`                      |

The files are written by `internal/config`, which keeps the same backup layout
(`<dir>/backup/<name>.bak-<timestamp><ext>`), so `RestoreAgent` restores what
any of them wrote. See `.design/agent-config-ssot.md` §8.

## Restoring

```go
result, err := agent.RestoreAgent(agent.AgentTypeCodex)
```

Each file listed in the agent's `AgentInfo.ConfigFiles` is restored from its
newest backup independently; the live file is backed up first so a restore can
be undone.
