// Platform binary packages: `tingly-box` declares one optionalDependency per
// supported platform (@tingly-dev/tingly-box-linux-x64, …); npm installs only the one
// whose os/cpu match and skips the rest silently. Each carries the release
// zip (bin/tingly-box-<os>-<arch>.zip, the same asset the download path
// fetches from GitHub), so an install needs nothing but the npm registry
// (mirrors included) — no GitHub download — and node_modules holds ~30 MB
// instead of the ~110 MB raw binary. The cli shim resolves it from here and
// falls back to the release download when it is missing (e.g.
// `--no-optional`, a registry mirror that hasn't synced the platform package
// yet, or a dev checkout). Rationale: .design/npm.md ("F. Platform packages").
//
// scripts/build-platform-packages.sh and the publish workflow read this map
// (via `node -e`) to build and wire the packages, so it is the single source
// of truth for names and the release-zip mapping. Names are scoped under
// @tingly-dev: npm's spam detection blocks batches of similar unscoped
// names, a scope we own does not trip it (.design/npm.md, "G").

import { createRequire } from "module";
import { existsSync } from "fs";
import { dirname, join } from "path";

// key: `${process.platform}-${process.arch}` → { name, zip }
// zip: the release asset name (release-cli.yml) the package is built from.
export const PLATFORM_PACKAGES = {
	"linux-x64": { name: "@tingly-dev/tingly-box-linux-x64", zip: "tingly-box-linux-amd64.zip" },
	"linux-arm64": { name: "@tingly-dev/tingly-box-linux-arm64", zip: "tingly-box-linux-arm64.zip" },
	"darwin-x64": { name: "@tingly-dev/tingly-box-darwin-x64", zip: "tingly-box-macos-amd64.zip" },
	"darwin-arm64": { name: "@tingly-dev/tingly-box-darwin-arm64", zip: "tingly-box-macos-arm64.zip" },
	"win32-x64": { name: "@tingly-dev/tingly-box-win32-x64", zip: "tingly-box-windows-amd64.zip" },
};

// Desktop GUI packages, same scheme (`tingly-box-gui` pins them as
// optionalDependencies). Only the platforms the GUI ships a zip for.
// zip: tingly-box-gui-<os>-<arch>.zip from release-gui.yml. The Linux zip is
// the GTK3 / WebKitGTK 4.1 build (the deb/rpm are the GTK4 build): a bare
// binary that needs those system libraries, checked by shared/linuxgui.js.
export const GUI_PLATFORM_PACKAGES = {
	"linux-x64": { name: "@tingly-dev/tingly-box-gui-linux-x64", zip: "tingly-box-gui-linux-amd64.zip" },
	"linux-arm64": { name: "@tingly-dev/tingly-box-gui-linux-arm64", zip: "tingly-box-gui-linux-arm64.zip" },
	"darwin-arm64": { name: "@tingly-dev/tingly-box-gui-darwin-arm64", zip: "tingly-box-gui-macos-arm64.zip" },
	"win32-x64": { name: "@tingly-dev/tingly-box-gui-win32-x64", zip: "tingly-box-gui-windows-amd64.zip" },
};

// Keep the same npm package names on both Linux libcs. Only CLI packages
// have a second zip. Node reports its runtime glibc version on GNU/Linux.
export function usesMusl() {
	return process.platform === "linux" && !process.report.getReport().header.glibcVersionRuntime;
}

// The GUI package entry for this host, or null when the app is not built for it.
export function guiPlatformPackage() {
	return GUI_PLATFORM_PACKAGES[`${process.platform}-${process.arch}`] || null;
}

export function platformPackageName() {
	const entry = PLATFORM_PACKAGES[`${process.platform}-${process.arch}`];
	return entry ? entry.name : null;
}

// Locate the installed platform package for this host. Resolution starts
// from `fromUrl` (the calling shim's import.meta.url), so it finds the
// package wherever npm put it: nested under the global install, hoisted in
// npx's cache, or a dev checkout's node_modules. Returns
// { name, version, zipPath } or null when not installed / incomplete.
// Never throws — the caller treats null as "use the download path".
export function findPlatformPackage(fromUrl, packages = PLATFORM_PACKAGES) {
	const entry = packages[`${process.platform}-${process.arch}`];
	if (!entry) return null;
	try {
		// Distinct identifier from the `require` the esbuild banner defines.
		const resolver = createRequire(fromUrl);
		const pkgJsonPath = resolver.resolve(`${entry.name}/package.json`);
		const pkg = resolver(pkgJsonPath);
		let zipPath = join(dirname(pkgJsonPath), "bin", entry.zip);
		if (packages === PLATFORM_PACKAGES && usesMusl()) {
			const musl = join(dirname(pkgJsonPath), "bin", entry.zip.replace("linux-", "linux-musl-"));
			if (existsSync(musl)) zipPath = musl;
		}
		if (!existsSync(zipPath)) return null;
		return { name: entry.name, version: pkg.version, zipPath };
	} catch {
		return null;
	}
}
