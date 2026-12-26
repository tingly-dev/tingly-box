#!/usr/bin/env bash
# go vet and go test -race of the swagger module (the OpenAPI route and schema generator; -short and only the affected packages in quick mode).
# go-root's ./... stays in the root module, so nothing else tests swagger's own
# packages; openapi-diff only checks the generated document.
# CI: daily.yml (test-swagger).
# paths: swagger/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
mapfile -t pkgs < <(go_packages swagger)
[ "${#pkgs[@]}" -gt 0 ] || exit 0
xin swagger go vet "${pkgs[@]}"
# shellcheck disable=SC2046 # go_short prints one word or nothing
xin swagger go test -race $(go_short) "${pkgs[@]}"
