#!/bin/sh
# CLI-only Go entry point. Go build tags select the SQLite driver.
set -eu
cd "$(dirname "$0")/.."
export CGO_ENABLED=${CGO_ENABLED:-0}
if [ "$#" -eq 0 ]; then
    set -- build -o "./build/tingly-box$(go env GOEXE)" ./cli/tingly-box
fi
case "$CGO_ENABLED" in
    1) exec go "$@" ;;
    0) ;;
    *) echo "CGO_ENABLED must be 0 or 1" >&2; exit 2 ;;
esac

os=$(go env GOOS)
arch=$(go env GOARCH)
case "$os/$arch" in
    linux/amd64|linux/arm64|darwin/amd64|darwin/arm64|windows/amd64|windows/arm64) ;;
    *) echo "Unsupported puresqlite target: $os/$arch" >&2; exit 1 ;;
esac
# Hardened macOS validates the team of every loaded dylib. Sign a private
# copy before embedding it. The verified Go module cache stays untouched.
if [ "$os" = darwin ] && [ -n "${APPLE_SIGNING_IDENTITY:-}" ]; then
    driver=github.com/tingly-dev/puresqlite
    src=$(go list -f '{{.Dir}}' "$driver")
    signed=$(mktemp -d)
    trap 'rm -rf "$signed"' EXIT
    mkdir "$signed/native" "$signed/autodriver"
    cp "$src/autodriver"/*.go "$signed/autodriver/"
    cp "$src"/*.go "$src/go.mod" "$signed/"
    lib="native/sqlite_darwin_$arch.dylib"
    cp "$src/$lib" "$signed/$lib"
    chmod u+w "$signed/$lib"
    codesign --force --timestamp --sign "$APPLE_SIGNING_IDENTITY" "$signed/$lib"
    codesign --verify --strict "$signed/$lib"
    # Go forbids overlays beneath GOMODCACHE. Redirect only this signed
    # build to the private copy through a read-only overlay of go.mod.
    cp go.mod "$signed/app.mod"
    go mod edit -replace="$driver=$signed" "$signed/app.mod"
    python3 -c 'import json,sys; print(json.dumps({"Replace": {"go.mod": sys.argv[1]}}))' \
        "$signed/app.mod" > "$signed/overlay.json"
    command=$1
    shift
    set -- "$command" "-overlay=$signed/overlay.json" "$@"
fi
if [ "$os" = linux ]; then
    libc=${SQLITE_LIBC:-}
    if [ -z "$libc" ]; then
        libc=glibc
        if [ -f /etc/alpine-release ]; then libc=musl; fi
    fi
    case "$libc/$arch" in
        glibc/amd64) loader=/lib64/ld-linux-x86-64.so.2 ;;
        glibc/arm64) loader=/lib/ld-linux-aarch64.so.1 ;;
        musl/amd64) loader=/lib/ld-musl-x86_64.so.1 ;;
        musl/arm64) loader=/lib/ld-musl-aarch64.so.1 ;;
        *) echo "SQLITE_LIBC must be glibc or musl" >&2; exit 2 ;;
    esac
    # Merge explicit build flags so release metadata cannot override the ELF loader.
    command=$1
    shift
    tags=
    ldflags=
    remaining=$#
    while [ "$remaining" -gt 0 ]; do
        arg=$1
        shift
        remaining=$((remaining - 1))
        case "$arg" in
            -tags|-ldflags)
                [ "$remaining" -gt 0 ] || exit 2
                arg="$arg=$1"
                shift
                remaining=$((remaining - 1)) ;;
        esac
        case "$arg" in
            -tags=*) tags=${arg#*=} ;;
            -ldflags=*) ldflags=${arg#*=} ;;
            *) set -- "$@" "$arg" ;;
        esac
    done
    if [ "$libc" = musl ]; then tags=${tags:+$tags,}musl; fi
    if [ -n "$tags" ]; then set -- "-tags=$tags" "$@"; fi
    set -- "$command" "-ldflags=$ldflags -I=$loader" "$@"
fi
go "$@"
