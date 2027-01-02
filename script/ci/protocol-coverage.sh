#!/usr/bin/env bash
# Merged coverage of the protocol data plane: `go test` plus the harness phases that replaced in-process tests.
# A report, not a gate; not wired into CI. Run it once per checkout to compare a change with its base:
#   script/ci/protocol-coverage.sh [--out DIR] [--skip-harness]
# Scope: internal/protocol/..., internal/protocoltest, cli/harness. The harness is built with `go build -cover`
# and run through its modes (the CI legs of harness-template.yml that need no Python/Node) with GOCOVERDIR;
# the duo/trio child servers are the same binary and write their own counters on SIGTERM (duo_serve.go).
# The main package (cli/harness) must be in -coverpkg, or the binary writes no coverage at all.
. "$(dirname "$0")/lib.sh"
go_workspace
isolate_home

out="" skip_harness=""
set -- "${ARGS[@]}"
while [ $# -gt 0 ]; do
  case "$1" in
    --out) out="$2"; shift 2 ;;
    --skip-harness) skip_harness=1; shift ;;
    *) die "unknown argument $1" ;;
  esac
done
[ -n "$out" ] || out="$(mktemp -d "${TMPDIR:-/tmp}/protocol-coverage.XXXXXX")"
mkdir -p "$out/covdata"
mod=github.com/tingly-dev/tingly-box
pkgs="$mod/internal/protocol/...,$mod/internal/protocoltest/...,$mod/cli/harness/..."

log "go test -coverpkg (profile $out/gotest.out)"
x go test -count=1 -coverpkg="$pkgs" -coverprofile="$out/gotest.out" ./internal/protocol/... ./internal/protocoltest/... ./cli/harness/...

profiles=("$out/gotest.out")
if [ -z "$skip_harness" ]; then
  x go build -cover -coverpkg="$pkgs" -o "$out/harness" ./cli/harness
  export GOCOVERDIR="$out/covdata"
  for mode in "matrix --mode=all" "matrix --mode=single --client=gosdk" "replay batch --upstream=vmodel" "lb --all" \
    "duo --batch 15 --body-mb 1" "trio --body-mb 0.25 --rounds 2 --per-worker 2 --load-routes all" routing; do
    # shellcheck disable=SC2086 # the mode string is a word list
    x "$out/harness" $mode || warn "harness $mode failed; its coverage is still merged"
  done
  unset GOCOVERDIR
  x go tool covdata textfmt -i="$out/covdata" -o="$out/harness.out"
  profiles+=("$out/harness.out")
fi
[ -z "$DRY_RUN" ] || exit 0
python3 -I "$ROOT/script/ci/protocol-coverage-merge.py" "${profiles[@]}" | tee "$out/report.txt"
log "report: $out/report.txt"
