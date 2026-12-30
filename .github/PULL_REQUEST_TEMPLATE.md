<!--
Default: ≤ 15 lines including headings and blank lines — Summary ≤ 2 sentences
(problem → outcome), Key Changes ≤ 5 one-line bullets, at most one optional
section (`## Notes`, only for rollout/compat concerns). Do not restate the diff
or list files; one fact, one place, nothing repeats the title.

Optional `## Why`, between Summary and Key Changes: only when the change has a
clear reason or intent a reviewer cannot see from the diff. State the motivation
and trade-off in ≤ 3 lines without repeating Summary; omit it otherwise. It adds
to the line limits above and does not count as an optional section.

Exception: a wire-protocol or schema migration, a security/permission boundary,
a public API or CLI break, or behavior a reviewer cannot verify from the diff
may add `## Details` for the semantics the diff cannot show (≤ 30 lines total,
at most two optional sections). Put rationale, alternatives and long tables in
a `.design/` doc and link it.

Nothing above `## Summary`, and nothing after the body: no requester note,
thread / session links, `---` rule, badge or hidden marker. These HTML comments
are guidance for filling the template in, not output.
Title (GitHub field): type(scope): description. Put `Fixes #n` at the end of
Summary only when the PR closes an issue.

Example (replace with your own):

## Summary
`open` waited a fixed 30s, so slow-but-healthy servers failed and dying ones passed. Readiness is now a classified state machine.
## Why
A longer timeout would only move the failure; distinct states let `open` say why a server is not ready, at the cost of a probe per second.
## Key Changes
- **Probe states**: unreachable, not-ready and wrong-instance ports are now distinct.
- **Timeout**: `--start-timeout` / `$TINGLY_BOX_START_TIMEOUT`, default 60s.
-->

## Summary
<!-- problem → outcome -->

## Key Changes
<!-- one behavior change per bullet -->
