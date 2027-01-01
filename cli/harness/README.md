# Tingly-Box Protocol Validation Harness

A standalone CLI (`harness`) that validates the tingly-box gateway end-to-end:
protocol transforms, routing rules, scenario dispatch, and real agent-CLI
compatibility — without needing a deployed server.

> Forward-looking work — new scenarios, fixture capture, broader upstream
> coverage, and a known fd-exhaustion issue — is tracked in
> [Planned work & known issues](#planned-work--known-issues) below.

The commands cover **three orthogonal axes**, each a small ladder of its own:

```
  axis 1: protocol-conversion correctness          axis 2: routing & dispatch behavior
  ─────────────────────────────────────            ────────────────────────────────────
   matrix   synthetic request cross-product         lb        LB dynamics simulator
            through an in-process gateway                     (fake upstreams, fake clock:
   replay   captured agent fixtures through                    breaker, failover, affinity)
            the in-process gateway                  routing   smart-routing e2e on the duo
   agent    real agent CLI spawned against                    topology (rule API → trace)
            the in-process gateway
                                                   axis 3: resource health
   (fidelity rises down each list;                 ─────────────────────────
    every rung shares one assertion                 duo       per-instance memory
    vocabulary: vmodel/benchmark/check)                       observation across two
                                                              full server processes
```

All single-process rungs (matrix / replay / agent) run **the full gateway
pipeline over real HTTP** — an in-process `httptest.Server` wired to a
VirtualServer mock provider; they differ in where the *request* comes from
(synthetic cross-product vs. captured fixture vs. a real CLI's own
construction). The duo-topology rungs (duo / routing) trade speed for
process-level fidelity: two full `server.Start()` child processes and real
TCP between them.

### Terms used by the commands

| Term | Meaning |
|------|---------|
| **definition** | A VModel `id` / `kind` file (JSON/YAML) loaded by `spec.Load`; the contract is in [`vmodel-definitions.md`](../../.design/vmodel-definitions.md). `matrix --config` takes these. |
| **fixture** | A captured agent request body under `testdata/fixtures/` that `replay` posts (not a definition). |
| **virtual** upstream | The in-process `VirtualServer` mock, used by `agent --mock` and `replay --upstream virtual`. |
| **vmodel** upstream | The seeded builtin vmodel provider dispatched in-process, used by `replay --upstream vmodel` (IDs from the default definitions). |
| `--config` | A VModel definition list for `matrix` only. |
| `--providers` | A providers/credentials YAML for `agent` and `replay` (see `init-config`); `--config` still works there as a deprecated alias. |

### Running your own definitions through the matrix

```sh
./harness matrix --mode=single --config model.yaml            # repeatable; replaces builtins
./harness matrix --mode=single --config model.yaml --scenario my-id
```

Each definition needs an `expect` block (the matrix rejects ones without
assertions) and `--mode=single`. Loading is strict: an explicit `kind` and
exactly one behavior block, duplicate IDs fail.

### Response retention acceptance

```sh
harness matrix --mode=response_retention
harness matrix --mode=response_retention --json > retention-results.json
```

Runs 40 real-HTTP gateway cases for Chat/Responses clients against Anthropic
V1/Beta upstream fixtures, in streaming and nonstream modes. Checks exact large
integer tool arguments, empty input, split deltas replacing initial snapshots,
initial text, Chat thinking, trailing usage and max-token truncation. Assertions
inspect raw client wire values, bypassing semantic normalization that could hide
number rounding. The suite also runs under `--mode=all` and
`go test ./internal/protocoltest -run '^TestResponseRetention$'`.

These are deterministic protocol acceptance cases with a controlled upstream;
they do not establish live-provider compatibility or execute an external tool.
MCP execution-hook suppression and mutable SDK-field behavior remain covered by
the targeted protocol tests, because they cannot be induced by provider JSON alone.

### Scope

The harness guards the **AI data plane** — protocol conversion, traffic
routing/dispatch, agent-client compatibility, and the resource health of that
path — because that is the product's core. This boundary is deliberate:

- **In scope:** everything a request touches between an agent client and an
  upstream model — transforms, rules, smart routing, LB/breaker/affinity,
  streaming, memory behavior under agentic traffic.
- **Out of scope (by design):** the management plane (CRUD APIs, GUI,
  frontend), remote control, and other non-gateway subsystems — those are
  covered by their own unit/integration tests. duo/routing intentionally
  *cross* two management surfaces (the rule API and the `/api/v1/requests`
  trace) because user configuration and explainability are part of the data
  plane's contract, but the harness does not aim to e2e the management plane.
- **Known open axes** (product-decision-gated, not accidental gaps): the
  remaining Google target paths (Responses has a dedicated matrix), multimodal (image-block) scenarios, automated
  real-provider conformance (Tier D — no command; `agent --providers` and
  `replay --upstream real` cover live providers by hand), and vmodel usage/quota tracking (the `IsVirtual()` short-circuit
  intentionally skips outbound dispatch helpers; tracked in the vmodel
  roadmap). See [Planned work & known issues](#planned-work--known-issues)
  below for scenario/fixture/upstream-coverage work still open.

The `servertool` matrix also covers real SDK MCP servers over Streamable HTTP
and SSE: discovery and gateway injection, owned-call suppression, argument
forwarding, structured results, `isError`, and the second model round, across
Anthropic/OpenAI sources and targets in stream and nonstream modes. These
hermetic remote-MCP cases run in the existing `matrix-servertool` CI leg.
Configuration persistence, lifecycle and client grants are covered by the MCP
package integration tests.

The `webtools` matrix (`--mode=webtools`) proves the builtin Server web tools
(`mcp_web_search` / `mcp_web_fetch`) actually **execute** end-to-end. Unlike the
`flags` case (which only proves injection), each row crosses a real `mcp-builtin`
stdio subprocess — the harness binary re-executes itself as the builtin server
(`MaybeRunWebtoolsFixture`) — with only the outbound HTTP boundary redirected at
a loopback Serper/Jina fixture, so request building, the tool round and result
formatting all run through real code. It covers two states:

- **ready** — the Server Tools source is globally enabled; and
- **on-demand** — Server Tools is globally **off** (MCP feature flag off too) but
  the rule's `web_tool` flag selects the tool. This is the #2859 on-demand
  contract: the tool is injected **and** executed despite the disabled source.

Each row asserts the model got the server replacement (native tool stripped, the
other native tool kept), the fixture service was called exactly once, and its
result was spliced into the second model round without the server-owned call
leaking to the client. The go-test gold standard is
`TestServerWebtoolsGatewayE2E`; the two share `webtools_fixture.go`.

### CI

Every hermetic mode runs in
[`.github/workflows/harness-template.yml`](../../.github/workflows/harness-template.yml)
(the single leg definition, called by `daily.yml` and by `release.yml` /
`release-cli.yml` to gate releases): matrix (single / transitive / idempotent
/ flags / content_shapes / cache_controls / cache_prefix /
claude_passthrough / vendor / servertool / webtools / thinking_limits /
flag_paths), one
matrix leg per client driver (gosdk / python / node / aisdk), `replay batch`
on the virtual and vmodel upstreams, `lb --all`, `duo --skip-memory`
(functional + multi-hop usage), `trio --skip-memory` (all functional/load
routes), and `routing` — gated by a single required `Harness result` status check.

Deliberate carve-outs:

- The duo **memory phase** is not a leg here: it runs in its own nightly
  workflow, [`memory.yml`](../../.github/workflows/memory.yml), together with the
  trio memory phase (see [Scheduled memory check](#scheduled-memory-check)).
- `--upstream real` stays **manual / nightly** — it needs `providers.yaml`
  with live credentials and is non-deterministic. This includes the Claude
  Code OAuth entry (below), the only live check that Anthropic accepts the
  gateway's re-signed OAuth requests.

New matrix sections must add a leg here too — nothing enforces the mapping,
so it silently drifts (see `cache_controls` / `cache_prefix` / `vendor`,
which shipped without a CI leg for weeks).

Triggers: the full matrix runs once a day on `main`
([`daily.yml`](../../.github/workflows/daily.yml), skipped when `main` has not
moved) and as the gate of every release (`release.yml`); both call
`harness-template.yml`. It no longer runs per PR — see
[`.design/ci.md`](../../.design/ci.md). `harness-matrix.yml` (`ci/**` pushes,
PR-merge) and `harness-pr.yml` (in-process `matrix --mode=all` on PRs) are
superseded and meant to be disabled; to run the harness on a branch now, use
`workflow_dispatch` on `daily.yml`, or `go run ./cli/harness matrix --mode=all`
locally.

### Checking a change locally

- Per change: `harness matrix --mode=all` (all in-process sections, ~15 s once
  built) plus `go test` on the packages you changed. For
  `internal/protocoltest` itself, `go test -short` skips the time-based duo
  cases.
- Once before merge: `go test -race ./internal/...`. A `-race` build is slow
  (minutes for `protocoltest`), so don't run it per commit.
- Compare against the base branch by case, not by totals: build the harness on
  both, run `--mode=all --json` on each, and diff the per-case status.
- Keep one checkout and a warm build cache. When the disk fills, remove stale
  worktrees and built binaries; `go clean -cache` makes the next build start
  from scratch.

---

## Quick start

```bash
# Build
go build -o harness ./cli/harness

# Tier A — exhaustive protocol-transform matrix
./harness matrix
./harness matrix --scenario text --source anthropic_v1 --target openai_chat

# Tier A through real client stacks (--client; see .design/harness-matrix.md
# "Client drivers"): official Go SDKs in-process, or real Python/Node SDKs
# via subprocess drivers under tests/clients/.
./harness matrix --mode=single --client=gosdk
./harness matrix --mode=single --client=python   # pip install -r tests/clients/python/requirements.txt
./harness matrix --mode=single --client=node     # npm install --prefix tests/clients/node
./harness matrix --mode=single --client=aisdk    # npm install --prefix tests/clients/aisdk (AI SDK by Vercel)

# Tier B — replay captured fixtures through the gateway
./harness replay batch --upstream virtual     # deterministic mock upstream
./harness replay batch --upstream vmodel      # in-process vmodel dispatch
./harness replay claude --upstream real --providers providers.yaml

# Tier C — run a real agent CLI through the gateway
./harness agent claude   --mock
./harness agent batch    --providers providers.yaml

# Claude Code auto-mode contract: the real claude CLI against the vmodel
# auto-mode fixtures (safeguard_results shape; dummy key, harmless echo;
# skipped when no claude binary is installed). Manual: CI has no claude CLI.
./harness automode

# Offline catalog validity check (providers.json + claude.models.json + cross-consistency)
./harness catalog check                       # embedded catalogs
./harness catalog check -f providers.json -f claude.models.json --json

# Generate a providers config template for Tier B/C real mode
./harness init-config --output providers.yaml

# Claude Code OAuth (real mode): the template's claude-code entry reads
# ${CLAUDE_CODE_OAUTH_TOKEN}; such an entry goes through the gateway's Claude
# OAuth chain signed as the newest native client (claude_code_version latest).
export CLAUDE_CODE_OAUTH_TOKEN=$(claude setup-token)
./harness replay claude --upstream real --providers providers.yaml
./harness agent  claude --providers providers.yaml
```

### OAuth providers (Claude Code)

`providers.yaml` entries normally carry an `apikey`. A Claude Code entry may
carry `oauth_token` instead (env-expanded the same way): the Bearer token of a
Claude Code login — `claude setup-token` prints a long-lived one, or copy
`access_token` from a tingly-box Claude Code OAuth provider. The harness then
binds the built-in rule to an anthropic-style OAuth provider (issuer
`claude_code`) with `claude_code_version` pinned to
`typ.ClaudeCodeVersionLatest`, so the request leaves the gateway as the newest
native Claude Code client — the only shape Anthropic still accepts for OAuth
traffic. Only `api_style: anthropic` with the `claude` agent is supported;
other OAuth-only templates are still skipped by `init-config`. The hermetic
twin of this path is `TestSetupRealOAuthAgent_ClaudeCode`
(`internal/protocoltest/agent_oauth_test.go`). Rationale and wire details:
`.design/claude-code-oauth-compat.md` §B4.2.

---

## Tier A — `matrix`

Validates **protocol transformation** over the 12 supported source → target
pairs in `protocoltest.DefaultPairs()`, each crossed with scenarios and both
streaming modes. Google targets and Anthropic V1 targets are not currently
part of this matrix. Each cell boots (or reuses) an in-process gateway +
VirtualServer mock, sends a minimal synthetic request as the source protocol over real HTTP, and asserts
on the round-trip result — so the full pipeline (routing, transform,
dispatch, response conversion) is on the tested path, not just the transform
functions.

```
  12 supported conversion pairs × scenarios × streaming/non-streaming
                            │
                            ▼
              one TestResult per case (pass / fail / skip)
```

- Defined by `protocoltest.DefaultMatrix()`; filter with
  `--scenario`, `--source`, `--target`, `--streaming`, `--non-streaming`.
- Known-broken cells are centralized in
  `protocoltest.skipSourceScenarios` (currently empty).
- `--json` for CI; `-v` / `-vv` to raise log verbosity; `--record-dir` to dump
  request/response pairs; `--batch N` (N ≥ 1) for stability runs. A selection
  with no matching cases exits non-zero.

**Use it for:** catching transform regressions exhaustively and instantly.

---

## Tier B — `replay`

Replays a **captured agent request body** (a "fixture") through a real,
in-process gateway. Hermetic and fast: it boots the gateway router in-process,
wires the agent's built-in rule to a chosen upstream, POSTs the fixture, and
runs assertions on the round-trip result. **No agent CLI is spawned.**

```
  testdata/fixtures/<style>/<scenario>.json
            │
            │  rewrite "model" → built-in rule's RequestModel
            ▼
  ┌───────────────────────────────────────────────────────────┐
  │  in-process gateway  (server.NewServer + httptest.Server)  │
  │                                                            │
  │   POST /tingly/<agent>/v1/{messages,responses}             │
  │        │                                                   │
  │        ▼                                                   │
  │   built-in rule  (builtin:claude_code:cc / codex / opencode)        │
  │        │  rule.Services[0] → provider                      │
  │        ▼                                                   │
  │   ┌─────────────┬──────────────┬─────────────────┐         │
  │   │  virtual    │   vmodel     │     real        │         │
  │   │  upstream   │   upstream   │     upstream    │         │
  │   └─────┬───────┴──────┬───────┴────────┬────────┘         │
  └─────────┼──────────────┼────────────────┼──────────────────┘
            │              │                │
   VirtualServer    in-process vmodel   live provider
   mock responses   registry dispatch   (from --providers)
   (deterministic)  (IsVirtual short-   (real network I/O)
            │         circuit)               │
            ▼              ▼                  ▼
     content-level    structural         structural
     assertions       assertions         assertions
   (Scenario.Assertions) (Scenario.Structural) (Scenario.Structural)
```

### Fixtures

`testdata/fixtures/<style>/<scenario>.json` — the on-the-wire request body an
agent CLI sends to the gateway, embedded via `//go:embed`.

| style              | agents            | gateway endpoint                       |
|--------------------|-------------------|----------------------------------------|
| `anthropic`        | claude, opencode  | `/tingly/<agent>/v1/messages`          |
| `openai_responses` | codex             | `/tingly/codex/v1/responses`           |

Scenarios: `text`, `tool_use`, `streaming_text` (see `replayScenarios`).

The fixture's `model` field is rewritten to the built-in rule's `RequestModel`
at replay time, so fixtures stay **upstream-agnostic** — the rule, not the
fixture, decides which provider+model the request resolves to.

### Upstreams

| `--upstream` | wiring                                          | assertions checked        |
|--------------|-------------------------------------------------|---------------------------|
| `virtual`    | built-in rule → in-process `VirtualServer` mock | `Scenario.Assertions` (content-level — response is deterministic) |
| `vmodel`     | built-in rule → seeded builtin vmodel provider, dispatched in-process via `provider.IsVirtual()` short-circuit | `Scenario.Structural` (upstream-independent) |
| `real`       | built-in rule → live provider from `--providers` | `Scenario.Structural` (upstream-independent) |

Only the `virtual` upstream controls the response byte-for-byte, so only it can
run the scenario's **content** assertions. `vmodel` and `real` responses aren't
test-controlled, so they get the scenario's **structural** checks (HTTP 200,
non-empty content, tool-call count, stream-event count) — both tiers are
defined on the Scenario itself (`vmodel/benchmark/scenario/builtins.go`), so a
new replay scenario needs only the matrix ctor and a vmodel id. Streaming runs
additionally assert the full client-facing SSE frame shape
(`StreamShapeForAgent`) on every upstream.

### Skip list

Known gateway defects are registered **once**, in protocoltest's
`skipSourceScenarios` (the matrix reads it directly; replay derives its skips
via `KnownDefectReason` + the agent's source protocol). Each entry is a
**real defect**, not a test artifact — fixing one is a one-line deletion in
one place. **Currently empty** — every Tier A cell and every replay run is in
the cross-product.

The one entry this list ever carried, `openai_responses|tool_use` (+
streaming variant), turned out not to be a gateway defect at all: the
harness's own OpenAI stream assembly (`assembleFromEvents`, `testenv.go`)
fell back from the Responses assembler to the Chat assembler whenever there
was no text content, which discarded the tool calls of a tool-call-only
Responses stream. Fixed there; both the matrix cells and every
`codex/tool_use` replay run are back in the cross-product.

**Use it for:** exercising the real gateway pipeline (rules, dispatch, vmodel
short-circuit) across every agent × scenario × upstream — fast and hermetic.

---

## Tier C — `agent`

Spawns a **real agent CLI** (`claude`, `codex`, `opencode`) as a subprocess and
points it at an in-process gateway. This is the only tier that exercises the
agent's own request construction, auth headers, and output parsing.

```
   ┌──────────────┐   spawn    ┌────────────────────────────┐
   │   harness    ├───────────▶│  agent CLI  (claude/codex/  │
   │   agent cmd  │            │             opencode)      │
   └──────┬───────┘            └─────────────┬──────────────┘
          │ writes env/config                │ HTTP
          │ (internalagent.BuildClaudeCodeEnv,│
          │  BuildOpenCodeConfig, …)          ▼
          │                    ┌────────────────────────────┐
          └───────────────────▶│   in-process gateway       │
                               │                            │
                               │   --mock     → virtual      │
                               │   --providers→ real provider│
                               └────────────────────────────┘
```

Two mutually-exclusive modes:

- `--mock` — virtual-model mode: gateway wired to an in-process mock upstream
  serving the shared text scenario. Exercises protocol translation + rule
  matching with zero external calls. Success requires more than a zero exit
  code: the CLI's output must contain the mock's fixed answer
  (`protocoltest.VirtualMockAnswerMarker`), so a CLI that prints an error yet
  exits cleanly is a FAIL.
- `--providers <file>` — real-provider mode: for every provider×model in the YAML,
  spins an isolated gateway, binds the built-in rule to that provider, and runs
  the agent CLI against it.

Agent argument also accepts `batch` — runs every supported agent in sequence,
continues past failures, exits non-zero if any failed.

### Persistence & resume

`--resume` is a boolean flag; no value is needed. Existing `--resume ""`
invocations still work, but the empty positional argument is unnecessary.

- Per-row results append to `harness-summary.csv` (flushed immediately, so
  partial progress survives Ctrl-C / crashes).
- Full prompt + output go to markdown files under `harness-output/`, named
  `<output_id>-<entry>.md` with the full UUID from the CSV. Filenames are
  sanitized and bounded without splitting Unicode characters.
- Summary/output write errors fail the command. Existing CSVs must have the
  current header and a complete final line before appending; older column
  layouts remain readable by
  resume helpers, but use a new `--summary` path for new runs.
- `--resume` skips every `(agent, entry)` already recorded in the summary.
- `--only-failing` re-runs only `(agent, entry)` pairs whose latest recorded
  row is `FAIL`/`TIMEOUT` — real-provider mode only, mutually exclusive with
  `--resume` (summary is append-only either way; read the latest row per key).
- `--timeout` caps each agent invocation (default `2m`; `0` disables). On
  timeout the child is killed and the row is recorded as `TIMEOUT`.

The local `tests/harness-baseline.sh` wrapper reuses `.tmp/harness/latest`
for `--resume` / `--only-failing`. Fresh runs get a unique directory. Its
`--extra` accepts whitespace-separated arguments, without shell evaluation or
quote expansion; paths supplied via `--real` / `HARNESS_BIN` preserve spaces.

### Agent config

Per-agent configuration is built by the production helpers:
`internal/agent` for Claude Code / OpenCode and
`internal/config.RenderCodexConfigTOML` for Codex. Codex's self-hosted provider sets
`requires_openai_auth = true`, so its isolated `auth.json` token is sent in
`Authorization: Bearer ...`. This uses the gateway token and requires no
OpenAI/ChatGPT account. The child also receives that token as `OPENAI_API_KEY`
to override any key inherited from the calling shell.

With Codex installed, run the authenticated mock regression (including an
incorrect inherited API key) without any real provider credentials:

```bash
HARNESS_CODEX_E2E=1 go test ./cli/harness -run '^TestCodexAgentMockAuthorization$' -v
```

**Use it for:** final compatibility validation against real CLIs and real
providers.

---

## Tier LB — `lb`

Simulates **load-balancing dynamics** — tier selection, mid-request failover, the breaker (trip + *timed*
recovery), and affinity stickiness / re-pinning — over a **request sequence** against programmable fake
upstreams. It runs the real `ServiceSelector.Select → dispatchWithPriorityFailover` path with a
deterministic breaker clock, so recovery is exercised without sleeping.

```bash
./harness lb --example cascade        # cascade | flat | grid | single | regression | ratelimit | authflip | crossmodel | halfopen | degrade | inactive | noeviction | withintier | multiaffinity
./harness lb --file scenario.yaml     # your own shape
./harness lb --example grid --table   # compact table instead of the default graph
./harness lb --example grid --json    # machine-readable trace
```

### Output

The default is a pencil graph — per request, the failover hops plus a state line (each svc's breaker/health
+ the affinity pin), so the trip, health exclusion, and pin movement are visible step by step:

```
#3  s1   openai/gpt-5.4 ✗500  →  openai/gpt-5.5 ✓200   →  client=200
       state: openai/gpt-5.4=open/unhealthy   openai/gpt-5.5=closed/healthy   pin=openai/gpt-5.4
#4  s1   openai/gpt-5.5 ✓200   →  client=200
       state: openai/gpt-5.4=open/unhealthy   openai/gpt-5.5=closed/healthy   pin=openai/gpt-5.5
```

`--table` gives a compact one-line-per-request form; `--json` the same data structurally. The engine
(`internal/server.LBSimulator`) is shared with the Go scenario tests, so the CLI and CI assert the same thing.

### HTTP status semantics

The fault scripts are status codes, and the sim classifies them into the **two
production feedback channels** exactly as a real request would (mirroring
`Server.reportHealthStatus` + the breaker recorder), so the *special* codes
behave faithfully:

| status | failover (real loop) | breaker | health monitor |
|--------|----------------------|---------|----------------|
| 2xx | commit | success | `ReportSuccess` |
| 429 | retry | failure | **rate-limited** (unhealthy for a window) |
| 500/502/503/504 | retry | failure | error (3-strike) |
| 401/403 | **terminal** | failure | **auth — immediately unhealthy** |
| 400/404/other | **terminal** | failure | error (3-strike) |

So a single **429** or **401/403** marks the service unhealthy on the *first* hit (health channel) and skips
it next request — distinct from the breaker's 3-strike trip; `final health` / JSON `final_health` show it.
Try `--example ratelimit` (429 → skipped → recovers) and `--example authflip` (401 → terminal + excluded).

### Cross-model failover and strict affinity TTL

Two behaviours the sim also models faithfully, matching recent fixes on the routing path:

- **Cross-model failover** — when tiers carry different models, a failover hop dispatches the *fallback's own*
  model, not the primary's. `--example crossmodel` shows it in the attempt column (`openai/gpt-5.4 → anthropic/claude-opus`).
- **Strict affinity TTL** — a lock expires exactly at `LockedAt + affinity_secs`; an in-window request is
  honored but does **not** extend it. The affinity TTL rides the same fake clock as the breaker/health
  (one `advance` moves all three), so the Go scenario suite asserts expiry-and-re-lock deterministically.

### Self-check (`expect`)

Built-in examples include an optional `expect` block that self-checks expected outcomes after the program runs. On mismatch, the CLI exits non-zero — useful for CI and for validating user `--file` scenarios. Fields (all optional):

- `final_status` — last request's `FinalStatus`
- `attempts` — last request's `Attempts` (exact, in order)
- `attempts_contain` / `attempts_exclude` — set membership checks
- `pin` / `pins` — final affinity pin (single-session or per-session)
- `breaker` / `health` — final snapshot subsets
- `distinct_first_attempts` — set of first-attempt serviceIDs across ALL request steps (within-tier load sharing)

All 14 built-in examples self-verify. The `expect` block is also available in `--file` scenarios, so users can self-check their own rules.

### Within-tier sub-tactic

The `tier` tactic supports a `within_tier_tactic` field (`random` by default) to choose how load is shared among services in the same tier. `--example withintier` demonstrates it with `random`, asserting that both top-tier peers appear as first attempts across 20 requests.

### Scenario file

A small YAML describes the rule *shape*, per-service fault scripts, and a program
of requests / clock-advances (see `testdata/lb/cascade.yaml`):

```yaml
rule_uuid: cascade
tactic: tier                 # tier | random
within_tier_tactic: random   # optional: within-tier sub-tactic (default: random); tier tactic only
affinity_secs: 1800          # 0 = off
services:
  - { provider: openai, model: gpt-5.4, tier: 0 }
  - { provider: openai, model: gpt-5.5, tier: 1 }
faults:                      # serviceID -> per-call status program
  # Shorthand: a bare status list. The last entry repeats once exhausted.
  openai/gpt-5.5: [200]
  # Structured form (same engine, vmodel.Sequence): `repeat` compacts runs and
  # `on_exhaust` picks loop | clamp (default, = last entry repeats) | fail.
  # The block below is equivalent to [500, 500, 500, 200].
  openai/gpt-5.4:
    steps:
      - { status: 500, repeat: 3 }
      - { status: 200 }
    on_exhaust: clamp
seed_pin: { session: s1, provider: anthropic, model: claude-sonnet }   # optional: pre-lock a stale pin
expect:                      # optional: self-check assertions (all fields optional)
  final_status: 200
  attempts: [openai/gpt-5.4]
  pin: openai/gpt-5.4
  breaker: { openai/gpt-5.4: closed, openai/gpt-5.5: closed }
program:
  - { request: s1 }          # request on session s1 (omit/"" = no affinity)
  - { advance: 31s }         # move the breaker clock forward
```

The shapes map to the **"Rule config shapes" taxonomy** in
`.design/tier-routing.md` (Single / Flat / Cascade / Grid). The
**G1 horizontal-tactic breaker-blind gap** documented there is now resolved,
and the fix is on the simulated path here for free: `lb` drives the real
`routing.ServiceSelector.Select` (see the intro above), so horizontal tactics
(random/token) get the same breaker-aware two-phase walk production does,
with no separate harness-side change needed.

**Use it for:** reproducing a customer's rule shape + outage pattern and watching
exactly how routing, failover, the breaker, and affinity behave over a sequence.

---

## Tier Duo — `duo`

> Design rationale, fidelity ledger, and observation contract:
> [`.design/harness-duo.md`](../../.design/harness-duo.md)

Two full tingly-box instances as **separate server processes**, verified
end-to-end over **real HTTP**: `tb2` (the gateway under test) routes
anthropic-scenario rules to `tb1`'s production vmodel endpoints, and the
harness drives Claude-Code-shaped conversations (megabytes of context per
turn) through tb2's protocol-conversion paths.

```
                 harness (parent process — drives requests, never measured)
                    │
                    │ Anthropic v1/beta stream          per-instance sampling
                    ▼                                   /api/v1/debug/{memstats,pprof/heap}
   ┌──────────────────────────────┐    real HTTP    ┌──────────────────────────────┐
   │  tb2  (gateway under test)   ├────────────────▶│  tb1  (vmodel upstream)      │
   │  own process, server.Start() │                 │  own process, server.Start() │
   └──────────────────────────────┘                 └──────────────────────────────┘
```

Each instance is booted through the full production path (`server.Start`:
background refreshers, config watcher, production `http.Server` timeouts) by
re-executing the harness binary itself, and — because each has its own Go
runtime — memory is observed **per instance** over the production
`/api/v1/debug/memstats` + `/api/v1/debug/pprof/heap` endpoints. A retention
slope therefore attributes directly: tb2 slope → gateway/conversion path,
tb1 slope → vmodel serving path. (The same endpoints work against any live
deployment for incident diagnosis.)

Both duo and trio compare response text exactly against a cached direct-upstream
baseline, preserving whitespace, Unicode and order. This runs for stream and
nonstream functional checks, every memory/burst request, and trio load requests.
A structurally valid response with altered, missing or duplicated text fails.
Baseline calls occur before measured load / during memory warmup. Web Tool streams
include the first-round explanation plus final text; nonstream checks final text.

Every anthropic-source route the vmodel can back is wired:

| route                 | client protocol         | upstream protocol         | Web Tool round | tb1 endpoint                          |
|-----------------------|-------------------------|---------------------------|----------------|---------------------------------------|
| `beta-to-chat`        | Anthropic Beta Messages | OpenAI Chat Completions   | no             | `/virtual/openai/v1/chat/completions` |
| `beta-to-responses`   | Anthropic Beta Messages | OpenAI Responses          | no             | `/virtual/openai/v1/responses`        |
| `beta-to-anthropic`   | Anthropic Beta Messages | Anthropic Messages        | no             | `/virtual/anthropic/v1/messages`      |
| `v1-to-chat`          | Anthropic v1 Messages   | OpenAI Chat Completions   | no             | `/virtual/openai/v1/chat/completions` |
| `v1-to-responses`     | Anthropic v1 Messages   | OpenAI Responses          | no             | `/virtual/openai/v1/responses`        |
| `v1-to-anthropic`     | Anthropic v1 Messages   | Anthropic Messages        | no             | `/virtual/anthropic/v1/messages`      |
| `beta-to-anthropic-web` | Anthropic Beta Messages | Anthropic Messages      | yes            | `/virtual/anthropic/v1/messages`      |
| `v1-to-anthropic-web` | Anthropic v1 Messages   | Anthropic Messages        | yes            | `/virtual/anthropic/v1/messages`      |

Route names read `<client>-to-<upstream>`. The `-web` routes run a Server
Tool round per request (see `.design/harness-duo.md` §5a).

(The Google target is deliberately not covered — the vmodel surface skips it
for now.)

Every non-web route also has a **`-slow` backpressure variant** (e.g.
`beta-to-chat-slow`): tb1 answers from a slow/large stream vmodel
(`--stream-kb` KB over roughly 2×`--stream-ms` wall time) while the harness
reads the SSE body slowly (`--read-delay-ms` between reads), so buffering
and pinning under real TCP backpressure — invisible with instant mock
responses — are on the measured path.

Three phases, all on by default:

- **Functional** — SSE event shape (`message_start` … `message_stop`),
  assembled content, `stop_reason`, usage propagation, and the non-streaming
  response body.
- **Memory** — per instance: allocation churn per request, **post-GC
  retention slope** across two sequential batches (a leak shows as a
  positive slope; transient spikes do not), peak live heap under a
  concurrent burst, and goroutine counts. This is the setup that pinned down
  #1255: 823 KB/request retained on the gateway before the fix, ~0.5 KB
  after. The run fails if **either instance's** slope exceeds
  `--max-slope-kb` (default 32). Default routes: `beta-to-chat` (fast) +
  `beta-to-chat-slow` (backpressure), `v1-to-anthropic` and
  `v1-to-anthropic-web` (the Anthropic SDK upstream, plain and with a Web
  Tool round). `--timeline-dir` writes each route's heap/RSS timeline as CSV.
- **Usage** (multi-hop, #3017) — its own chain of `--hops` tb processes
  (default 3) in front of a mock provider that reports cache reads **and**
  cache writes:

  ```
  client ──Anthropic v1/beta──▶ hop1 ──link──▶ hop2 ──link──▶ hop3 ──provider──▶ mock
  ```

  Routes read `<client>-to-<link>-to-<provider>` (`beta-to-chat-to-anthropic`
  = Claude Code beta client, hops talk OpenAI Chat to each other, the last
  hop talks Anthropic to the provider); link and provider are each `chat`,
  `responses` or `anthropic`, 18 routes in all. Per route, one streaming and
  one non-streaming request; the client's Anthropic usage and **every hop's
  usage record** (`/api/v1/usage/records`: input, output, cache read, cache
  write) must equal the mock's numbers. With 3 hops the middle one is a pure
  passthrough of the link format, which a 2-hop chain never exercises.
  `--usage-routes` picks routes, `--skip-usage` skips the phase. Without
  functional and memory phases (`--skip-func --skip-memory`) the tb1+tb2
  pair is not booted at all.

```bash
./harness duo                                   # functional: all routes; memory: the four default routes
./harness duo --mem-routes all                  # memory slope on every fast route
./harness duo --mem-routes beta-to-chat-slow --stream-kb 1024 --stream-ms 2000 --read-delay-ms 50   # heavy backpressure
./harness duo --routes beta-to-responses,v1-to-responses --skip-memory
./harness duo --body-mb 4 --batch 30            # heavier sweep
./harness duo --skip-func --profile-dir /tmp    # memory only, write per-instance pprof heap profiles
go tool pprof -top -inuse_space /tmp/duo-beta-to-chat-tb2-final.pb.gz
./harness duo --skip-func --skip-memory         # usage only: 3 hops × 18 routes, seconds once built
./harness duo --skip-func --skip-memory --hops 5 --usage-routes beta-to-chat-to-chat -v
./harness duo --json                            # machine-readable report
./harness duo -v                                # relay both children's server logs
```

The engine lives in `internal/protocoltest/duo*.go` and is shared with the
`TestDuoFunctional` / `TestDuoUsageChain` /
`TestDuoWriteTimeoutSurvivesClearedDeadline` Go tests (whose
`TestMain` re-executes the test binary as the child servers), so CI guards
the same per-instance slope threshold.

### Scheduled memory check

[`memory.yml`](../../.github/workflows/memory.yml) runs every night at 04:47
UTC+8 on `main` (skipped when `main` has not moved since the last green
scheduled run), on manual dispatch, and on PRs that change the workflow or its
scripts. Mock upstreams only (tb1's vmodels and the DeepSeek fixture), so no
model spend. Two parallel jobs; on a cold Go cache the duo job takes ~8
minutes (half of it the build, ~3.7 minutes the four routes) and the test job
~4:

| job | runs | fails when |
|---|---|---|
| Duo memory phase | `harness duo --skip-func --batch 30 --json --timeline-dir out --profile-dir out` over the default memory routes (2 MB bodies) | either instance's slope on any route > 32 KB/request |
| Trio memory phase (same job, runs after) | `harness trio --skip-func --skip-load --timeline-dir out/trio --profile-dir out/trio` (beta-to-chat-to-chat and its `-slow` variant) | any of the three instances' slope > 32 KB/request |

The former Duo memory Go tests (`TestDuoMemoryRegression`, `TestDuoAnthropicMemoryRegression`, `TestDuoBackpressure`) and `TestTrioMemoryRegression` were removed: the harness phases above cover the same routes with larger bodies and batches.

Margins: healthy routes measure 0–10 KB/request (tb2) and the #2899 pin
measured 2050 (`v1-to-anthropic`) and 4116 (`v1-to-anthropic-web`) KB/request,
so the threshold sits ~3× over the noise and ~60× under the leak. Each
post-GC checkpoint takes the lower of two forced-GC samples 1.1 s apart: a
request the instance is still finishing when the checkpoint fires otherwise
counts as one retained body (±90 KB/request on an 8-request batch on a
loaded runner).

A scheduled failure opens an issue titled *Scheduled memory regression check
is failing* (or comments on the open one); the next green scheduled run
comments and closes it. Every run uploads artifacts for 14 days, so a green
run is the baseline for a red one:

- `duo-memory/summary.md` — one row per route: tb1 and tb2 KB/request kept,
  verdict, tb2 churn, burst peak and RSS (also in the run's step summary).
- `duo-memory/report.json` — the full `--json` report, timeline included.
- `duo-memory/duo-<route>-timeline.csv` — heap and RSS every 250 ms plus the
  post-GC checkpoints (`post_gc=true`).
- `duo-memory/duo-<route>-<tb1|tb2>-{baseline,final}.pb.gz` — heap profiles.
- `duo-memory-go-test/` — the test log and its profiles.

Reading a failure:

1. Which instance and route: the summary row marked **LEAK**. tb2 is the
   gateway (conversion, routing, logging, trace store), tb1 the vmodel
   upstream. A slope near one body per request (2048 KB for 2 MB bodies;
   double on `-web`, which makes two upstream calls) is a per-request pin of
   the request body. A few hundred KB on only one run, gone on a rerun, is
   noise; dispatch the workflow again to tell.
2. Retention or a stuck request: in the timeline CSV, the `post_gc=true`
   rows climb by batch (staircase) for a pin; a climbing RSS with a flat heap
   points outside the Go heap (tb2's `tb2_child_rss_mb` is the `mcp-builtin`
   subprocess on `-web` routes).
3. What holds it: diff the final heap against the baseline, and against a
   green run's final profile of the same route:

   ```bash
   go tool pprof -top -inuse_space -diff_base duo-v1-to-anthropic-tb2-baseline.pb.gz duo-v1-to-anthropic-tb2-final.pb.gz
   ```

   Then look for the store that keeps it past the request (span store, log
   rings, caches holding a substring of a parsed body: see the case studies
   in `.design/harness-duo.md` §4).
4. Reproduce locally with the same settings and an isolated `HOME`:
   `HOME=$(mktemp -d) ./harness duo --skip-func --batch 30 --mem-routes <route> --profile-dir out --timeline-dir out`.

Dispatch inputs `mem-routes`, `batch` and `body-mb` override the defaults
(e.g. `mem-routes=all` for a wider sweep).

## Tier Routing — `routing`

> Design rationale and trace-surface contract:
> [`.design/harness-duo.md`](../../.design/harness-duo.md) §"Routing scenarios"

Smart-routing e2e verification on the duo topology. Each scenario is a rule
shape (base services + smart-routing partitions) plus a request program;
rules are created through **tb2's production rule API** — the same path a
user's configuration takes — and every decision is asserted on two
independent surfaces:

- **wire level** — tb1 hosts a pool of service-identity vmodels
  (`duo-svc-a` … `duo-svc-f`), each answering with its own marker, so which
  service a request landed on is read directly from the response body;
- **explanation level** — tb2's `/api/v1/requests/:id` timeline joins the
  `smartrouting` evaluation trace by the harness-supplied `X-Request-Id`;
  the engine asserts `outcome`, the matched partition description, and the
  final `routed_model` — the same surface a user debugging their routing
  config reads.

```bash
./harness routing                      # all built-in scenarios
./harness routing --list               # catalog with descriptions
./harness routing --scenarios pipeline-health-before-smart-routing,pipeline-smart-routing-before-affinity,pipeline-affinity-before-load-balancer,pipeline-smart-routing-before-load-balancer
./harness routing --file my-rules.yaml # user-defined scenarios (see testdata/routing/example.yaml)
./harness routing --json               # machine-readable report
```

Built-ins cover the smart-routing position catalog (token, thinking,
context_user, model, time_range, agent.claude_code), **first-match ordering**,
and four explicit pipeline invariants: **health before smart-routing**,
**smart-routing before affinity**, **affinity before load-balancer**, and
**smart-routing before load-balancer**. Each pipeline scenario asserts the
opt-in debug routing source and exact evaluated-stage path in addition to the
wire responder and smart-routing timeline. Time-range windows are built
relative to the wall clock — hours-wide margins, no clock seam needed.

Semantics worth knowing when authoring scenarios:

- When **no partition matches**, the LB falls back to the **union** of base
  + partition services, so `expect.svc` is only deterministic for matched
  requests; miss requests assert `outcome: no_match` on the trace instead.
- Pipeline expectations can assert `source`, `selected_model`, and the exact
  ordered `stages`. `svc` remains the independent final wire responder, so a
  failover scenario can distinguish the initially selected service from the
  service that ultimately answered.
- `service_ttft` / `service_capacity` (stats-driven, pass on empty data)
  and `proxy_vision` (processor-bearing bypass op) are not covered yet.

**Use it for:** answering "given this rule config and this request shape,
where does the request go and why" — machine-checked, over the full
pipeline (rule API → extraction → smart stage → affinity → LB → conversion
→ upstream).

## Three-instance deployment — `trio`

`trio` runs the common deployment as **three independent full server processes**:

```text
request driver → client TB → mid TB → upstream TB /virtual (deterministic vmodel)
                 TB3         TB2      TB1
```

Both forwarding TBs run the real routing, authentication and conversion pipeline.
The upstream TB serves the same production virtual-model endpoints as `duo`.
The driver is outside all measured heaps. This topology is distinct from the
existing `duo --hops=3` usage-only chain: functional, load and memory phases
here all use the same three running instances.

Routes are `<v1|beta>-to-<link>-to-<upstream>`: the Anthropic client surface,
client-TB→mid-TB protocol, and mid-TB→upstream-TB protocol. Both links independently
select `chat`, `responses` or `anthropic`, giving **18 fast paths** and 18
`-slow` backpressure variants. `all` selects the fast paths. For example,
`beta-to-chat-to-responses` exercises Anthropic beta → Chat → Responses →
the upstream vmodel, with the response converted back through both gateways.

```bash
go build -o harness ./cli/harness
./harness trio                              # function + load + memory
./harness trio --skip-memory --json          # CI-safe function + load
./harness trio --skip-memory --load-routes=all
./harness trio --skip-func --skip-memory --rounds=100 --workers=8 --per-worker=20
./harness trio --skip-func --skip-load \
  --mem-routes=beta-to-chat-to-responses-slow \
  --profile-dir=artifacts/heap --timeline-dir=artifacts/timeline
```

- **Function:** stream frame shape, finish reason and usage, plus nonstream
  usage, and exact reconstructed text equality against a direct upstream
  baseline in both modes. Duo uses the same content checks.
- **Performance/stability:** a warmup followed by repeated concurrent rounds on
  the same processes. Each request must fully drain and pass the stream
  assertions and exact content comparison; HTTP errors, corrupted/truncated
  streams and read failures count as
  failures, with no driver retry. Report each round's success count, successful
  requests/sec, end-to-end p50/p95/p99 and wire TTFB p95. TTFB can precede the first
  content token. Worker concurrency defaults to 4, 5 requests each, over 3 rounds;
  use `--load-routes`, `--workers`, `--per-worker`, `--rounds` to extend a soak.
  Any failure fails the command. `--max-p95-ms` optionally adds a latency gate;
  default 0 reports timing without enforcing a machine-dependent budget.
- **Memory:** warmup, two sequential batches and a concurrent burst. Each TB has
  its own post-GC retention slope, allocation churn, heap/RSS peak, goroutine
  counts, heap profiles and timeline. Any TB exceeding `--max-slope-kb` (default
  32 KB/request) fails. Slow routes use `--stream-kb`, `--stream-ms` and
  `--read-delay-ms` to apply upstream delay and downstream read pressure.

JSON names the role URLs explicitly; memory retains the duo schema with
`tb1.instance=upstream`, `tb2.instance=mid`, `tb3.instance=client`. CSV adds
`tb3_heap_mb,tb3_rss_mb`. Profile files use `duo-<route>-<role>-*.pb.gz` through
the shared memory engine. Output directories are created automatically.

CI includes `trio-functional-load` with all 18 functional/load routes and two
short load rounds, no timing budget and no memory slope gate. Memory thresholds
remain a local/dedicated-runner check (`TestTrioMemoryRegression`); shared-runner
noise should not gate latency or retention. The hermetic vmodel measures gateway
overhead and resource retention; live-provider behavior, tool rounds, multimodal
payloads, process restart recovery and cancellation are separate coverage axes.

## Agent reference

| agent      | API style          | gateway endpoint                  | built-in rule UUID  | RequestModel       |
|------------|--------------------|-----------------------------------|---------------------|--------------------|
| `claude`   | `anthropic`        | `/tingly/claude_code/v1/messages` | `builtin:claude_code:cc`   | `tingly/cc`        |
| `codex`    | `openai` (Responses)| `/tingly/codex/v1/responses`      | `builtin:codex:default`    | `tingly-codex`     |
| `opencode` | `anthropic`        | `/tingly/opencode/v1/messages`    | `builtin:opencode:default` | `tingly-opencode`  |

---

## Code map

```
cli/harness/
  main.go            Kong CLI root: version / matrix / agent / replay / lb /
                     duo / trio / routing / provider / init-config
  matrix.go          Tier A command — wraps protocoltest.Matrix
  matrix_definitions.go  --config: definition files → matrix scenarios
  replay.go          Tier B command — fixture replay, upstream selection
  duo.go             Tier Duo command — wraps protocoltest.DuoEnv (function +
                     per-instance memory) and protocoltest.DuoChain (multi-hop
                     usage); child mode via MaybeRunDuoServe in main.go
  trio.go            Three-instance function, load/stability and memory command
  routing.go         Tier Routing command — smart-routing scenarios on the duo
                     topology (built-ins, --file YAML, wire + trace assertions)
  duo_report.go      shared duo-topology CLI scaffolding (boot line, check
                     blocks, JSON/PASS/exit)
  testdata/routing/  example user-defined routing scenario YAML
  agent.go           Tier C command — flags, mode selection, resume/only-failing
  agent_mock.go      Tier C --mock mode: one run against the VirtualServer upstream
  agent_batch.go     Tier C `batch`: every agent in sequence, one summary
  agent_exec.go      Tier C agent CLI drivers (claude/codex/opencode), timeout
  agent_real.go      Tier C real-provider mode: config iteration, per-entry runs
  lb.go              Tier LB command — load-balancing scenario simulator
  lb_schema.go       lb scenario YAML schema (faults, services, program steps)
  lb_expect.go       lb self-check: the `expect` block evaluated against the outcome
  lb_render.go       lb trace output: pencil graph, table
                     (engine: internal/server.LBSimulator; shapes per
                     .design/tier-routing.md)
  testdata/lb/       sample LB scenario YAML files
  config.go          init-config: generates providers.yaml from provider templates
                     (Claude Code emitted as an oauth_token entry)
  summary.go         CSV summary persistence / resume bookkeeping
  output.go          full prompt+output markdown file writer
  output_writer.go   table / JSON result rendering
  testdata/fixtures/ embedded replay fixtures, grouped by API style
    anthropic/        text.json, tool_use.json, streaming_text.json
    openai_responses/ text.json, tool_use.json, streaming_text.json

internal/protocoltest/   shared engine used by all tiers
  matrix.go          Tier A cross-product engine + skipSourceScenarios (the
                     known-defect registry; replay reads it via KnownDefectReason)
  testenv.go         TestEnv + gatewayCore (the shared single-process env
                     skeleton) + dispatch (real-HTTP send for both modes)
  agent_env.go       AgentTestEnv: built on gatewayCore + SetupAgent / SetupVModelAgent
  replay.go          SetupVirtualAgentScenario, ReplayFixture, stream-shape
                     assertions (AnthropicStreamShape / ResponsesStreamShape)
  aliases.go         re-exports of the check/scenario foundation (the canonical
                     Assertion library and Scenario fixtures live in
                     vmodel/benchmark/{check,scenario})
  real_model.go      providers.yaml parsing for --upstream=real / --providers
  duo.go             Tier Duo parent: routes, child spawning, request driving
  duo_serve.go       Tier Duo child: full server boot + gateway/vmodel seeding
  trio.go            Three-instance boot and 18 × fast/slow route wiring
  trio_load.go       Validated concurrent streams, latency/TTFB and throughput
  duo_content.go     Shared duo/trio upstream baselines and exact text checks
  duo_checks.go      Tier Duo functional phase
  duo_memory.go      Tier Duo memory phase (per-instance sampling over HTTP)
  duo_routing.go     Tier Routing engine: scenario model, rule-via-API seeding,
                     wire + smart_routing-trace assertions
  duo_routing_scenarios.go  built-in scenario catalog + YAML loader
```

---

## How the tiers share code

The commands are thin CLI shells over one engine (`internal/protocoltest`),
which itself consumes the shared check/scenario foundation:

```
   vmodel/benchmark/check      Assertion + RoundTripResult — the ONE assertion
                               vocabulary (matrix, replay, duo functional)
   vmodel/benchmark/scenario   Scenario fixtures: mock responses + content
                               Assertions + upstream-independent Structural
                    ▲
                    │
   internal/protocoltest
     Matrix engine + known-defect registry   ◀── matrix (test + CLI, one path)
     gatewayCore → TestEnv / AgentTestEnv    ◀── matrix / replay / agent
     ReplayFixture / Setup* / stream shapes  ◀── replay
     DuoEnv (two or three processes) + DuoCheck ◀── duo / trio / routing
     RealModelEntry / providers.yaml         ◀── replay / agent
```

Notably, **replay reuses the matrix's `Scenario.Assertions`** for the
`virtual` upstream and `Scenario.Structural` elsewhere, and the duo
functional phase runs the same assertion library over its two-process
round trips — one vocabulary at every fidelity level.

---

## Planned work & known issues

Forward-looking work and open problems, focused mostly on Tier B (`replay`).

### Expand replay scenario coverage

Replay currently runs `text`, `tool_use`, `streaming_text`. Tier A's matrix
defines more scenarios that replay should also exercise through the real
gateway pipeline:

| scenario             | matrix `Scenario` ctor          | fixture work needed                  |
|----------------------|----------------------------------|--------------------------------------|
| `tool_result`        | `ToolResultScenario()`          | multi-block fixture w/ `tool_result` |
| `thinking`           | `ThinkingScenario()`            | fixture w/ thinking enabled          |
| `multi_turn`         | `MultiTurnScenario()`           | fixture w/ assistant+user history    |
| `streaming_tool_use` | `StreamingToolUseScenario()`    | streaming fixture, tool-call assert  |
| `error`              | `ErrorScenario()`               | fixture that should 4xx; assert it   |

Each new scenario needs:
1. an entry in `replayScenarios` (matrix scenario ctor + `defaultVModel` —
   both assertion tiers already live on the Scenario itself: content
   `Assertions` for the virtual upstream, upstream-independent `Structural`
   for vmodel/real),
2. a fixture per API style under `testdata/fixtures/<style>/<scenario>.json`,
3. an entry in `replayScenarioOrder`.

### Fixture capture mode

Fixtures under `testdata/fixtures/` are currently **hand-authored**. They
should be **captured from real agent CLI runs** so they stay faithful to
what the CLIs actually send (headers, system blocks, metadata, tool schemas
drift over time).

Proposed: a `harness replay capture <agent> --scenario <name>` subcommand
that runs the Tier C agent path with request recording enabled, extracts the
raw gateway request body, and writes it to the right fixture path. This
makes fixture refresh a one-command operation when an agent CLI updates.
Open questions: design the capture flow (reuse Tier C's in-process gateway +
recorder), and decide whether captured fixtures are committed or
regenerated in CI.

### Broader upstream coverage

- `--upstream vmodel` currently uses `echo-model` (shared) and
  `web-search-example` (tool) for every scenario. Add per-scenario vmodel
  IDs that exercise more of the vmodel registry (thinking models,
  multi-block responses).
- `--upstream real`: allow running **all** runnable config entries, not just
  `firstRunnableEntry`, so replay can sweep a provider matrix the way
  `agent --providers` does.

### Known issue: full single-process test run can exhaust file descriptors

Originally reproduced via `go test -tags e2e ./internal/protocoltest/` when
that command still ran the full pair × scenario × mode matrix as ~1500
`TestEnv`s in one go-test process — that entry point no longer exists (broad
matrix execution now lives only in the CLI; see [CI](#ci) above and
`.design/harness-matrix.md` §4), so this exact repro no longer applies as
originally described. The underlying leak is still unverified as fixed, so
re-derive a repro against the current `go test ./internal/protocoltest/...`
suite (smaller today, but still many `TestEnv`s across
content_shapes/cache_controls/cache_prefix/vendor/duo/routing/failover)
before closing this out, or drive `--batch` through
`cli/harness matrix --mode=all` at a low `ulimit -n` instead.

Evidence from an fd probe (one `TestEnv`, `/proc/self/fd`): an env holds ~8
db fds; `Config.CloseStores()` (closes the store-manager and provider-model
gorm pools) returns no error but releases only the provider-model
connection — the store-manager pool's `tingly.db` connections stay open
after `sql.DB.Close`, i.e. they are held in-use somewhere in the init path
(`Migrate` / `InsertDefaultRule` / `HydrateRules` are the suspects), and the
guardrails `ProtectedCredentialStore` pool (`guardrails.db`, opened by
`server.NewServer`) has no close path at all.

Open items:
- Audit the store-manager query paths for whatever keeps connections
  checked out (leaked `Rows` / `Tx` / prepared stmt), so `CloseStores`
  actually drains the pool.
- Give `ProtectedCredentialStore` a `Close` and call it on server teardown.
- **Done when:** the fd probe shows 0 remaining fds after `TestEnv.Close`,
  and `go test ./internal/protocoltest/...` (full package, one process)
  passes at `ulimit -n 4096`.

### Antigravity protocol conversion

Run the Responses → Google single-hop matrix (shared conversion layer):

```sh
go build -o /tmp/harness ./cli/harness
/tmp/harness matrix --mode=single --source openai_responses --target google
```

Run the dedicated local Antigravity transport test:

```sh
/tmp/harness matrix --mode=antigravity
/tmp/harness matrix --mode=antigravity --streaming
```

The dedicated mode drives the real gateway, OAuth-provider client selection,
Google SDK and Antigravity request/response envelope against a loopback
fixture with synthetic credentials. It checks parallel function calls in
one response, out-of-order results replayed in the next Responses request,
call IDs versus item IDs, finish events and usage delivered after the finish
marker. Both streaming modes are covered; no live account is required.
The mode is included in `--mode=all`. Google's API is not an inbound
two-hop gateway endpoint; the existing idempotent and transitive chains do
not imply a Google-native inbound route.
