#!/usr/bin/env bash
# go build and go vet of ./cli/... (the tingly-box binary; embeds the committed placeholder dist).
# CI: daily.yml (compile-cli).
# paths: *.go go.mod go.sum go.work cli/* internal/* pkg/* ai/* afk/* agentboot/* agentskills/* imbot/* projects/* remote/* sandbox/* swagger/* vmodel/* !*.md !*/.design/* !*/.research/* !*_test.go !*/testdata/* internal/web/dist/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
x go build ./cli/...
x go vet ./cli/...
