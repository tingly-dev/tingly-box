#!/usr/bin/env bash
# Unit tests of the web UI (vitest run in frontend/), without @tingly/projects' own
# tests: frontend-projects runs those.
# Quick mode runs only the test files that import a changed file (vitest --changed).
# Test workers: CI_WORKERS, else locally from the free cores (2..8). CI_SHARD=K/N
# runs one shard of the files (CI splits the suite over two jobs).
# CI: verify-frontend.yml (PR, job "Unit tests", one per shard).
# paths: frontend/* openapi.json !frontend/*.md
. "$(dirname "$0")/../lib.sh" "$@"
frontend_ready
mapfile -t scope < <(vitest_scope)
shard="$(vitest_shard)"
workers="$(workers_flag --maxWorkers)"
# shellcheck disable=SC2086 # $shard and $workers are one word or nothing
xin frontend pnpm test --exclude 'packages/projects/**' "${scope[@]}" $shard $workers
