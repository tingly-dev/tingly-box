#!/usr/bin/env bash
# Run `go mod tidy` in every internal Go module, one after another.
#
#   script/deps/go-mod-tidy.sh            # tidy every internal module
#   script/deps/go-mod-tidy.sh --dry-run  # print the commands only
#
# Internal modules are the tracked and new untracked go.mod files outside
# libs/* (the SDK submodules have their own flow). Each module is tidied on its
# own (GOWORK=off, like go-deps.sh) with the host's Go toolchain, so go.work is
# not synced here; use script/ci/checks/go-deps.sh --fix for that.
for arg in "$@"; do
  case "$arg" in
    -h | --help)
      awk 'NR == 1 { next } /^#/ { sub(/^# ?/, ""); print; next } { exit }' "$0"
      exit 0
      ;;
  esac
done
. "$(dirname "$0")/../ci/lib.sh" "$@"
[ "${#ARGS[@]}" -eq 0 ] || die "unknown argument: ${ARGS[0]} (use --help)"
command -v go >/dev/null || die "go is not on PATH"

mapfile -t dirs < <(
  git -C "$ROOT" ls-files --cached --others --exclude-standard -- '*go.mod' ':!libs/*' |
    while IFS= read -r f; do dirname "$f"; done | sort -u
)
[ "${#dirs[@]}" -gt 0 ] || die "no internal go.mod files found"
log "tidying ${#dirs[@]} internal modules"
for dir in "${dirs[@]}"; do
  xin "$dir" env GOWORK=off GOTOOLCHAIN=local go mod tidy
done
log "done"
