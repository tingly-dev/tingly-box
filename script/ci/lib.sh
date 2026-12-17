# shellcheck shell=bash
# Shared helpers for script/ci/checks/*.sh and script/ci/setup/*.sh. Source it first thing:
#
#   . "$(dirname "$0")/../lib.sh" "$@"
#
# It sets ROOT (the repository root), parses the common flags (--dry-run, -h)
# and leaves the remaining arguments in ARGS. A check is plain bash that calls
# `x` (or `xin <dir>`) for every command it runs, so --dry-run can print them
# instead. See script/ci/README.md.
#
# Environment (all optional; GitHub Actions sets CI=true):
#   CI             set by CI: fail instead of fixing up the local environment
#   CI_DRY_RUN=1   same as --dry-run
#   CI_WORKERS=N   test worker count (vitest --maxWorkers); default 4 locally
#   CI_CACHE_DIR   where downloaded tools, pinned libs/* and the generated
#                  go.work live; default ${XDG_CACHE_HOME:-~/.cache}/tingly-box-ci
#   CI_SHARED_CACHE  a cache root shared by every worktree on this machine:
#                  Go's build cache is $CI_SHARED_CACHE/go/build, its module
#                  cache $CI_SHARED_CACHE/go/mod and the pnpm store
#                  $CI_SHARED_CACHE/pnpm, exported to everything the checks run
#                  (unset: whatever go env / pnpm already use; ignored under CI)
#   CI_MODE=full   run what CI runs; the local default is quick (see `quick`)
#   CI_BASE        the ref quick mode compares with (default origin/main)
#   CI_SKIP_FILE   set by script/ci/run: skip writes its reason there
#   CI_NOTE_FILE   set by script/ci/run: note appends there for the summary

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
CHECK_NAME="$(basename "$0" .sh)"
DRY_RUN="${CI_DRY_RUN:-}"
CI_CACHE_DIR="${CI_CACHE_DIR:-${XDG_CACHE_HOME:-$HOME/.cache}/tingly-box-ci}"
ARGS=()
cd "$ROOT"

# One set of caches per machine, not per worktree or run (see CI_SHARED_CACHE).
if [ -n "${CI_SHARED_CACHE:-}" ] && [ -z "${CI:-}" ]; then
  export GOCACHE="$CI_SHARED_CACHE/go/build"
  export GOMODCACHE="$CI_SHARED_CACHE/go/mod"
  # pnpm 10 reads pnpm_config_*, not npm_config_store_dir.
  export pnpm_config_store_dir="$CI_SHARED_CACHE/pnpm"
  mkdir -p "$GOCACHE" "$GOMODCACHE" "$pnpm_config_store_dir"
fi

for arg in "$@"; do
  case "$arg" in
    --dry-run) DRY_RUN=1 ;;
    -h | --help)
      # The header comment of the check (after the shebang) is its help.
      sed -n '2,/^[^#]/{/^#/s/^# \{0,1\}//p}' "$0"
      exit 0
      ;;
    *) ARGS+=("$arg") ;;
  esac
done

is_ci() { [ -n "${CI:-}" ] && [ "${CI:-}" != "false" ]; }

log() { printf '\033[1;34m[%s]\033[0m %s\n' "$CHECK_NAME" "$*" >&2; }

warn() {
  if is_ci; then echo "::warning::$CHECK_NAME: $*" >&2; else printf '\033[1;33m[%s] warning:\033[0m %s\n' "$CHECK_NAME" "$*" >&2; fi
}

die() {
  if is_ci; then echo "::error::$CHECK_NAME: $*" >&2; else printf '\033[1;31m[%s] error:\033[0m %s\n' "$CHECK_NAME" "$*" >&2; fi
  exit 1
}

# skip REASON: what this check needs is missing from the machine (a library, sudo,
# a kernel feature), which says nothing about the code. Locally the check stops
# with exit 3 and `run` lists it as skipped, not failed; in CI, which provisions
# the environment, it fails like die.
skip() {
  is_ci && die "$*"
  printf '\033[1;33m[%s] skipped:\033[0m %s\n' "$CHECK_NAME" "$*" >&2
  [ -z "${CI_SKIP_FILE:-}" ] || printf '%s\n' "$*" >"$CI_SKIP_FILE"
  exit 3
}

