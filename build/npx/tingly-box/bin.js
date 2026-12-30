#!/usr/bin/env node

import { existsSync, mkdirSync } from "fs";
import { createRequire } from "module";
import { dirname, join } from "path";
import { fileURLToPath } from "url";
import { cacheDir } from "../shared/cachedir.js";
import { cleanupRetiredInstallDirs, cleanupStaleBinaryCaches } from "../shared/cleanup.js";
import { downloadAndExtractZip, extractZipFile } from "../shared/download.js";
import { DEFAULT_ARGS, IS_NPX, downloadFailureHints, sourceArgs } from "../shared/entry.js";
import { execBinary } from "../shared/exec.js";
import { launchGui } from "../shared/gui.js";
import { findPlatformPackage, platformPackageName, usesMusl } from "../shared/platform.js";
import { parseTransportVersion } from "../shared/transport.js";

// Configuration for binary downloads
const BASE_URL = "https://github.com/tingly-dev/tingly-box/releases/download";

// Default branch to use when not specified via transport version
// This will be replaced during the NPX build process
const BINARY_RELEASE_BRANCH = "latest";

const { version: VERSION, remainingArgs } = parseTransportVersion();

const SOURCE_ARGS = sourceArgs("npx", "npm");

// This shim's own npm version; the platform package must carry the same one.
const OWN_VERSION = createRequire(import.meta.url)("./package.json").version;

// Where the binary comes from for this launch. An explicit
// --transport-version always means the release download of that tag. The
// default launch prefers the platform package npm installed next to this
// shim (no network, works through registry mirrors); it is used only when
// its version equals the shim's so a partial upgrade can't pair an old
// binary with a new shim. Otherwise: download the baked release tag.
function resolveBinarySource() {
	if (VERSION === "latest") {
		const local = findPlatformPackage(import.meta.url);
		if (local && local.version === OWN_VERSION) {
			return { kind: "package", tag: `v${local.version}`, local };
		}
		// A default launch only reaches the download when the platform
		// package is missing or mismatched; say which if that download fails.
		const hints = downloadFailureHints(platformPackageName(), OWN_VERSION, local?.version);
		return { kind: "download", tag: BINARY_RELEASE_BRANCH, hints, local };
	}
	// An explicit --transport-version asked for the download; no hints needed.
	return { kind: "download", tag: VERSION, hints: [] };
}

// Extract the platform package's release zip into the versioned cache dir
// — the same extraction the download path does, just from a local file.
// Running from the cache rather than from node_modules keeps the invariants
// the download path already has: a running daemon keeps its inode while
// `npm install -g` retires the package dir (on Windows npm could not even
// remove a locked exe), and the stale-cache sweep, shortcut relaunch and
// `--transport-version` all keep one layout.
async function installFromPackage(local, extractDir) {
	console.log(`📦 First run: preparing Tingly Box from ${local.name}@${local.version} for future launches...`);
	await extractZipFile(local.zipPath, extractDir, { quiet: true });
}

async function getPlatformArchAndBinary() {
	const platform = process.platform;
	const arch = process.arch;

	let platformDir;
	let archDir;
	let binaryName;
	binaryName = "tingly-box";
	let suffix = ""

	if (platform === "darwin") {
		platformDir = "macos";
		if (arch === "arm64") archDir = "arm64";
		else archDir = "amd64";
	} else if (platform === "linux") {
		platformDir = usesMusl() ? "linux-musl" : "linux";
		if (arch === "x64") archDir = "amd64";
		else if (arch === "ia32") archDir = "386";
		else archDir = arch; // fallback
	} else if (platform === "win32") {
		platformDir = "windows";
		if (arch === "x64") archDir = "amd64";
		else if (arch === "ia32") archDir = "386";
		else archDir = arch; // fallback
		suffix = ".exe";
	} else {
		console.error(`Unsupported platform/arch: ${platform}/${arch}`);
		process.exit(1);
	}

	return { platformDir, archDir, binaryName, suffix };
}

