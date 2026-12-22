#!/usr/bin/env bash
# go build and go vet of the Wails3 GUI on Linux (GTK4 + WebKitGTK 6.0 through cgo).
# Needs: apt install libgtk-4-dev libwebkitgtk-6.0-dev
# CI: daily.yml (compile-gui).
# paths: gui/* go.work internal/* pkg/* ai/* agentboot/* imbot/* projects/* remote/* sandbox/* !*.md !*/.design/* !*/.research/* !*_test.go !*/testdata/* internal/web/dist/*
. "$(dirname "$0")/../lib.sh" "$@"
if [ -z "$DRY_RUN" ] && ! pkg-config --exists gtk4 webkitgtk-6.0; then
  skip "gtk4 / webkitgtk-6.0 headers missing: apt install libgtk-4-dev libwebkitgtk-6.0-dev"
fi
go_workspace
x go build ./gui/wails3/...
x go vet ./gui/wails3/...
