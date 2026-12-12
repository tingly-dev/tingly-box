# npm distribution

How tingly-box ships through npm, and the plan to make `npm install -g` viable
again.

## Architecture today

Packages under `build/npx/`, published by `.github/workflows/npm.yml` on
each GitHub release, started by hand (`workflow_dispatch` only, so the releaser
picks tag, dist-tag and packages; `release-cli.yml` and `release-gui.yml` only
announce suggested inputs in their job summary; the run then waits for the
`production` environment approval, except a release candidate — tag
`vX.Y.Z-rcN` published to dist-tag `rc` — which runs in the reviewer-less
`npm-rc` environment and publishes without one):

- **`tingly-box`** — thin shim (`bin.js` + `package.json`, ~1.4 MB published
  after esbuild bundling). It declares one `optionalDependency` per platform
  (below), pinned to its own exact version; npm installs only the one whose
  `os`/`cpu` match the host. On first run the shim copies that package's
  binary into `~/.cache/tingly-box/<tag>/bin/` and execs it from there. When
  no platform package is present it falls back to downloading the platform
  zip from GitHub Releases into the same place. CI bakes the release tag into
  `BINARY_RELEASE_BRANCH` at publish time, so npm package version ↔ binary
  version are 1:1 coupled either way.
- **`@tingly-dev/tingly-box-linux-x64`, `-linux-arm64`, `-darwin-x64`,
  `-darwin-arm64`, `-win32-x64`** — the release zip, unchanged, at
  `bin/tingly-box-<os>-<arch>.zip`; no bins of their own, `os`/`cpu` fields
  set. Built by `build/npx/scripts/build-platform-packages.sh` and published
  *before* the shim at the same version. Not meant to be installed directly.
- **`tingly-box-gui`** — shim variant for the desktop UI, published on demand;
  platform packages for macOS arm64, Windows x64 and Linux x64/arm64 (the
  Linux ones are the GTK3 bare binary; the shim checks system libraries first), same
  scheme as the cli. Intel Macs and Windows arm64 exit pointing at
  the release assets (`gui-packaging.md`).
  The install-and-launch logic is `shared/gui.js`; the `tingly-box` shim also
  routes `tb gui` / `tb app` to it (shell launch is an npm-only need, so the Go
  CLI has no such command). With no platform package next to it, `tb gui`
  installs `<gui platform package>@<its own version>` from the npm registry on
  demand; a version that was never published is an error, never a fallback.
  Flow diagram: [`npm.pencil.md`](./npm.pencil.md).

The shims expose `tingly-box` and `tb` bins. A shim never writes into its
own install dir — binaries and caches live under `~/.cache/tingly-box/`.

Common shim logic lives in `build/npx/shared/` (cache-dir resolution, the
two cleanup sweeps, `--transport-version` parsing, entry semantics, platform
package resolution, download + zip extraction, exec-failure diagnostics);
each `bin.js` keeps only its own flow and imports the rest via relative
path. Publishing is unaffected because mitigation A esbuild-bundles the
entry into one file — `shared/` is a source-layout concern only.
Dependencies (`undici`, `unzipper`) are hoisted to `build/npx/package.json`
so dev runs and the esbuild step resolve them from a single `node_modules`;
the per-package manifests carry no dependencies at all (the shim's
`optionalDependencies` are injected by CI at publish time, so a dev checkout
always exercises the download path unless a platform package is planted —
which is what `test-shim.sh` T6 does).

No-args behavior is split by invocation (see `cli-entry-semantics.md`): under
npx / `npm exec` (`npm_command=exec`) the shim keeps the historical run-now
behavior as `restart --daemon -y` (`-y` is a compatibility no-op — `restart`
no longer prompts); run as an installed bin (global install) it passes
`--help` instead — server lifecycle is explicit (`tingly-box start`, which
daemonizes by default) so a casual `tingly-box` can't kill in-flight AI
requests. `--source` follows the same split (`npx`/`npm`) with unified
handling downstream.

