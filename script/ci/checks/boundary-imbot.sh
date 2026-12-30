#!/usr/bin/env bash
# imbot (the IM platform adapters) imports no other module of this repository.
# CI: daily.yml (test-imbot-module).
# paths: imbot/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
deps="$(xin imbot go list -deps -test -f '{{with .Module}}{{.Path}}{{end}}' ./...)"
bad="$(grep '^github.com/tingly-dev/tingly-box' <<<"$deps" | grep -vx 'github.com/tingly-dev/tingly-box/imbot' | sort -u || true)"
[ -z "$bad" ] || die "imbot imports $(paste -sd, - <<<"$bad"); it is a leaf library (Remote and Tingly Box import it)"
