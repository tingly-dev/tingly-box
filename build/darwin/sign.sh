#!/usr/bin/env bash
# macOS code signing and notarization for the CLI binary and TinglyBox.app.
# One script for CI (release-cli.yml, release-gui.yml) and local builds
# (build/darwin/Taskfile.yml). Everything is optional: with nothing configured
# it ad-hoc signs exactly like before, so forks, PR checks and machines without
# an Apple Developer account keep working. Setup guide: .design/macos-signing.md.
#
#   sign.sh setup                  CI: import the Developer ID certificate into a
#                                  temporary keychain; export APPLE_SIGNING_IDENTITY
#                                  (and the API key path) to $GITHUB_ENV
#   sign.sh sign <path> [id]       sign a .app bundle or a bare Mach-O binary
#   sign.sh notarize <path>        submit to Apple's notary service, wait, staple (.app)
#   sign.sh verify <path>          check the signature (and Gatekeeper, if Developer ID)
#   sign.sh all <path> [id]        setup + sign + notarize + verify + cleanup, one go
#   sign.sh mode                   print what would happen: notarize | sign | adhoc
#   sign.sh cleanup                CI: delete the temporary keychain
#
# Environment (all optional):
#   APPLE_SIGNING_IDENTITY        "Developer ID Application: Name (TEAMID)" or its
#                                 SHA-1; unset = ad-hoc signature
#   APPLE_CERTIFICATE_P12_BASE64  setup: base64 of the exported .p12
#   APPLE_CERTIFICATE_PASSWORD    setup: the .p12 export password
#   Notarization credentials, first complete set wins:
#   APPLE_NOTARY_PROFILE          a `xcrun notarytool store-credentials` profile (local)
#   APPLE_API_KEY_ID + APPLE_API_ISSUER_ID + APPLE_API_KEY_PATH (or APPLE_API_KEY,
#                                 the .p8 file's text)   App Store Connect API key
#   APPLE_ID + APPLE_APP_SPECIFIC_PASSWORD + APPLE_TEAM_ID   Apple ID
#   ENTITLEMENTS                  defaults to sandbox/macvm/vz.entitlements
#
# A configured-but-broken setup fails instead of falling back: shipping an
# unsigned build when signing was intended would go unnoticed.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
ENTITLEMENTS="${ENTITLEMENTS:-$ROOT/sandbox/macvm/vz.entitlements}"
TMP="${RUNNER_TEMP:-${TMPDIR:-/tmp}}"
KEYCHAIN="$TMP/tb-signing.keychain-db"

log() { printf '[sign] %s\n' "$*" >&2; }
die() { printf '[sign] error: %s\n' "$*" >&2; exit 1; }
gh_env() { [ -n "${GITHUB_ENV:-}" ] && printf '%s=%s\n' "$1" "$2" >>"$GITHUB_ENV"; return 0; }

# Which notarytool credentials are set: profile | apikey | appleid | "".
notary_auth() {
  if [ -n "${APPLE_NOTARY_PROFILE:-}" ]; then echo profile
  elif [ -n "${APPLE_API_KEY_ID:-}" ] && [ -n "${APPLE_API_ISSUER_ID:-}" ] \
    && { [ -n "${APPLE_API_KEY_PATH:-}" ] || [ -n "${APPLE_API_KEY:-}" ]; }; then echo apikey
  elif [ -n "${APPLE_ID:-}" ] && [ -n "${APPLE_APP_SPECIFIC_PASSWORD:-}" ] && [ -n "${APPLE_TEAM_ID:-}" ]; then echo appleid
  fi
}

# APPLE_API_KEY (the .p8 text, or base64 of it) -> a file in APPLE_API_KEY_PATH.
write_api_key() {
  local key="$TMP/tb-AuthKey.p8"
  if printf '%s' "$APPLE_API_KEY" | grep -q 'BEGIN PRIVATE KEY'; then
    printf '%s\n' "$APPLE_API_KEY" >"$key"
  else
    printf '%s' "$APPLE_API_KEY" | base64 --decode >"$key" || die "APPLE_API_KEY is neither a .p8 nor base64 of one"
  fi
  chmod 600 "$key"
  export APPLE_API_KEY_PATH="$key"
}

mode() {
  if [ -z "${APPLE_SIGNING_IDENTITY:-}" ]; then echo adhoc
  elif [ -n "$(notary_auth)" ]; then echo notarize
  else echo sign
  fi
}

