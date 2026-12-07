#!/usr/bin/env bash
# Projects must not depend on Tingly Box's root module (Tingly Box imports it, never the reverse).
# CI: daily.yml (test-projects).
# paths: projects/* agentboot/* agentskills/* imbot/* remote/* sandbox/* swagger/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
deps="$(xin projects go list -deps -f '{{with .Module}}{{.Path}}{{end}}' ./...)"
if grep -qx 'github.com/tingly-dev/tingly-box' <<<"$deps"; then
  die "projects imports github.com/tingly-dev/tingly-box (the root module); go through Host instead"
fi
