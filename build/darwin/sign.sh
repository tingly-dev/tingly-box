#!/usr/bin/env bash
# Code signing and notarization for the macOS CLI binary and TinglyBox.app.
# Guide: .design/macos-signing.md.
#
#   sign.sh sign <path> [identifier]
#       Developer ID (hardened runtime + timestamp) if APPLE_SIGNING_IDENTITY is
#       set, else ad hoc. Always with the macvm virtualization entitlement.
#   sign.sh notarize <path>
#       Submit to Apple, wait, staple (.app only; a bare binary cannot be
#       stapled). Credentials: APPLE_NOTARY_PROFILE (local keychain profile), or
#       APPLE_API_KEY (.p8 text) + APPLE_API_KEY_ID + APPLE_API_ISSUER_ID.
#   sign.sh release <path> [identifier]
#       CI. Without APPLE_CERTIFICATE_P12_BASE64: ad hoc, as before. With it:
#       import the .p12 into a temporary keychain, sign, notarize.
set -euo pipefail

ENTITLEMENTS="$(cd "$(dirname "$0")/../.." && pwd)/sandbox/macvm/vz.entitlements"
TMP="${RUNNER_TEMP:-${TMPDIR:-/tmp}}"
KEYCHAIN="$TMP/tb-signing.keychain-db"

die() { echo "sign.sh: $*" >&2; exit 1; }

sign() {
  local path="$1" id="${2:-}" args=(--force --entitlements "$ENTITLEMENTS")
  [ -n "$id" ] && args+=(--identifier "$id")
  if [ -n "${APPLE_SIGNING_IDENTITY:-}" ]; then
    # Notarization requires Developer ID, hardened runtime and a secure timestamp.
    codesign "${args[@]}" --options runtime --timestamp --sign "$APPLE_SIGNING_IDENTITY" "$path"
  else
    codesign "${args[@]}" --deep --sign - "$path"
  fi
  codesign --verify --strict --verbose=2 "$path"
}

notarize() {
  local path="$1" zip="$TMP/notarize.zip" key="$TMP/tb-AuthKey.p8" auth out id
  if [ -n "${APPLE_NOTARY_PROFILE:-}" ]; then
    auth=(--keychain-profile "$APPLE_NOTARY_PROFILE")
  elif [ -n "${APPLE_API_KEY:-}" ]; then
    printf '%s\n' "$APPLE_API_KEY" >"$key"
    auth=(--key "$key" --key-id "${APPLE_API_KEY_ID:?}" --issuer "${APPLE_API_ISSUER_ID:?}")
  else
    die "no notarization credentials: set APPLE_NOTARY_PROFILE, or APPLE_API_KEY + APPLE_API_KEY_ID + APPLE_API_ISSUER_ID"
  fi
  ditto -c -k --keepParent "$path" "$zip"
  out="$(xcrun notarytool submit "$zip" "${auth[@]}" --wait --timeout 45m --output-format json)" || true
  echo "$out"
  if [ "$(plutil -extract status raw -o - - <<<"$out" 2>/dev/null)" != Accepted ]; then
    # The log lists every reason for a rejection.
    id="$(plutil -extract id raw -o - - <<<"$out" 2>/dev/null || true)"
    [ -z "$id" ] || xcrun notarytool log "$id" "${auth[@]}" || true
    rm -f "$zip" "$key"
    die "notarization of $path was not accepted"
  fi
  rm -f "$zip" "$key"
  if [ -d "$path" ]; then
    xcrun stapler staple "$path"
    spctl --assess --type execute --verbose=2 "$path"
  fi
}

build_cli() {
  # Sign the embedded dylib and the executable with the same identity.
  ( unset APPLE_CERTIFICATE_P12_BASE64 APPLE_CERTIFICATE_PASSWORD APPLE_API_KEY
    export APPLE_SIGNING_IDENTITY
    .github/scripts/build-cli.sh )
}

release() {
  if [ -z "${APPLE_CERTIFICATE_P12_BASE64:-}" ]; then
    echo "sign.sh: APPLE_CERTIFICATE_P12_BASE64 not set, ad-hoc signing"
    if [ "$cmd" = release-cli ]; then build_cli; fi
    sign "$@"
    return
  fi
  # Configured means it must work: a partial setup fails rather than ships unsigned.
  for v in APPLE_CERTIFICATE_PASSWORD APPLE_API_KEY APPLE_API_KEY_ID APPLE_API_ISSUER_ID; do
    [ -n "${!v:-}" ] || die "$v is required once APPLE_CERTIFICATE_P12_BASE64 is set"
  done
  local pass
  pass="$(openssl rand -hex 24)"
  trap 'security delete-keychain "$KEYCHAIN" 2>/dev/null || true' EXIT
  security create-keychain -p "$pass" "$KEYCHAIN"
  security set-keychain-settings -lut 21600 "$KEYCHAIN"
  security unlock-keychain -p "$pass" "$KEYCHAIN"
  base64 --decode <<<"$APPLE_CERTIFICATE_P12_BASE64" >"$TMP/tb.p12"
  security import "$TMP/tb.p12" -P "$APPLE_CERTIFICATE_PASSWORD" -A -t cert -f pkcs12 -k "$KEYCHAIN"
  rm -f "$TMP/tb.p12"
  security set-key-partition-list -S apple-tool:,apple: -k "$pass" "$KEYCHAIN" >/dev/null
  security list-keychains -d user -s "$KEYCHAIN" login.keychain-db
  APPLE_SIGNING_IDENTITY="$(security find-identity -v -p codesigning "$KEYCHAIN" | awk '/Developer ID Application/ { print $2; exit }')"
  [ -n "$APPLE_SIGNING_IDENTITY" ] || die "the .p12 holds no \"Developer ID Application\" certificate"
  if [ "$cmd" = release-cli ]; then build_cli; fi
  sign "$@"
  notarize "$1"
}

cmd="${1:-}"
shift || true
case "$cmd" in
  release-cli) release "$@" ;;
  sign | notarize | release)
    [ $# -ge 1 ] || die "usage: sign.sh $cmd <path>"
    "$cmd" "$@" ;;
  *) sed -n '2,14p' "$0"; exit 2 ;;
esac
