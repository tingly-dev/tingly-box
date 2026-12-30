#!/usr/bin/env bash
# go vet and go test -race of the sandbox module, then assert that the bubblewrap
# conformance suite really ran (it skips without bwrap, pasta and nft, or when
# unprivileged user namespaces are restricted). CI installs those first and fails
# without them; locally the check ends as skipped (environment missing), or ok
# with a warning under SANDBOX_CONFORMANCE=0.
# CI: daily.yml (test-sandbox).
# paths: sandbox/* go.work !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace
isolate_home
mapfile -t pkgs < <(go_packages sandbox)
[ "${#pkgs[@]}" -gt 0 ] || exit 0
xin sandbox go vet "${pkgs[@]}"
# shellcheck disable=SC2046 # go_short prints one word or nothing
xin sandbox go test -race $(go_short) -v "${pkgs[@]}"
# Only bubblewrap's: the microVM suite needs KVM and a guest kernel and skips
# in CI too (run it by hand, see sandbox/microvm).
if [ -z "$DRY_RUN" ] && (cd "$ROOT/sandbox" && go test -count=1 -run TestConformance -v ./bwrap/) | grep -q 'SKIP: TestConformance'; then
  if [ "${SANDBOX_CONFORMANCE:-1}" = 0 ]; then
    warn "the bubblewrap conformance suite was skipped"
  else
    skip "vet and tests passed, but the bubblewrap conformance suite was skipped (needs bwrap, pasta, nft and unprivileged user namespaces; SANDBOX_CONFORMANCE=0 accepts that)"
  fi
fi
