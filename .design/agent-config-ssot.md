# Agent config SSOT: one resolution pipeline

Status: Phase 1 implemented in this PR (resolver + CLI/Projects/sandbox migration); later phases are proposals
Date: 2026-12-02

Related: `request-defaults-and-profile-resolution.md` is the audit of the request defaults, the
cross-protocol field policy and the Profile chain. This document is the resolution design and its
Phase 1.

## 1. Problem

The agent launch config (env, settings document, model) was composed in two places: the named
profile path (`ResolveCCProfileSettings` -> `BuildCCProfileSettings`) and the connection-default
path (`GenerateCCEnv` in the CLI, `DefaultClaudeCodePrefs().ToEnv` in the former `internal/tbclient`). Each surface picked
its own layers, and a new surface had to copy the composition. Consumers today: `tingly-box profile`
(`default` or a named profile; `cc` was removed 2026-12-08), Projects threads, folder sessions, the coordinator, sandbox launch, and the standalone Projects
settings service.

## 2. Shape

`internal/agent/agent_config.go`:

```go
type AgentConfigPreset int // AgentConfigDefault, AgentConfigProfile

type AgentConfigRequest struct {
    Preset       AgentConfigPreset
    ScenarioPath string           // "claude_code" or "claude_code:<profileID>"
    Profile      *typ.ProfileMeta // required for AgentConfigProfile
    BaseURL, APIKey string
}

type ResolvedAgentConfig struct {
    Env, BaseEnv, PreferencesEnv map[string]string
    DefaultModel, DefaultMode, InheritedDefaultMode string
    OverrideKeys []string; HasOverrides bool
}

func ResolveAgentConfig(cfg, req) (ResolvedAgentConfig, error)
func MaterializeAgentConfig(cfg, req) (ResolvedAgentConfig, settingsPath string, error)
```

- **One resolver**: the composition order is fixed; the preset only selects which sources
  participate.