cmd_setup() {
  if [ -z "${APPLE_CERTIFICATE_P12_BASE64:-}" ]; then
    if [ "${GITHUB_ACTIONS:-}" = true ] && [ -n "${APPLE_SIGNING_IDENTITY:-}" ]; then
      die "APPLE_SIGNING_IDENTITY is set but APPLE_CERTIFICATE_P12_BASE64 is not: a CI runner has no certificate of its own"
    fi
    log "APPLE_CERTIFICATE_P12_BASE64 not set: builds stay ad-hoc signed"
    if [ -n "$(notary_auth)" ]; then
      log "warning: notarization credentials are set but no certificate; nothing will be notarized"
    fi
    return 0
  fi
  [ -n "${APPLE_CERTIFICATE_PASSWORD:-}" ] || die "APPLE_CERTIFICATE_PASSWORD is required with APPLE_CERTIFICATE_P12_BASE64"

  local p12 kc_pass
  p12="$TMP/tb-signing.p12"
  kc_pass="$(openssl rand -hex 24)"
  printf '%s' "$APPLE_CERTIFICATE_P12_BASE64" | base64 --decode >"$p12" \
    || die "APPLE_CERTIFICATE_P12_BASE64 is not valid base64"

  security delete-keychain "$KEYCHAIN" >/dev/null 2>&1 || true
  security create-keychain -p "$kc_pass" "$KEYCHAIN"
  security set-keychain-settings -lut 21600 "$KEYCHAIN"
  security unlock-keychain -p "$kc_pass" "$KEYCHAIN"
  security import "$p12" -P "$APPLE_CERTIFICATE_PASSWORD" -A -t cert -f pkcs12 -k "$KEYCHAIN" \
    || die "could not import the .p12 (wrong APPLE_CERTIFICATE_PASSWORD?)"
  rm -f "$p12"
  security set-key-partition-list -S apple-tool:,apple: -k "$kc_pass" "$KEYCHAIN" >/dev/null
  # Keep the login keychain in the search list, add ours first.
  # shellcheck disable=SC2046
  security list-keychains -d user -s "$KEYCHAIN" $(security list-keychains -d user | tr -d '"')

  local identity="${APPLE_SIGNING_IDENTITY:-}"
  if [ -z "$identity" ]; then
    # The first "Developer ID Application" identity in the imported .p12, by SHA-1
    # (unambiguous even if the runner has another certificate with the same name).
    identity="$(security find-identity -v -p codesigning "$KEYCHAIN" \
      | awk '/Developer ID Application/ { print $2; exit }')"
  fi
  [ -n "$identity" ] || die "the .p12 holds no valid \"Developer ID Application\" identity (an \"Apple Development\" or \"Mac App Distribution\" certificate cannot be notarized)"
  if [ -n "${APPLE_TEAM_ID:-}" ] && ! security find-identity -v -p codesigning "$KEYCHAIN" | grep -F "$identity" | grep -q "($APPLE_TEAM_ID)"; then
    log "warning: the signing identity does not belong to APPLE_TEAM_ID=$APPLE_TEAM_ID"
  fi
  log "signing identity: $(security find-identity -v -p codesigning "$KEYCHAIN" | grep -F "$identity" | head -1 | sed 's/^ *[0-9]*) //')"
  export APPLE_SIGNING_IDENTITY="$identity"
  gh_env APPLE_SIGNING_IDENTITY "$identity"

  if [ -z "${APPLE_API_KEY_PATH:-}" ] && [ -n "${APPLE_API_KEY:-}" ]; then
    write_api_key
    gh_env APPLE_API_KEY_PATH "$APPLE_API_KEY_PATH"
  fi
  log "mode: $(mode)"
}

cmd_sign() {
  local target="${1:?usage: sign.sh sign <path> [identifier]}" ident="${2:-}"
  [ -e "$target" ] || die "$target does not exist"
  local args=(--force --entitlements "$ENTITLEMENTS")
  [ -n "$ident" ] && args+=(--identifier "$ident")
  if [ -z "${APPLE_SIGNING_IDENTITY:-}" ]; then
    log "ad-hoc signing $target (APPLE_SIGNING_IDENTITY not set)"
    codesign "${args[@]}" --deep --sign - "$target"
  else
    # Notarization needs: Developer ID, hardened runtime, secure timestamp, no
    # get-task-allow. No --deep: the bundle has a single executable, and Apple
    # advises signing nested code explicitly rather than with --deep.
    log "Developer ID signing $target"
    codesign "${args[@]}" --options runtime --timestamp --sign "$APPLE_SIGNING_IDENTITY" "$target"
  fi
  codesign --verify --strict --verbose=2 "$target"
}

