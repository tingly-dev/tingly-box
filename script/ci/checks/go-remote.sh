#!/usr/bin/env bash
# go vet and go test -race of the remote module.
# CI: daily.yml (test-remote).
# paths: remote/* agentboot/* imbot/* sandbox/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
xin remote go vet ./...
xin remote go test -race ./...
