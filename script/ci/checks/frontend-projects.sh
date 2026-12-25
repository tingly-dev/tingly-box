#!/usr/bin/env bash
# @tingly/projects (the Projects web UI): typecheck, unit tests and build (quick
# mode: incremental tsc, only the test files that import a changed file).
# Test workers: CI_WORKERS, else locally from the free cores (2..8). CI_SHARD=K/N
# runs one shard of the tests; typecheck and build then run in shard 1 only. The
# package imports only @tingly/ui from the rest of frontend/, so `run changed`
# picks it for those two packages and the workspace manifests; CI runs it on
# every frontend change.
# CI: verify-frontend.yml (PR, job "Projects web UI", one per shard).
# paths: frontend/packages/projects/* frontend/packages/ui/* frontend/package.json frontend/pnpm-lock.yaml frontend/pnpm-workspace.yaml !frontend/*.md
. "$(dirname "$0")/../lib.sh" "$@"
frontend_ready
mapfile -t scope < <(vitest_scope)
shard="$(vitest_shard)"
if first_shard; then
  mapfile -t tsc < <(tsc_flags projects)
  xin frontend pnpm --filter @tingly/projects typecheck "${tsc[@]}"
fi
workers="$(workers_flag --maxWorkers)"
# shellcheck disable=SC2086 # $shard and $workers are one word or nothing
xin frontend pnpm --filter @tingly/projects test "${scope[@]}" $shard $workers
if first_shard; then
  xin frontend pnpm --filter @tingly/projects build
fi
