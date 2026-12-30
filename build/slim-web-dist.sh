#!/usr/bin/env bash
# Drop the plain copy of every embedded web UI file that has a .gz sibling.
#
# `pnpm build` writes name.br and name.gz next to each text file (frontend/
# scripts/precompress.mjs). The plain copy is ~60% of the embedded UI (18 MB of
# 29 MB) and only unencoded requests need it; the server gunzips name.gz for
# those (internal/server/webui_static.go). Used by the CLI release build only:
# the desktop GUI serves the embedded files as they are, with no negotiation.
#
# usage: build/slim-web-dist.sh [dir]   (default internal/web/dist)
set -euo pipefail
dir=${1:-"$(dirname "$0")/../internal/web/dist"}
[ -d "$dir" ] || { echo "no such directory: $dir" >&2; exit 1; }
before=$(du -sk "$dir" | cut -f1)
# index.html stays: the server checks for it (server_design.go) and it is tiny.
find "$dir" -type f -name '*.gz' ! -name 'index.html.gz' -print0 |
  while IFS= read -r -d '' gz; do
    plain=${gz%.gz}
    # only files the server may gunzip (webui_static.go: compressible) and
    # only when a .br copy exists too, so modern browsers are unaffected
    case "$plain" in
      *.js|*.mjs|*.css|*.json|*.svg|*.txt|*.xml|*.wasm) ;;
      *) continue ;;
    esac
    [ -f "$plain" ] && [ -f "$plain.br" ] && rm -f "$plain"
  done
echo "slim web dist: $((before / 1024)) MB -> $(($(du -sk "$dir" | cut -f1) / 1024)) MB on disk"
