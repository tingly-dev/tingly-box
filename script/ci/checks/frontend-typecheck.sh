#!/usr/bin/env bash
# Type-check the web UI (frontend/, tsc --noEmit; incremental in quick mode).
# CI: verify-frontend.yml (PR), build-frontend.yml (release).
# paths: frontend/* openapi.json !frontend/*.md
. "$(dirname "$0")/../lib.sh" "$@"
frontend_ready
mapfile -t tsc < <(tsc_flags host)
xin frontend pnpm typecheck "${tsc[@]}"
