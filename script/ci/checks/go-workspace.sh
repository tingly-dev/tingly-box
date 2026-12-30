#!/usr/bin/env bash
# Test go_workspace, the go.work every Go check uses when libs/* are empty (a
# fresh worktree): go_work_rewrite against a fixture (offline), then go_workspace
# on this repo with empty libs/* (here, or a scratch worktree of HEAD when they
# are checked out) and `go list -m` on the result. Catches a go.work change that
# breaks local Go checks, e.g. two replaces of one SDK ("conflicting replacements").
# CI: verify-ci.yml (go-license).
# paths: go.work .gitmodules libs/* script/ci/lib.sh
. "$(dirname "$0")/../lib.sh" "$@"
command -v go >/dev/null || die "go is not on PATH"
[ -n "$DRY_RUN" ] && { log "dry run: would test go_work_rewrite on a fixture and go_workspace on this repo"; exit 0; }

scratch="$(mktemp -d "${TMPDIR:-/tmp}/go-workspace-check.XXXXXX")"
wt=""
cleanup() {
  if [ -n "$wt" ]; then
    rm -rf "$wt" "$CI_CACHE_DIR/gowork/$(printf '%s' "$wt" | cksum | cut -d' ' -f1)"
    git -C "$ROOT" worktree prune
  fi
  rm -rf "$scratch"
}
trap cleanup EXIT

# 1. Fixture: a pinned module replaced by the go.work (block form, with a
# version), one it does not mention, and a relative replace that is not a pin.
fx="$scratch/fixture"
mkdir -p "$fx/repo/libs/sdk" "$fx/repo/tool" "$fx/repo/other" "$fx/pins/sdk" "$fx/pins/extra"
gomod() { printf 'module %s\n\ngo 1.21\n%s' "$2" "${3:-}" > "$1/go.mod"; }
gomod "$fx/pins/sdk" example.com/sdk
echo 'package sdk; const Name = "pinned"' > "$fx/pins/sdk/sdk.go"
gomod "$fx/pins/extra" example.com/extra
echo 'package extra; const Name = "extra"' > "$fx/pins/extra/extra.go"
gomod "$fx/repo/other" example.com/other
echo 'package other; const Name = "other"' > "$fx/repo/other/other.go"
gomod "$fx/repo" example.com/app $'\nrequire (\n\texample.com/sdk v0.0.0\n\texample.com/extra v0.0.0\n\texample.com/other v0.0.0\n)\n'
cat > "$fx/repo/main.go" <<'GO'
package main

import (
	"example.com/extra"
	"example.com/other"
	"example.com/sdk"
)

func main() { println(sdk.Name, extra.Name, other.Name) }
GO
gomod "$fx/repo/tool" example.com/app/tool $'\nrequire example.com/sdk v0.0.0\n'
printf 'package main\n\nimport "example.com/sdk"\n\nfunc main() { println(sdk.Name) }\n' > "$fx/repo/tool/main.go"
cat > "$fx/repo/go.work" <<'WORK'
go 1.21

use (
	.
	// a comment
)

use ./tool

replace (
	example.com/sdk v0.0.0 => ./libs/sdk // the submodule
)

replace example.com/other => ./other
WORK
pins="example.com/sdk"$'\t'"libs/sdk"$'\t'"$fx/pins/sdk"$'\n'"example.com/extra"$'\t'"libs/extra"$'\t'"$fx/pins/extra"$'\n'

log "go_work_rewrite on a fixture"
out="$scratch/out/go.work"
mkdir -p "$(dirname "$out")"
go_work_rewrite "$fx/repo" "$pins" < "$fx/repo/go.work" > "$out" || die "go_work_rewrite failed on the fixture"
for m in example.com/sdk example.com/extra example.com/other; do
  n="$(grep -cE "^(replace)?[[:space:]]*$m( |$)" "$out" || true)"
  [ "$n" = 1 ] || { cat "$out" >&2; die "$m has $n replaces in the generated go.work, want 1"; }
done
grep -qF "example.com/sdk => $fx/pins/sdk" "$out" || { cat "$out" >&2; die "example.com/sdk is not replaced with its pinned copy"; }
got="$(cd "$fx/repo" && GOWORK="$out" GOPROXY=off GOFLAGS='' go run . 2>&1)" || { cat "$out" >&2; die "go run with the generated go.work: $got"; }
[ "$got" = "pinned extra other" ] || die "fixture printed '$got', want 'pinned extra other'"
got="$(cd "$fx/repo/tool" && GOWORK="$out" GOPROXY=off GOFLAGS='' go run . 2>&1)" || die "go run ./tool with the generated go.work: $got"

log "go_work_rewrite fails on a ./libs replace with no pin"
printf 'go 1.21\n\nuse .\n\nreplace example.com/gone => ./libs/gone\n' > "$fx/missing.work"
if err="$(go_work_rewrite "$fx/repo" "$pins" < "$fx/missing.work" 2>&1 >/dev/null)"; then
  die "go_work_rewrite accepted a ./libs replace with no pinned copy"
fi
grep -q 'example.com/gone' <<<"$err" || die "the missing-pin error does not name the module: $err"

# 2. This repo with empty libs/*.
empty=1
for dir in "$ROOT"/libs/*/; do
  [ -f "$dir/go.mod" ] && empty=0
done
target="$ROOT"
if [ "$empty" = 0 ]; then
  wt="$scratch/worktree"
  x git -C "$ROOT" worktree add -q --detach "$wt" HEAD
  target="$wt"
fi
log "go_workspace on $target (libs/* empty)"
# Not CI: in CI go_workspace leaves empty libs/* alone.
(
  ROOT="$target"
  cd "$ROOT" || exit 1
  unset CI GOWORK
  go_workspace
  [ -n "${GOWORK:-}" ] || die "go_workspace set no GOWORK with empty libs/*"
  x go list -m >/dev/null
)
log "ok"
