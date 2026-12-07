# script/ci — the CI checks, runnable locally

Every check that CI runs as plain logic lives here as one script, and the
workflows call these same scripts. Run the one you need instead of waiting on
GitHub. Design and the full inventory: [`.design/ci.md`](../../.design/ci.md) → “本地跑 CI”.

```bash
script/ci/run list                 # every check and what it does
script/ci/run changed              # the checks this branch touches (vs origin/main)
script/ci/run frontend-lint go-projects
script/ci/run changed --dry-run    # print the commands only
script/ci/checks/go-sandbox.sh -h  # one check's help (its header comment)
```

`run` keeps going after a failure and prints a summary; `--stop` stops at the
first one. Each check can also be run directly: `script/ci/checks/<name>.sh`.

## Layout

| Path | What |
|---|---|
| `run` | Entry: `list`, `changed [BASE]`, `all`, or check names |
| `checks/<name>.sh` | One check. Line 2 is its summary; `# CI:` names the workflow job that runs it; `# paths:` the globs `run changed` matches (`*` crosses `/`, `!glob` excludes) |
| `setup/frontend.sh` | `pnpm install --frozen-lockfile` + `pnpm gen:api`; the `setup-frontend` action runs it in CI, the frontend checks run it locally when `frontend/node_modules` is missing |
| `lib.sh` | Shared helpers: `x`/`xin` (print, then run unless `--dry-run`), `go_workspace`, `isolate_home`, `frontend_ready`, `tool` |

## Environment

| Variable | Effect |
|---|---|
| `CI` | Set by GitHub Actions. Errors become `::error::` annotations and nothing is fixed up |
| `CI_DRY_RUN=1` | Same as `--dry-run` |
| `CI_WORKERS=N` | vitest `--maxWorkers`. Default 4 locally (a full run flakes on a busy machine), the tool's own default in CI |
| `CI_CACHE_DIR` | Downloaded actionlint/shellcheck, pinned `libs/*` copies, the generated go.work. Default `${XDG_CACHE_HOME:-~/.cache}/tingly-box-ci` |
| `SANDBOX_CONFORMANCE=0` | `go-sandbox`: warn instead of fail when the bubblewrap conformance suite skips |

## Local pitfalls the scripts handle

- **Empty `libs/*` submodules** (a fresh worktree): the Go checks fetch the
  pinned SDK commits into `CI_CACHE_DIR/libs` and point `GOWORK` at a generated
  go.work that replaces the SDKs with them. The worktree is not touched. In CI
  the checkout fetches the submodules instead.
- **`~/.tingly-box`**: the Go test checks, `catalog-check` and `openapi-diff`
  run with `HOME` set to a scratch dir (Go's caches and env file are kept), so
  nothing boots against your real data.
- **Busy machine**: vitest runs with 4 workers locally.
- **Symlinked `frontend/node_modules`**: warned about (vitest fails with
  “Denied ID”); run `script/ci/setup/frontend.sh` to install in the tree.
- **Go version**: a warning when the local Go differs from the go.work version CI uses.

`case-collisions` matches every path, so `run changed` always runs it (one
`git ls-files`, ~0.15s on the whole repo); `verify-repo.yml` runs it with
`--self-test` on every PR. Paths limit it: `checks/case-collisions.sh frontend/`.

## Not covered here

`compile-gui` needs `libgtk-4-dev libwebkitgtk-6.0-dev`; `docker-smoke build`
needs the submodules checked out (the image compiles the source). Harness legs
(`harness-template.yml`), the memory regression (`memory.yml`), native and
release builds, and publishing still live in the workflows; see `.design/ci.md`.

## Adding a check

1. `checks/<name>.sh`: the shebang, a one-line summary, `# CI:` and `# paths:`
   lines, then `. "$(dirname "$0")/../lib.sh" "$@"` and the commands through `x`/`xin`.
2. Keep CI-only concerns in the YAML: checkout, toolchains, caches, `sudo apt`,
   secrets, matrices, artifacts and step summaries.
3. Call it from the workflow, and add the script and `script/ci/lib.sh` to the
   workflow's `paths`.
4. `script/ci/run ci-lint`.
