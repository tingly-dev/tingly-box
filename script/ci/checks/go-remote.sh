#!/usr/bin/env bash
# go vet and go test -race of the remote module (-short and only the affected packages in quick mode).
# CI: daily.yml (test-remote).
# paths: remote/* agentboot/* imbot/* sandbox/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
mapfile -t pkgs < <(go_packages remote)
[ "${#pkgs[@]}" -gt 0 ] || exit 0
xin remote go vet "${pkgs[@]}"
# shellcheck disable=SC2046 # go_short prints one word or nothing
xin remote go test -race $(go_short) "${pkgs[@]}"
