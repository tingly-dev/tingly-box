#!/usr/bin/env bash
# go vet and go test -race of the root module (Tingly Box itself, without gui/wails3; -short in quick mode).
# ./... from the root covers only the root module's packages; gui/wails3 and the
# other workspace modules are their own modules with their own checks.
# CI: daily.yml (test-root).
# paths: *.go go.mod go.sum go.work cli/* internal/* pkg/* ai/* afk/* agentboot/* agentskills/* imbot/* projects/* remote/* sandbox/* swagger/* vmodel/* libs/* !*.md !*/.design/* !*/.research/* internal/web/dist/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
x go vet ./...
# shellcheck disable=SC2046 # go_short prints one word or nothing
x go test -race $(go_short) ./...
