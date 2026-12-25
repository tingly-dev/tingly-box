# Agent configuration

**Accepted decision.** [internal/agent](../internal/agent) owns the configuration
that tingly-box writes for external tools. The Web UI, CLI and TUI share those
writers. Claude Code launches resolve the same preferences and rules without
reapplying the user's main settings.

- [Who owns each step](#who-owns-each-step)
- [Generated values and existing files](#generated-values-and-existing-files)
- [Files and routes](#files-and-routes)
- [Status and restore](#status-and-restore)
- [Claude Code launch settings](#claude-code-launch-settings)
- [When changes take effect](#when-changes-take-effect)
- [Verification](#verification)

## Who owns each step

| Responsibility | Entry point |
|---|---|
| Persist box settings, providers, routing rules, profiles and the listen address | [internal/config](../internal/config) |
| Submit Quick Config, manual preview and reapply requests | [configApplyApi.ts](../frontend/src/services/configApplyApi.ts) |
| Validate HTTP input, resolve OAuth credentials, map responses and notify running sessions | [server module](../internal/server/module/configapply) |
| Coordinate CLI and TUI rule updates, apply, show and restore | [AgentUseCase](../internal/usecase/agent.go) |
| Describe CLI tools and their default routes, resolve preferences, render, compare, write and restore files | [internal/agent](../internal/agent) |
| Run Claude Code and refresh resident processes | [agentboot](../agentboot/README.md) |

Keeping the existing `internal/agent` path lets Projects, tbclient and the
profile launcher reuse their existing imports. The dependency runs from
`internal/agent` to `internal/config`. Each tool keeps its own merge and
recovery rules. For example, OpenCode preserves unrelated providers while
WorkBuddy must discover installed editions before restoring files.

The CLI uses [tool metadata](../internal/agent/info.go),
[argument parsing](../internal/agent/parse.go) and
[request and result types](../internal/agent/types.go) directly from
`internal/agent`. [PR #3387](https://github.com/tingly-dev/tingly-box/pull/3387)
retires the former public Go package and its re-exports. External Go callers
cannot import the internal replacement. HTTP routes, CLI commands and file
formats remain unchanged.

The [Codex schema](../internal/config/codex-model-catalog.schema.json)
stays at its published path because generated catalogs reference its URL.
[AFK](afk.md) runs Smart Guide in process and has no role in file writes.

### Apply and preview

- **Web UI.** Apply uses the server's `Config.LocalBaseURL()`. A browser
  reaching port 8080 through a tunnel to a server listening on 12580 must
  leave the server's local client pointing at 12580. A manual snippet may
  use 8080. [manualBaseURL](../internal/server/module/configapply/manual_base_url.go)
  validates the optional browser address and falls back to the listen address.
- **CLI and TUI.** `agent apply`, Agent mode and Quickstart use
  `AppManager.RuntimeBaseURL()`. When a provider and model are supplied,
  `AgentUseCase.Apply` updates routing first so the new model appears in
  the generated file. A missing provider or failed rule update produces a
  warning. [ApplyFiles](../internal/agent/cli_apply.go) still applies the
  available rules using preferences read from disk.
- **Rules.** [AgentInfo](../internal/agent/info.go) supplies the default model
  and scenario for each CLI tool. Claude Code follows its built-in rule UUID
  across renames and preserves split slots. For the other tools,
  `ScenarioRuleModels` takes active nonempty request models in declaration
  order and removes duplicates. Codex also derives context windows,
  compaction percentages and thinking levels from the rules.

### Generated values and existing files

[internal/agent/model](../internal/agent/model) contains the Go structs for
generated JSON, TOML and YAML, grouped by tool. It has no dependencies.
Preferences, apply requests and results, launch settings and file operations
stay in `internal/agent`.

[OpenCodeConfigPayload](../internal/agent/model/opencode.go) describes the
gateway provider, options and models. Preview serializes that payload directly.
[Apply](../internal/agent/apply_config_opencode.go) decodes the existing
document into maps and replaces only the managed provider. Decoding the
whole document into the generated type would discard other settings.

The same boundary applies to Claude settings, Codex TOML, dsh YAML and
WorkBuddy model entries. Dynamic keys such as environment variables and
model IDs still use maps. Codex generates its entire catalog and replaces
auth.json on credential changes according to [auth mode](codex-auth.md).
The [Claude hook installers](../internal/agent/apply_config_claude.go)
remain opt-in. Normal Apply does not install notification or IM hooks.
[Repeated installation](../internal/agent/apply_config_claude_test.go)
preserves user hooks and skips matching event, matcher and command triples.

## Files and routes

The HTTP routes below are relative to `/api/v1/config/`. Every listed tool supports
`POST apply/<tool>` and `POST restore/<tool>`. WorkBuddy is available through
HTTP and the Web UI only. The other four also support CLI apply and restore.

| Tool and writer | Files managed on the host | Preview |
|---|---|---|
| [Claude Code](claude-code-config.md) · `ApplyMainClaudeCodeSettings` | Merge `~/.claude/settings.json`, update onboarding in `~/.claude.json`, optionally install `~/.claude/tingly-statusline.sh` | `POST claude/preview` |
| [Codex](codex-config.md) · `ApplyCodex` | Under `~/.codex/`, update `config.toml` including the optional proxy setting, handle `auth.json` by [auth mode](codex-auth.md), optionally generate `tingly-model-catalog.json` | `POST preview/codex` |
| OpenCode · `ApplyOpenCode` | Merge gateway providers into `~/.config/opencode/opencode.json` and preserve other providers | `GET preview/opencode` includes Windows and Unix setup scripts |
| DeepSeek Harness · `ApplyDsh` | Write `settings.yaml` and `.credentials.yaml` under `$DSH_HOME`, defaulting to `~/.dsh` | `POST preview/dsh` |
| [WorkBuddy](workbuddy-agent.md) · `ApplyWorkBuddy` | Merge managed entries in each installed edition's `models.json` under `~/.workbuddy/` and `~/.workbuddy-ai/` | `GET preview/workbuddy` masks the API key |

`GET claude`, `GET codex` and `GET dsh` return current preferences.
`GET claude/env` returns launch environment values. The [route table](../internal/server/module/configapply/routes.go)
also exposes the box's own settings through `GET` and `PUT /api/v1/config`.

## Status and restore

`GET <tool>/status` supports Claude Code, Codex, dsh and WorkBuddy. OpenCode
has no status route. [Status checks](../internal/agent/client_config_status.go)
compare gateway-owned values with current rules. They report `not_applied`,
`applied` or `outdated`. A different host spelling alone does not invalidate
a matching gateway endpoint. Claude token differences are masked. Codex
accepts a user-selected default model if the gateway still serves it.

[Backup and restore](../internal/agent/apply_config.go) operates per file.
Backups live in a sibling `backup/` directory with a timestamp and a sequence
suffix for collisions. Default retention is three per file. Restore uses the
newest backup and saves the current file first. [RestoreAgent](../internal/agent/restore.go)
uses `AgentInfo.ConfigFiles`. Generated scripts and catalogs fall outside this
list. [WorkBuddy](../internal/agent/workbuddy.go) discovers installed editions
at restore time. Check the returned failures even on HTTP 200. One file can
succeed while another fails. Restoring files leaves routing rules unchanged.

## Claude Code launch settings

`tingly-box profile default` and `tingly-box profile <name>` are the CLI
launch paths. [ResolveAgentConfig](../internal/agent/agent_config.go) builds
the environment in the following order.

1. **Main settings.** [mainClaudeCodeBaseEnv](../internal/agent/cc_main_apply.go)
   preserves unknown user keys. For a missing or unmanaged file, start with
   defaults and overlay existing values. In a managed file a cleared
   preference stays cleared. Preserve explicit off values such as
   `CLAUDE_CODE_AUTO_MODE_SERVER=0`.
2. **Routing.** Recompute [model slots](claude-code-slots.md) and the 1M
   window from the selected scenario. A named profile uses its own rules.
   Remove a stale `ANTHROPIC_MODEL` when the default follows Sonnet.
   `DefaultModel` comes from the slots even if that env key is absent.
   `followContext1MWindow` preserves custom window sizes. The UI waits for
   the rule save before sending `{reapply: true}`.
3. **Named profile.** Apply `ProfileMeta.ClaudeCode.Env`, then delete
   `UnsetEnv` keys. Ignore legacy overrides of rule-owned model keys.
   An invalid permission mode falls back to the inherited mode or `auto`.
   The editor compares `PreferencesEnv` with `BaseEnv` to store the delta.
4. **Connection.** Use the current gateway URL, token and scenario. Preserve
   user proxy exclusions and add loopback hosts to `NO_PROXY`.

The [profile launcher](../internal/command/profile_launch.go) honors an
explicit port override. `MaterializeAgentConfig` uses
[BuildCCProfileSettings](../internal/agent/cc_settings.go) to write
`settings.json` and a status-line wrapper under the box's `claude/` directory,
in `default/` or the profile's own directory. Profile create, edit and rename
also regenerate artifacts. Deleting a profile cleans them up.
[Profile MCP settings](claude-profile-mcp.md) can add a sibling `mcp.json`.

[Projects](../internal/server/module/projects/launch.go) and
[tbclient](../internal/tbclient/tb_client.go) use resolved env for the default
case and a generated file for named profiles. This lets a sandboxed process
receive settings without reading the host home directory. Projects owns its
thread and coordinator files. Project defaults are copied at thread creation.
Explicit launch options for model, effort and permission mode take precedence
over file defaults.

## When changes take effect

A successful Claude apply or restore notifies Projects. Saved box config and
thread changes also trigger refresh. The host recomputes launch options and
calls [Engine.RefreshConfig](../agentboot/engine/refresh.go) asynchronously.

| Change | Effect on a resident process |
|---|---|
| Permission mode, permission rules, model | Live controls apply mode immediately, rules at the next tool call and model at the next turn. |
| Env, settings path or non-permission content, effort, MCP, sandbox, custom system prompt or output style | [launchSignature](../agentboot/engine/turn.go) detects changes. An idle process with no background work can close immediately. Otherwise the next turn relaunches it with `--resume`. |
| Options outside the signature and live controls, such as `MaxTurns` | Picked up on a subsequent process start. |

A CLI apply in another process can change the main file without notifying
the running server. The server does not watch that file directly. The next
turn resolves it again.

## Verification

- `go test ./internal/agent ./internal/usecase ./internal/server/module/configapply`
  covers rendering, rule updates, backups, restore targets and HTTP responses.
- `script/ci/checks/harness-config-apply.sh` exercises real routes and launch
  settings in an isolated home with the race detector.
- `script/ci/checks/e2e-config-apply.sh` checks the embedded Web UI through
  a forwarded port and compares the results with CLI apply.
- `script/ci/run changed` selects broader checks, including OpenAPI comparison
  for changes to the backend.
