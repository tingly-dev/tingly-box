#!/usr/bin/env bash
# go vet and go test -race of the imbot module (the IM platform adapters; -short and only the affected packages in quick mode).
# go-root's ./... stays in the root module and imbot-harness runs only the
# TestTingly integration tests, so nothing else tests imbot's own packages.
# CI: daily.yml (test-imbot-module).
# paths: imbot/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
mapfile -t pkgs < <(go_packages imbot)
[ "${#pkgs[@]}" -gt 0 ] || exit 0
xin imbot go vet "${pkgs[@]}"
# shellcheck disable=SC2046 # go_short prints one word or nothing
xin imbot go test -race $(go_short) "${pkgs[@]}"
