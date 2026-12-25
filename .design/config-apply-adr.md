# ADR · One owner for external tool configuration

Accepted against `origin/main` at `aefaed7a8`.

## Decision

Keep **`internal/agent`** as the owner of external tool configuration. Removing `ai/agent` resolves the naming overlap while preserving the existing import path for launchers, Projects and other consumers. This puts the existing shared applies beside their renderers, disk readers, status checks, backups and restores. Keep cohesive files by tool. A new dispatcher or generic file format interface would add little since each tool has different ownership and recovery rules.

- `internal/config` owns box settings, providers, profiles, rules, model token and listen address. The dependency runs from `internal/agent` to config. Keep the published Codex schema at its existing URL under `internal/config` so generated catalogs and older clients keep working.
- `internal/server/module/configapply` keeps routes, HTTP validation, auth, response mapping, change notifications and the existing GET/PUT of box settings. Move tool-specific preview construction, comparison and WorkBuddy orchestration behind `internal/agent` functions. Keep manual URL validation at the HTTP boundary.
- `internal/usecase` coordinates CLI rule updates before file writes, preserving warnings and counts. CLI/TUI own prompts and messages. The frontend keeps its current API. Keep one Claude launcher through `profile`, sharing resolution with Projects and tbclient.
- **Remove `ai/agent`**. Move its four CLI tool types, parser, metadata, request/result contracts and tests into `internal/agent`. Only the old internal bridge and restore code imported it. Drop the bridge aliases. Removing this public Go import path is an approved breaking change for external Go callers. Keep HTTP, CLI and on-disk contracts stable. WorkBuddy remains HTTP-only.
- `agentboot` runs Claude Code processes and handles their protocol. `afk` runs Smart Guide in process. Neither owns gateway configuration. Keep both independent.

## Current paths

Scenario pages and Quick Config dialogs use `frontend/src/services/configApplyApi.ts` via the control client. Under `/api/v1/config`, POST `apply/<tool>` and `restore/<tool>` cover all five tools. CLI `agent apply/restore` and TUI Agent use AgentUseCase → AgentApply. TUI Quickstart also applies. CLI show/list and confirmation previews are read-only. CLI may first upsert routing rules, then re-read current file preferences. HTTP submits explicit options or requests Claude reapply.

| Tool | Current writer and managed outputs | Additional paths |
|---|---|---|
| Claude Code | HTTP and CLI → ApplyMainClaudeCodeSettings → config helpers merge `~/.claude/settings.json`, onboarding in `~/.claude.json`, optional `~/.claude/tingly-statusline.sh` | `claudeCodeApply.ts` handles reapply after rule edits. GET claude, env and status, POST claude/preview. Notify and IM script/hook writers have no production callers found. |
| Codex | HTTP and CLI → ApplyCodex → config helpers update `~/.codex/config.toml`, optional `tingly-model-catalog.json`, proxy preference and `auth.json` according to auth mode | GET codex and status, POST preview/codex. HTTP resolves OAuth tokens. ChatGPT-only clears gateway config. |
| OpenCode | HTTP and CLI → ApplyOpenCode → merge managed providers into `~/.config/opencode/opencode.json` | GET preview/opencode returns config and manual scripts. No status endpoint. |
| DeepSeek Harness | HTTP and CLI → ApplyDsh → `$DSH_HOME/settings.yaml` and `.credentials.yaml` | GET dsh and status, POST preview/dsh. Preserve home fallback and credential separation. |
| WorkBuddy | HTTP only → handler_workbuddy → config.ApplyWorkBuddyConfig merges managed models into installed editions' `~/.workbuddy/models.json` and `~/.workbuddy-ai/models.json` | GET preview/workbuddy and workbuddy/status. Restore per installed edition with individual outcomes. |

Restore uses the newest backup per registered path. The four CLI tools share RestoreAgent with HTTP. Generated catalogs and scripts are outside that list. Preserve backup names, retention, modes, no-op writes and partial failures.

**Launch and profile files.** Scenario profile create, rename, edit and delete materialize or clean Claude artifacts via `cc_settings.go`. The profile CLI uses MaterializeAgentConfig and MCP helpers for `<box-config>/claude/{default,<id>--<name>}/settings.json`, `statusline.sh` and optional `mcp.json`. Projects and tbclient resolve default env or materialize a named profile. Projects also requests MCP and hands off to profile. Keep sandbox thread/coordinator settings in Projects and isolated Claude, Codex and OpenCode test homes in `cli/harness`. Reuse renderers without writing the real home.

## Implementation sequence

One unmerged PR with separate commits for moves and behavior changes. Use scripted moves, diff inspection and Go verification where tingly-go is unavailable. Update CI path filters alongside moves. Check for test import cycles and schema name changes at every step.

1. Characterize current outputs and restore scope in isolated homes. Cover gaps in WorkBuddy, dsh, OpenCode and profile behavior. Record HTTP schema and CLI baselines.
2. Pure move of the coupled apply_config* and client_config_status files and tests into `internal/agent`. Keep this mechanical diff together because writers share private backup helpers and result types. Splitting by tool here would require temporary copies or a config → `internal/agent` import cycle. Qualify box dependencies and verify the schema URL.
3. Move ai/agent into `internal/agent` and delete the re-exports.
4. Move CLI rule coordination to usecase. Use registered paths for result reporting where identical. Rename misleading builder and bridge files by responsibility. Correct comments describing OpenCode as only an IDE extension, restore as I/O-free, and status host selection as browser-driven. Preserve returned description strings and CLI names.
5. Consolidate status constants, diff handling and Claude comparison. Share rule inputs and endpoint construction across preview, status and apply. Preserve secret masking, ordering, empty arrays and intentional manual-preview differences.
6. Move WorkBuddy discovery, preview, apply and restore coordination out of HTTP. Keep per-edition failures and absent-install behavior. Review unused hook writers separately before pruning.
7. Fix TUI Agent and Quickstart passing literal `localhost` with a regression test for nondefault listen ports. Use the same runtime URL resolver as CLI.

**Checks and risks.** Run focused Go tests including the ai module, `script/ci/run changed`, `script/ci/checks/harness-config-apply.sh` and `script/ci/checks/e2e-config-apply.sh`. Require an actual browser run. Compare generated API schemas, flags, file bytes and repeat writes. Preserve server LocalBaseURL and CLI RuntimeBaseURL including port overrides. Only manual snippets may use a validated browser address. Rules own slots and 1M. Merge managed env keys and preserve unrelated user settings. Guard hybrid auth, rollback after proxy updates and profile inheritance against drift. See [agent configuration](agent-config-ssot.md) and [agentboot primitives](agentboot-primitives.md).

**Evidence limits.** The assessment ref was unavailable to git show and fetch, and GitHub PR search found no matching head. This proposal uses the supplied summary and decisions, current source, tests and design docs. The named memories and ~/tingly-go/tingly-go were unavailable in this workspace.
