#!/usr/bin/env bash
# Checks that the repo is on exactly one version of anthropic-sdk-go: the one
# the libs/anthropic-sdk-go submodule declares. Run it after bumping the
# submodule, and again after every rebase onto main while an upgrade is in
# flight.
#
# A build alone misses this: code that still imports an old major path
# compiles as soon as something (`go mod tidy`, gopls) adds that major back to
# go.mod from the module proxy, and the binary then quietly mixes the upstream
# SDK (without the fork patches) into the request path.
#
# Checks, over the working tree (tracked and untracked files, not ignored ones;
# libs/ submodules are not searched):
#   1. every .go import of the SDK uses the submodule's module path
#   2. every go.mod / go.sum / go.work entry names that module path
#   3. Taskfile ANTHROPIC_SDK_GO_VERSION and the .gitmodules branch agree, and
#      every go.mod require carries the version in that tag
#   4. every module that requires the SDK resolves it to the submodule, through
#      its own replace or through go.work (use + replace)
#
# Upgrade flow: bump the submodule, .gitmodules branch and Taskfile version,
# then run this script and fix what it reports until it passes.
#
# Usage:
#   script/lint/anthropic-sdk-version.sh
#
# Exits 0 when consistent, 1 on a violation, 2 when it cannot run.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

BASE=github.com/anthropics/anthropic-sdk-go
BASE_RE=${BASE//./\\.}
SUBMODULE=libs/anthropic-sdk-go

want=$(awk '$1 == "module" { print $2; exit }' "$SUBMODULE/go.mod" 2>/dev/null || true)
if [ -z "$want" ]; then
  echo "cannot read the module path from $SUBMODULE/go.mod; run: git submodule update --init $SUBMODULE" >&2
  exit 2
fi

fail=0
report() {
  echo "  $1" >&2
  fail=1
}

# major_of prints the major-version element ("v2", "v3", ... or "" for v0/v1)
# of a module or import path under BASE.
major_of() {
  local rest=${1#"$BASE"}
  rest=${rest#/}
  rest=${rest%%/*}
  if [[ $rest =~ ^v[0-9]+$ ]]; then echo "$rest"; fi
}

want_major=$(major_of "$want")

# 1. Go imports.
echo "== imports (want $want)"
while IFS= read -r hit; do
  content=${hit#*:*:}
  path=$(grep -oE "\"$BASE_RE(/[^\"]*)?\"" <<<"$content" | head -1 | tr -d '"')
  if [ "$(major_of "$path")" != "$want_major" ]; then
    report "$hit"
  fi
done < <(git grep --untracked -nE "\"$BASE_RE(/[^\"]*)?\"" -- '*.go' || true)

# 2. Module files: every module path token must be the wanted one.
echo "== go.mod / go.sum / go.work"
while IFS= read -r hit; do
  content=${hit#*:*:}
  while IFS= read -r token; do
    if [ "${token% }" != "$want" ]; then
      report "$hit"
      break
    fi
  done < <(grep -oE "$BASE_RE(/v[0-9]+)? " <<<"$content")
done < <(git grep --untracked -nE "$BASE_RE(/v[0-9]+)? " -- '*go.mod' '*go.sum' '*go.work' '*go.work.sum' || true)

# 3. Pinned versions.
echo "== versions"
tag=$(awk -F'"' '/ANTHROPIC_SDK_GO_VERSION:/ { print $2; exit }' Taskfile.yml)
branch=$(git config -f .gitmodules "submodule.$SUBMODULE.branch" || true)
want_version=${tag##*-}
if [ -z "$tag" ]; then
  report "Taskfile.yml: ANTHROPIC_SDK_GO_VERSION not found"
elif [ "$tag" != "$branch" ]; then
  report "Taskfile.yml ANTHROPIC_SDK_GO_VERSION ($tag) != .gitmodules branch ($branch)"
fi
if [ -n "$want_major" ] && [[ $want_version != "$want_major".* ]]; then
  report "version $want_version (from $tag) is not on major $want_major ($want)"
fi
while IFS= read -r hit; do
  content=${hit#*:*:}
  version=$(grep -oE "$BASE_RE(/v[0-9]+)? v[^ ]+" <<<"$content" | awk '{ print $2 }')
  if [ "$version" != "$want_version" ]; then
    report "$hit (want $want_version)"
  fi
done < <(git grep --untracked -nE "^[[:space:]]*(require[[:space:]]+)?$BASE_RE(/v[0-9]+)? v" -- '*go.mod' || true)

# 4. Every requiring module resolves the SDK to the submodule.
echo "== replace"
work_uses=$(awk '/^use[[:space:]]*\(/ { in_use = 1; next } in_use && /^\)/ { in_use = 0 } in_use { sub(/^\.\/?/, "", $1); print $1 }' go.work)
work_replaces=0
if grep -qE "^replace[[:space:]]+$BASE_RE(/v[0-9]+)?[[:space:]]+=>[[:space:]]+\./$SUBMODULE\$" go.work; then
  work_replaces=1
fi
while IFS= read -r gomod; do
  dir=$(dirname "$gomod")
  [ "$dir" = . ] && dir=""
  if grep -qE "^replace[[:space:]]+$BASE_RE" "$gomod"; then
    continue
  fi
  if [ "$work_replaces" = 1 ] && grep -qxF "$dir" <<<"$work_uses"; then
    continue
  fi
  report "$gomod requires $BASE but neither it nor go.work replaces it with ./$SUBMODULE"
done < <(git grep --untracked -lE "^[[:space:]]*(require[[:space:]]+)?$BASE_RE(/v[0-9]+)? v" -- '*go.mod' || true)

if [ "$fail" -ne 0 ]; then
  echo "anthropic-sdk-go: inconsistent with $want ($tag); fix the entries above" >&2
  exit 1
fi
echo "anthropic-sdk-go: consistent on $want $want_version"
