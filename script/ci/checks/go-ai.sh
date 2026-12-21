#!/usr/bin/env bash
# go vet and go test -race of the ai module (-short and only the affected packages in quick mode).
# CI: daily.yml (test-ai).
# paths: ai/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
mapfile -t pkgs < <(go_packages ai)
[ "${#pkgs[@]}" -gt 0 ] || exit 0
xin ai go vet "${pkgs[@]}"
# shellcheck disable=SC2046 # go_short prints one word or nothing
xin ai go test -race $(go_short) "${pkgs[@]}"