# quick: true in quick mode, the local default: go test -short, vitest only on
# the test files that import a changed file, incremental tsc. CI always runs
# full, and so does `run --full` (CI_MODE=full).
quick() { ! is_ci && [ "${CI_MODE:-quick}" != full ]; }

# note TEXT: log TEXT and keep it for run's summary (e.g. what quick mode left out).
note() {
  log "$*"
  [ -z "${CI_NOTE_FILE:-}" ] || printf '%s\n' "$*" >>"$CI_NOTE_FILE"
}

# changed_since: merge-base(CI_BASE, HEAD), the commit quick mode compares
# with; empty when there is none (e.g. no origin/main).
changed_since() { git -C "$ROOT" merge-base "${CI_BASE:-origin/main}" HEAD 2>/dev/null || true; }

# worktree_key: a per-worktree directory name for state kept in CI_CACHE_DIR.
worktree_key() { printf '%s' "$ROOT" | cksum | cut -d' ' -f1; }

# go_short: "-short" in quick mode (tests that check testing.Short() skip, e.g.
# the Duo memory regressions), nothing in full mode.
go_short() {
  quick || return 0
  note "go test -short"
  echo -short
}

# vitest_scope: the vitest flags of quick mode, one per line: --changed
# <merge-base> runs only the test files that import a changed file (vitest
# itself runs them all when a package.json, a vite/vitest config or a setup file
# changed). Nothing in full mode, without a merge-base, or when pnpm-lock.yaml changed.
vitest_scope() {
  quick || return 0
  local base
  base="$(changed_since)"
  if [ -z "$base" ]; then
    note "every test file (no merge-base with ${CI_BASE:-origin/main})"
  elif { git -C "$ROOT" diff --name-only "$base"; git -C "$ROOT" ls-files --others --exclude-standard; } | grep -qx 'frontend/pnpm-lock.yaml'; then
    note "every test file (pnpm-lock.yaml changed)"
  else
    note "vitest --changed: only the test files that import a changed file"
    printf '%s\n' --changed "$base" --passWithNoTests
  fi
}

# tsc_flags NAME: the extra tsc flags of quick mode: --incremental, with the
# build info kept in CI_CACHE_DIR per worktree under NAME (the first run is a
# full check). Nothing in full mode.
tsc_flags() {
  quick || return 0
  local info
  info="$CI_CACHE_DIR/tsbuildinfo/$(worktree_key)/$1.tsbuildinfo"
  mkdir -p "$(dirname "$info")"
  note "tsc --incremental"
  printf '%s\n' --incremental --tsBuildInfoFile "$info"
}

# x CMD...: print the command, then run it (only print it under --dry-run).
x() {
  printf '+ %s\n' "$(printf '%q ' "$@")" >&2
  [ -n "$DRY_RUN" ] && return 0
  "$@"
}

# xin DIR CMD...: x, inside DIR (relative to ROOT).
xin() {
  local dir="$1"
  shift
  printf '+ (cd %s && %s)\n' "$dir" "$(printf '%q ' "$@")" >&2
  [ -n "$DRY_RUN" ] && return 0
  (cd "$ROOT/$dir" && "$@")
}

# isolate_home: point HOME at a scratch dir for anything that may boot the app
# or read ~/.tingly-box, while keeping Go's caches, env file and module proxy
# settings (they default to paths under HOME and would otherwise be re-downloaded).
isolate_home() {
  if command -v go >/dev/null; then
    local v
    for v in GOPATH GOMODCACHE GOCACHE GOENV; do
      export "$v=$(go env "$v")"
    done
  fi
  CI_HOME="$(mktemp -d "${TMPDIR:-/tmp}/tingly-box-ci-home.XXXXXX")"
  export HOME="$CI_HOME"
  log "HOME=$HOME (isolated)"
}

