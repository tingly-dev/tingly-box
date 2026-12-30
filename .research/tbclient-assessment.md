# `internal/tbclient`: what it is for and whether it can go

Assessment against `origin/main` at `5cf7e8e16` (2026-12-25). No code changed.

## What it is

`internal/tbclient` (4 files, 770 lines, 373 of them tests) is the "TB client"
the IM bots used to configure the Claude Code process they started. It came in
with the SmartGuide agent (#444, #460): the bot handler, the SmartGuide agent
and `tingly-box remote` each held a `tbclient.TBClient` to ask the server for
the Claude Code env, a profile's settings path, a scenario endpoint and the
data directory. #1701 (2026-09-05) added `HTTPTBClient` so an out-of-process
bot could ask the same questions over REST, and added
`GET /api/v1/config/claude/env` for it.

Its consumers then went away:

- #2192 (2026-10-22, "delete the old chat execution path"): every IM chat runs
  as a Projects thread, so the bot handler, the SmartGuide agent and
  `remote.go` stopped holding a `TBClient`. Since then nothing outside the
  package uses the interface, the HTTP client or the mock.
- `HTTPTBClient` / `NewHTTPTBClient` never had a caller outside the package
  (`git log -S NewHTTPTBClient -- ':!internal/tbclient'` is empty).
- #2844 (SSOT agent config) moved all real logic into `internal/agent`
  (`ResolveAgentConfig`, `MaterializeAgentConfig`, `ClaudeCodeSlotModels`).
  What is left in `TBClientImpl` are thin wrappers around those.

## Callers today

Found with `tingly-go prune ./internal/tbclient` (6 import sites = 3 files,
counted once in this worktree and once in the main checkout) and per-symbol
`git grep` across the whole repo (root module, `projects/`, `remote/`,
`imbot/`, `agentboot/`, `ai/`, CLIs, frontend, scripts).

| Caller | Uses |
|---|---|
| `internal/server/module/configapply/handler.go:117` (`GET /api/v1/config/claude/env`) | `NewTBClient(cfg).GetClaudeCodeEnv` |
| `internal/server/module/scenario/models.go:92, :183` (tier listing, route preview; shared with Projects D15) | `NewTBClient(cfg).GetClaudeCodeEnv` |
| `internal/server/module/projects/host.go:25, 39, 55` (+ `projects_test.go:76, 92`) | `*TBClientImpl` field, `ClaudeCodeDefaultModel` |

No other module (`projects/`, `remote/`, `imbot/`, `agentboot/`) imports it,
nor does the frontend, codegen (the package has no swagger models) or any
script. It is under `internal/`, so nothing outside
`github.com/tingly-dev/tingly-box/...` can import it; it is not a release
artifact or a published API.

## Classification

| Part | Status | Notes |
|---|---|---|
| `NewTBClient`, `TBClientImpl` | used | only as a holder for `cfg` |
| `TBClientImpl.GetClaudeCodeEnv` | used, duplicated | = `agent.ResolveAgentConfig(cfg, {Preset: AgentConfigDefault, ScenarioPath: "claude_code", BaseURL: cfg.LocalBaseURL(), APIKey: cfg.GetModelToken()}).EnvList()`. Projects writes the same call inline three times (`projects/host.go:83` `ThreadEnv`, `launch.go:33` `LaunchEnv`, `launch.go:98` `claudeEnv`). |
| `TBClientImpl.ClaudeCodeDefaultModel` (+ `resolveClaudeCodeModels`, `claudeCodeModels`) | used, duplicated | = `agent.defaultModelFor(cfg, "claude_code", false)`, also returned as `ResolvedAgentConfig.DefaultModel` (which `Host.ThreadEnv` already returns). Only the `def` field of `claudeCodeModels` is read outside tests. |
| `TBClientImpl.GetClaudeCodeSettingsPathForProfile` | dead (tests only), duplicated | same `MaterializeAgentConfig` call as the profile branch of `projects/launch.go:44` `LaunchEnv` |
| `TBClientImpl.GetHTTPEndpointForScenario`, `findFirstRuleForScenario`, `HTTPEndpointConfig` | dead | no caller since #2192 |
| `TBClientImpl.GetDataDir` | dead | no caller since #2192 |
| `GetScenarioEndpointPath` | dead (tests only), stale | a hand-kept scenario→path switch that already misses scenarios (e.g. image gen, advisor); everything else builds `"/tingly/" + scenario` |
| `TBClient` interface | dead | only the package's own compile-time assertions |
| `HTTPTBClient`, `NewHTTPTBClient`, `doJSON`, `apiResponse` (+ `err`) | dead | never called outside the package; `apiResponse` is not used even inside it |
| `MockTBClient` (`mock.go`, non-test file) | dead | pulls `testify/mock` into a production package |
| `tb_client_test.go` | partly valuable | the `ResolveClaudeCodeModels_*` and `GetClaudeCodeEnv_*` cases test `agent.ClaudeCodeSlotModels` / `ResolveAgentConfig` through the wrapper (UUID-vs-legacy rule, Context1M suffix, wildcard listen host → loopback, honouring main settings). Check them against `internal/agent/*_test.go` before deleting; move any that aren't covered. The HTTP, endpoint-path and profile-path cases go with their code. |

So: of ~400 lines of production code, two ~10-line wrappers are live, and both
duplicate code that already exists in `internal/agent` and Projects.

### Related, outside the package

- `GET /api/v1/config/claude/env` (`configapply/routes.go:30`, in
  `openapi.json`) was added only for `HTTPTBClient`. Its only callers now are
  `internal/server/configapply_harness_test.go:554, :823`; the frontend does
  not call it. It is a public, documented route, so removing it is a separate
  decision (an outside script could use it).
- CI path filters name the package: `.github/workflows/verify-config-apply.yml:16`,
  `.github/workflows/verify-imbot-projects.yml:15`,
  `script/ci/checks/harness-config-apply.sh:5`.
- `.design` docs that mention it: `agent-config-ssot.md`, `claude-code-config.md`,
  `claude-code-slots.md`, `config-migration.md`, `projects.md`, `rule-uuid.md`,
  `workbuddy-agent.md`, `backend-organization.md`, `remote-into-projects.md`.
  Two are already wrong: `remote-cc-profile.md:40–53` describes the bot
  calling `TBClient.GetClaudeCodeSettingsPathForProfile` / `GetClaudeCodeEnv`
  (removed in #2192), and `third-party-credentials.md:213` lists tbclient as
  sending provider requests (it never did).
- The comment at `internal/server/server_lifecycle.go:81` and
  `internal/agent/agent_config.go:17`, `cc_settings.go:68` mention it.

## Options

| | Option | Files | Risk |
|---|---|---|---|
| A | **Prune dead parts only.** Delete `http_client.go`, `mock.go`, the interface, `GetHTTPEndpointForScenario`, `GetDataDir`, `GetClaudeCodeSettingsPathForProfile`, `GetScenarioEndpointPath`, `HTTPEndpointConfig`, `findFirstRuleForScenario` and their tests. Keeps `NewTBClient` / `GetClaudeCodeEnv` / `ClaudeCodeDefaultModel`. | `internal/tbclient/*`, fix `remote-cc-profile.md`, `third-party-credentials.md` | Very low: compile-checked, no outside callers. Leaves a two-method package whose name no longer fits. |
| **B (recommended)** | **Remove the package; fold the two wrappers into `internal/agent`.** Add e.g. `agent.ClaudeCodeDefaultEnv(cfg) ([]string, error)` and export `agent.ClaudeCodeDefaultModel(cfg)` (today's `defaultModelFor(cfg, "claude_code", false)`). Switch `configapply/handler.go`, `scenario/models.go` (2 sites) and `projects/host.go` (+ `projects_test.go`) to them; optionally let Projects' three inline `ResolveAgentConfig` default calls use the same helper. Move uncovered `tb_client_test.go` cases into `internal/agent`. Drop `internal/tbclient/**` from the two workflow path filters and the CI check's `paths:` line; update the `.design` mentions. | delete `internal/tbclient/` (4 files); edit `internal/agent/agent_config.go` (+ test), `configapply/handler.go`, `scenario/models.go`, `projects/host.go`, `projects/projects_test.go`, 2 workflows, `harness-config-apply.sh`, ~11 `.design` docs, 3 comments | Low. Behaviour is the same call with the same arguments; the config-apply harness (`script/ci/run changed` → `harness-config-apply`) and the `scenario` / `projects` module tests cover the changed paths. Main risk is losing a regression test while moving them. |
| B+ | B, and also remove `GET /api/v1/config/claude/env`. | B + `configapply/routes.go`, `handler.go`, `types.go`, `openapi.json`/swagger + frontend client (`task codegen`), harness test | Medium: public route removal; an outside script calling it would break. Only worth it if you want the API surface trimmed; not needed for the cleanup. |
| C | Keep as is. | — | None now; keeps ~350 lines of dead code, a `testify/mock` import in production code and two misleading docs. |

Recommendation: **B**, keeping the `/config/claude/env` route. It removes the
whole package with one small helper added to the package that already owns the
logic, and the change is mechanical. If you would rather not touch callers,
A is the safe minimum.

## Outcome

The user picked **B** (2026-12-25), keeping `GET /api/v1/config/claude/env`.
`internal/tbclient` is removed; its two live wrappers are
`agent.ClaudeCodeDefaultEnv` / `agent.ClaudeCodeDefaultModel`
(`internal/agent/cc_default.go`), and the cases not already covered in
`internal/agent` moved to `cc_default_test.go`.
