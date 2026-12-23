#!/usr/bin/env bash
# Three full server processes: functional matrix and repeated validated load.
# CI: harness-template.yml (trio-functional-load leg).
# paths: internal/protocol/* internal/protocolserver/* internal/protocoltest/* internal/forwarding/* internal/server/* internal/typ/* vmodel/* ai/* cli/harness/* libs/* go.mod go.sum go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
x go run ./cli/harness trio --skip-memory --body-mb=0.25 --rounds=2 --per-worker=2 --load-routes=all --json
