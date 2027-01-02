#!/usr/bin/env bash
# Gate the Go dependency licences: every module the workspace's packages pull in (linux, windows, darwin) must be MIT, Apache-2.0, BSD-2-Clause, BSD-3-Clause, ISC, Unlicense, MPL-2.0 or LicenseRef-MIT-Lucent; unknown or missing fails. --update rewrites the notices table.
# --update emits rows in module/package-path order inside the generator,
# using the C locale; no sorting of the generated file is needed.
# CI: verify-ci.yml (go-license).
# paths: *go.mod *go.sum go.work go.work.sum THIRD_PARTY_NOTICES.md !*.md !*/.design/* !*/.research/*
. "$(dirname "$0")/../lib.sh" "$@"
go_workspace

# The scanner (google/go-licenses): `check` is the allowlist gate, `report` is
# the module -> licence/URL table behind the notices. It has no release
# binaries, so build the pinned module with `go install` into CI_CACHE_DIR; it
# must be a native binary, not `go run`: the scan itself runs with
# GOOS=windows/darwin, and `go run` would build the tool for that GOOS too.
GOLICENCES_VERSION=v2.0.1

# The allowlist. MPL-2.0 is allowed because this repository is itself MPL-2.0
# (LICENSE.txt): only the MPL-covered files stay MPL, so an MPL dependency adds
# no obligation the project does not already carry. It is listed explicitly so
# that a new MPL dependency is a deliberate allowlist change, not an accident.
# LicenseRef-MIT-Lucent is the Lucent dtoa notice (goja/ftoa): permissive like
# MIT (use, copy, modify, distribute; keep the notice; no endorsement).
ALLOWED_LICENSES=MIT,Apache-2.0,BSD-2-Clause,BSD-3-Clause,ISC,Unlicense,MPL-2.0,LicenseRef-MIT-Lucent

# The build targets that ship: the CLI builds all three, the desktop app ships
# linux, windows and darwin. A Windows- or macOS-only module is only reachable
# with its GOOS, so scan each.
PLATFORMS="linux windows darwin"

NOTICES="$ROOT/THIRD_PARTY_NOTICES.md"

# Module paths whose licence the scanner cannot read from the tagged module.
# The audit that established each one: .research/go-dependency-licenses.md.
# - this repository's own 11 workspace modules: first party, not third party;
# - go-localereader v0.0.1 has no LICENSE file (MIT on upstream master);
# - segmentio/asm v1.2.1 is MIT-0 ("MIT No Attribution", SPDX MIT-0): permissive,
#   but the scanner's classifier does not recognise it ("Did not find license").
# Both still appear in the notices table, linked to their own licence file.
IGNORE=(
  --ignore github.com/tingly-dev/tingly-box
  --ignore github.com/mattn/go-localereader
  --ignore github.com/segmentio/asm
)

# Modules the scanner does not see, included in the table by hand. yaml.v2 is
# in the module graph but not linked into any binary; go-localereader is
# ignored above. The links point at their own licence/NOTICE files.
EXCEPTION_MODULES="github.com/mattn/go-localereader github.com/segmentio/asm gopkg.in/yaml.v2"

# weixin v2.4.12 (current main) ships no LICENSE file; #3147 bumps it to
# v2.4.13, which adds MIT. Ignore it only while the pinned module still has no
# license file, so the bump switches the gate on with no edit here. The table
# still gets a row, linked to the upstream licence.
WEIXIN_DIR="$(go list -m -f '{{.Dir}}' github.com/tingly-dev/weixin/v2 2>/dev/null || true)"
if [ -n "$WEIXIN_DIR" ] && [ ! -f "$WEIXIN_DIR/LICENSE" ]; then
  IGNORE+=(--ignore github.com/tingly-dev/weixin/v2)
  EXCEPTION_MODULES+=" github.com/tingly-dev/weixin/v2"
fi

exception_licence() {
  case "$1" in
    gopkg.in/yaml.v2) echo "MIT, Apache-2.0" ;;
    github.com/segmentio/asm) echo "MIT-0" ;;
    *) echo "MIT" ;;
  esac
}

