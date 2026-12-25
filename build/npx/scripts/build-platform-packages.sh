#!/usr/bin/env bash
# Build the per-platform binary packages (@tingly-dev/tingly-box-linux-x64, …) that the
# `tingly-box` package pulls in as optionalDependencies. Each package is the
# release zip itself (bin/<zip>, unchanged) plus a package.json pinned to the
# same version as the shim; the shim extracts it into its versioned cache on
# first run. Used by .github/workflows/npm.yml and test-shim.sh.
# Design: .design/npm.md ("F. Platform packages").
#
# Usage: build-platform-packages.sh <version> <zip-dir> <out-dir> [cli|gui]
#   version  npm version to stamp (release tag without the leading "v")
#   zip-dir  directory holding the release zips (tingly-box-<os>-<arch>.zip);
#            platforms whose zip is absent are skipped with a notice
#   out-dir  one package directory per platform is written under here, at
#            <out-dir>/<package name> (so <out-dir>/@tingly-dev/tingly-box-linux-x64)
#   cli|gui  which family (default cli): the tingly-box binary packages, or the
#            desktop-app packages (@tingly-dev/tingly-box-gui-<os>-<cpu>) that
#            tingly-box-gui pins
# Prints the names of the packages built, one per line, on stdout.
set -euo pipefail

VERSION="${1:?usage: $0 <version> <zip-dir> <out-dir>}"
ZIP_DIR="$(cd "${2:?usage: $0 <version> <zip-dir> <out-dir>}" && pwd)"
OUT_DIR="${3:?usage: $0 <version> <zip-dir> <out-dir>}"
KIND="${4:-cli}"
case "$KIND" in
	cli) MAP=PLATFORM_PACKAGES; WHAT="tingly-box binary"; OWNER=tingly-box ;;
	gui) MAP=GUI_PLATFORM_PACKAGES; WHAT="tingly-box desktop app"; OWNER=tingly-box-gui ;;
	*) echo "unknown kind: $KIND (cli|gui)" >&2; exit 1 ;;
esac
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
NPX_DIR="$(dirname "$SCRIPT_DIR")"

# Entry names of a zip, one per line (Git Bash on Windows has no unzip).
zip_entries() {
	if command -v unzip >/dev/null 2>&1; then
		unzip -l "$1" | awk '{print $NF}'
	else
		"${PY:-python3}" -c 'import sys, zipfile; print("\n".join(zipfile.ZipFile(sys.argv[1]).namelist()))' "$1"
	fi
}

mkdir -p "$OUT_DIR"
OUT_DIR="$(cd "$OUT_DIR" && pwd)"

# Node on Windows wants a mixed path (C:/…), not Git Bash's /c/….
NODE_NPX_DIR="$NPX_DIR"
if command -v cygpath >/dev/null 2>&1; then NODE_NPX_DIR="$(cygpath -m "$NPX_DIR")"; fi

# key|name|zip lines from the single source of truth in shared/platform.js.
PLATFORMS="$(node -e '
import("file:///'"${NODE_NPX_DIR#/}"'/shared/platform.js").then(m => {
  for (const [key, { name, zip }] of Object.entries(m.'"$MAP"')) console.log(`${key}|${name}|${zip}`);
});')"

while IFS='|' read -r key name zip; do
	os="${key%-*}"
	cpu="${key##*-}"
	zip_path="$ZIP_DIR/$zip"
	if [ ! -f "$zip_path" ]; then
		echo "skip $name: $zip not found in $ZIP_DIR" >&2
		continue
	fi
	binary="tingly-box"
	[ "$os" = "win32" ] && binary="tingly-box.exe"
	# gui binaries carry their own name (never `tingly-box`, the CLI's); on
	# macOS the zip holds the app bundle, not a bare binary.
	if [ "$KIND" = gui ]; then
		binary="tingly-box-gui"
		[ "$os" = "win32" ] && binary="tingly-box-gui.exe"
		[ "$os" = darwin ] && binary="TinglyBox.app/Contents/MacOS/tingly-box-gui"
	fi
	# Sanity: the zip must hold the binary at its top level (what the shim extracts).
	zip_entries "$zip_path" | grep -qx "$binary" \
		|| { echo "$zip does not contain $binary at its top level" >&2; exit 1; }

	pkg_dir="$OUT_DIR/$name"
	rm -rf "$pkg_dir"
	mkdir -p "$pkg_dir/bin"
	cp "$zip_path" "$pkg_dir/bin/$zip"
	# Supply both loaders through the existing trusted npm package names.
	# Pre-puresqlite releases used one static binary for both libcs.
	if [ "$KIND" = cli ] && [ "$os" = linux ]; then
		musl="${zip/linux-/linux-musl-}"
		if [ -f "$ZIP_DIR/$musl" ]; then
			zip_entries "$ZIP_DIR/$musl" | grep -qx "$binary" || { echo "Invalid $musl" >&2; exit 1; }
			cp "$ZIP_DIR/$musl" "$pkg_dir/bin/$musl"
		fi
	fi

	cat > "$pkg_dir/package.json" <<JSON
{
  "name": "$name",
  "version": "$VERSION",
  "description": "$WHAT for $os-$cpu (release zip). Installed automatically as an optional dependency of the $OWNER package; not meant to be installed directly.",
  "homepage": "https://github.com/tingly-dev/tingly-box",
  "repository": {
    "type": "git",
    "url": "git+https://github.com/tingly-dev/tingly-box.git"
  },
  "license": "MPL-2.0",
  "author": "Tingly Dev",
  "publishConfig": {
    "access": "public"
  },
  "os": [
    "$os"
  ],
  "cpu": [
    "$cpu"
  ],
  "files": [
    "bin/"
  ]
}
JSON
	cat > "$pkg_dir/README.md" <<MD
# $name

The $WHAT for $os-$cpu, as the release zip. This package is pulled
in automatically by the [\`$OWNER\`](https://www.npmjs.com/package/$OWNER)
package as an optional dependency and extracted on first run; install that
one instead:

\`\`\`bash
npm install -g $OWNER
\`\`\`
MD
	echo "built $name@$VERSION ($(du -h "$pkg_dir/bin/$zip" | cut -f1))" >&2
	echo "$name"
done <<< "$PLATFORMS"
