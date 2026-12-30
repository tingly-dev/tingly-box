#!/bin/sh
set -eu
if [ "${SQLITE_LIBC:-}" = musl ]; then
    exec docker run --rm -v "$(realpath "$1"):/cli:ro" -v "$(realpath "$0"):/smoke:ro" alpine:3.22 sh /smoke /cli
fi
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
"$1" --config-dir "$tmp/config" provider add sqlite-smoke https://example.invalid dummy openai
test -s "$tmp/config/db/tingly.db"
"$1" --config-dir "$tmp/config" provider list > "$tmp/list"
grep -F sqlite-smoke "$tmp/list"
