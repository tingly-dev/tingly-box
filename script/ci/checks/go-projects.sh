#!/usr/bin/env bash
# go vet and go test -race of the projects module (-short and only the affected packages in quick mode).
# CI: daily.yml (test-projects).
# paths: projects/* agentboot/* agentskills/* imbot/* remote/* sandbox/* swagger/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
mapfile -t pkgs < <(go_packages projects)
[ "${#pkgs[@]}" -gt 0 ] || exit 0
xin projects go vet "${pkgs[@]}"
# shellcheck disable=SC2046 # go_short prints one word or nothing
xin projects go test -race $(go_short) "${pkgs[@]}"
