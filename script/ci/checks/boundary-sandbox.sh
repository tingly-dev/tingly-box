#!/usr/bin/env bash
# The sandbox module (the isolation layer every host uses) imports no other module of this repository.
# CI: daily.yml (test-sandbox).
# paths: sandbox/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
deps="$(xin sandbox go list -deps -f '{{with .Module}}{{.Path}}{{end}}' ./...)"
if grep -v '^github.com/tingly-dev/tingly-box/sandbox$' <<<"$deps" | grep -q '^github.com/tingly-dev/tingly-box'; then
  die "sandbox imports another module of this repository"
fi
