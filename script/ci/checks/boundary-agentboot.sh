#!/usr/bin/env bash
# agentboot (the Claude Code runtime under Projects) imports no module of this repository but sandbox.
# CI: daily.yml (test-agentboot).
# paths: agentboot/* sandbox/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
deps="$(xin agentboot go list -deps -test -f '{{with .Module}}{{.Path}}{{end}}' ./...)"
bad="$(grep '^github.com/tingly-dev/tingly-box' <<<"$deps" | grep -vxE 'github.com/tingly-dev/tingly-box/(agentboot|sandbox)' | sort -u || true)"
[ -z "$bad" ] || die "agentboot imports $(paste -sd, - <<<"$bad"); it may depend only on sandbox (Projects and Remote import agentboot)"
