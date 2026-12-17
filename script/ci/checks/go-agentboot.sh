#!/usr/bin/env bash
# go vet and go test -race of the agentboot module (-short and only the affected packages in quick mode): the
# Claude Code runtime under Projects (engine, claude adapter, pool, process).
# CI: daily.yml (test-agentboot).
# paths: agentboot/* sandbox/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
mapfile -t pkgs < <(go_packages agentboot)
[ "${#pkgs[@]}" -gt 0 ] || exit 0
xin agentboot go vet "${pkgs[@]}"
# shellcheck disable=SC2046 # go_short prints one word or nothing
xin agentboot go test -race $(go_short) "${pkgs[@]}"
