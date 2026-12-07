#!/usr/bin/env bash
# The multi-hop usage phase of harness duo (#3017): client → 3 tb hops → mock provider, usage incl. cache read/write at every hop.
# CI: daily.yml (harness: the duo-functional leg of harness-template.yml runs `harness duo --skip-memory`, which includes this phase).
# paths: internal/protocol/* internal/protocolserver/* internal/protocoltest/* internal/forwarding/* internal/toolengine/* internal/server/* internal/db/* internal/typ/* vmodel/* ai/* cli/harness/* libs/* go.mod go.sum go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
x go run ./cli/harness duo --skip-func --skip-memory
