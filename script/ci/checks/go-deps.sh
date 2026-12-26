#!/usr/bin/env bash
# Check every internal Go module's tidy state and go.work coverage; --fix updates them after dependency changes.
# CI: verify-ci.yml (go-license) on dependency changes, daily.yml (go-deps) for
# drift from code-only changes (removing an import can leave a module untidy
# without touching its go.mod); read-only by default.
# paths: *go.mod *go.sum *.go go.work go.work.sum .gitmodules libs/*
# Usage: script/ci/checks/go-deps.sh [--fix] [--dry-run]
# --fix: tidy each module with GOWORK=off, sync the repository workspace, then
# tidy again to complete standalone checksums. Does not select newer releases.
# Requires the pinned libs/* submodules: git submodule update --init --recursive.
. "$(dirname "$0")/../lib.sh" "$@"

fix=""
for arg in "${ARGS[@]}"; do
  case "$arg" in
    --fix) fix=1 ;;
    --check) ;;
    *) die "unknown argument: $arg (use --help)" ;;
  esac
done
command -v go >/dev/null || die "go is not on PATH"
command -v python3 >/dev/null || die "python3 is not on PATH"
[ -f "$ROOT/go.work" ] || die "repository go.work is missing"
# GOWORK=off tidy reads each module's ./libs replaces, so the pinned copies the
# other Go checks use cannot stand in for empty submodules here.
for dir in "$ROOT"/libs/*/; do
  [ -n "$DRY_RUN" ] || [ -f "$dir/go.mod" ] || skip "${dir#"$ROOT"/} is empty: git submodule update --init --recursive"
done

# Discover first-party modules, including newly added, untracked modules.
# Git does not descend into SDK submodules or ignored caches/vendor trees.
# Sort by declared module path, not directory name or the caller's locale.
module_paths="$(python3 - "$ROOT" <<'PY'
import json
import os
import pathlib
import subprocess
import sys

root = pathlib.Path(sys.argv[1])
files = subprocess.check_output([
    "git", "ls-files", "--cached", "--others", "--exclude-standard", "-z",
    "--", "go.mod", "**/go.mod",
]).split(b"\0")
env = dict(os.environ, GOWORK="off")
entries = []
for raw in set(files) - {b""}:
    file = pathlib.Path(os.fsdecode(raw))
    if not (root / file).is_file():
        continue
    module = json.loads(subprocess.check_output(
        ["go", "mod", "edit", "-json"], cwd=root / file.parent, env=env,
    ))
    entries.append((module["Module"]["Path"], str(file.parent)))
for _, directory in sorted(entries):
    print(directory)
PY
)"
[ -n "$module_paths" ] || die "no internal go.mod files found"
mapfile -t modules <<<"$module_paths"

# Always use this repository's workspace, even when CI or the caller exports
# GOWORK=off or points it at a generated workspace elsewhere.
export GOWORK="$ROOT/go.work"
plan="$(python3 - "$ROOT" "${modules[@]}" <<'PY'
import json
import os
import subprocess
import sys

root = sys.argv[1]
expected = {os.path.realpath(os.path.join(root, p)) for p in sys.argv[2:]}
workspace = json.loads(subprocess.check_output(["go", "work", "edit", "-json"]))
used = {os.path.realpath(os.path.join(root, u["DiskPath"])): u["DiskPath"]
        for u in workspace.get("Use", [])}
for path in sorted(set(used) - expected):
    print("drop\t" + used[path])
for path in sorted(expected - set(used)):
    relative = os.path.relpath(path, root)
    print("add\t" + ("." if relative == "." else "./" + relative))
PY
)"
if [ -n "$plan" ]; then
  if [ -z "$fix" ]; then
    printf '%s\n' "$plan" >&2
    die "go.work does not match the internal modules; run $0 --fix"
  fi
  while IFS=$'\t' read -r action path; do
    case "$action" in
      add) x go work use "$path" ;;
      drop) x go work edit "-dropuse=$path" ;;
    esac
  done <<<"$plan"
fi

log "checking ${#modules[@]} internal modules"
if [ -n "$fix" ]; then
  for module in "${modules[@]}"; do
    xin "$module" env GOWORK=off go mod tidy
  done
  x go work sync
  # sync can raise module requirements without adding every standalone
  # go.mod checksum. A second tidy is needed even when workspace builds pass.
  for module in "${modules[@]}"; do
    xin "$module" env GOWORK=off go mod tidy
  done
fi

failed=0
for module in "${modules[@]}"; do
  if ! xin "$module" env GOWORK=off go mod tidy -diff; then
    warn "$module is not tidy; run $0 --fix"
    failed=1
  fi
done
[ "$failed" = 0 ] || die "one or more internal modules need tidy"
x go list -m all >/dev/null
log "all internal modules are tidy and the workspace resolves"
