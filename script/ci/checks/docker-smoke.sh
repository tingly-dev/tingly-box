#!/usr/bin/env bash
# Docker bind-mount smoke test (#1662): build an image from build/docker/ and run
# it against a fresh, unchowned host directory. Usage: docker-smoke.sh [build|npm]...
# (default: both). The build image compiles the source, so it needs the libs/*
# submodules checked out; locally it needs passwordless sudo and a free port 12580.
# CI: harness-docker.yml (PR and main, on build/docker/**).
# paths: build/docker/* .github/scripts/docker-smoke-test.sh
. "$(dirname "$0")/../lib.sh" "$@"
command -v docker >/dev/null || die "docker is not on PATH"
# The smoke test publishes port 12580 and reads the mount back with sudo once
# the entrypoint has chowned it to UID 999 (CI runners have both).
if [ -z "$DRY_RUN" ] && [ "$(id -u)" != 0 ]; then
  sudo -n true 2>/dev/null || die "needs passwordless sudo (the entrypoint chowns the mount to UID 999)"
fi
if [ -z "$DRY_RUN" ] && ss -Hltn 'sport = :12580' 2>/dev/null | grep -q .; then
  die "port 12580 is in use (the smoke test publishes it)"
fi
variants=("${ARGS[@]}")
[ "${#variants[@]}" -gt 0 ] || variants=(build npm)
for v in "${variants[@]}"; do
  case "$v" in build | npm) ;; *) die "unknown image '$v' (build or npm)" ;; esac
  if [ "$v" = build ] && [ ! -f libs/openai-go/go.mod ]; then
    die "libs/* submodules are empty: git submodule update --init --recursive"
  fi
  x docker build -f "build/docker/docker.$v.Dockerfile" -t "tingly-box-smoke:$v" .
  x .github/scripts/docker-smoke-test.sh "tingly-box-smoke:$v" /app/.tingly-box
done
