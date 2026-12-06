#!/usr/bin/env bash
# Unit tests of the web UI (vitest run in frontend/).
# Test workers: CI_WORKERS (default 4 locally: a full run flakes on a busy machine).
# CI: verify-frontend.yml (PR).
# paths: frontend/* openapi.json !frontend/*.md
. "$(dirname "$0")/../lib.sh" "$@"
frontend_ready
# shellcheck disable=SC2046 # workers_flag prints one word or nothing
xin frontend pnpm test $(workers_flag --maxWorkers)
