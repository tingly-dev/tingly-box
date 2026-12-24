#!/usr/bin/env bash
# End-to-end config apply: the real binary with its Web UI in an isolated HOME, a headless browser reaching it through a forwarded port, and the CLI's agent apply (frontend/e2e/config-apply.e2e.mjs).
# Needs: Playwright's Chromium (cd frontend && pnpm exec playwright install chromium), or CHROMIUM_PATH. E2E_TMPDIR: a short temp dir for the browser (Chromium fails on a long TMPDIR); E2E_ARTIFACTS: where screenshots of failed steps go.
# CI: verify-config-apply.yml (e2e).
# paths: internal/server/module/configapply/* internal/server/module/scenario/* internal/server/module/rule/* internal/app/* internal/lock/* internal/command/agent_command.go internal/toolconfig/* internal/usecase/agent*.go internal/command/tui/agent_mode.go internal/command/tui/quickstart.go internal/command/profile_launch.go internal/config/server_settings.go frontend/e2e/* frontend/src/pages/scenario/* frontend/src/services/configApplyApi.ts frontend/src/services/profileApi.ts frontend/src/components/UnifiedRoutingGraph.tsx frontend/src/components/ModelRequestHeader.tsx frontend/src/components/rule-card/* !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
frontend_ready
if [ -z "$DRY_RUN" ] && [ -z "${CHROMIUM_PATH:-}" ] &&
  ! (cd "$ROOT/frontend" && node -e "process.exit(require('fs').existsSync(require('playwright').chromium.executablePath()) ? 0 : 1)"); then
  skip "no browser: run (cd frontend && pnpm exec playwright install chromium) or set CHROMIUM_PATH"
fi

# The binary embeds the Web UI from internal/web/dist (gitignored).
xin frontend pnpm build
x mkdir -p "$ROOT/internal/web/dist"
x cp -R "$ROOT/frontend/dist/." "$ROOT/internal/web/dist/"
bin_dir="$(mktemp -d "${TMPDIR:-/tmp}/tingly-box-e2e-bin.XXXXXX")"
x go build -o "$bin_dir/tingly-box" ./cli/tingly-box
xin frontend env TB_BIN="$bin_dir/tingly-box" TMPDIR="${E2E_TMPDIR:-${TMPDIR:-/tmp}}" node --test e2e/config-apply.e2e.mjs
