#!/usr/bin/env bash
# The config apply harness: Claude Code / Codex apply driven through the real router into an isolated HOME (renames, 1M, forwarded ports, re-apply over a user's settings).
# CI: verify-config-apply.yml (PRs touching config apply); daily.yml runs it within go-root.
# covered-by: go-root
# paths: internal/server/module/configapply/* internal/server/module/scenario/* internal/server/module/projects/* internal/tbclient/* internal/lock/* internal/app/* internal/command/agent_command.go internal/command/cc_command.go internal/server/configapply_harness_test.go internal/server/server.go internal/toolconfig/* internal/usecase/agent*.go internal/command/tui/agent_mode.go internal/command/tui/quickstart.go internal/command/profile_launch.go internal/config/server_settings.go internal/config/cc_slots.go !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
x go test -race -count=1 -run 'TestConfigApplyHarness' ./internal/server/
