#!/usr/bin/env bash
# The Tingly IM and Projects integration harness (go test -race -run '^TestTingly' of internal/server/module/projects).
# CI: daily.yml (test-imbot).
# paths: internal/* imbot/* projects/* remote/* agentboot/* go.work go.mod
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
x go test -race ./internal/server/module/projects -run '^TestTingly' -count=1
