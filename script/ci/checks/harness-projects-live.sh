#!/usr/bin/env bash
# The live Projects harness: every builtin journey against the real server and the real claude CLI with a scripted vmodel model, plus coverage by area.
# CI: none (needs the claude CLI); run it when the live harness, vmodel/script or Claude Code changes.
# paths: projects/internal/harness/live/* projects/cmd/tingly-project/harness.go vmodel/script/* vmodel/spec/* !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
command -v claude >/dev/null || skip "the claude CLI is not on PATH"
go_workspace
isolate_home
# The journeys run claude under their own HOME; this keeps any update off the
# shared install (the runner sets it for claude too).
export DISABLE_AUTOUPDATER=1
work="$(mktemp -d "${TMPDIR:-/tmp}/projects-live.XXXXXX")"
pkgs=github.com/tingly-dev/tingly-box/projects/...,github.com/tingly-dev/tingly-box/agentboot/...
x ./build/cli-go.sh build -o "$work/tingly-box" ./cli/tingly-box
x go build -o "$work/tingly-project" ./projects/cmd/tingly-project
x go build -cover -coverpkg="$pkgs" -o "$work/tingly-project-cover" ./projects/cmd/tingly-project
# Claude Code embeds every CLAUDE.md above its working directory: the runs go
# under /dev/shm when it is there, away from the checkout's.
root="$work/runs"
[ -d /dev/shm ] && [ -w /dev/shm ] && root="$(mktemp -d /dev/shm/projects-live.XXXXXX)"
mapfile -t journeys < <("$work/tingly-project" harness list | awk 'NF {print $1}')
x "$work/tingly-project" harness run "${journeys[@]}" --tb "$work/tingly-box" \
  --projects-bin "$work/tingly-project-cover" --cover-dir "$work/cover" --root "$root"
x go tool covdata textfmt -i="$work/cover" -o "$work/live.out"
x python3 -I "$ROOT/script/ci/projects-coverage-areas.py" "$work/live.out"
rmdir "$root" 2>/dev/null || true
