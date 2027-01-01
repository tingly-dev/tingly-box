#!/usr/bin/env bash
# mcphub is the shared bottom layer: it must not import any other Tingly module (Tingly Box, Projects and Remote import it).
# CI: daily.yml (test-mcphub).
# paths: mcphub/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
deps="$(xin mcphub go list -deps -f '{{with .Module}}{{.Path}}{{end}}' ./...)"
if grep -E '^github.com/tingly-dev/' <<<"$deps" | grep -qvx 'github.com/tingly-dev/tingly-box/mcphub'; then
  die "mcphub imports another Tingly module; pass host data in through an interface the host implements"
fi
