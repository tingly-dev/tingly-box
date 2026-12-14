#!/usr/bin/env bash
# Install, test and build the homepage (homepage/, Vite + TypeScript) into homepage/dist.
# CI: homepage.yml (PR, and the Pages deploy on main).
# paths: homepage/* frontend/src/assets/icons/*
. "$(dirname "$0")/../lib.sh" "$@"
xin homepage pnpm install --frozen-lockfile
xin homepage pnpm test
xin homepage pnpm build
