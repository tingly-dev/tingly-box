#!/usr/bin/env bash
# Build the tb binary at a given commit, for bisecting memory regressions.
#
#   tests/stress/build_at.sh <commit> <out-binary> [--dry-run]
#
# Checks the commit out into a detached worktree under $TMPDIR (reused across
# calls), writes an out-of-tree go.work with absolute paths, and points the
# libs/* SDK submodules at LIBS_DIR (default: the main checkout's libs/), so
# no submodule update is needed. Set GOCACHE/GOMODCACHE beforehand to share caches.
set -euo pipefail

commit=${1:?commit}
out=${2:?output binary}
dry=${3:-}
repo=$(git rev-parse --show-toplevel)
libs=${LIBS_DIR:-$(dirname "$(git -C "$repo" rev-parse --path-format=absolute --git-common-dir)")/libs}
wt=${TMPDIR:?}/tb-bisect-wt
work=${TMPDIR}/tb-bisect-go.work

if [[ "$dry" == "--dry-run" ]]; then
  echo "commit=$commit out=$out worktree=$wt libs=$libs"
  exit 0
fi

if [[ ! -d "$wt" ]]; then
  git -C "$repo" worktree add --detach "$wt" "$commit" >/dev/null
else
  git -C "$wt" checkout -q --detach "$commit"
fi

{
  echo "go $(awk '/^go /{print $2; exit}' "$wt/go.work")"
  echo
  echo "use ("
  awk '/^use \(/{f=1; next} f&&/^\)/{f=0} f{print $1}' "$wt/go.work" \
    | grep -v '^\./gui' | sed "s#^\.#\t$wt#"
  echo ")"
  echo
  echo "replace ("
  echo "	github.com/anthropics/anthropic-sdk-go => $libs/anthropic-sdk-go"
  echo "	github.com/openai/openai-go/v4 => $libs/openai-go"
  echo "	google.golang.org/genai => $libs/go-genai"
  echo ")"
} > "$work"
cp "$wt/go.work.sum" "${work}.sum" 2>/dev/null || true

(cd "$wt" && GOWORK="$work" go build -o "$out" ./cli/tingly-box)
echo "built $(git -C "$wt" log -1 --format='%h %s') -> $out"
