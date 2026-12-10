#!/usr/bin/env bash
# go vet and go test -race of the agentboot module (-short in quick mode): the
# Claude Code runtime under Projects (engine, claude adapter, pool, process).
# CI: daily.yml (test-agentboot).
# paths: agentboot/* sandbox/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
xin agentboot go vet ./...
# shellcheck disable=SC2046 # go_short prints one word or nothing
xin agentboot go test -race $(go_short) ./...
