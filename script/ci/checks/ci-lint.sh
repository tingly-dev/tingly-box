#!/usr/bin/env bash
# Lint the CI itself: actionlint over .github/workflows/*.yml (with shellcheck on
# every run: block) and shellcheck over .github/scripts/, build/darwin/ and script/ci/.
# Warnings and errors fail; shellcheck's info/style notes do not. Uses the
# pinned versions below, from PATH when they match, else downloaded into
# CI_CACHE_DIR, so CI and a local run lint with the same tools.
# CI: verify-ci.yml (PR).
# paths: .github/workflows/* .github/actions/* .github/scripts/* build/darwin/*.sh script/ci/*
. "$(dirname "$0")/../lib.sh" "$@"
ACTIONLINT_VERSION=1.7.12
SHELLCHECK_VERSION=0.10.0
export SHELLCHECK_OPTS="${SHELLCHECK_OPTS:---severity=warning}"

if [ "$(shellcheck --version 2>/dev/null | sed -n 's/^version: //p')" != "$SHELLCHECK_VERSION" ]; then
  tool shellcheck "$SHELLCHECK_VERSION" \
    "https://github.com/koalaman/shellcheck/releases/download/v$SHELLCHECK_VERSION/shellcheck-v$SHELLCHECK_VERSION.linux.$(uname -m).tar.xz" \
    "shellcheck-v$SHELLCHECK_VERSION/shellcheck"
fi
if [ "$(actionlint -version 2>/dev/null | head -n1)" != "$ACTIONLINT_VERSION" ]; then
  arch="$(uname -m)"; case "$arch" in x86_64) arch=amd64 ;; aarch64) arch=arm64 ;; esac
  tool actionlint "$ACTIONLINT_VERSION" \
    "https://github.com/rhysd/actionlint/releases/download/v$ACTIONLINT_VERSION/actionlint_${ACTIONLINT_VERSION}_$(uname -s | tr '[:upper:]' '[:lower:]')_$arch.tar.gz"
fi
[ -n "$DRY_RUN" ] || { actionlint -version | head -n1; shellcheck --version | sed -n 2p; }

# Only workflows/*.yml: actionlint reads actions/*/action.yml as workflows and rejects them.
x actionlint -color=false .github/workflows/*.yml
x shellcheck .github/scripts/*.sh build/darwin/*.sh script/ci/run script/ci/lib.sh script/ci/checks/*.sh script/ci/setup/*.sh
