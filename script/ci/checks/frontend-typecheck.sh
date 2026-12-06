#!/usr/bin/env bash
# Type-check the web UI (frontend/, tsc --noEmit).
# CI: verify-frontend.yml (PR), build-frontend.yml (release).
# paths: frontend/* openapi.json !frontend/*.md
. "$(dirname "$0")/../lib.sh" "$@"
frontend_ready
xin frontend pnpm typecheck
