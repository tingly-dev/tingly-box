#!/usr/bin/env bash
# Publish independent optional platform packages and print only registry-ready
# exact-version package names (stdout is used to generate optionalDependencies).
# A failed platform must not prevent healthy platforms from shipping.
set -euo pipefail
VERSION="${1:?version required}"
TAG="${2:?dist-tag required}"
shift 2
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
LOGS="$(mktemp -d)"
trap 'rm -rf "$LOGS"' EXIT

ready() {
  local name="$1" version
  version="$(npm view "$name@$VERSION" version --prefer-online --fetch-retries=0 --fetch-timeout=15000 2>/dev/null)" &&
    [ "$version" = "$VERSION" ]
}

publish_one() {
  local dir="$1" name="$2" attempt
  if ! ready "$name"; then
    if ! "$SCRIPT_DIR/npm-oidc-check.sh" "$name"; then
      echo "::warning::$name@$VERSION: OIDC unavailable; omitting optional dependency"
      return 1
    fi
    if ! "$SCRIPT_DIR/npm-publish.sh" "$VERSION" "$TAG" "$dir"; then
      echo "::warning::$name@$VERSION: publish failed; checking registry anyway"
    fi
  fi
  for ((attempt=1; attempt<=10; attempt++)); do
    if ready "$name"; then return 0; fi
    if [ "$attempt" -lt 10 ]; then sleep 30; fi
  done
  echo "::warning::$name@$VERSION not visible; omitting optional dependency"
  return 1
}

i=0
for dir in "$@"; do
  i=$((i+1))
  (
    name="$(cd "$dir" && node -p 'require("./package.json").name')"
    if publish_one "$dir" "$name" > "$LOGS/$i.log" 2>&1; then
      printf '%s\n' "$name" > "$LOGS/$i.ready"
    fi
  ) &
done
wait
for ((i=1; i<=$#; i++)); do
  cat "$LOGS/$i.log" >&2
  if [ -f "$LOGS/$i.ready" ]; then cat "$LOGS/$i.ready"; fi
done