- **One writer**: `MaterializeAgentConfig` is the only path that writes a settings file (via
  `BuildCCProfileSettings`): `profile default` gets the `default` settings file, a profile its own.
  A Projects launch without a profile passes the resolved env instead (a sandbox cannot read the
  file's home).
- **One connection helper**: `agent.ApplyConnectionEnv` sets the gateway URL, token and NO_PROXY;
  `GenerateRoutingEnv` adds the scenario path and model slots.

Consumer mapping:

| Consumer | Preset | Output used |
|---|---|---|
| `tingly-box profile default` | `Default` | settings file + MCP config |
| `tingly-box profile p` | `Profile` | settings file + MCP config |
| Projects worker/folder (and remote chats), no profile | `Default` | env only |
| Projects worker/folder, profile p | `Profile` | settings file |
| Coordinator, no profile | `Default` (`Host.ThreadEnv` / `CoordinatorEnv`) | env + default model |
| Coordinator, profile p | `Profile` | settings file |
| Sandbox launch | inherits the resolved env | `sandbox.FilterEnv` keeps `CLAUDE_CODE_*` + every `opts.Env` name |

## 3. Precedence (who wins, and why)

Env/settings composition, low to high:

| # | Layer | Source | Why it sits here |
|---|---|---|---|
| 1–2 | The main settings as `agent apply` leaves them | `mainClaudeCodeBaseEnv`: the user's env keys apply does not manage (**all, incl. unknown**), then the preferences `AppliedMainClaudeCodeApply` reproduces | Apply is the one source: a file tb has not applied gets tb's defaults (`DefaultClaudeCodePrefs`), a value cleared in a file tb applied stays cleared, the user's own value stays (2026-12-08) |
| 3 | Rule-derived model slots + routing | `ApplyMainClaudeCodeRouting` (no profile, = `BuildMainClaudeCodeEnv`), `GenerateRoutingEnv` (a profile's own rules) | rules are tb's own model routing; they must override a stale hand-written model |
| 4 | Named-profile overrides | `ProfileMeta.ClaudeCode.Env` / `UnsetEnv` | a profile is a deliberate per-profile delta; its domain rules (no rule-owned model keys, no connection keys) still apply |
| 5 | Connection values | `ApplyConnectionEnv` | the launch must reach this server, whatever the user or profile wrote |

Both presets read layers 1–2, because a sandboxed thread cannot read `~/.claude/settings.json`, and
a launch without a profile gets exactly the env Apply writes (harness: "launches without a profile
… get exactly what Apply wrote"). A profile starts from the same base and differs only by its own
rules, its overrides and its own plugins (MCP profile, scenario flags on `claude_code:<id>`). The
former `CLIDefault` (`tingly-box cc`: layers 1 as four forced legacy switches, 3 and 5, passed with
`--settings` above the user's own file) went with `cc` (2026-12-08); `profile default` uses
`Default`.

Launch options sit on top of the env, as CLI flags from `agentboot.ExecutionOptions`:

| Override | Source | Wins over |
|---|---|---|
| model | thread `ModelOverride` (worker) / `t.Model` (folder) / `CoordinatorModel`, else `DefaultModel` | the env `ANTHROPIC_MODEL` |
| effort | thread `EffortOverride` / `CoordinatorEffort` | the env thinking settings |
| permission mode | thread `PermissionMode` else project default `auto` | the profile/settings `defaultMode` |
| project defaults | `pinThreadDefaults` copies profile/model/effort/mode onto the thread at creation | later project edits do not change existing threads |

## 4. Unknown vs unset

- **Unknown env keys** in the user's settings survive `Default` and `Profile` untouched
  (`maps.Copy`, no whitelist).
- **Explicit unset** is the profile's `UnsetEnv`; it deletes the key and is reported in
  `OverrideKeys`.
- **Rule-owned keys** (`ANTHROPIC_MODEL`, the slot models) cannot be overridden by a profile; the
  rule is the single source. A stored legacy override is ignored.
- **defaultMode**: an invalid value falls back to the inherited mode (or `auto`); it is not written.
- Known preservation, flagged for a later phase: when rule generation omits `ANTHROPIC_MODEL` (the
  sonnet slot equals the default), the resolver still deletes a user's `ANTHROPIC_MODEL`
  (`agent_config.go`, preserved from `cc_settings.go`). This is P7 in
  `request-defaults-and-profile-resolution.md` §4.1; Phase 1 keeps it for identical behaviour.

## 5. Effect timing

| Timing | Fields | Mechanism |
|---|---|---|
| launch-time | env (sorted), settings path + non-permission content, effort, MCP content, sandbox, entrypoint, `CustomSystemPrompt` and `OutputStyle` (hashed; only Projects sets them: the coordinator prompt and the project's output style, both editable per project; no style keeps the old signature) | hashed into `launchSignature`; a change relaunches the resident process |
| live | model, permission mode, `permissions` / `autoMode` | `SetModel`, `SetPermissionMode`, `apply_flag_settings` |
| neither (gap) | `AppendSystemPrompt`, `AllowedTools`, `DisallowedTools`, `FallbackModel`, `MaxTurns` | not in the signature and not live; a change waits for a natural restart (S5) |

A default-routed resident process relaunches on an env change (env is in the signature); a profile
process relaunches on a settings-file content change (the non-permission content is hashed).

### 5.1 Following a change without waiting for a turn

The table above says what a *turn* does. A change made while a process sits idle (or while a long
turn runs) must not wait for that process's next turn: the Apply page, a saved profile or rule, and
a thread's own model / mode / profile picker are all "do it now" actions.

- **One path.** The host recomputes the same launch options a turn would (`turnLaunch` /
  `launchOptions`, so the same `SessionConfig` rendering and the same settings file) and hands them
  to `Engine.RefreshConfig`. There is no second renderer and no config format of the engine's own.
- **Live first.** `set_model`, `set_permission_mode` and `apply_flag_settings` are sent to every
  resident process — idle or mid-turn. Permission rules take effect from the next tool call, the
  mode immediately (the real-CLI live journey `config-follow` shows a write that auto mode allows
  asking for a card once plan mode was set mid-turn), the model from the next turn.
- **Restart only when it costs nothing.** A launch-time change (env, gateway, MCP, the rest of the
  settings file, the system prompt, sandbox) reshapes the process, which a control cannot do. The
  engine closes the process now only when it is idle, not restarting, not being opened and has no
  background tasks; otherwise the change waits for the next turn, whose signature check does the
  same restart with `--resume`. Nothing is killed while work is attached, and the conversation is
  never lost either way.
- **Who triggers it.** Tingly Box calls `App.ConfigChanged()` when the Claude Code Apply page writes
  its settings, when the config watcher sees a saved `config.json` (rules, profiles, the listen
  address, the token, a hand edit), and the standalone app does the same for its saved connection.
  Projects itself calls it for a thread whose model, mode or profile changed. `ConfigChanged` is
  asynchronous and coalesced, so an HTTP apply is not held up by it.
- **Known gap.** A `tingly-box agent apply` run in *another process* only writes
  `~/.claude/settings.json`; this server does not watch that file, so those sessions follow it at
  their next turn, as before. The engine also only pushes the live keys; a change to
  `AppendSystemPrompt`, allowed/disallowed tools, `FallbackModel` or `MaxTurns` is still the
  "neither" row above.

## 6. #2841 behaviour carried by the resolver

- `Default` starts from the main settings as Apply leaves them (the user's unknown keys included),
  then rule models, then connection values; `ApplyConnectionEnv` is shared. (Until 2026-12-08 it
  seeded `DefaultClaudeCodePrefs` under the file, which brought back values cleared on the Apply
  page.)
- The resolved env is the sandboxed thread's only carrier; it survives `sandbox.FilterEnv` through
  `CLAUDE_CODE_*` and every `opts.Env` name (asserted in the sandbox test).
- Env is in `launchSignature`; the ported tests are `TestLaunchSignature_ChangesWhenEnvChanges` and
  `TestRunPersistentTurn_RelaunchesWhenTheSettingsFileChanges`, plus
  `TestGetClaudeCodeEnv_HonorsMainSettings`, `TestGetClaudeCodeEnv_DefaultsWithoutSettings` and
  `TestThreadEnvHonorsMainClaudeSettings`.
- **One deliberate deviation from the #2841 branch**: the resolver keeps
  `CLAUDE_CODE_AUTO_MODE_SERVER=0`. The #2841 branch drops it; losing it would let Claude Code ask
  the server to review auto-mode actions, which tb's gateway cannot pass through. This matches
  today's `main` behaviour.

## 7. Phase 1 status and deferred work

Implemented: the resolver and its migrations (`internal/agent/agent_config.go`; CLI
`internal/command/cc_command.go`; `agent.ClaudeCodeDefaultEnv` in `internal/agent/cc_default.go`, which replaced `internal/tbclient` in 2026-12; `internal/server/module/projects`), with
golden/precedence tests and the #2841-intent tests.

Deferred (deliberately, not copied into the resolver yet):

- **MCP config**: `MaterializeCCProfileMCPConfig` is still its own writer. Fold it into
  `ResolvedAgentConfig` (`MCPConfig`) in Phase 2.
- **CLI flags**: `--model` / `--effort` / `--permission-mode` are still derived by `agentboot` from
  `ExecutionOptions`; they are not part of the resolver output. The precedence table above is the
  contract until they are.
- **Standalone Projects settings service** (`projects/internal/server/module/settings`): it builds a
  minimal env from its own saved connection (`ThreadEnv` / `CoordinatorEnv`), not the Tingly Box
  config. Phase 2 either adapts it to the resolver shape or documents it as a separate connection.
- **Non-Claude agents**: the preset/request/output shape is agent-agnostic. A new agent supplies its
  own routing env builder and preset; it reuses the source precedence and writer rather than copying
  Claude-specific composition. No non-Claude implementation yet.
- The `ANTHROPIC_MODEL` deletion (section 4) and any further profile semantics changes.

## 8. Every producer, and the plan to converge them (2026-12-08)

Phase 1 gave launches one resolver, but client configs are still built by several pipelines that
each picked their own inputs. An audit (2026-12-08) found these producers:

| Producer | Builder | Writes |
|---|---|---|
| Web apply `POST /config/apply/claude` | client prefs → `ToEnv` → `ApplyMainClaudeCodeRouting` → `config.buildClaudeSettings` (managed-key merge) | `~/.claude/settings.json`, `.claude.json` |
| CLI / TUI / quickstart `agent apply` | `AgentApply` → `ai/agent` `BuildEnv` (own defaults) → `ai/agent` copy of `buildClaudeSettings` (merge, never clears) | the same files |
| `tingly-box profile`, Projects, profiles | `ResolveAgentConfig` presets → `BuildCCProfileSettings` | profile `settings.json`, env lists, `mcp.json` |
| Status `GET /config/claude/status` | expected = `Default` preset (`agent.ClaudeCodeDefaultEnv`), not the web writer | — |
| Codex / OpenCode / dsh | `internal/config/apply_config_*` (web) and byte-for-byte copies in `ai/agent/apply_support.go` (CLI) | `~/.codex`, `opencode.json`, `$DSH_HOME` |
| WorkBuddy | `internal/config/apply_config_workbuddy.go` only | `models.json` |
| Frontend | `derivePrefsFromRules`, `prefsToEnvPreview`, `restoreAppliedClaudeCodePrefs` re-implement slots, defaults, 1M window and NO_PROXY | preview and the apply body |

The same rule therefore exists in several copies, and the copies have drifted:

- **Gateway address**: request Host (web apply), `GetServerHost` (the former tbclient, Projects: the LAN IP under
  `--host 0.0.0.0`, which a sandbox cannot reach because only loopback ports are exposed),
  `localhost` + configured port (CLI apply), `localhost` + runtime port (`tingly-box cc`, now `profile`).
- **Defaults**: `DefaultClaudeCodePrefs`, `applyLegacyDefaultEnv`, `ai/agent` `BuildEnv` and the
  frontend each hold a different set; the CLI apply forces them over values the user tuned.
- **1M compact window**: four policies (`followContext1MWindow`; forced `1000000` in
  `GenerateRoutingEnv` and `projectDefaultEnv`; the frontend restore), and the status check does not
  compare the window.
- **Merge vs replace** of the settings `env`: managed-key merge (web), merge-never-clear (CLI),
  replace (profile files).
- **Codex CLI vs web**: the CLI copy lacks per-rule compact percents, stale catalog removal and the
  ChatGPT/hybrid auth modes.

### Target

One pipeline per agent, used by every surface:

1. **One address rule per target**, chosen by the caller and passed to the builder (builders never
   guess from the request):
   - *this machine* (Apply, CLI `agent apply`, `tingly-box profile`, Projects, MCP configs): the server's
     listen address, `config.LocalBaseURLFor(listenHost, port)`; in the server
     `Config.LocalBaseURL`, in a CLI process `AppManager.RuntimeBaseURL`;
   - *wherever the user pastes it* (the Manual tabs, copy-paste snippets and scripts): the address the
     page reached tb at, sent by the page as `baseUrl` (#3043). SSH tunnels and UI-only proxies have
     no clean answer and are left to the user.
2. **One Claude Code env builder** for the main settings file, shared by web apply, CLI apply and the
   status check: defaults → the user's applied values → rule-owned slots and 1M window → connection.
   The status check compares against exactly what apply would write.
3. **One writer per file** (`internal/config`), with the managed-key merge; the `ai/agent` copies of
   the Claude, Codex, OpenCode and dsh writers go away and `ai/agent` keeps only the agent registry
   and restore, or is folded into `internal/agent`.
4. **One 1M window policy** (`followContext1MWindow`) in every preset.
5. **Frontend renders, the backend decides**: the dialog's preview and its rule-derived values come
   from a backend preview endpoint, not from TS copies of the Go rules.

### Stack (one PR each, in order)

| # | Scope | Status |
|---|---|---|
| 1 | Gateway address: `LocalBaseURLFor`; `agent.ClaudeCodeDefaultEnv`, Projects launch and MCP use `LocalBaseURL`; the server records its listen host next to the port file; `agent apply` and `tingly-box cc` use `RuntimeBaseURL`; `AgentApply` takes a base URL | #3040, #3043 |
| 2 | Claude Code main settings: `agent.ApplyMainClaudeCodeSettings` / `BuildMainClaudeCodeEnv` serve the Web UI apply, CLI `agent apply` (re-applying `AppliedMainClaudeCodeApply`, what the file holds) and the status check; `ai/agent`'s Claude writer, `BuildEnv` and `BuildClaudeCodeModelConfig` are gone | #3047 |
| 3 | Codex / OpenCode / dsh: `agent.ApplyCodex` / `ApplyOpenCode` / `ApplyDsh` (`internal/agent/tool_apply.go`) serve the Web UI apply and CLI `agent apply`, which re-applies what the files hold (`AppliedCodexApply`, incl. hybrid auth; `AppliedDshPrefs`) and creates its rules before writing, so the files list the new rule's model; the status check and previews use the same `ScenarioRuleModels` / `CodexRuleInputs`. `ai/agent` keeps only agent types, info and restore from backup (its writers, the registry and `apply_support.go` are gone) | #3049 |
| 4 | 1M window: `followContext1MWindow` is the one policy, in `GenerateRoutingEnv`, `projectDefaultEnv` and profiles (the window inherited from the main file follows the profile's rules; a user-picked window is no longer forced to `1000000`); status compares the window | #3050 |
| 5 | Frontend: the Claude Code dialog's preferences and env come from `POST /config/claude/preview` (`agent.PreviewMainClaudeCode`; `defaults` for reset, `baseUrl` for the Manual tab); one-click Apply and the 1M toggle send `{reapply: true}` (the CLI's apply), and the toggle waits for the rule save; `derivePrefsFromRules`, `prefsToEnvPreview` and `claudeCodePrefsState.ts` are gone | #3051 (+ e2e #3053) |
| 6 | Launches: `tingly-box cc` removed, `tingly-box profile default` / `<name>` is the one launcher (#3054); every launch (profile default, Projects, remote, `@cc` via `agent.ClaudeCodeDefaultEnv`, profiles) starts from what `agent apply` writes (`mainClaudeCodeBaseEnv`); a profile adds its own rules, overrides and plugins | this branch |

Each step keeps the config apply harness (`internal/server/configapply_harness_test.go`) green and
adds its cases there: the harness is the contract every surface is checked against.
