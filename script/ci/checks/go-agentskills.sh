#!/usr/bin/env bash
# go vet and go test -race of the agentskills module.
# CI: daily.yml (test-agentskills).
# paths: agentskills/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
xin agentskills go vet ./...
xin agentskills go test -race ./...
