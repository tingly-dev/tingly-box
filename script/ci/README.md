# script/ci — the CI checks, runnable locally

Every check that CI runs as plain logic lives here as one script, and the
workflows call these same scripts. Run the one you need instead of waiting on
GitHub. Design and the full inventory: [`.design/ci.md`](../../.design/ci.md) → “本地跑 CI”.

```bash
script/ci/run list                 # every check and what it does
script/ci/run changed              # the checks this branch touches (vs origin/main), quick, 3 at a time
script/ci/run changed --full       # the same checks as CI runs them
script/ci/run frontend-lint go-projects -j 1
script/ci/run changed --dry-run    # print the commands only
script/ci/checks/go-sandbox.sh -h  # one check's help (its header comment)
```

`run` keeps going after a failure; `--stop` stops at the first one and kills
the checks still running. Each check can also be run directly:
`script/ci/checks/<name>.sh` (quick locally too; `CI_MODE=full` for full).

### After changing Go dependencies

```bash
script/ci/checks/go-deps.sh --fix   # update every internal module and sync go.work
script/ci/checks/go-license.sh --update # refresh notices when dependency versions change
script/ci/run go-deps              # check standalone tidy and workspace coverage
```

The script discovers tracked and new untracked `go.mod` files, excluding SDK
submodules and ignored directories, and checks that `go.work` lists them all.
Modules are processed in declared module-path order, independent of directory
names and the caller's locale, so command output is stable across machines.
`--fix` first repairs workspace membership, runs `GOWORK=off go mod tidy` in
every module, runs `go work sync`, then tidies each module again to complete
standalone checksums. It uses the repository's `go.work` even if `GOWORK` was
exported by another check. It does not upgrade dependencies to newer releases.
Review and commit the resulting manifests and checksums. Initialize the pinned
`libs/*` submodules before running it; `--dry-run` previews the update commands.
The default check is read-only, so it can run alongside other checks.
`verify-ci.yml` runs it before the license gate on dependency changes, and
`daily.yml` runs it every day, because a code-only change (removing an import)
can leave a module untidy without touching its `go.mod`. For the same reason
`run changed` picks it for any `*.go` change; with empty `libs/*` it skips.

`go-license.sh --update` sorts notices by module/package path inside its
generator with C-locale ordering before writing the rows. CI uses that same
generator for its freshness check; do not sort `THIRD_PARTY_NOTICES.md` manually.

### Quick and full

Locally `run` is quick unless `--full` is given; CI is always full (the
workflows call the checks with `CI` set, and `quick` in `lib.sh` is false
there). Quick mode changes four things and notes each in the summary:

| Check | Quick | Left for `--full` and CI |
|---|---|---|
| `go-root`, `go-projects`, `go-remote`, `go-sandbox`, `go-agentskills`, `go-agentboot`, `go-imbot`, `go-swagger`, `imbot-harness` | `go test -race -short` | tests that skip under `testing.Short()`, e.g. the Duo memory regressions (about 170 s of `go-root`) |
| `go-root`, `go-projects`, `go-remote`, `go-sandbox`, `go-agentskills`, `go-agentboot`, `go-ai`, `go-afk`, `go-imbot`, `go-swagger` | `go vet` / `go test` only the packages the change reaches (`go_packages`, below); none, and the check passes at once, when it reaches none | the module's other packages |
| `frontend-test`, `frontend-projects` | `vitest --changed <merge-base>`: only the test files that import a changed file | test files that import nothing changed. Vitest runs them all when a `package.json`, a vite/vitest config or a setup file changed, and the check does when `pnpm-lock.yaml` did |
| `frontend-typecheck`, `frontend-projects` | `tsc --incremental`, the build info in `CI_CACHE_DIR/tsbuildinfo/<worktree>/` | nothing (incremental tsc reports the same errors); the first run in a worktree is a full check |

Everything else (vet, builds, lint, the boundary checks, harnesses) is the same
in both modes. Quick compares with the merge-base of `CI_BASE` (default
`origin/main`; `run changed BASE` sets it) and runs every test file when there
is none.

### Parallel, logs and the summary

