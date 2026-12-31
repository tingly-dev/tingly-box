#!/usr/bin/env bash
# Upgrade regular (non-libs) Go dependencies across every internal module.
#
#   script/deps/upgrade.sh                # latest minor/patch of every dependency
#   script/deps/upgrade.sh --patch        # only patch releases
#   script/deps/upgrade.sh --exclude MOD  # leave MOD at its current version (repeatable)
#   script/deps/upgrade.sh --dry-run      # print the commands only
#
# For every internal module (the modules go-deps.sh discovers) it runs
# `go get <dep>@upgrade` (or @patch) for each required module in the repository
# workspace, so the local libs/* submodules stay in use and nothing is replaced
# by an upstream copy. It then runs go-deps.sh --fix to tidy every module,
# refresh go.sum and sync go.work. Review the result with `git diff`.
#
# GOTOOLCHAIN=local keeps the host's Go: an upgrade that needs a newer Go fails
# its module's go get with a clear error instead of downloading a toolchain and
# bumping the go directives (skip such a module with --exclude).
#
# It never jumps a major version: a new major has a new import path and needs
# code changes, so use the module's new path by hand.
#
# Left alone, because their version is not managed here:
#   - internal tingly-box modules and the ./libs/* SDK submodules (replaced
#     locally; libs are bumped through the libs submodule flow and Taskfile pins)
#   - github.com/tingly-dev/tingly-design/go (pinned together with the npm
#     package by TINGLY_DESIGN_GO_VERSION; update with `task design:update`)
# Use --exclude for anything else to keep pinned (e.g. github.com/tingly-dev/agentboot).
# Help before lib.sh: its sed -h form is GNU-only and macOS /usr/bin/sed rejects it.
for arg in "$@"; do
  case "$arg" in
    -h | --help)
      awk 'NR == 1 { next } /^#/ { sub(/^# ?/, ""); print; next } { exit }' "$0"
      exit 0
      ;;
  esac
done
. "$(dirname "$0")/../ci/lib.sh" "$@"

command -v go >/dev/null || die "go is not on PATH"
command -v python3 >/dev/null || die "python3 is not on PATH"
[ -f "$ROOT/go.work" ] || die "repository go.work is missing"
for dir in "$ROOT"/libs/*/; do
  [ -n "$DRY_RUN" ] || [ -f "$dir/go.mod" ] || skip "${dir#"$ROOT"/} is empty: git submodule update --init --recursive"
done

query="$(printf '@%s' upgrade)"
excludes=()
i=0
while [ "$i" -lt "${#ARGS[@]}" ]; do
  arg="${ARGS[$i]}"
  case "$arg" in
    --patch) query="@patch" ;;
    --exclude)
      i=$((i + 1))
      [ "$i" -lt "${#ARGS[@]}" ] || die "--exclude needs a module path"
      excludes+=("${ARGS[$i]}")
      ;;
    --exclude=*) excludes+=("${arg#--exclude=}") ;;
    *) die "unknown argument: $arg (use --help)" ;;
  esac
  i=$((i + 1))
done

# One line per module: "<dir>\t<space-separated deps to upgrade>". Modules are
# the same set go-deps.sh checks (tracked and new untracked go.mod files, no
# libs/* submodules), sorted by declared module path so output is stable.
plan="$(python3 - "$ROOT" "${excludes[@]}" <<'PY'
import json
import os
import pathlib
import subprocess
import sys

root = pathlib.Path(sys.argv[1])
extra_excludes = set(sys.argv[2:])
env = dict(os.environ, GOWORK="off")

files = subprocess.check_output([
    "git", "ls-files", "--cached", "--others", "--exclude-standard", "-z",
    "--", "go.mod", "**/go.mod",
]).split(b"\0")
entries = []
for raw in set(files) - {b""}:
    file = pathlib.Path(os.fsdecode(raw))
    if not (root / file).is_file():
        continue
    module = json.loads(subprocess.check_output(
        ["go", "mod", "edit", "-json"], cwd=root / file.parent, env=env,
    ))
    entries.append((module["Module"]["Path"], str(file.parent), module))
entries.sort()

# A module whose version is pinned elsewhere: internal modules cannot be
# fetched at all, locally replaced modules (libs/*, internal) have their own
# update flow, and tingly-design/go is pinned with its npm package.
exclude = {path for path, _, _ in entries} | extra_excludes
exclude.add("github.com/tingly-dev/tingly-design/go")


def local_replaces(doc):
    return {
        r["Old"]["Path"] for r in doc.get("Replace") or []
        if not r["New"].get("Version")
    }


work = json.loads(subprocess.check_output(["go", "work", "edit", "-json"], cwd=root))
exclude |= local_replaces(work)
for _, _, module in entries:
    exclude |= local_replaces(module)

for _, directory, module in entries:
    deps = [r["Path"] for r in module.get("Require") or [] if r["Path"] not in exclude]
    print(directory + "\t" + " ".join(deps))
PY
)"

count="$(printf '%s\n' "$plan" | grep -c .)"
log "upgrading non-libs dependencies in $count modules (${query})"
failed=()
while IFS=$'\t' read -r dir deps; do
  [ -n "$deps" ] || continue
  read -r -a mods <<<"$deps"
  args=()
  for m in "${mods[@]}"; do args+=("$m$query"); done
  if ! xin "$dir" env GOTOOLCHAIN=local go get "${args[@]}"; then
    warn "$dir: go get failed; leaving its go.mod for you to inspect (use --exclude for a dep that needs a newer Go)"
    failed+=("$dir")
  fi
done <<<"$plan"

tidy=(env GOTOOLCHAIN=local script/ci/checks/go-deps.sh --fix)
[ -z "$DRY_RUN" ] || tidy+=(--dry-run)
log "tidying and syncing the workspace"
x "${tidy[@]}" || die "go-deps.sh --fix failed; fix the error above and re-run it"

[ "${#failed[@]}" -eq 0 ] || die "go get failed for: ${failed[*]}"
log "done; review the result with: git diff"
