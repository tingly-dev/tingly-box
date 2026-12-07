#!/usr/bin/env bash
# Offline validity check of the embedded model catalogs (go run ./cli/harness catalog check).
# CI: daily.yml (catalog-check).
# paths: internal/catalog/* cli/harness/* !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
x go run ./cli/harness catalog check
