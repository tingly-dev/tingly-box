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
#   CI_WORKERS=N   test worker count (vitest --maxWorkers); locally the default
#                  follows the free cores (2..8, see worker_budget)
#   CI_SHARD=K/N   run shard K of N of a vitest suite (CI splits suites over jobs)
#   CI_WORKER_SHARE set by script/ci/run: how many test checks run at once
#   CI_CACHE_DIR   where downloaded tools, pinned libs/* and the generated
#                  go.work live; default ${XDG_CACHE_HOME:-~/.cache}/tingly-box-ci.
#   GOCACHE, GOMODCACHE, pnpm_config_store_dir
#                  optional tool overrides; otherwise use the host's settings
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

# quick: true in quick mode, the local default: go test -short on the affected
# packages only (go_packages), vitest only on the test files that import a
# changed file, incremental tsc. CI always runs full, and so does `run --full`
# (CI_MODE=full).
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

# go_packages DIR: the packages of the Go module in DIR (relative to ROOT) that
# a Go check vets and tests, one per line. Full mode: ./... . Quick mode: only
# the packages the change since changed_since reaches through imports. A
# changed file counts for its package (a file that is not Go, e.g. an embedded
# asset, for the nearest directory above it with Go files); a package whose
# change is only _test.go files or testdata counts for itself, not for the
# packages importing it. Nothing at all when the change reaches no package of
# the module. Falls back to ./... when there is no merge-base, a go.mod,
# go.sum, go.work, .gitmodules or libs/* changed, or go list fails.
go_packages() {
  local mod="$1" base files
  if ! quick; then echo ./...; return 0; fi
  base="$(changed_since)"
  if [ -z "$base" ]; then
    note "every package (no merge-base with ${CI_BASE:-origin/main})"
    echo ./...
    return 0
  fi
  files="$( { git -C "$ROOT" diff --name-only "$base"; git -C "$ROOT" ls-files --others --exclude-standard; } | sort -u)"
  if grep -Eq '(^|/)go\.(mod|sum|work|work\.sum)$|^\.gitmodules$|^libs/' <<<"$files"; then
    note "every package (Go module files or libs/* changed)"
    echo ./...
    return 0
  fi
  # One "src|test IMPORTPATH" line per changed file that lands in a Go package.
  local f d kind gomod modpath rel changed=""
  while IFS= read -r f; do
    case "$f" in '' | *.md | .design/* | */.design/* | .research/* | */.research/* | libs/*) continue ;; esac
    case "$f" in
      */testdata/*) kind=test d="${f%%/testdata/*}" ;;
      *_test.go) kind=test d="$(dirname "$f")" ;;
      *) kind=src d="$(dirname "$f")" ;;
    esac
    while [ "$d" != . ] && ! compgen -G "$ROOT/$d/*.go" >/dev/null; do d="$(dirname "$d")"; done
    [ "$d" != . ] || continue
    gomod="$d"
    while [ "$gomod" != . ] && [ ! -f "$ROOT/$gomod/go.mod" ]; do gomod="$(dirname "$gomod")"; done
    [ -f "$ROOT/$gomod/go.mod" ] || continue
    modpath="$(awk '$1 == "module" {print $2; exit}' "$ROOT/$gomod/go.mod")"
    rel="${d#"$gomod"}"
    [ "$gomod" != . ] || rel="/$d"
    changed+="$kind $modpath$rel"$'\n'
  done <<<"$files"

  local listing
  if ! listing="$(cd "$ROOT/$mod" && go list -e -test -f '{{.ImportPath}}|{{.ForTest}}|{{join .Deps " "}}' ./... 2>/dev/null)" || [ -z "$listing" ]; then
    note "every package (go list failed)"
    echo ./...
    return 0
  fi
  # For each package of the module (its test variants folded in): affected when
  # it changed, or when it or its tests import a package with a non-test change.
  local out
  out="$(awk -v changed="$changed" '
    BEGIN {
      FS = "|"
      n = split(changed, lines, "\n")
      for (i = 1; i <= n; i++) {
        if (lines[i] == "") continue
        split(lines[i], kv, " ")
        self[kv[2]] = 1
        if (kv[1] == "src") src[kv[2]] = 1
      }
    }
    {
      ip = $1; ft = $2
      if (ft == "" && ip ~ /\.test$/) next        # the generated test main
      key = (ft != "") ? ft : ip
      sub(/ \[.*/, "", key)
      all[key] = 1
      if (key in self) hit[key] = 1
      m = split($3, deps, " ")
      for (i = 1; i <= m; i++) {
        d = deps[i]; sub(/ \[.*/, "", d)
        if (d in src) { hit[key] = 1; break }
      }
    }
    END {
      for (k in all) total++
      for (k in hit) count++
      printf "%d %d\n", count, total              # first line: the counts
      for (k in hit) print k
    }' <<<"$listing")"
  local counts hits total
  counts="$(head -n 1 <<<"$out")"
  hits="${counts% *}" total="${counts#* }"
  out="$(tail -n +2 <<<"$out")"
  if [ "$hits" = 0 ]; then
    note "no package affected by the change"
  elif [ "$hits" = "$total" ]; then
    note "every package (all $total affected)"
    echo ./...
  else
    note "$hits of $total packages (affected by the change)"
    sort <<<"$out"
  fi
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

