#!/usr/bin/env bash
# go vet and go test -race of the agentskills module (-short and only the affected packages in quick mode).
# CI: daily.yml (test-agentskills).
# paths: agentskills/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
mapfile -t pkgs < <(go_packages agentskills)
[ "${#pkgs[@]}" -gt 0 ] || exit 0
xin agentskills go vet "${pkgs[@]}"
# shellcheck disable=SC2046 # go_short prints one word or nothing
xin agentskills go test -race $(go_short) "${pkgs[@]}"
