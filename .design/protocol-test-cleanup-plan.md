# Protocol test cleanup plan (`internal/protocol/...` + `internal/protocoltest/...`)

Status: **revision 4 — PR 1 (#3528) and PR 3 implemented; PR 2 dropped.** Decisions 3 and 7 approved as recommended (§4); lint and the
`-short` gate change are **deferred** until after the three PRs are measured. Every change must stay human-reviewable:
small mechanical edits, commits split by kind, new infrastructure as small as possible.

**PR 2 dropped (user decision).** Reading the code showed its premises were wrong: the layered upstream already exists
(`benchmark.NewModelServer()` = `virtualserver` + capture middleware; `NewServer(inner)` wraps any handler), so
`vmodeltest.NewUpstream` would add nothing; Google on `virtualserver` needs a new vmodel→Google renderer (~200+ lines,
over the 300-line glue budget once the matrix is adapted); and `bridge_matrix` / `bridge_equivalence` / `ir_roundtrip` /
`roundtrip` test different layers (bridge vs transform chain, direct vs IR pipeline, gateway), so merging them would lose
assertions. The standard upstream is therefore `NewModelServer()` + `NewScenarioServer()` (see test-infrastructure.md).

**PR 3 as done:** Duo/Trio memory and backpressure tests left `go test` (the harness phases cover the same routes with
larger bodies; `memory.yml` now also runs `harness trio --skip-func --skip-load` and drops its Go-test job);
`TestTrioFunctionalAndLoad` became `TestTrioSmoke`; table-driven compaction only where the near-duplicates share a type
(V1-vs-Beta pairs need different SDK types and stay separate).

Corrections found while implementing PR 1 (the earlier text above is otherwise kept as written):
- `protocol/test/benchmark_test.go` holds real Go benchmarks, not an empty file; it stays.
- The `*-project` temp-dir leak is already fixed on main (`gatewayCore.rootDir`); the ~1285 leftovers were from a stale
  base. No `TempConfigDir` helper is needed.
- `protocol/test/provider_model_e2e_test.go` did not compile with the `e2e` tag (SDK `Role`/`Content` fields gone) and
  one case asserted stale behaviour (Haiku keeps thinking; the model has no thinking dialect). It is now
  `transform/provider_models_test.go`, runs by default, and both are fixed.
- Of the 5 live-key tests in `protocol`, the chat→responses ones were already ported by #3524; the rest are ported
  as vmodel `*_VModelEnvelope` tests or deleted (no vmodel reasoning support, so the thinking live test has no replacement).
- The three inline `stream/*_golden` cases are left inline in PR 1 (moving them is not a mechanical change). Research done on `main` @ ba3e3d03d (2027-01-01).
Goal (from the user): re-examine all tests in both trees and reorganise / merge / delete /
speed up, using **VModel** (`vmodel/`, `virtualserver.NewService()`) as the standard in-process upstream.

How the numbers below were obtained: `go test -count=1 -json` (no `-race`, not `-short`) on
`./internal/protocol/...` and `./internal/protocoltest/...`. The ~445 s `-race` figure is the
user's/CI's earlier measurement and was **not re-measured**. Duplication claims below come from
file/func names and targeted reading, not from diffing assertions — each merge PR must confirm
with a coverage diff (see "Verification rule").

## 1. Inventory

| | files | `Test*` funcs | lines | executed cases (pass) |
|---|---|---|---|---|
| `internal/protocol/...` (24 pkgs) | 150 | 855 | 35.6k | 1703 (plus ~0 skips except live-key ones) |
| `internal/protocoltest/` (1 pkg, + 23.7k lines of non-test harness code) | 54 | 170 | 6.8k | 2042 |

### 1.1 `internal/protocol` by package

| pkg | funcs / lines | covers | fixtures |
|---|---|---|---|
| `request` | 132 / 7.3k | request transforms between every protocol pair, cache_control, images, thinking, tool repair | hand-written Go structs/JSON, many small table tests |
| `stream` | 127 / 6.8k | stream converters (OpenAI↔Anthropic↔Responses↔Google), passthrough, wire events, TTFT, teardown | hand-written SSE/iterators, 3 `*_golden_test.go` (inline goldens), 2 `*_vmodel_e2e_test.go` (vmodel) |
| `transform` | 165 / 4.8k | transform chain, vendor/consistency/thinking/tool-block transforms | Go structs; `fullchain`, `chain`, `vendor`, `consistency` overlap in setup |
| `ops` | 100 / 3.1k | per-vendor request/response ops (deepseek, gemini, kimi, nvidia, cursor, claude-code) | hand JSON; cursor-compat uses `testdata/cursor_compat` golden + `-update` |
| `assembler` (+`streamemit`) | 89 / 2.3k | stream → final-message assemblers | hand-written events |
| `nonstream` | 37 / 1.8k | non-stream response converters | hand-written |
| `stage` (+5 subpkgs) | 66 / 3.5k | Protocol Stage bridges, compose, upstream, toolround | `stage/upstream` uses httptest stubs; others in-memory |
| root `protocol` | 49 / 1.6k | context, loop, upstream error, gjson retention (heap measurement, 4.3 s) | hand-written |
| `token`, `usage`, `metaid`, `thinking`, `ids`, `sse`, `wire`, `toolnamespace` | ~70 / ~2.0k | leaf helpers | table tests |
| `test` | 22 / 1.3k | **no `_test` for CI**: `manual_test.go` (live Google key) + `provider_model_e2e_test.go` (`//go:build e2e`) + empty-ish `benchmark_test.go` | live key / build tag |

### 1.2 `internal/protocoltest` by group

| group | files | what | runtime (non-race, full) |
|---|---|---|---|
| Semantic matrix | `matrix_test`, `matrix_config_test`, `flag_paths_test`, `thinking_limits_test`, `idempotent_mechanism_test` | DefaultPairs × scenarios × stream/non-stream through a real gateway + `VirtualServer` (= `benchmark.Server`, **not** `virtualserver.Service`); 598 + 201 + 141 + 93 cases. `flag_paths`/`thinking_limits` skip in `-short` | tens of s (parallel) |
| In-memory bridge/IR | `bridge_matrix`, `bridge_equivalence`, `ir_roundtrip` (540 lines) | Protocol Stage bridges in memory (no gateway); IR round trips | few s |
| Round-trip/wire e2e | `roundtrip`, `golden`, `content_shapes`, `response_model`, `response_retention`, `cache_*`, `claude_passthrough`, `vendor_transforms`, `google_*`, `xai_responses`, `qoder_anthropic`, `usage_record`, `compaction_state`, `limits_e2e` | named wire expectations per feature | s each |
| Web tools | `native_websearch` (398), `native_websearch_golden`, `server_webtools_e2e`, `guardrails*`, `mcp_*`, `toolround_*memory` | server-tool loops | ~1–3 s each |
| Duo/Trio (load + memory) | `duo_*`, `trio_test` | real gateway under load, memory slope, backpressure. **`duo_test`, `trio_test` skip in `-short`** | **the bulk**: DuoAnthropicMemory 34.8 s, DuoMemory 24.9 s, TrioFunctionalAndLoad 18.6 s, DuoBackpressure 14.3 s, TrioMemory 11.9 s, DuoFunctional 7.1 s ≈ 112 of 157 s |
| Clients/agents | `client_subprocess`, `agent_oauth`, `agent_real`, `virtual_client*`, `virtual_server*` | SDK/CLI drivers, tests of the harness itself | <1–4 s |
| Externally gated | `real_claude_websearch` (needs `TB_REAL_CLAUDE=1`), `codex_completion_e2e` (needs `TINGLY_CODEX_BIN`) | real CLIs | skipped in CI |

Harness code (non-test) in `protocoltest` is 23.7k lines — 3.5× the test code — and is shared with
`cli/harness` and `script/ci/checks/harness-*.sh` (`harness-trio`, `harness-duo-usage`, …). Same
scenarios therefore run up to three times: `go test`, harness CLI `matrix`, and harness CI jobs.

### 1.3 Measured runtime (this machine, non-race)

- `internal/protocol/...`: **6.6 s** total, of which 4.4 s is one test (`TestCopyingBodyDoesNotReduceRetention`,
  heap measurement, already `-short`-gated). Not a runtime problem; the problem there is structure.
- `internal/protocoltest`: **157 s** (one package, so it is also the critical path for `go-root`).
  Under `-race` the user saw ~445 s (≈2.8×). Six Duo/Trio tests are ~70 % of it; everything else is ~45 s.
- Skipped in a plain run: 8 live-key tests in `protocol` (`TestAnthropicNonStreamRequest`, 2× `protocol/test`,
  `TestHandleAnthropicToOpenAIStreamResponse`, 2× chat→responses stream, 2× `TestOpenAIChatToAnthropicStream*`),
  plus `TestRealClaudeWebSearch`, `TestCodexResponsesCompletionE2E`. None ever runs in CI.
- `go-root.sh` runs `go test -race -short` on affected packages, so Duo/Trio/flag_paths/thinking_limits are
  **not** in the PR gate; they run via harness workflows only (`harness-pr.yml`, `harness-matrix.yml`).

## 2. Problems found

1. **Live-key tests that never run** (8 above + `protocol/test/manual_test.go`). They hard-code
   `model := ""` in two of them (`TestOpenAIChatToAnthropicStream` sets `model := ""` then skips when
   empty — it can *never* run even with a key). Dead code. Each has a vmodel-covered sibling or can get one
   (#3524 did this for usage ordering: `*_vmodel_e2e_test.go`).
2. **Tests of nothing / build-tag-only**: `protocol/test/provider_model_e2e_test.go` (20 funcs, `e2e` tag,
   never built in CI; only `transform/e2e_test.go` is run by `Taskfile` `-run TestE2E`). Its name says
   "e2e" but it is a transform-chain unit test with a provider host; it overlaps `transform/fullchain_test.go`
   and `transform/vendor_test.go`. `protocol/test/benchmark_test.go` has 0 `Test` funcs.
3. **Two different "mock providers"**: `protocoltest.VirtualServer` wraps `vmodel/benchmark.Server`
   (scenario responder), whereas `protocol/stream/*_vmodel_e2e_test.go`, and `stage/upstream` each build their
   own server (`virtualserver.NewService()` or hand httptest). Each ad-hoc one re-implements `closeNotifyRecorder`
   (4 copies: `protocol/loop_test.go`, `stream/openai_to_anthropic_test.go`, `protocolserver`, `server`).
4. **Duplicated coverage (to verify per PR)**:
   - Same transform asserted at three levels: `request/*` (func), `transform/*` (chain), `protocoltest` matrix
     (gateway). e.g. Anthropic↔Responses: `request/anthropic_to_responses_test`, `request/openai_responses_to_anthropic_test`,
     `stream/anthropic_beta_to_openai_responses_golden_test`, `protocoltest` matrix + `bridge_matrix` +
     `ir_roundtrip` + `bridge_equivalence`. `bridge_matrix`/`bridge_equivalence`/`ir_roundtrip` are three
     in-memory pair×scenario loops in one package with separate skip logic.
   - Vendor (deepseek/kimi/nvidia/gemini) checks live in `ops/`, `transform/vendor_test` (941 lines),
     `request/*deepseek*`, `protocol/test/provider_model_e2e`, `protocoltest/vendor_transforms`.
   - `transform/`: `chain_test` (547) / `fullchain_test` (689) / `consistency_test` (445) / `vendor_test` each
     define their own context constructor (`newFullChainContext` …).
   - `protocoltest/roundtrip_test.go` (10 named tests) mostly duplicates what `TestMatrixSingle` already exercises.
5. **Slow**: Duo/Trio memory/load tests (≈112 s of 157 s) — by design (they drive real request volume to measure
   heap slope); cause is request count, not I/O. They are correctly skipped in `-short`, but are also
   run by harness jobs (`harness-trio`), i.e. twice. `TestCopyingBodyDoesNotReduceRetention` 4.3 s for a 3-line intent.
6. **Flaky-prone patterns**: ~1285 leftover `*-project` dirs in the thread TMPDIR (`pv-env-*-project`, `duo-*-project`)
   — `TestEnv` makes a sibling `<config dir>-project` beside `t.TempDir()` config dirs and nothing removes it
   (known pitfall, memory `test-config-dir-project-sibling`; since #3446 go-root fails on leftovers).
   Two-minute-scale heap-slope assertions depend on machine load. `time.Sleep` in tests: only 2 occurrences — fine.
   Global mutable `knownGaps` map (written at init; read-only later — OK but untyped).
7. **Goldens**: `-update` exists in 3 places, each with its own `flag.Bool("update")` and README text
   (`protocoltest/golden_test.go`, `native_websearch_golden_test.go` — same package, *one* flag — and
   `ops/request_openai_cursor_compat_golden_test.go`). The three `stream/*_golden_test.go` files keep goldens
   inline in Go with **no** regeneration tooling. 44 files under `testdata`; no single doc on policy.
8. **Stale/misleading**: `test-infrastructure.md` still says protocoltest `VirtualServer` is its own thing, while
   it is now a thin wrapper over `benchmark.Server`; `protocol/test/` package name "test" says nothing;
   `nonstream_test.go` compares a "legacy" helper to the "pure" one — verify the legacy function still has callers;
   `protocoltest` skip messages like "run via `harness matrix --mode=flag_paths`" are correct but make the
   combination suites invisible to the PR gate.
9. **Table-test opportunities**: `request/` has 132 funcs in 7.3k lines (many `TestX_CaseN` of identical shape);
   `ops/request_openai_*` (deepseek/gemini/kimi/nvidia/extensions) are parallel structures; `transform/vendor*`.
10. **Missing coverage** (pair × stream/non-stream × tools): the matrix covers `DefaultPairs()` × `AllScenarios()`,
    but (a) it does not run in `-short`/PR gate for flag_paths and thinking_limits; (b) Google as *upstream* in
    tool-loop and Duo is missing (noted in memory: duo chain lacks Google/tool-loop); (c) mid-stream error /
    truncation per pair exists only for a few pairs (`roundtrip` 3 tests) rather than as matrix scenarios;
    (d) stream converters (`stream/`) are tested on hand-built iterators, never against a real SDK stream of a
    wire-accurate server except 3 vmodel tests.

## 3. VModel's fit

What it already does (from `vmodel/README.md`, `.design/vmodel*.md`, and code):
- Protocol-compliant **Anthropic (v1+beta), OpenAI Chat, OpenAI Responses** endpoints, streaming + non-stream;
  defaults `virtual-gpt-4`, `virtual-claude-3`, `echo-model`; text, tool calls (`ask-user-question`, …),
  reasoning, usage shapes (`RegisterStreamTestMocks`: prompt/completion/cache/reasoning usage).
- Error catalog: `RegisterErrorMocks` / `RegisterExtendedErrorMocks` / `RegisterAllErrorMocks`
  (pre-content 429/500, mid-stream close/event, 401/403/5xx/400), plus `error_injection.go` and `sequence` models
  (ordered responses for retry/failover), `script`, recorded responses, `spec.Definition` YAML/JSON loader.
- Standalone listener (`tb vmodel`, random port, `/healthz`), `vmodel/vmodeltest` client, `vmodel/benchmark`
  scenario server with request capture + endpoint hit counters (this is what `protocoltest` uses), `capture`.
- Harness link: `protocoltest.VirtualServer` → `benchmark.Server`; `cli/harness matrix --config vmodel/testdata/unified.yaml`;
  `script/ci/checks/harness-*.sh` run via `go run ./cli/harness …` against the same server.

Gaps to fill (each must be added *outside* `RegisterDefaults`, per the README registration discipline):
1. **Google generateContent** endpoint in `virtualserver` (`vmodel/benchmark` and the standalone `vmodel/spec` runtime serve Google; the production
   `virtualserver.Service` handlers do not — grep-level finding, confirm in phase 5). Needed to make Google a first-class pair member.
2. **One upstream for tests**: unify `benchmark.Server` (scenario-driven, captures requests) and
   `virtualserver.Service` (model-driven). Proposal: `vmodel/vmodeltest.NewUpstream(t, opts...)` that mounts the
   `virtualserver` handlers **plus** request capture/hit counting, and can load `protocoltest.Scenario` as
   `spec.Definition` — one helper, returns `BaseURL(protocol)`, `Requests()`, `Hits()`.
3. **Scenario ↔ Definition parity**: a scenario library (text, tool call, parallel tool calls, thinking+signature,
   image, cache-usage, truncated `max_tokens`, mid-stream error, pre-stream error) expressed once as `spec.Definition`
   and consumed by both `go test` and harness CLI.
4. **Wire-fidelity sentinels**: usage-chunk after `finish_reason` (done in #3524), `[DONE]` framing, `response.completed`
   ordering for Responses, Anthropic `message_delta` usage — make these named vmodel behaviours, not test-local code.
5. **Deterministic clock/ids** option, so goldens need no scrubbing.

## 4. Two design discussions

### 4.1 Single in-process upstream: `virtualserver.Service` vs `benchmark.Server`

Facts (read from code): `benchmark.Server` (`vmodel/benchmark/server.go`, `scenario_responder.go`, `capture.go`) is a
test bench: pluggable responders, **request capture + per-endpoint hit counters**, serves Anthropic/Chat/Responses/**Google**,
driven by `scenario.Scenario` (which already implements `vmodel.VirtualModel`). `benchmark.LocalServer` already wraps
`virtualserver.Service`. `virtualserver.Service` is the production `/virtual/*` handler set (`handler.go` 725 lines,
`handler_responses.go`, errors/sequences/decisions) with **no capture and no Google**; it imports `internal/protocol`,
`internal/typ`, `internal/decision` (i.e. it *is* production code).

| | `virtualserver.Service` | `benchmark.Server` |
|---|---|---|
| Wire fidelity | best: same code users hit; fixes land once | scenario-driven builders; fidelity depends on `MockResponseBuilder`s (905 lines of builtins) |
| Capabilities | models, errors, sequences, scripts, decisions, Responses surface | scenarios, Google, capture, hit counts, in-process transport |
| Request capture | none (tests only see the response) | yes — needed by every gateway e2e test (“what did the gateway forward?”) |
| Coupling to prod | tied to prod handler; a prod change can move a test (arguably good: drift is caught) | none |
| Migration cost | adding capture = a small middleware; adding Google = one more handler | protocoltest already on it (cost 0); `stream/`, `stage/upstream` tests must move |

**Recommendation: one helper, layered — not either/or.** `vmodeltest.NewUpstream(t, opts...)` = `virtualserver` handlers
(canonical wire behaviour, incl. the new Google routes) behind a **capture/hit-count middleware** (lifted from
`benchmark/capture.go`, which stays the implementation), serving `scenario.Scenario` and named vmodels from the same registry.
`benchmark.Server` keeps only load/bench use (`benchmark/bench.go`, `client.go`). Reasons: wire fidelity has a single owner;
capture is cheap to add as middleware and is the only thing `benchmark` has that `virtualserver` lacks; `Scenario` is already a
`VirtualModel`, so no scenario rewrite. Risk: prod handler behaviour drifting under tests — mitigated by the matrix
running both directions (it is what already catches #1255-style regressions). Decide-by-measurement fallback: if adapting
scenario mocks onto `virtualserver` needs >~300 lines of glue, stop and keep `benchmark.Server` as the upstream and only
share the helper API (`NewUpstream` signature is the same either way).

### 4.2 Where the scenario library lives

Correction to revision 1: it is **already** in `vmodel/benchmark/scenario` (`scenario.go` 401 + `builtins.go` 905 lines,
depends only on `vmodel` + `benchmark/check`); `protocoltest/aliases.go` just re-exports it, and `vmodel/spec`
(`catalog.go`, `definition.go`, `runtime.go`) already imports it. So the real options are:

| | `vmodel/spec` | `protocoltest` | stay in `vmodel/benchmark/scenario` (recommended) |
|---|---|---|---|
| Dependency direction | spec imports scenario today → moving scenarios into spec inverts/loops | harness CLI, vmodel YAML and `spec` would import an `internal` package that pulls in the whole gateway (`internal/server`, config, guardrails) | scenario → vmodel+check only; everyone (spec, protocoltest, cli/harness, `stream/` tests) depends downward |
| Harness CLI / YAML reuse | good for data | poor (heavy import, cycles with `cli/harness`) | good; YAML reuses via `spec.Definition` already |
| Test-only vs shipped | spec is shipped (tb vmodel) — Go assertion closures don’t belong | test-only, correct | already mixed: `builtins` is test-only data but in a shipped module; acceptable since linker drops it, but assertions stay out of spec |
| Go assertions | can’t be YAML | fine | fine |

**Recommendation: do not move it.** Keep the library in `vmodel/benchmark/scenario`; split by content: response *data*
(text/tool/thinking/usage/error shapes) is expressible as `spec.Definition` and is the part the harness/YAML share;
*assertions* stay Go next to the scenario. New scenarios (parallel tools, truncation, mid-stream error, Google tool loop)
are added there. `protocoltest` keeps only gateway-specific scenarios (web tools, guardrails). If the user wants a clearer
name, `git mv` to `vmodel/scenario` is a possible follow-up, not part of this work.

## 5. Target structure (after all PRs)

```
internal/protocol/**          unit tests only: hand-built inputs, table-driven; no network, env, or skip.
internal/protocoltest/        e2e only: TestEnv (gateway) + vmodeltest.NewUpstream.
   matrix_*                   one pair x scenario x stream matrix (absorbs bridge_matrix, bridge_equivalence,
                              ir_roundtrip, most of roundtrip). -short = core scenarios {text, tool, error} x all pairs.
   feature_*                  named wire features (web tools, cache, thinking, failover, usage), table tests.
   (live)  //go:build live    real claude/codex/key tests. The only place env-gated tests may live.
   Duo/Trio load+memory       no longer `go test`: run by `cli/harness` (duo/trio modes) + existing harness-* CI checks.
internal/protocoltest/testkit  ClosingRecorder, Golden (single -update flag), TempConfigDir (cleans `-project` sibling).
vmodel/vmodeltest             NewUpstream (virtualserver + capture + Google + deterministic ids/clock).
vmodel/benchmark/scenario     scenario library (unchanged location).
```

Golden policy: goldens only for wire output (SSE/JSON); one `testkit.Golden(t, name, got)`, one `-update` flag (plus
`UPDATE_GOLDEN=1`), files in the owning package’s `testdata/` with a README naming the regen command; no inline goldens >20 lines.

## 6. Delivery: 3 PRs (order matters; each independently mergeable and green)

### PR 1 — Foundations, dead-test removal, conventions lint  (low risk)
Scope
- `testkit`: `ClosingRecorder` (replaces the 4 copies), `Golden` (replaces 3 `-update` flags; move the 3 inline `stream/*_golden`
  cases to `testdata/`), `TempConfigDir` that also removes the `<dir>-project` sibling (+ `TestMain` leak check in `protocoltest`).
- Live-key tests: port those with unique assertions to vmodel (candidates from reading: chat→responses stream tests,
  anthropic→openai stream; pattern = #3524); delete the rest. Delete `protocol/test/manual_test.go` and empty `benchmark_test.go`;
  move `provider_model_e2e_test.go` + `transform/e2e_test.go` into `transform/` as normal tests (drop the `e2e` tag and the
  Taskfile `-tags=e2e` line), deduping against `vendor_test`/`fullchain_test`.
- New check `script/ci/checks/go-test-conventions.sh` (+ entry in `script/ci/README.md`, `.design/ci.md`, path filter) — rules in §7.
- Docs: `.design/test-infrastructure.md` (fix stale VirtualServer text, testing conventions section), this doc status.
Verification: case-name + per-package coverage diff vs a baseline recorded first (`go test -json`, `-coverprofile`; stored in `.research/`);
`script/ci/run changed`; after a full `protocoltest` run no `*-project` leftovers in TMPDIR (was ~1285).
Impact: −~2.3k lines (dead live tests ≈0.8k, `protocol/test` ≈1.3k, dedupe), +~0.4k (testkit, lint). Runtime ≈ unchanged.

### PR 2 — vmodel as the standard upstream + matrix merge  (highest risk)
Scope
- `vmodeltest.NewUpstream` on `virtualserver` + capture middleware; **Google routes added to `virtualserver`** (user-approved);
  deterministic id/clock option. Fallback rule in §4.1 if glue is too large.
- `protocoltest.VirtualServer` becomes a thin wrapper (API kept for `cli/harness` and harness CI scripts), then migrate
  `stream/*_vmodel_e2e_test.go` and `stage/upstream` onto `NewUpstream`.
- Merge `bridge_matrix` / `bridge_equivalence` / `ir_roundtrip` / most of `roundtrip` into the one matrix; add missing scenarios
  (parallel tools, truncation, mid-stream error per pair, Google tool loop, Google in Duo routing) to `vmodel/benchmark/scenario`.
- Tighten lint: httptest-stub rule goes from warn to error, with an allowlist file for tests that need hand stubs on purpose.
- Docs: `.design/vmodel.md` (“standard test upstream”), `vmodel/README.md` (Google routes, registration discipline unchanged —
  test-only fixtures stay out of `RegisterDefaults`).
Verification: `go run ./cli/harness matrix` report before/after identical for existing cases; every removed case mapped to a matrix case
(listed in the PR); `script/ci/run changed` incl. harness checks; `-short` PR-gate time measured.
Impact: −~0.8k lines tests, +~0.8k (upstream, scenarios) ⇒ ≈0 net; harness code shrinks later (two mock stacks → one).
Runtime: matrix subset joins `-short`: +10–20 s expected (decision 5 default below); full `protocoltest` ≈ unchanged.

### PR 3 — Load tests to harness, table-test compaction, final docs  (medium risk)
Scope
- Remove Duo/Trio memory/load/backpressure from `go test` (drop the `testing.Short` skip dance; the tests’ logic stays in
  `protocoltest` non-test code which `cli/harness` already calls); keep one cheap functional Duo + Trio smoke in default `go test`.
  Confirm `harness-trio.sh` / `harness-duo-usage.sh` (and the workflows) cover every test removed — add a harness mode for any that
  are not (e.g. Anthropic memory regression #2899, write-timeout, backpressure).
- Table-test compaction, one package at a time inside this PR (commits per package): `request/`, `ops/request_openai_*`,
  `transform/vendor*`, `transform/{chain,fullchain,consistency}` shared context helper.
- Add per-test runtime budget check (no test >5 s in `-short` without allowlist) to the conventions lint.
- Docs: `.design/test-infrastructure.md` final, CI docs for the harness ownership of load tests.
Verification: per-package coverage ≥ baseline; case-name diff; harness jobs green on the PR; timings re-measured (`-race` too).
Impact: −~1.5–2.5k lines. Runtime: full `protocoltest` 157 s → ~45 s; `-race` ≈ 445 s → ~130 s (estimate from the 2.8× ratio, re-measure).

Whole effort: ≈ −3k to −4k lines of tests (7–9 %), −~110 s non-race runtime, one mock-upstream stack.

## 7. Convention lint (`script/ci/checks/go-test-conventions.sh`)

Scope: `internal/protocol/**`, `internal/protocoltest/**` (extend to `vmodel/**` later). Failing rules, each with a one-line message
pointing to this doc; an allowlist file `script/ci/test-conventions.allow` for justified exceptions (each with a reason).
1. **No live keys outside `live`:** `_test.go` files that read `*_API_KEY`/`*_MODEL`/`TB_REAL_*`/`TINGLY_*_BIN` via `os.Getenv`/`LookupEnv`,
   or `t.Skip` on an env var, must carry `//go:build live`. (`live` tests never run in default CI; they are listed by a `task` entry.)
2. **Only allowed build tags:** `live` (and `load` if PR 3 needs one); `e2e` and other tags are errors.
3. **Goldens via testkit:** `flag.Bool("update"` allowed only in `testkit`; `testdata/` dirs must have a README with the regen command.
4. **Shared helpers:** no `type closeNotifyRecorder`, no duplicated `newTestContext`-style helpers defined outside `testkit` (name denylist).
5. **vmodel upstream:** `httptest.NewServer` in those trees must use `vmodeltest.NewUpstream`, or the file is in the allowlist (warn in PR 1, error in PR 2).
6. **No temp-dir leaks:** no `os.MkdirTemp`/`os.TempDir`/literal `/tmp` in tests (use `t.TempDir()` / `testkit.TempConfigDir`);
   `protocoltest` `TestMain` fails if `*-project` siblings remain.
7. **Runtime budget (PR 3):** `go test -short -json` run on the two trees; a single test >5 s without an allowlist entry fails.
8. **No skip-forever tests:** `t.Skip` unconditional or on a constant-empty variable (e.g. `model := ""`) is an error.
Implementation: grep/awk checks in the script (fast, no Go parse needed); rule 6’s leak check and rule 7’s budget run as part of
the existing Go test pass. Registered in `script/ci/run` and `.design/ci.md` like the other checks, following `script/ci/README.md`.

## 8. Decisions (recorded)

| # | decision | source |
|---|---|---|
| 1 | port live-key tests with unique assertions to vmodel, delete the rest | user |
| 2 | Duo/Trio load/memory out of `go test`; `cli/harness` owns them | user |
| 3 | layered upstream: `virtualserver` handlers + capture (recommended §4.1) | **pending user** |
| 4 | Google endpoints added to `virtualserver` | user |
| 5 | PR-gate `-short` may grow **≤20 s** to include core matrix (default proposed by me; user did not answer — if PR 2 measures more, shrink the subset rather than exceed) | **default, unconfirmed** |
| 6 | table-test compaction included (PR 3) | user |
| 7 | scenario library stays in `vmodel/benchmark/scenario` (recommended §4.2) | **pending user** |
