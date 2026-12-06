#!/usr/bin/env bash
# Docker bind-mount smoke test (#1662): build an image from build/docker/ and run
# it against a fresh, unchowned host directory. Usage: docker-smoke.sh [build|npm]...
# (default: both). The build image compiles the source, so it needs the libs/*
# submodules checked out.
# CI: harness-docker.yml (PR and main, on build/docker/**).
# paths: build/docker/* .github/scripts/docker-smoke-test.sh
. "$(dirname "$0")/../lib.sh" "$@"
command -v docker >/dev/null || die "docker is not on PATH"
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