notary() {
  local auth
  auth="$(notary_auth)"
  case "$auth" in
    profile) xcrun notarytool "$@" --keychain-profile "$APPLE_NOTARY_PROFILE" ;;
    apikey)
      [ -n "${APPLE_API_KEY_PATH:-}" ] || write_api_key
      xcrun notarytool "$@" --key "$APPLE_API_KEY_PATH" --key-id "$APPLE_API_KEY_ID" --issuer "$APPLE_API_ISSUER_ID" ;;
    appleid) xcrun notarytool "$@" --apple-id "$APPLE_ID" --password "$APPLE_APP_SPECIFIC_PASSWORD" --team-id "$APPLE_TEAM_ID" ;;
    *) die "no notarization credentials" ;;
  esac
}

cmd_notarize() {
  local target="${1:?usage: sign.sh notarize <path>}"
  case "$(mode)" in
    adhoc) log "skipping notarization: not Developer ID signed"; return 0 ;;
    sign) log "skipping notarization: no notary credentials (signed with Developer ID only; Gatekeeper still blocks downloads)"; return 0 ;;
  esac
  local zip result id status
  zip="$TMP/notarize-$(basename "$target").zip"
  rm -f "$zip"
  # notarytool takes a zip, dmg or pkg; --keepParent keeps the .app folder.
  ditto -c -k --norsrc --noextattr --keepParent "$target" "$zip"
  log "submitting $(basename "$target") to the Apple notary service (usually a few minutes)"
  result="$(notary submit "$zip" --wait --timeout 45m --output-format json)" || true
  rm -f "$zip"
  printf '%s\n' "$result" >&2
  id="$(printf '%s' "$result" | plutil -extract id raw -o - - 2>/dev/null || true)"
  status="$(printf '%s' "$result" | plutil -extract status raw -o - - 2>/dev/null || true)"
  if [ "$status" != "Accepted" ]; then
    if [ -n "$id" ]; then notary log "$id" >&2 || true; fi
    die "notarization of $target ended with status '${status:-unknown}'"
  fi
  log "notarized (submission $id)"
  # Tickets can be stapled to bundles, dmg and pkg, not to a bare binary:
  # Gatekeeper looks a binary's ticket up online.
  if [ -d "$target" ]; then
    xcrun stapler staple "$target" >&2
    xcrun stapler validate "$target" >&2
  fi
}

cmd_verify() {
  local target="${1:?usage: sign.sh verify <path>}"
  codesign --verify --deep --strict --verbose=2 "$target"
  codesign -d --entitlements - --xml "$target" 2>/dev/null | grep -q 'com.apple.security.virtualization' \
    || die "$target lacks the com.apple.security.virtualization entitlement"
  if [ -n "${APPLE_SIGNING_IDENTITY:-}" ]; then
    codesign -dvv "$target" 2>&1 | grep -q '^Authority=Developer ID Application' || die "$target is not Developer ID signed"
    codesign -dvv "$target" 2>&1 | grep -q 'flags=.*runtime' || die "$target lacks the hardened runtime"
    if [ "$(mode)" = notarize ] && [ -d "$target" ]; then
      spctl --assess --type execute --verbose=2 "$target"
    fi
  fi
}

cmd_cleanup() {
  security delete-keychain "$KEYCHAIN" >/dev/null 2>&1 || true
  rm -f "$TMP/tb-AuthKey.p8" "$TMP/tb-signing.p12"
}

case "${1:-}" in
  setup) cmd_setup ;;
  sign) shift; cmd_sign "$@" ;;
  notarize) shift; cmd_notarize "$@" ;;
  verify) shift; cmd_verify "$@" ;;
  all)
    shift
    trap cmd_cleanup EXIT
    cmd_setup; cmd_sign "$@"; cmd_notarize "$1"; cmd_verify "$1"
    if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
      echo "* macOS signing of \`$(basename "$1")\`: $(mode)" >>"$GITHUB_STEP_SUMMARY"
    fi ;;
  mode) mode ;;
  cleanup) cmd_cleanup ;;
  *) sed -n '2,30p' "$0"; exit 2 ;;
esac
