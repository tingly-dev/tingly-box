#!/usr/bin/env bash
# Unit tests of the web UI (vitest run in frontend/), without @tingly/projects' own
# tests: frontend-projects runs those (the same job in CI runs both checks).
# Quick mode runs only the test files that import a changed file (vitest --changed).
# Test workers: CI_WORKERS (default 4 locally: a full run flakes on a busy machine).
# CI: verify-frontend.yml (PR).
# paths: frontend/* openapi.json !frontend/*.md
. "$(dirname "$0")/../lib.sh" "$@"
frontend_ready
mapfile -t scope < <(vitest_scope)
# shellcheck disable=SC2046 # workers_flag prints one word or nothing
xin frontend pnpm test --exclude 'packages/projects/**' "${scope[@]}" $(workers_flag --maxWorkers)
