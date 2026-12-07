#!/usr/bin/env bash
# The Tingly IM and Projects integration harness (go test -race -run '^TestTingly' of internal/server/module/projects).
# CI: daily.yml (test-imbot).
# covered-by: go-root (its go test ./... runs these tests too; run changed/all drop this check then)
# paths: internal/* imbot/* projects/* remote/* agentboot/* go.work go.mod !*.md !*/.design/* !*/.research/* internal/web/dist/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
x go test -race ./internal/server/module/projects -run '^TestTingly' -count=1
