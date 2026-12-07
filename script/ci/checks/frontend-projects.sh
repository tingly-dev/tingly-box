#!/usr/bin/env bash
# @tingly/projects (the Projects web UI): typecheck, unit tests and build (quick
# mode: incremental tsc, only the test files that import a changed file).
# Test workers: CI_WORKERS (default 4 locally). The package imports only
# @tingly/ui from the rest of frontend/, so `run changed` picks it for those two
# packages and the workspace manifests; CI runs it on every frontend change.
# CI: verify-frontend.yml (PR).
# paths: frontend/packages/projects/* frontend/packages/ui/* frontend/package.json frontend/pnpm-lock.yaml frontend/pnpm-workspace.yaml !frontend/*.md
. "$(dirname "$0")/../lib.sh" "$@"
frontend_ready
mapfile -t tsc < <(tsc_flags projects)
mapfile -t scope < <(vitest_scope)
xin frontend pnpm --filter @tingly/projects typecheck "${tsc[@]}"
# shellcheck disable=SC2046 # workers_flag prints one word or nothing
xin frontend pnpm --filter @tingly/projects test "${scope[@]}" $(workers_flag --maxWorkers)
xin frontend pnpm --filter @tingly/projects build
