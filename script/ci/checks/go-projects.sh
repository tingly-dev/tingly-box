#!/usr/bin/env bash
# go vet and go test -race of the projects module.
# CI: daily.yml (test-projects).
# paths: projects/* agentboot/* agentskills/* imbot/* remote/* sandbox/* swagger/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
xin projects go vet ./...
xin projects go test -race ./...
