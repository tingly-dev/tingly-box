#!/usr/bin/env bash
# Regenerate openapi.json (the swagger command) and fail if it differs from the
# committed one: a changed API needs `task codegen`. The command reads no config
# and writes only its output (TestSwagger_IsSideEffectFree in internal/command);
# the isolated HOME stays as a second guard. Local only for now; no workflow runs it.
# paths: internal/* pkg/* swagger/* projects/* cli/tingly-box/* openapi.json !*.md !*/.design/* !*/.research/* !*_test.go !*/testdata/* internal/web/dist/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
out="$HOME/openapi.json"
x go run ./cli/tingly-box swagger --output "$out"
[ -n "$DRY_RUN" ] && exit 0
if ! diff -u openapi.json "$out"; then
  die "openapi.json is stale: run 'task codegen' (with an isolated HOME) and commit the result"
fi
