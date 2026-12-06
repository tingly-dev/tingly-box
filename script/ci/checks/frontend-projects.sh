#!/usr/bin/env bash
# @tingly/projects (the Projects web UI): typecheck, unit tests and build.
# Test workers: CI_WORKERS (default 4 locally).
# CI: verify-frontend.yml (PR).
# paths: frontend/* openapi.json !frontend/*.md
. "$(dirname "$0")/../lib.sh" "$@"
frontend_ready
xin frontend pnpm --filter @tingly/projects typecheck
# shellcheck disable=SC2046 # workers_flag prints one word or nothing
xin frontend pnpm --filter @tingly/projects test $(workers_flag --maxWorkers)
xin frontend pnpm --filter @tingly/projects build
