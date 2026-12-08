#!/usr/bin/env bash
# The config apply harness: Claude Code / Codex apply driven through the real router into an isolated HOME (renames, 1M, forwarded ports, re-apply over a user's settings).
# CI: harness-config-apply.yml (PRs touching config apply).
# covered-by: go-root
# paths: internal/server/* internal/config/* internal/agent/* internal/middleware/* internal/tbclient/* ai/agent/* script/ci/checks/harness-config-apply.sh !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
x go test -race -count=1 -run 'TestConfigApplyHarness' ./internal/server/
