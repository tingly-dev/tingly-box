# CI workflows: agent notes

See [`.design/ci.md`](../../.design/ci.md) for which workflow runs when and why (PR = frontend, plus the cheap repo-wide `verify-repo.yml` on every PR; Go and harness run daily; releases gate on the full harness).

## Run the checks locally before merging

The check logic lives in [`script/ci/checks/`](../../script/ci/README.md), one script per check, and the workflows call those scripts. Before merging, run the checks for what you touched instead of waiting on GitHub:

```bash
script/ci/run changed            # the checks whose paths this branch touches (vs origin/main), quick mode
script/ci/run changed --full     # the same checks the way CI runs them (no go test -short, every vitest file)
script/ci/run list               # all checks; run any by name: script/ci/run go-projects frontend-lint
```

The Daily checks (Go builds and tests, catalog, IM harness) never run on a PR, so `script/ci/run changed` is the only pre-merge signal for Go changes. New check logic goes into a `script/ci/checks/<name>.sh` that the workflow calls, not into a `run:` block; keep checkout, toolchains, caches, `sudo apt`, secrets, matrices and artifacts in the YAML, and list the script and `script/ci/lib.sh` in the workflow's `paths`.

## Lint the workflows

**After any change under `.github/workflows/` or `.github/actions/`, lint with actionlint before committing, and keep it clean.** YAML parsing alone misses bad `needs`, wrong `with:` inputs, expression errors and shell mistakes.

```bash
script/ci/run ci-lint     # pinned actionlint + shellcheck (downloaded on first use)
```

It runs `SHELLCHECK_OPTS=--severity=warning actionlint -color=false .github/workflows/*.yml` and `shellcheck` over `.github/scripts/*.sh` and `script/ci/`. With `shellcheck` on PATH, actionlint also checks the shell in every `run:`; without it that part is silently skipped (the script always provides it). `verify-ci.yml` runs the same script on PRs that touch `.github/` or `script/ci/`.

Lint only `workflows/*.yml` (actionlint reads `actions/*/action.yml` as workflows and rejects them). For non-trivial shell in a step, run it locally against a stub `gh` or real release assets first; e.g. `file` output wording differs from what you expect.

## Rules that bite

- Never `! cmd` as an assertion: `set -e` ignores a negated command, so it never fails the step. Use `if cmd; then exit 1; fi`.
- Never put quotes inside a variable that is expanded unquoted (`TAGS="-tags 'x'"`): the quotes reach the program literally.
- Shell shared by several steps or jobs goes in a script, not copy-pasted `run:` blocks: check logic in `script/ci/checks/`, workflow-only helpers (that need `gh`, npm publishing or `GITHUB_*`) in `.github/scripts/` (shellcheck-able, testable against a stub `npm`/`gh`).
- A job `needs:` a job that may be skipped (e.g. `frontend` when `orchestrated`) needs an explicit status check (`if: ${{ !failure() && !cancelled() }}`, or `!cancelled() && needs.x.result == 'success'`), and so does every job downstream of it: a skipped ancestor fails the default `success()`.
- A called workflow's job permissions can only narrow its caller's: grant write scopes on the `uses:` job (see `release.yml`).
- `npm.yml` is bound to npm Trusted Publishing by its file name (no environment on the npm side). Do not rename it. Its approval gate is the `production` environment; only a `vX.Y.Z-rcN` tag published to dist-tag `rc` runs in the reviewer-less `npm-rc` environment instead.