## Making `npm install -g` viable again

Status: A + B implemented (2026-08), E implemented (2026-09), effective from
the next publish; C is still a proposal. Today the README recommends `npx` only, because
`npm update -g tingly-box` intermittently fails with `ENOTEMPTY` and leaves the
global install broken. The rest of this doc explains the failure and lays out
the path to re-enable global installs.

- A lives in `.github/workflows/npm.yml` ("Bundle shim into a single
  dependency-free file" steps for the cli and gui jobs, plus smoke-tests
  that run the compiled shim with no `node_modules`).
- B is `cleanupRetiredInstallDirs()` and E is `cleanupStaleBinaryCaches()`,
  both in `build/npx/shared/cleanup.js`, called by the cli and gui shims.
- `build/npx/harness-npm.sh` rehearses the whole release from the current source
  against a local registry under a virtual version (see
  [`harness-npm.md`](./harness-npm.md)); `test-shim.sh` below instead runs the
  shims against an existing release.
- `build/npx/test-shim.sh <release-tag>` codifies the verification: it builds
  the published artifact the same way CI does (pin tag, esbuild bundle) and
  runs the matrix — sweep skipped under a fresh `node_modules` mtime, exact
  retire-shape sweep under an old one (sibling/human dirs untouched), an
  end-to-end download + `version` against the real release, and the
  stale-cache sweep guards (rollback kept, fresh/non-tag/file entries
  untouched; Linux only, where `XDG_CACHE_HOME` sandboxes the cache root),
  the structured download-failure output, and the platform-package install
  path with its version-mismatch fallback (T6, linux/x86_64 only).
  Section G exercises `shared/gui.js` through `tb gui` / `tb app` and the
  pinned gui shim on pretend Windows x64 / macOS arm64 hosts (a preload
  overrides `process.platform`/`arch`; `open` and `codesign` are fakes): cache
  hit and detached launch, `open -a`, install from a fake GUI platform package
  and cache reuse, exit 1 with guidance on unsupported platforms, and no `npm`
  on PATH. Section E extracts a ~20 MB executable and execs it immediately 30
  times (the `ETXTBSY` race), and T7 has a stub that logs to stderr after the
  shim returned (the app must not die of SIGPIPE). None of it needs the network.
  It also esbuild-bundles the gui shim and parse-checks it, so a broken
  `shared/` import fails the harness for every package. Run it before
  touching the shims or the publish workflow. CI runs it too: the
  `verify-npx-shim` job in `verify-release-cli.yml` executes it on every release
  (and on manual runs against any tag).

### The failure, precisely

```
npm error code ENOTEMPTY
npm error syscall rename
npm error path .../lib/node_modules/tingly-box
npm error dest .../lib/node_modules/.tingly-box-BweFGdMf
```

When npm updates a global package it first "retires" the old copy by renaming
`node_modules/tingly-box` → `node_modules/.tingly-box-<hash>`, installs the new
tree, then deletes the retired dir. Two properties of npm's implementation make
this fragile and *sticky*:

1. **The retire name is deterministic** — `<hash>` is derived from the path,
   not random. So if one update is interrupted (Ctrl-C, crash, disk full) and
   leaves `.tingly-box-<hash>` behind, **every subsequent update fails** with
   ENOTEMPTY (rename dest is a non-empty dir) until the leftover is removed by
   hand. This matches the observed "fails once, then tb is broken until manual
   cleanup".
2. **The rename moves the whole package dir including its nested
   `node_modules`** — our published shim is 2 files, but at install time npm
   materializes `undici` (hundreds of files) + `unzipper` under
   `node_modules/tingly-box/node_modules/`. A big tree widens the window for
   partial failures (AV scanners, NFS/OneDrive-backed homes, concurrent npx).

Note what is *not* the cause: the shim never writes into its own install dir
(binaries go to `~/.cache/tingly-box/<tag>/bin`), so we aren't corrupting our
own package. This is an npm-side weakness we have to engineer around, same
class of pain that pushed Claude Code off npm-global installs to a native
installer + self-update.