# no_tmp_leaks CMD...: run CMD (through x) with TMPDIR pointed at a fresh,
# empty dir, then fail if CMD left anything in it. Go tests that use
# os.MkdirTemp without removing the dir (or a server's sibling of it) leaked
# ~1000 dirs, ~230M, per go-root run; t.TempDir() cleans up after itself.
# The dir is removed either way; CMD's own failure wins.
no_tmp_leaks() {
  [ -n "$DRY_RUN" ] && { x "$@"; return 0; }
  local tmp rc=0 left
  tmp="$(mktemp -d "${TMPDIR:-/tmp}/no-tmp-leaks.XXXXXX")"
  TMPDIR="$tmp" x "$@" || rc=$?
  left="$(ls -A "$tmp")"
  rm -rf "$tmp"
  [ "$rc" = 0 ] || return "$rc"
  if [ -n "$left" ]; then
    printf '%s\n' "$left" | head -20 >&2
    die "the command left $(printf '%s\n' "$left" | wc -l) entries in TMPDIR (listed above): use t.TempDir(), or remove the dir in a t.Cleanup after stopping what writes to it"
  fi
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
  # A Go cache inside the checkout is a per-worktree copy that nothing else
  # shares; it only fills the disk. Locally, point out it should be the host's.
  if ! is_ci; then
    local v p
    for v in GOCACHE GOMODCACHE; do
      p="$(go env "$v")"
      case "$p/" in "$ROOT"/*) warn "$v=$p is inside this checkout: point it at the host's shared Go cache (unset the variable, or fix it with go env -w)" ;; esac
    done
  fi

  local missing=0 dir
  for dir in "$ROOT"/libs/*/; do
    [ -f "$dir/go.mod" ] || missing=1
  done
  [ "$missing" = 0 ] && return 0
  # A CI job that needs them checks them out (submodules: true); one that does
  # not (test-sandbox) builds fine without them.
  is_ci && return 0

  log "libs/* submodules are empty: using pinned copies under $CI_CACHE_DIR/libs"
  local pins="" type sha path name libdir url mod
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
    if [ ! -f "$libdir/go.mod" ]; then
      [ -n "$DRY_RUN" ] && { log "dry run: $path is not fetched yet, no go.work written"; return 0; }
      die "pinned $path ($sha) has no go.mod in $libdir"
    fi
    mod="$(awk '$1 == "module" {print $2; exit}' "$libdir/go.mod")"
    pins+="$mod"$'\t'"$path"$'\t'"$libdir"$'\n'
  done < <(git -C "$ROOT" ls-tree HEAD libs/)

  local work
  work="$CI_CACHE_DIR/gowork/$(worktree_key)/go.work"
  mkdir -p "$(dirname "$work")"
  # Written aside and moved into place: checks run in parallel, and one must
  # never read another's half-written go.work.
  go_work_rewrite "$ROOT" "$pins" < "$ROOT/go.work" > "$work.$$" || { rm -f "$work.$$"; die "cannot generate $work"; }
  mv -f "$work.$$" "$work"
  export GOWORK="$work"
  log "GOWORK=$GOWORK"
}