(async () => {
	// `tb gui` / `tb app` start the desktop app instead of the CLI binary. This
	// lives in the shim, not the Go binary: only npm users launch the app from
	// a shell (everyone else opens it like any other app), and the shim already
	// knows how to fetch, cache and start it.
	if (remainingArgs[0] === "gui" || remainingArgs[0] === "app") {
		await launchGui({
			shimUrl: import.meta.url,
			ownVersion: OWN_VERSION,
			version: VERSION,
			releaseTag: BINARY_RELEASE_BRANCH,
			retryCmd: `npx tingly-box ${remainingArgs.join(" ")}`,
			fromRegistry: true,
		});
		return;
	}

	cleanupRetiredInstallDirs(dirname(fileURLToPath(import.meta.url)));

	const platformInfo = await getPlatformArchAndBinary();
	const { platformDir, archDir, binaryName, suffix } = platformInfo;

	const source = resolveBinarySource();
	// Cache dir is keyed by the binary's release tag, whichever way it arrives.
	const branchName = source.tag;

	// Build ZIP download URL
	const zipFileName = `${binaryName}-${platformDir}-${archDir}.zip`;
	const downloadUrl = `${BASE_URL}/${branchName}/${zipFileName}`;

	// Use branch name for caching
	const cacheRoot = join(cacheDir(), "tingly-box");
	const tinglyBinDir = join(cacheRoot, branchName, platformDir === "linux-musl" ? "bin-musl" : "bin");

	// Create the binary directory
	try {
		if (!existsSync(tinglyBinDir)) {
			mkdirSync(tinglyBinDir, { recursive: true });
		}
	} catch (mkdirError) {
		console.error(`❌ Failed to create directory ${tinglyBinDir}:`, mkdirError.message);
		process.exit(1);
	}

	// The extracted binary path (now all platforms use unified name "tingly-box")
	const binaryPath = join(tinglyBinDir, `${binaryName}${suffix}`);

	// If binary doesn't exist, install it from the platform package or
	// download and extract the release ZIP
	if (!existsSync(binaryPath)) {
		if (source.kind === "package") {
			await installFromPackage(source.local, tinglyBinDir);
			if (!existsSync(binaryPath)) {
				console.error(`❌ ${source.local.name} did not contain ${binaryPath}`);
				process.exit(1);
			}
		} else {
			if (VERSION === "latest") {
				if (source.local) {
					console.warn(`⚠️  ${source.local.name}@${source.local.version} does not match tingly-box@${OWN_VERSION}, downloading the release instead`);
				} else {
					console.log(`ℹ️  The npm platform package is unavailable; the binary must be downloaded from GitHub.`);
				}
			}
			await downloadAndExtractZip(downloadUrl, tinglyBinDir, {
				hints: source.hints,
				quietExtraction: true,
				// Historical releases shipped a single static Linux binary.
				fallbackUrl: platformDir === "linux-musl" ? downloadUrl.replace("tingly-box-linux-musl-", "tingly-box-linux-") : undefined,
			});
			if (!existsSync(binaryPath)) {
				console.error(`❌ The release ZIP did not contain the expected binary: ${binaryPath}`);
				process.exit(1);
			}
		}
		console.log(`✅ Installed to ${binaryPath}`);
	} else {
		console.log(`✅ Already installed at ${binaryPath}`);
	}

	// The binary for this tag is in place — old tag dirs are now safe to GC.
	cleanupStaleBinaryCaches(cacheRoot, branchName);

	// Use default args if no arguments provided; always prepend the source
	// flag so any npx invocation records its launch source.
	const baseArgs = remainingArgs.length > 0 ? remainingArgs : DEFAULT_ARGS;
	if (remainingArgs.length === 0) {
		console.log(IS_NPX
			? "🚀 Starting Tingly Box in the background; waiting for startup status..."
			: "ℹ️  No command provided; showing Tingly Box help.");
	}
	execBinary(binaryPath, [...SOURCE_ARGS, ...baseArgs], {
		retryCmd: `npx tingly-box ${remainingArgs.join(' ')}`,
		cacheRoot,
	});
})();