Manual recovery, for installs predating the self-heal (B):

```bash
NPM_GLOBAL_DIR=$(npm root -g)
rm -rf "$NPM_GLOBAL_DIR/tingly-box" "$NPM_GLOBAL_DIR"/.tingly-box-*
npm install -g tingly-box@latest
```

### Plan

Ordered by cost; A+B remove the sharp edges, C removes the *need* to ever run
`npm update -g`, which is the real fix.

#### A. Ship the shim as a zero-dependency single file

Bundle `bin.js` with esbuild at publish time (CI step in `npm.yml`, before
`npm publish`) so `undici` + `unzipper` are inlined and published
`dependencies` become `{}`:

```bash
npx esbuild bin.js --bundle --platform=node --target=node18 \
  --format=esm --banner:js="import{createRequire}from'module';const require=createRequire(import.meta.url);" \
  --outfile=bin.js --allow-overwrite
```

(The `createRequire` banner is needed because `unzipper` is CJS and esbuild's
ESM output otherwise emits bare `require` calls.)

Effect: the global package dir holds 2 files (~1–2 MB), no nested
`node_modules` is ever created, the retire-rename is near-atomic, and
`npm i -g` / `npx` get faster (no dep resolution). This shrinks the ENOTEMPTY
window to almost nothing but does not fix stickiness (B does).

Applies to the cli and gui shims. Since F, a cli install does materialize
one nested directory —
the platform package — but it is a single ~20 MB file plus a manifest, not
a dependency tree.

#### B. Self-heal retired leftovers in the shim

On startup, `bin.js` knows its own install location
(`dirname(fileURLToPath(import.meta.url))`). If its parent directory contains
stale `.tingly-box-*` retire dirs, remove them. This un-bricks the *next*
`npm update -g` automatically — the deterministic-name stickiness disappears.

Safety guards (the retired dir is npm's *rollback source* while a transaction
is in flight — `_rollbackMoveBackRetiredUnchanged` in arborist's reify — so
deleting it at the wrong moment would turn a recoverable failed update into a
broken install):

- Only inside a directory literally named `node_modules`, and only names
  matching npm's exact retire shape `.<own-name>-<8 alphanumeric>` (see
  `@npmcli/arborist/lib/retire-path.js`). Cross-package leftovers
  (`.tingly-box-gui-*` seen from `tingly-box`) and human-made dirs
  (`.tingly-box-backup`) never match. If npm changes the shape, the sweep
  degrades to a no-op — the safe direction.
- Skip the sweep entirely when the parent `node_modules` mtime is fresh
  (< 5 min): retiring/extracting/removing entries all touch the parent's
  mtime, so an in-flight npm transaction always looks fresh. True leftovers
  get swept on a later launch — eventual cleanup is the design intent.
- Everything wrapped in try/catch; cleanup never blocks launch.

#### C. Decouple binary version from npm version: `tb update`

Today CI pins `BINARY_RELEASE_BRANCH` to the release tag inside the published
`bin.js`, so getting a new Go binary requires a new npm package — that's why
users run `npm update -g` at all. Invert this:

1. **Go CLI grows `tingly-box update`** (and the webui "new version" banner
   points at it): query latest release, download the platform zip into
   `~/.cache/tingly-box/<new-tag>/bin/` (each version in its own dir — no
   in-place overwrite, so no Windows locked-exe problem, and a running daemon
   keeps its old inode), verify it runs (`--version`), then atomically write a
   `~/.cache/tingly-box/current` pointer file (write temp + rename).
2. **Shim resolves `current` first**: if the pointer exists and the binary it
   names exists, exec that; otherwise fall back to the baked-in
   `BINARY_RELEASE_BRANCH` tag (first-run bootstrap, and the floor version).
   The stale `getLatestVersion()` in `bin.js` (it fetches the download URL and
   would fail to parse) gets deleted — "what is latest" is the Go side's job.
