# Test cleanup wave 2 — twelve modules

Follows [`protocol-test-cleanup-plan.md`](./protocol-test-cleanup-plan.md) (wave 1: `internal/protocol`, `internal/protocoltest`,
merged as #3528/#3529/#3531). Same rules: every change human-reviewable (small mechanical diffs, commits split by kind,
per-commit line counts in the PR), no new lint or gate until the whole effort is measured, conventions in
[`test-infrastructure.md`](./test-infrastructure.md).

## Survey (main @ 5e6579780, this machine, no `-race`)

| module | files / funcs / lines | go test | coverage | notes |
|---|---|---|---|---|
| decision | 2 / 8 / 109 | <0.1 s | 81.9% | fine |
| forwarding | 0 / 0 / 0 | – | 0.0% own (exercised via servertest/protocoltest) | 4 source files, no tests of its own |
| guardrails | 12 / 53 / 1.6k | 0.9 s | 25.5% (`pipeline` 13.2, `mutate` 34.1; `adapter`, `configsource`, `utils` 0) | largest coverage gap |
| imagestore | 1 / 4 / 208 | <0.1 s | 69.9% | fine |
| loadbalance | 3 / 53 / 1.4k | 0.1 s | 82.9% | 3 `time.Sleep` |
| protocol / protocoltest | wave 1 | | | done; `closeNotifyRecorder` alias still in 43 places |
| protocolserver | 61 / 306 / 10.0k | 7.8 s | 54.2% (`servertool` 23.8) | 2 tests skipped on an empty fixture, 1 live-key e2e, 6 local `closeNotifyRecorder` |
| server | 93 / 497 / 21.8k | **156 s** (package sum) | n/a | slow tests are `module/projects` Tingly harness tests (3–9 s each, scripted Claude CLI + python3); 9 `time.Sleep`; 4 local `closeNotifyRecorder`; env-gated `design_agent_browser`; `e2e`-tagged `wechat_qr` |
| servertest | 14 / 32 / 3.5k | 11 s | n/a | `TestAdaptorFeature` failed on main (SSE Content-Type charset) — fixed in its own PR; 4 sleeps |
| vision | 10 / 59 / 2.2k | 0.1 s | imagegen 49.7, visionproxy 64.2 | live e2e (`e2e` tag, `TINGLY_API_KEY`) |
| webtools | 7 / 61 / 1.5k | 2.9 s | 75–93% | DuckDuckGo live test is opt-in (`TB_LIVE_DUCKDUCKGO=1`), fine |

Skipped on a plain run: `TestBetaDecode`, `TestDecode` (protocolserver, fixture `anthropic_test.txt` is empty),
`TestE2E_OpenCodeModelTable_MatchesLiveUpstream` (`OPENCODE_API_KEY`), `TestDesignAgentBrowserServer` (needs a running server),
`TestLiveSearch` (opt-in).

## Direction (user, after the survey)

Cleanup and rationalisation first, not new coverage: track B is deferred. Work goes straight onto this PR, `server` and
`protocol`-related modules first (`protocolserver`, `server`, `servertest`), commits split by kind.

Done on this PR: the two empty-fixture decode tests and their fixture are replaced by `TestDecodeClaudeCodeCapture`, which
decodes the real Claude Code captures in `vmodel/examples/capture` into the beta/V1/gateway request types; OpenCode live e2e now `-tags live`;
`closeNotifyRecorder` in `protocolserver` and `server` is `testkit.ClosingRecorder`; the `e2e` tag on `server/module/imbot`
`wechat_qr_test.go` dropped (24 plain unit tests were never running). #3537 fixes the `servertest` SSE Content-Type failure.
Left on purpose: `TestDesignAgentBrowserServer` (a dev fixture server, not referenced from any script — needs a decision),
the 1.1 s `time.Sleep`s in `configapply/handler_workbuddy_test.go` (second-granular backup names; a fix needs a clock in
production code), and the `module/projects` harness tests (Projects area).

## Proposed PRs (independent, each off main; at most three tracks at a time)

Track A — dead, live and flaky tests
1. servertest: SSE Content-Type assertion (done, 1 line).
2. protocolserver: delete the two empty-fixture tests and the empty fixture; put the OpenCode live e2e behind `//go:build live`
   (or delete); replace the 6 local `closeNotifyRecorder` with `testkit.ClosingRecorder`.
3. server + protocol: same `ClosingRecorder` swap (4 + the 43 aliases in `protocol` collapse to one import); `wechat_qr` `e2e` tag → `live`;
   decide the fate of `TestDesignAgentBrowserServer`.
4. vision: `e2e` tag test → `live`, keep the vmodel-based coverage (port what only the live test asserts).
5. sleeps: review `time.Sleep` in loadbalance (3), server (9), servertest (4): replace with polling/channels where it is a wait.

Track B — coverage gaps (each PR adds tests only, table-driven, vmodel upstream where a model is needed)
6. guardrails: `pipeline`, `mutate`, then `adapter`/`configsource`/`utils`.
7. protocolserver/servertool (23.8%) and forwarding (no tests).
8. vision/imagegen (49.7%).

Track C — speed
9. server `module/projects` Tingly harness tests: find what they share (process start per test?) and reuse it; measure first.

Verification per PR: test-name and coverage diff against a baseline taken first; merged coverage
(`script/ci/protocol-coverage.sh`) for anything that moves tests into the harness.

## Decisions for the user
- Parallelism: how many tracks may run at once (proposal: 2, each its own worktree/branch; subagents only if approved).
- Live-key tests in protocolserver/vision: tag `live` and keep, or delete? (proposal: `live` tag; delete where a vmodel test already asserts the same.)
- Coverage gaps: a target (e.g. guardrails `pipeline`/`mutate` ≥ 60%) or best effort per PR?
- `module/projects` speed (PR 9) sits in the Projects area: in scope?
