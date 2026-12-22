#!/usr/bin/env bash
# Lint the web UI: oxlint, the style-literal baseline and the API-array check.
# CI: verify-frontend.yml (PR).
# paths: frontend/* openapi.json !frontend/*.md
. "$(dirname "$0")/../lib.sh" "$@"
frontend_ready
xin frontend pnpm lint