# go_work_rewrite ROOT PINS < go.work > new go.work: the repo's go.work made
# usable from outside ROOT, with the SDKs replaced by their pinned copies.
# PINS has one "module<TAB>libs/name<TAB>dir" line per pinned copy.
#  - use paths and relative replace targets become absolute (the root module
#    as the bare path: "<root>/." is "not one of the workspace modules");
#  - a replace of a pinned module is rewritten in place to its copy, so each
#    module keeps exactly one replace (two are "conflicting replacements");
#  - pinned modules the go.work does not replace yet are appended;
#  - a replace into ./libs/ with no pinned copy fails, naming the module.
# go_workspace uses it; checks/go-workspace.sh tests it.
go_work_rewrite() {
  PINS="$2" awk -v root="$1" '
    function abs(p) {
      if (p ~ /^\//) return p
      sub(/^\.(\/|$)/, "", p)
      return p == "" ? root : root "/" p
    }
    function relpath(p) { return p == "." || p == ".." || p ~ /^\.\.?\// }
    # One replace directive, without the "replace" keyword; ind is its indent.
    function rep(line, ind,    f, n, i, arrow, m, t, lib) {
      n = split(line, f, /[ \t]+/)
      for (i = 1; i <= n; i++) if (f[i] == "=>") arrow = i
      if (!arrow) { print ind line; return }
      m = f[1]; t = f[arrow + 1]
      if (m in pin) {
        if (done[m]++) return
        print ind m " => " pin[m]
        return
      }
      lib = t; sub(/^\.\//, "", lib)
      if (lib ~ /^libs\//) {
        printf "go.work replaces %s with %s, but no pinned copy of %s exists (not a submodule committed in HEAD?)\n", m, t, lib > "/dev/stderr"
        bad = 1; return
      }
      if (relpath(t)) f[arrow + 1] = abs(t)
      out = f[1]; for (i = 2; i <= n; i++) out = out " " f[i]
      print ind out
    }
    BEGIN {
      np = split(ENVIRON["PINS"], lines, "\n")
      for (i = 1; i <= np; i++) {
        if (lines[i] == "") continue
        split(lines[i], p, "\t")
        if (p[1] == "" || p[3] == "") { print "bad pin line: " lines[i] > "/dev/stderr"; bad = 1; continue }
        pin[p[1]] = p[3]; order[++k] = p[1]
      }
    }
    { sub(/\r$/, "") }
    /^use[ \t]*\(/ { inuse = 1; print "use ("; next }
    /^replace[ \t]*\(/ { inrep = 1; print "replace ("; next }
    (inuse || inrep) && /^[ \t]*\)/ { inuse = inrep = 0; print ")"; next }
    inuse && NF && $1 !~ /^\/\// { print "\t" abs($1); next }
    inrep && NF && $1 !~ /^\/\// { l = $0; sub(/^[ \t]+/, "", l); sub(/[ \t]*\/\/.*$/, "", l); rep(l, "\t"); next }
    /^use[ \t]/ { print "use " abs($2); next }
    /^replace[ \t]/ { l = $0; sub(/^replace[ \t]+/, "", l); sub(/[ \t]*\/\/.*$/, "", l); rep(l, "replace "); next }
    { print }
    END {
      first = 1
      for (i = 1; i <= k; i++) {
        m = order[i]
        if (done[m]) continue
        if (first) { print ""; first = 0 }
        print "replace " m " => " pin[m]
      }
      exit bad
    }
  '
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

# worker_budget CORES LOAD SHARE: the test workers one check gets: half the
# cores the 1-minute load leaves free, split between the SHARE checks that run
# tests side by side, kept within 2..8. Pure, so ci-lib can test it.
worker_budget() {
  awk -v c="$1" -v l="$2" -v s="$3" 'BEGIN {
    if (s < 1) s = 1
    n = int((c - l) / (2 * s))
    if (n < 2) n = 2
    if (n > 8) n = 8
    print n
  }'
}

# workers_flag FLAG: "FLAG=N". CI_WORKERS when set; nothing in CI (the tool's
# default); else worker_budget of this host now, shared with the
# CI_WORKER_SHARE test checks `run` started alongside (a full vitest run flakes
# when the host is busy, and wastes idle cores when it is not).
workers_flag() {
  if [ -n "${CI_WORKERS:-}" ]; then
    printf '%s=%s' "$1" "$CI_WORKERS"
  elif ! is_ci; then
    local cores load share n
    cores="$(nproc 2>/dev/null || echo 4)"
    load="$(cut -d' ' -f1 /proc/loadavg 2>/dev/null || echo 0)"
    share="${CI_WORKER_SHARE:-1}"
    n="$(worker_budget "$cores" "$load" "$share")"
    note "$n test workers ($cores cores, load $load, $share test check(s) at once)"
    printf '%s=%s' "$1" "$n"
  fi
}

# vitest_shard: "--shard=K/N" from CI_SHARD (CI splits a suite over jobs), or
# nothing. Dies on a malformed value rather than silently running everything.
vitest_shard() {
  [ -n "${CI_SHARD:-}" ] || return 0
  [[ $CI_SHARD =~ ^([1-9][0-9]*)/([1-9][0-9]*)$ ]] && [ "${BASH_REMATCH[1]}" -le "${BASH_REMATCH[2]}" ] \
    || die "CI_SHARD wants K/N with 1 <= K <= N, not '$CI_SHARD'"
  echo "--shard=$CI_SHARD"
}

# first_shard: true unless CI_SHARD names a shard other than the first, so a
# sharded check runs its one-off steps (typecheck, build) once, not per shard.
first_shard() { [ -z "${CI_SHARD:-}" ] || [ "${CI_SHARD%%/*}" = 1 ]; }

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