# go_workspace: make Go builds work. The root and gui/wails3 modules replace
# the SDKs with ./libs/*, which are git submodules. In CI the checkout fetches
# them; locally they are often empty (a fresh worktree), so fetch the pinned
# commits into CI_CACHE_DIR and use a generated go.work that replaces the SDKs
# with those copies (the worktree itself is not touched).
go_workspace() {
  command -v go >/dev/null || die "go is not on PATH"
  local want have
  want="$(awk '$1 == "go" {print $2; exit}' "$ROOT/go.work")"
  have="$(go env GOVERSION)"
  case "$have" in go"${want%.*}"*) ;; *) warn "go.work asks for go $want, using $have (CI uses ${want%.*})" ;; esac

  local missing=0 dir
  for dir in "$ROOT"/libs/*/; do
    [ -f "$dir/go.mod" ] || missing=1
  done
  [ "$missing" = 0 ] && return 0
  # A CI job that needs them checks them out (submodules: true); one that does
  # not (test-sandbox) builds fine without them.
  is_ci && return 0

  log "libs/* submodules are empty: using pinned copies under $CI_CACHE_DIR/libs"
  local replaces="" type sha path name libdir url mod
  while read -r _ type sha path; do
    [ "$type" = commit ] || continue
    name="${path#libs/}"
    libdir="$CI_CACHE_DIR/libs/$name-${sha:0:8}"
    if [ ! -f "$libdir/go.mod" ]; then
      url="$(git -C "$ROOT" config -f .gitmodules "submodule.$path.url")"
      x git init -q "$libdir"
      x git -C "$libdir" fetch -q --depth 1 "$url" "$sha"
      x git -C "$libdir" checkout -q FETCH_HEAD
    fi
    [ -n "$DRY_RUN" ] && [ ! -f "$libdir/go.mod" ] && continue
    mod="$(awk '$1 == "module" {print $2; exit}' "$libdir/go.mod")"
    replaces+="replace $mod => $libdir"$'\n'
  done < <(git -C "$ROOT" ls-tree HEAD libs/)

  local work
  work="$CI_CACHE_DIR/gowork/$(worktree_key)/go.work"
  mkdir -p "$(dirname "$work")"
  # Written aside and moved into place: checks run in parallel, and one must
  # never read another's half-written go.work.
  # The repo's go.work with absolute use paths (the root module as the bare
  # path: "<root>/." is "not one of the workspace modules"), plus the replaces.
  awk -v root="$ROOT" '
    function abs(p) { sub(/^\.\/?/, "", p); return p == "" ? root : root "/" p }
    /^use \(/ { inuse = 1; print; next }
    inuse && /^\)/ { inuse = 0; print; next }
    inuse && NF { print "\t" abs($1); next }
    /^use / { print "use " abs($2); next }
    { print }
  ' "$ROOT/go.work" > "$work.$$"
  printf '\n%s' "$replaces" >> "$work.$$"
  mv -f "$work.$$" "$work"
  export GOWORK="$work"
  log "GOWORK=$GOWORK"
}

# frontend_ready: locally, install frontend/ and generate the API client when
# that has not happened yet (in CI, setup-frontend has done both).
frontend_ready() {
  if [ -L "$ROOT/frontend/node_modules" ]; then
    warn "frontend/node_modules is a symlink: vitest may fail with 'Denied ID' (vite fs.allow); run script/ci/setup/frontend.sh in this tree"
  fi
  if [ ! -e "$ROOT/frontend/node_modules" ]; then
    x "$ROOT/script/ci/setup/frontend.sh" ${DRY_RUN:+--dry-run}
  elif [ ! -f "$ROOT/frontend/src/client/schema.d.ts" ] || [ "$ROOT/openapi.json" -nt "$ROOT/frontend/src/client/schema.d.ts" ]; then
    xin frontend pnpm gen:api
  fi
}

# workers_flag FLAG: "FLAG=N" from CI_WORKERS; locally 4 when unset (a full
# vitest run flakes on a busy machine), nothing in CI (the tool's default).
workers_flag() {
  if [ -n "${CI_WORKERS:-}" ]; then
    printf '%s=%s' "$1" "$CI_WORKERS"
  elif ! is_ci; then
    printf '%s=4' "$1"
  fi
}

# tool NAME VERSION URL [MEMBER]: put a pinned release binary on PATH from
# CI_CACHE_DIR/bin/NAME-VERSION, downloading the .tar.gz/.tar.xz at URL on first
# use (MEMBER is its path inside the archive; default NAME).
tool() {
  local name="$1" version="$2" url="$3" member="${4:-$1}"
  local dir="$CI_CACHE_DIR/bin/$name-$version"
  if [ ! -x "$dir/$name" ]; then
    log "downloading $name $version"
    x mkdir -p "$dir"
    if [ -z "$DRY_RUN" ]; then
      local z=-z
      case "$url" in *.xz) z=-J ;; esac
      curl -sSfL "$url" | tar -x "$z" -f - -C "$dir" "$member"
      [ "$member" = "$name" ] || mv "$dir/$member" "$dir/$name"
    fi
  fi
  export PATH="$dir:$PATH"
}