3. `update` also GCs old `~/.cache/tingly-box/<tag>` dirs, keeping the
   previous one as rollback — same keep policy as E, which the shim already
   applies on every launch; `update` just makes the GC immediate instead of
   waiting for the next shim run.

After C, the npm package is a thin installer/launcher that changes rarely
(only when shim logic changes); users update via `tb update` and never touch
`npm update -g`. This is the same endgame as Claude Code's native installer,
reached without leaving npm as the distribution channel.

#### E. GC stale binary caches

Orthogonal to the install-dir problems above: each cli or gui release
installs its binaries into a fresh
`~/.cache/<package>/<tag>/` dir — by design, so updates never overwrite a
binary in place (no Windows locked-exe problem, a running daemon keeps its
old inode) — but nothing ever removed the old tag dirs, so the cache grew by
one full binary per release forever.

`cleanupStaleBinaryCaches()` (`build/npx/shared/cleanup.js`) sweeps them on
every launch of any shim, once the current tag's binary is confirmed in
place. Policy and guards:

- Keep the tag in use, plus the most recently touched *other* tag dir as
  rollback; sweep the rest.
- Only directories whose name is exactly a release-tag shape (`latest` or
  `vX.Y.Z[-pre]`, the `validateTransportVersion` grammar) are candidates —
  files (e.g. plan C's future `current` pointer) and human-made dirs never
  match.
- Skip any candidate touched within the last hour: a concurrent
  version-pinned `npx tingly-box@old` may be downloading into it right now.
  True stale dirs get swept on a later launch — eventual cleanup, same intent
  as B.
- Deleting a binary still running from a swept dir is safe on POSIX (the
  inode outlives the unlink); on Windows the locked exe makes `rmSync` throw,
  the error is swallowed, and the sweep retries on a later launch.
- Everything in try/catch; cleanup never blocks launch. Each package sweeps
  only its own cache root (`tingly-box`, `tingly-box-gui`).

Note the sweep covers *our* cache only. npm's own `_npx` / `_cacache` stores
also accumulate one entry per `npx tingly-box@<version>` invocation, but
those are npm's caches with npm's own eviction (`npm cache` handles them);
the shim has no business reaching into them.

#### F. Platform packages: the binary ships through npm

Status: implemented 2026-09, effective from the next publish.

The npm registry is the binary's primary channel for `tingly-box`, following
the per-platform package pattern used by esbuild / swc / biome / sharp.
This supports networks that can reach npm but cannot download GitHub assets.

- **Per-platform packages** `@tingly-dev/tingly-box-<os>-<cpu>` (Node's `process.platform`
  / `process.arch` names, matching their `os`/`cpu` fields) carry the
  release zip itself. `shared/platform.js` is the single source of truth
  for the names and the zip each one holds; the build script and the
  publish workflow read it with `node -e`. A user downloads exactly one
  (~20–30 MB). The zip stays compressed in `node_modules`: the npm tarball
  is gzip already, so shipping the raw binary saved nothing on the wire
  but cost ~110 MB on disk per install for the non-UPX macOS/Windows
  builds (2026-09, first cut shipped the raw binary).
- **Exact-version pins.** CI sets `optionalDependencies.<name> = <version>`
  on the shim at publish time, and the shim uses a platform package only if
  `version === own version` (`shared/platform.js` + `resolveBinarySource()`
  in `bin.js`). A partial upgrade can't pair an old binary with a new shim;
  the mismatch falls through to the download with a warning.
- **Extract into the versioned cache, don't exec in `node_modules`.** The
  shim extracts the packaged zip into `~/.cache/tingly-box/v<ver>/bin/`
  with the same `extractZipBuffer` the download path uses (only the source
  differs: local file vs GitHub) and runs it from there, so every invariant
  the download path already had still holds: a running daemon keeps its
  inode while `npm install -g` retires the package dir (on Windows npm
  could not even remove a locked exe from under a running server), the
  stale-cache sweep (E) sees one layout, and shortcut relaunch /
  `--transport-version` are unchanged. Cost: one extraction (~1–2 s) per
  version.
- **Download stays as the fallback.** `--no-optional`, a mirror that hasn't
  synced the platform package yet, an unsupported platform, or an explicit
  `--transport-version` all take the GitHub path exactly as before. When the
  fallback then fails on a default launch, the failure output names the
  missing platform package and the reinstall command
  (`downloadFailureHints` in `shared/entry.js`) — reaching the download at
  all means the package is absent, so that is the fix, before retry/proxy.
- **Publish order.** One `publish-cli` job (one production approval per
  release): build all five platform packages from the release zips (count
  checked against `PLATFORM_PACKAGES`), publish all five concurrently
  (background processes in one step, so the single approval is kept; a
  matrix job per platform would need a second approval for the shim job),
  then wire and publish the shim. A version already on the registry is a
  skip, not a failure, and the registry's own "previously published"
  rejection counts as "already there" because `npm view` on the read
  replicas can lag a publish by minutes.
- **Readiness gate before the shim publishes.** A successful `npm publish`
  only means the write landed, not that every read replica serves it yet.
  The "Smoke-test a real install" step — the one already doing what a user
  does before the shim is published — first polls `npm view <name>@<version>`
  for all five platform packages concurrently (same background-process-then-
  `wait` shape as the publish step) and fails the job if any is still
  invisible after 5 minutes, then does the `npm pack` +
  `npm install -g --prefix <scratch>` of the shim tarball against the real
  registry, asserting the binary came from `@tingly-dev/tingly-box-linux-x64`
  and nothing was downloaded. Gating here — right before the shim's own
  `npm publish` — means the shim never goes out pinning a platform version a
  fresh `npm install` could race ahead of and fall back to the (slower, and
  on some networks unreachable) GitHub download for. The download fallback
  keeps its own separate smoke test.
- **A failed smoke test pauses for manual review instead of failing the
  release outright.** `publish-cli` uploads the already-built shim
  (`bin.js` + `package.json`) as the `tingly-box-npm-package` artifact right
  after bundling, before either smoke-test step runs — cheap, and means the
  artifact exists even if a smoke test then fails the job. The smoke tests
  themselves are unchanged (still a normal, job-failing step): the
  registry-visibility timeout shown in `install.log` is usually npm
  read-replica lag, not a bad build, so failing the whole run outright would
  be too blunt. `publish-cli-review` runs only when `publish-cli` failed,
  behind the `production` environment — its required reviewers are what
  actually pause the run, also for a release candidate. (When the trusted
  publisher still named `production`, a separate `production-smoke-review`
  environment made the shim's publish fail with a 404 on PUT, run
  39923757721, while the platform packages published fine.)
  Approving lets it download the artifact and run `npm publish` itself;
  rejecting (or leaving it unanswered) fails that job too, so the release
  ends in error without publishing — no separate "did review pass" branching
  needed, `create-release` and `build-docker-npx` just also accept
  `publish-cli-review` having succeeded wherever they previously only
  accepted `publish-cli`.
- **Docker readiness.** Before installing the CLI, the npm image Dockerfile
  checks that both the exact `tingly-box` version and its Linux x64 platform
  package are visible through `npm view`. This uses the same 30 × 10-second
  registry polling pattern as the shim's platform-package gate.

Verification: `test-shim.sh` T6 builds `@tingly-dev/tingly-box-linux-x64` from the
real release zip, plants it where npm nests a global install's optional
deps, and checks install-from-package (no download, binary in the cache
dir, version reported), then flips the package version and checks the
download fallback. T5 covers the structured failure output.

Interaction with C (`tb update`): unchanged in spirit. After F, users on a
mirror registry get new binaries via `npm install -g tingly-box@latest`
without GitHub access; C would still remove the need to touch npm at all.
If C lands, `tb update` should prefer the registry too (fetch the platform
package tarball) and fall back to the release zip.

#### D. README posture

Done (2026-08, alongside the entry-semantics split): the README and user
manual advertise both paths — npx one-shot, and
`npm install -g tingly-box@latest` + `tb start`, with updates via
`npm install -g tingly-box@latest && tb restart` (prefer install over
`npm update -g` — the install path re-resolves cleanly and also crosses
major versions). Once C lands, the update instruction becomes `tb update`.

### Rollout

1. A + B in the next shim release (no Go changes; CI + bin.js only). ✅
2. Entry-semantics split + README/user-manual flip to "npm install -g
   supported" (see `cli-entry-semantics.md`). ✅ 2026-08
3. E in the next shim release (bin.js only). ✅ 2026-09
4. F: platform packages (CI + bin.js). ✅ 2026-09.
   The five `@tingly-dev/tingly-box-<os>-<cpu>` packages were first published
   by hand (`build/npx/scripts/publish-platform-packages-manual.sh`, 2026-09)
   so Trusted Publishing could be configured on them; see G.
5. C behind a normal feature PR (Go `update` command + shim `current`
   resolution); ship shim change in the same release train as the Go command.

## G. npm auth: Trusted Publishing (OIDC), no tokens

Status: implemented 2026-09.

npm revoked classic tokens (2025-11), capped granular tokens at 90 days and is
removing the "bypass 2FA" option, so a token in a GitHub secret cannot publish
from CI any more. `npm.yml` therefore publishes via Trusted Publishing: the
job requests a GitHub Actions OIDC id-token (`permissions: id-token: write`)
and npm >= 11.5.1 exchanges it for a single-publish credential. There is no
`NPM_TOKEN` secret and no `NODE_AUTH_TOKEN` in the workflow.

- **npmjs.com side.** Every package (`tingly-box`, `tingly-box-gui`, the five
  platform packages) has one Trusted Publisher: GitHub Actions, org
  `tingly-dev`, repo `tingly-box`, workflow `npm.yml`, **no environment**,
  with Allowed actions including `npm publish` (configs created
  after 2026-09-03 default to stage publish only, which makes `npm publish`
  fail with a generic "package not found"). All fields are exact-match; renaming the workflow file
  breaks publishing until the npm config is updated. The environment is left
  empty so both `production` (stable, required reviewers) and `npm-rc`
  (release candidates, no reviewers) can publish; a package can hold only one
  trusted publisher, so it cannot name both. The approval gate therefore lives
  in `npm.yml` (`setup` picks the environment: only `vX.Y.Z-rcN` + dist-tag
  `rc` gets `npm-rc`), not on npmjs.com. Publishing
  access on each package is set to "Require two-factor authentication and
  disallow tokens".
- **Provenance** is attached automatically for OIDC publishes from a public
  repo; the explicit `--provenance` flag is kept as a no-op guard.
- **Why the platform packages are scoped.** The first attempt used unscoped
  `tingly-box-<os>-<cpu>` names; after four of them npm's spam detection
  rejected the fifth (`403 Package name triggered spam detection`), a rule
  that targets batches of similar names in the public namespace. Names under
  a scope we own (`@tingly-dev`) do not trip it. The four unscoped packages
  that did get published (`tingly-box-{linux-x64,linux-arm64,darwin-x64,darwin-arm64}@0.260903.1`)
  are orphaned and should be `npm deprecate`d; no shim ever referenced them.
- **New package names** cannot be configured for Trusted Publishing before
  they exist, so a brand-new package is first published by hand (an empty
  placeholder version, or the real one with
  `build/npx/scripts/publish-platform-packages-manual.sh <tag>`), then
  configured with `npm trust` or on npmjs.com, then left to CI. Step by step:
  [ci.md](./ci.md).
- **Local runs** (`npm publish` from a laptop) still work with 2FA and are the
  fallback if GitHub OIDC is unavailable.
