#!/usr/bin/env bash
# go vet and go test -race of the agentskills module (-short in quick mode).
# CI: daily.yml (test-agentskills).
# paths: agentskills/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
xin agentskills go vet ./...
# shellcheck disable=SC2046 # go_short prints one word or nothing
xin agentskills go test -race $(go_short) ./...
