#!/usr/bin/env bash
# Release build. GOOS, GOARCH and RELEASE_TAG are supplied by the matrix.
set -euo pipefail
mkdir -p dist
flags="-s -w -X main.version=${RELEASE_TAG:?}"
flags+=" -X main.gitCommit=$(git rev-parse HEAD)"
flags+=" -X main.buildTime=$(date -u '+%Y-%m-%d-%H-%M-%S')"
flags+=" -X main.goVersion=$(go env GOVERSION | sed 's/^go//')"
flags+=" -X main.platform=${GOOS:?}/${GOARCH:?}"

# Preserve the static cgo fallback. The Linux legs use native runners.
if [[ ${CGO_ENABLED:-0} == 1 ]]; then
  case "$GOOS/$GOARCH" in
    linux/*)
      export CC=musl-gcc
      flags+=' -linkmode external -extldflags=-static' ;;
    windows/arm64)
      export CC='zig cc -target aarch64-windows-gnu'
      export CXX='zig c++ -target aarch64-windows-gnu'
      flags+=' -linkmode external -extldflags=-static' ;;
  esac
fi

# The CLI serves the web UI through content negotiation, so the plain copy of
# files that also ship as .gz/.br is dead weight in the binary (~18 MB).
build/slim-web-dist.sh

build/cli-go.sh build -tags=sqlite_omit_load_extension,nomsgpack -ldflags="$flags" \
  -trimpath -o "dist/tingly-box$(go env GOEXE)" ./cli/tingly-box
