#!/usr/bin/env bash
# Production build of the web UI (vite build + precompress into frontend/dist).
# CI: verify-frontend.yml (PR), build-frontend.yml (release).
# paths: frontend/* openapi.json !frontend/*.md
. "$(dirname "$0")/../lib.sh" "$@"
frontend_ready
xin frontend pnpm build
