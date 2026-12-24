#!/bin/sh
# CLI-only Go entry point. Keep the normal workspace (including Wails) on mattn.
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

# Use the same directory as the active workspace to preserve relative paths.
# The CI workspace can live outside the checkout when submodules are absent.
base=$(go env GOWORK)
case "$base" in ""|off) base="$PWD/go.work" ;; esac
if command -v cygpath >/dev/null; then base=$(cygpath -u "$base"); fi
work=$(mktemp "$(dirname "$base")/.nocgo.XXXXXXXX")
trap 'rm -f "$work" "$work.sum"' EXIT
cp "$base" "$work"
cp build/cli.sum "$work.sum"
GOWORK=$work
if command -v cygpath >/dev/null; then GOWORK=$(cygpath -w "$work"); fi
export GOWORK
fork=github.com/tingly-dev/puresqlite
version=$(awk -v fork="$fork" '$1==fork && $2 !~ /\/go.mod$/ {print $2}' build/cli.sum)
driver=github.com/mattn/go-sqlite3
go work edit -replace="$driver=$fork@$version"

os=$(go env GOOS)
arch=$(go env GOARCH)
case "$os/$arch" in
    linux/amd64|linux/arm64|darwin/amd64|darwin/arm64|windows/amd64|windows/arm64) ;;
    *) echo "Unsupported puresqlite target: $os/$arch" >&2; exit 1 ;;
esac
# Hardened macOS validates the team of every loaded dylib. Sign a private
# copy before embedding it. The verified Go module cache stays untouched.
if [ "$os" = darwin ] && [ -n "${APPLE_SIGNING_IDENTITY:-}" ]; then
    src=$(go list -f '{{.Dir}}' "$driver")
    signed=$(mktemp -d)
    trap 'rm -f "$work" "$work.sum"; rm -rf "$signed"' EXIT
    mkdir "$signed/native"
    cp "$src"/*.go "$src/go.mod" "$signed/"
    lib="native/sqlite_darwin_$arch.dylib"
    cp "$src/$lib" "$signed/$lib"
    chmod u+w "$signed/$lib"
    codesign --force --timestamp --sign "$APPLE_SIGNING_IDENTITY" "$signed/$lib"
    codesign --verify --strict "$signed/$lib"
    go work edit -replace="$driver=$signed"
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