Checks run `-j N` at a time (default 3, or `CI_JOBS`), the longest first (by the
time each took last run in this mode, kept in `CI_CACHE_DIR/durations/`; checks
with no recorded time go first); each one's output goes to its own log under
`$TMPDIR/tingly-box-ci.*/<name>.log`. Before they start, `run`
sets up what they share once (the Go workspace and the frontend install), so
parallel checks never install or fetch at the same time. A failed check's log
(its last 200 lines) is printed when it ends. `--dry-run` runs one check at a
time and prints every command. The run ends with a table:

```
━━ Summary: quick mode, -j 3, 3m05s
status   check                  time  note
ok       compile-cli             19s
skip     compile-gui              0s  gtk4 / webkitgtk-6.0 headers missing: apt install …
ok       go-root                160s  go test -short
FAIL     openapi-diff             2s  log: …/tingly-box-ci.Ab12Cd/openapi-diff.log
```

`run changed` prints, for each check it picks, the first changed file that
matched and the glob that took it in, so a surprising pick is easy to trace:

```
Selected by (first changed file → glob):
  go-root              internal/loadbalance/breaker.go → internal/*
  imbot-harness        internal/loadbalance/breaker.go → internal/*  (left out: go-root runs it too)
```

- **Docs don't run Go checks**: the Go checks' `# paths:` exclude `*.md`,
  `*/.design/*` and `*/.research/*` (AGENTS.md and CLAUDE.md included), except
  `internal/web/dist/*`, which the binary embeds.
- **Go checks test only the affected packages** (quick mode, `go_packages` in
  `lib.sh`): a changed file counts for its package (a file that is not Go, such
  as an embedded catalog JSON, for the nearest directory above it with Go
  files), and every package of the module whose code or tests import a changed
  package is in. A change of only `_test.go` files or `testdata/` counts for that
  package alone. One `go list -test ./...` per module (about 1 s warm). It falls
  back to `./...` with no merge-base, when a `go.mod`/`go.sum`/`go.work`,
  `.gitmodules` or `libs/*` changed, or when `go list` fails. The note column
  says which (`12 of 160 packages`, `no package affected by the change`).
- **Test-only changes don't build**: `compile-cli`, `compile-gui` and
  `openapi-diff` exclude `*_test.go` and `*/testdata/*` from their paths.
