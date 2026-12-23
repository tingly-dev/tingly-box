#!/usr/bin/env bash
# Install frontend/ (pnpm install --frozen-lockfile) and generate the API client
# from the committed openapi.json (pnpm gen:api). The frontend checks run this
# themselves when frontend/node_modules is missing.
# CI: the setup-frontend action, after Node, pnpm and the store cache.
. "$(dirname "$0")/../lib.sh" "$@"
command -v pnpm >/dev/null || die "pnpm is not on PATH (corepack enable)"
xin frontend pnpm approve-builds --all
xin frontend pnpm install --frozen-lockfile
xin frontend pnpm gen:api