exception_url() {
  case "$1" in
    gopkg.in/yaml.v2) echo "https://github.com/go-yaml/yaml/blob/v2.4.0/LICENSE" ;;
    github.com/mattn/go-localereader) echo "https://github.com/mattn/go-localereader/blob/master/LICENSE" ;;
    github.com/segmentio/asm) echo "https://github.com/segmentio/asm/blob/v1.2.1/LICENSE" ;;
    github.com/tingly-dev/weixin/v2) echo "https://github.com/tingly-dev/weixin/blob/main/LICENSE" ;;
  esac
}

golicenses() {  # GOOS ARGS...
  local goos="$1"
  shift
  x env GOOS="$goos" "$GOLICENSES" "$@"
}

# Build the scanner once per CI_CACHE_DIR. Not via `x` for the path lookup:
# the check under --dry-run must not need the binary to exist.
golicenses_install() {
  local dir="$CI_CACHE_DIR/bin/go-licenses-$GOLICENCES_VERSION"
  local bin="$dir/go-licenses"
  if [ ! -x "$bin" ]; then
    log "installing go-licenses $GOLICENCES_VERSION"
    x env GOBIN="$dir" go install "github.com/google/go-licenses/v2@$GOLICENCES_VERSION"
  fi
  printf '%s\n' "$bin"
}

check_platforms() {
  local goos
  for goos in $PLATFORMS; do
    if ! golicenses "$goos" check ./... "${IGNORE[@]}" --allowed_licenses="$ALLOWED_LICENSES"; then
      die "disallowed or unknown Go dependency licence for GOOS=$goos; change the dependency, or add it to the allowlist here and in .design/licenses.md if it really is acceptable"
    fi
  done
}

