#!/usr/bin/env bash
# go vet and go test -race of the root module (Tingly Box itself, without gui/wails3; -short and only the affected packages in quick mode).
# ./... from the root covers only the root module's packages; gui/wails3 and the
# other workspace modules are their own modules with their own checks.
# CI: daily.yml (test-root).
# paths: *.go go.mod go.sum go.work cli/* internal/* pkg/* ai/* afk/* agentboot/* agentskills/* imbot/* projects/* remote/* sandbox/* swagger/* vmodel/* libs/* !*.md !*/.design/* !*/.research/* internal/web/dist/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
mapfile -t pkgs < <(go_packages .)
[ "${#pkgs[@]}" -gt 0 ] || exit 0
x go vet "${pkgs[@]}"
# shellcheck disable=SC2046 # go_short prints one word or nothing
no_tmp_leaks go test -race $(go_short) "${pkgs[@]}"