- **`# covered-by: CHECK`**: `changed` and `all` leave the check out when CHECK
  runs too (`imbot-harness`: `go-root`'s `go test ./...` already runs its tests).
  Checks named on the command line always run.
- **Frontend**: `frontend-test` runs the host's, `@tingly/ui`'s and the other
  packages' vitest files but not `@tingly/projects`'; `frontend-projects` runs
  those, and `run changed` picks it only for `frontend/packages/{projects,ui}/`
  and the workspace manifests (`package.json`, `pnpm-lock.yaml`,
  `pnpm-workspace.yaml`): the package imports nothing else from `frontend/`.
  CI's frontend job runs both, so it still runs every test once.

### Skipped is not failed

A check whose environment is missing on this machine (no gtk4 for
`compile-gui`; no docker, passwordless sudo or `libs/*` submodules for
`docker-smoke`; no `libs/*` submodules for `go-deps`; the bubblewrap suite skipped by `go-sandbox`) stops through
`skip` in `lib.sh`: exit 3, listed as `skip` with its reason in the summary,
and the run still passes. In CI (`CI` set) `skip` fails like `die`, since the
workflow installs what the check needs.

## Layout

| Path | What |
|---|---|
| `run` | Entry: `list`, `changed [BASE]`, `all`, or check names |
| `checks/<name>.sh` | One check. Line 2 is its summary; `# CI:` names the workflow job that runs it; `# paths:` the globs `run changed` matches (`*` crosses `/`, `!glob` excludes, a later glob takes a file back in); optional `# covered-by:` |
| `setup/frontend.sh` | `pnpm install --frozen-lockfile` + `pnpm gen:api`; the `setup-frontend` action runs it in CI, the frontend checks run it locally when `frontend/node_modules` is missing |
| `lib.sh` | Shared helpers: `x`/`xin` (print, then run unless `--dry-run`), `die`, `skip`, `note`, `quick` and the quick-mode flags (`go_short`, `vitest_scope`, `tsc_flags`), `workers_flag` / `worker_budget`, `vitest_shard` / `first_shard`, `go_workspace`, `isolate_home`, `no_tmp_leaks` (go-root fails when tests leave files in TMPDIR), `frontend_ready`, `tool`. `checks/ci-lib.sh` tests the runner and these helpers |

## Environment

| Variable | Effect |
|---|---|
| `CI` | Set by GitHub Actions. Errors become `::error::` annotations and nothing is fixed up |
| `CI_DRY_RUN=1` | Same as `--dry-run` |
| `CI_MODE=full` | Same as `--full`; quick is the local default, CI is always full |
| `CI_JOBS=N` | How many checks `run` runs at a time (default 3; `-j N` wins) |
| `CI_BASE` | The ref quick mode compares with (default `origin/main`) |
| `CI_WORKERS=N` | vitest `--maxWorkers`, exactly. Locally the default follows the host: half the cores the 1-minute load leaves free, split between the test checks `run` runs side by side, within 2..8 (noted in the summary). The tool's own default in CI |
| `CI_SHARD=K/N` | `frontend-test` / `frontend-projects`: run shard K of N of the vitest files (`--shard`); `frontend-projects` runs its typecheck and build in shard 1 only. `verify-frontend.yml` runs 2 shards of each as separate jobs |
| `CI_CACHE_DIR` | CI state only: downloaded tools, pinned `libs/*` copies, generated go.work and TypeScript build info. Default `${XDG_CACHE_HOME:-~/.cache}/tingly-box-ci` |
| `GOCACHE`, `GOMODCACHE`, `pnpm_config_store_dir` | Set these independently to override the Go build cache, Go module cache or pnpm store. Otherwise the tools use the host's settings, even when `CI_CACHE_DIR` is set. |
| `SANDBOX_CONFORMANCE=0` | `go-sandbox`: ok with a warning, instead of skipped, when the bubblewrap conformance suite skips |

## Local pitfalls the scripts handle

- **Empty `libs/*` submodules** (a fresh worktree): the Go checks fetch the
  pinned SDK commits into `CI_CACHE_DIR/libs` and point `GOWORK` at a generated
  go.work that replaces the SDKs with them. The worktree is not touched. In CI
  the checkout fetches the submodules instead. The generated go.work is the
  repo's with absolute paths and each `replace … => ./libs/<name>` rewritten
  to the pinned copy (one replace per module; a `./libs` replace with no pinned
  copy is an error). `go-workspace` tests this, also in `verify-ci.yml`.
- **`~/.tingly-box`**: the Go test checks, `catalog-check` and `openapi-diff`
  run with `HOME` set to a scratch dir (Go's caches and env file are kept), so
  nothing boots against your real data.
- **Busy machine**: the vitest worker count follows the free cores (2 on a
  saturated host, up to 8 on an idle one), shared when `frontend-test` and
  `frontend-projects` run side by side. If tests still time out, use `-j 1` or
  `CI_WORKERS=2`.
- **Symlinked `frontend/node_modules`**: warned about (vitest fails with
  “Denied ID”); run `script/ci/setup/frontend.sh` to install in the tree.
- **Go version**: a warning when the local Go differs from the go.work version CI uses.
- **Go cache inside the checkout**: a warning when `GOCACHE` or `GOMODCACHE`
  points into the worktree (a per-worktree copy nobody shares); use the host's
  shared cache instead (unset the override or correct it with `go env -w`).

`case-collisions` matches every path, so `run changed` always runs it (one
`git ls-files`, ~0.15s on the whole repo); `verify-repo.yml` runs it with
`--self-test` on every PR. Paths limit it: `checks/case-collisions.sh frontend/`.

## Not covered here

`compile-gui` needs `libgtk-4-dev libwebkitgtk-6.0-dev`; `docker-smoke build`
needs the submodules checked out (the image compiles the source); without them
both end as skipped (see above). Harness legs
(`harness-template.yml`), the memory regression (`memory.yml`), native and
release builds, and publishing still live in the workflows; see `.design/ci.md`.

## Adding a check

1. `checks/<name>.sh`: the shebang, a one-line summary, `# CI:` and `# paths:`
   lines, then `. "$(dirname "$0")/../lib.sh" "$@"` and the commands through `x`/`xin`.
   A Go check's paths end with the docs exclusion (`!*.md !*/.design/* !*/.research/*`).
   Use `skip` for a missing local environment, `die` for everything else.
2. Keep CI-only concerns in the YAML: checkout, toolchains, caches, `sudo apt`,
   secrets, matrices, artifacts and step summaries.
3. Call it from the workflow, and add the script and `script/ci/lib.sh` to the
   workflow's `paths`.
4. `script/ci/run ci-lint`.