# generate NOTICES-FILE: a table of the same module set. License text is not
# reproduced; each row links the module's own licence (and NOTICE, when it has
# one). Deterministic, so CI can regenerate and diff it.
generate() {
  local dest="$1" tmp goos mod url licence ver name f dir notice_file licence_cell notice_cell module
  tmp="$(mktemp -d)"

  # A library is the set of packages covered by one license file; its Name is
  # usually the module path but can be a package path (cloud.google.com/go/
  # civil). The template adds the module's version, which the default CSV omits.
  cat >"$tmp/report.tmpl" <<'TMPL'
{{range .}}{{.Name}}	{{.Version}}	{{.LicenseURL}}	{{.LicenseName}}
{{end}}
TMPL
  : >"$tmp/report.tsv"
  for goos in $PLATFORMS; do
    golicenses "$goos" report ./... --template "$tmp/report.tmpl" "${IGNORE[@]}" >>"$tmp/report.tsv"
  done
  # Module path -> version/directory (for libraries named after a package, and
  # for finding a NOTICE file next to the license).
  go list -m -f '{{.Path}}	{{.Version}}	{{.Dir}}' all >"$tmp/modules.tsv" 2>/dev/null || true

  declare -A licence_of=() version_of=() url_of=() module_version=() module_dir=()
  while IFS=$'\t' read -r mod ver f; do
    [ -n "$mod" ] || continue
    module_version[$mod]="$ver"
    module_dir[$mod]="$f"
  done <"$tmp/modules.tsv"
  while IFS=$'\t' read -r name ver url licence; do
    [ -n "$name" ] || continue
    if [ -z "${url_of[$name]:-}" ] && [ -n "$url" ] && [ "$url" != Unknown ]; then
      url_of[$name]="$url"
    fi
    if [ -z "${version_of[$name]:-}" ] && [ -n "$ver" ] && [ "$ver" != Unknown ]; then
      version_of[$name]="$ver"
    fi
    case ", ${licence_of[$name]:-}," in
      *", ${licence:-unknown},"*) ;;
      *) licence_of[$name]="${licence_of[$name]:-}${licence_of[$name]:+, }${licence:-unknown}" ;;
    esac
  done <"$tmp/report.tsv"

  for mod in $EXCEPTION_MODULES; do
    licence_of[$mod]="$(exception_licence "$mod")"
    url_of[$mod]="$(exception_url "$mod")"
  done
  # The SDKs are replaced with the libs/ submodules, so the scanner cannot
  # infer a URL: link the copy that is actually built.
  url_of[github.com/openai/openai-go/v4]="libs/openai-go/LICENSE"
  url_of[github.com/anthropics/anthropic-sdk-go/v2]="libs/anthropic-sdk-go/LICENSE"
  url_of[google.golang.org/genai]="libs/go-genai/LICENSE"

  # Order the module/package keys before emitting rows below, so both --update
  # and CI's freshness check produce the same ordered document directly.
  # LC_ALL=C avoids different collation rules on developer machines and CI.
  {
    cut -f1 "$tmp/report.tsv"
    for mod in $EXCEPTION_MODULES; do printf '%s\n' "$mod"; done
  } | LC_ALL=C sort -u >"$tmp/modules"

  # module_for LIBRARY: the longest module path that prefixes it.
  module_for() {
    local lib="$1" m best=""
    for m in "${!module_dir[@]}"; do
      if [ "$lib" = "$m" ] || [[ "$lib" == "$m"/* ]]; then
        [ "${#m}" -le "${#best}" ] || best="$m"
      fi
    done
    printf '%s' "$best"
  }

  {
    cat <<'HEADER'
THIRD-PARTY NOTICES
===================

Tingly Box (github.com/tingly-dev/tingly-box) is licensed under the Mozilla
Public License 2.0 (LICENSE.txt), with a separate commercial license
(LICENSE-COMMERCIAL.txt). It includes the third-party Go modules listed below.

Generated by script/ci/checks/go-license.sh --update; do not edit by hand. The
modules are those reachable from the workspace's packages for linux, windows
and darwin, i.e. the code that ships in the CLI and the desktop app. The license
and NOTICE texts are not reproduced here: each row links to the module's own
file, upstream or the vendored SDK under libs/. The Inter typeface notice is in
NOTICE.

| Module | Version | License | License text | NOTICE |
| --- | --- | --- | --- | --- |
HEADER
    while IFS= read -r name; do
      [ -n "$name" ] || continue
      module="$(module_for "$name")"
      ver="${version_of[$name]:-${module_version[$module]:-}}"
      url="${url_of[$name]:-}"
      case "$url" in
        http*) licence_cell="[$(basename "$url")]($url)" ;;
        "") licence_cell="not recorded" ;;
        *) licence_cell="[$url]($url)" ;;
      esac
      notice_cell="-"
      dir="${module_dir[$module]:-}"
      notice_file=""
      for f in NOTICE NOTICE.txt NOTICE.md; do
        if [ -n "$dir" ] && [ -f "$dir/$f" ]; then
          notice_file="$f"
          break
        fi
      done
      if [ -n "$notice_file" ]; then
        if [ -n "$url" ]; then
          notice_cell="[$notice_file](${url%/*}/$notice_file)"
        else
          notice_cell="$notice_file"
        fi
      fi
      printf '| %s | %s | %s | %s | %s |\n' "$name" "${ver:--}" "${licence_of[$name]:-unknown}" "$licence_cell" "$notice_cell"
    done <"$tmp/modules"
  } >"$dest"

  rm -rf "$tmp"
}

GOLICENSES="$(golicenses_install)"

if [ "${ARGS[0]:-}" = "--update" ]; then
  check_platforms
  if [ -n "$DRY_RUN" ]; then
    note "would rewrite THIRD_PARTY_NOTICES.md"
    exit 0
  fi
  generate "$NOTICES.tmp"
  mv "$NOTICES.tmp" "$NOTICES"
  note "wrote THIRD_PARTY_NOTICES.md"
  exit 0
fi

check_platforms

# The notices must describe the same dependency set. Quick mode leaves this to
# --full and CI (it regenerates the table, a few seconds on a warm cache).
if quick; then
  note "THIRD_PARTY_NOTICES.md freshness checked by --full/CI (--update after a dependency change)"
elif [ -n "$DRY_RUN" ]; then
  note "THIRD_PARTY_NOTICES.md freshness: skipped under --dry-run"
else
  tmp_out="$(mktemp)"
  generate "$tmp_out"
  if ! diff -q "$NOTICES" "$tmp_out" >/dev/null; then
    diff -u "$NOTICES" "$tmp_out" | head -80 >&2 || true
    rm -f "$tmp_out"
    die "THIRD_PARTY_NOTICES.md is stale: run script/ci/checks/go-license.sh --update"
  fi
  rm -f "$tmp_out"
fi
