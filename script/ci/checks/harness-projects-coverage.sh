#!/usr/bin/env bash
# Coverage of Projects by feature area under the in-process harness (projects/internal/harness): a report, not a gate.
# CI: daily.yml (test-projects, after the tests; continue-on-error), the table also goes to the job summary.
# paths: projects/internal/* agentboot/* script/ci/projects-coverage-areas.py !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
out="$(mktemp -d "${TMPDIR:-/tmp}/projects-coverage.XXXXXX")"
pkgs=github.com/tingly-dev/tingly-box/projects/...,github.com/tingly-dev/tingly-box/agentboot/...
xin projects go test -count=1 -coverpkg="$pkgs" -coverprofile="$out/inproc.out" ./internal/harness/
x python3 -I "$ROOT/script/ci/projects-coverage-areas.py" "$out/inproc.out" | tee "$out/areas.txt"
if [ -z "$DRY_RUN" ] && [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
  {
    echo '### Projects coverage by area (in-process harness)'
    echo '```'
    cat "$out/areas.txt"
    echo '```'
  } >>"$GITHUB_STEP_SUMMARY"
fi
