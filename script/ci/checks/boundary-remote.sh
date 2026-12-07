#!/usr/bin/env bash
# Remote must not depend on the root module or on Projects (they import Remote; its ports live in remote/agent).
# CI: daily.yml (test-remote).
# paths: remote/* agentboot/* imbot/* sandbox/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
deps="$(xin remote go list -deps -f '{{with .Module}}{{.Path}}{{end}}' ./...)"
if grep -qxE 'github.com/tingly-dev/tingly-box|github.com/tingly-dev/tingly-box/projects' <<<"$deps"; then
  die "remote imports the root module or projects; define a port in remote/agent instead"
fi
