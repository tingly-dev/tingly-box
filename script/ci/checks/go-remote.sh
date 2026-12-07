#!/usr/bin/env bash
# go vet and go test -race of the remote module (-short in quick mode).
# CI: daily.yml (test-remote).
# paths: remote/* agentboot/* imbot/* sandbox/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
xin remote go vet ./...
# shellcheck disable=SC2046 # go_short prints one word or nothing
xin remote go test -race $(go_short) ./...
