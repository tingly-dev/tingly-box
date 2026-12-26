#!/usr/bin/env bash
# The ai module imports no other module of this repository, and its public ai/agent package only the standard library.
# CI: daily.yml (test-ai).
# paths: ai/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
deps="$(xin ai go list -deps -test -f '{{with .Module}}{{.Path}}{{end}}' ./...)"
bad="$(grep '^github.com/tingly-dev/tingly-box' <<<"$deps" | grep -vx 'github.com/tingly-dev/tingly-box/ai' | sort -u || true)"
[ -z "$bad" ] || die "ai imports $(paste -sd, - <<<"$bad"); it is a leaf library"
# ai/agent is public and promises its importers a standard-library-only
# dependency set; its own tests may use anything.
pkgs="$(xin ai go list -deps -f '{{if not .Standard}}{{.ImportPath}}{{end}}' ./agent/...)"
bad="$(grep -v '^github.com/tingly-dev/tingly-box/ai/agent\(/.*\)\?$' <<<"$pkgs" | sort -u || true)"
[ -z "$bad" ] || die "ai/agent imports non-standard packages: $(paste -sd, - <<<"$bad"); it must stay standard-library-only"
