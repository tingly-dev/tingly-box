# Go dependency license audit

- Date: 2026-12-08
- Repository: `github.com/tingly-dev/tingly-box` (branch `main`, audited in worktree
  `.claude/worktrees/audit-go-dependency-license-comp-541a61`)
- Scope: every Go module in the workspace — 11 `go.mod` files and their `go.sum` sets,
  plus the extra sums in `go.work.sum`.
- Method is read-only with respect to the repository: no `go mod tidy`, no edits to any
  `go.mod`/`go.sum`. Modules that were not already extracted in the shared module cache
  were fetched with `go mod download -json <module>@<version>` (cache only).

## Headline verdict

**Compatible.** The repository is MPL-2.0 with a commercial-license option, and all
**226 third-party Go modules** are permissively licensed (MIT / Apache-2.0 / BSD-2 /
BSD-3 / ISC / Unlicense). **No GPL, AGPL, LGPL, MPL, SSPL, BUSL, Elastic, Commons-Clause
or non-commercial dependency was found.** Two modules ship no `LICENSE` file (only a
"## License MIT" line in their README) — a small hygiene issue, not a compatibility
blocker. Apache-2.0 `NOTICE` files must be propagated when binaries are distributed.

## 1. Project license

| Evidence | What it says |
|---|---|
| `LICENSE.txt` lines 1–2 | `Mozilla Public License` / `Version 2.0` — the project is **MPL-2.0** |
| `LICENSE-COMMERCIAL.txt` | Separate commercial license available from Tingly Inc. (`biz@tingly.dev`) |
| `NOTICE` | Copyright © 2026 Tingly Inc.; MPL-2.0 with commercial licensing; mentions only the bundled **Inter** font (SIL OFL 1.1) |

There is no `license` field in `go.mod` (Go modules have no such field) and no `COPYING`
file. The license is MPL-2.0, i.e. weak/file-level copyleft, dual-offered commercially.

## 2. Go version and module layout

- Every `go.mod` (root and nested) declares `go 1.26.0`; **no `toolchain` directive** is
  present anywhere. `go.work` likewise declares `go 1.26.0`.
- `go.work` uses 11 modules: root, `afk`, `agentboot`, `agentskills`, `ai`, `gui/wails3`,
  `imbot`, `projects`, `remote`, `sandbox`, `swagger`.
- SDKs under `libs/` are git submodules replaced into the root module:
  `libs/openai-go` (`github.com/openai/openai-go/v4`), `libs/anthropic-sdk-go`,
  `libs/go-genai`. Their licenses were read from the populated submodules in the main
  checkout (`/home/x0079/tingly-box/libs/*/LICENSE`); the audit worktree's submodules are
  empty.
- Module set counted: **226 third-party modules** — 65 direct (non-`// indirect` in some
  workspace `go.mod`), 122 indirect but named in a `go.mod`, 39 present only in
  `go.sum`/`go.work.sum` (transitive graph / test-only; all permissive).

## 3. Method

1. Parsed all 11 `go.mod` files with `go mod edit -json` for module path, `go` directive,
   `toolchain`, and every `require` (with the `Indirect` flag).
2. Parsed all `go.sum` files (root 458 lines; nested modules add more) and the main
   checkout's `go.work.sum`; unioned every `module@version`. Where a module appears at
   several versions, the highest version was used (MVS/workspace approximation).
3. For each module, read `LICENSE*`, `LICENCE*`, `COPYING*`, `COPYRIGHT*`, `NOTICE*`,
   `UNLICENSE*` at the module root from either
   `/home/x0079/go/pkg/mod/<module>@<version>/` or the module zip in
   `/home/x0079/go/pkg/mod/cache/download/<module>/@v/<version>.zip`.
4. Classified license text by its own wording (Apache "Version 2.0", MIT permission
   sentence, BSD "Redistribution and use…"/"Neither the name", ISC permission sentence,
   MPL/GPL/LGPL/AGPL/SSPL/BUSL/Unlicense/CC0/CC-BY, etc.). Nothing was inferred from a
   module name.
5. Scanned every license file for copyleft/restricted keywords (`GNU`, `GPL`, `LGPL`,
   `AGPL`, `general public license`, `Mozilla Public`, `SSPL`, `Business Source`,
   `Elastic License`, `Commons Clause`, `CC BY-NC`, `non-commercial`, `copyleft`). The
   only hit was the word "non-commercial" inside the Unlicense text ("for any purpose,
   commercial or non-commercial"), which is a permission, not a restriction.
6. Modules fetched during the audit because they were not yet extracted locally:
   `kr/pty`, `creack/pty`, `go-json-experiment/json`, `google/gofuzz`, `kisielk/errcheck`,
   `kisielk/gotool`, `matryer/is`, `pkg/diff`, `x/xerrors`, `cpuguy83/go-md2man/v2`
   v2.0.6, `pmezard/go-difflib` v1.0.0, `Azure/azure-sdk-for-go/sdk/azidentity` (+`/cache`),
   `AzureAD/microsoft-authentication-extensions-for-go/cache`, `keybase/go-keychain`,
   `x/telemetry`, `x/tools/go/expect`, `x/tools/go/packages/packagestest`.
   All were downloaded into the shared module cache only; repository files were untouched.

Full machine-readable data for all 226 modules: [`go-dependency-licenses.tsv`](go-dependency-licenses.tsv)
(module, version, detected license, direct/indirect/transitive).

## 4. Compatibility against MPL-2.0 (+ commercial)

- MPL-2.0 permits combining MPL-covered files into a "Larger Work" with code under other
  licenses, provided the MPL-covered files stay MPL (§3.3). Permissive dependencies impose
  no reciprocity, so there is no conflict.
- Apache-2.0 is compatible with MPL-2.0; the only practical obligation is retaining the
  Apache license text and any upstream `NOTICE`.
- Commercial relicensing works: MIT/BSD/ISC/Apache-2.0/Unlicense all permit proprietary
  and commercial distribution as long as copyright/license notices are preserved.
- The classic "Apache-2.0 + GPLv2-only" incompatibility is not relevant here because no
  GPL-family dependency exists.
- MPL-2.0's secondary-license compatibility (GPL/LGPL/AGPL) is likewise not triggered.

## 5. Notable dependencies (everything that is not plain permissive)

There are **no strong- or weak-copyleft dependencies**. The rows below are the modules
whose license file is dual/multi-licensed, carries a `NOTICE`, or is missing a license
file. Everything else is MIT/Apache-2.0/BSD/ISC (summarized in §6).

| Module | Version | License (from the file read) | Evidence | Verdict |
|---|---|---|---|---|
| `github.com/tingly-dev/weixin/v2` | v2.4.12 | MIT — **stated only in README** | `…/weixin/v2@v2.4.12/README.md` §License ("MIT"); **no LICENSE/COPYING/NOTICE in the module zip**; `https://raw.githubusercontent.com/tingly-dev/weixin/main/{,v2/}LICENSE` both 404 | ⚠️ Add a `LICENSE` file to the repo and retag |
| `github.com/mattn/go-localereader` | v0.0.1 | MIT — **stated only in README** | module zip `$GOMODCACHE/cache/download/github.com/mattn/go-localereader/@v/v0.0.1.zip` contains only `README.md`, `localereader*.go`, `cmd/acptee/main.go` — **no LICENSE/COPYING/NOTICE**; `README.md` §License says "MIT"; upstream `master` later added `LICENSE` ("The MIT License (MIT)", Copyright (c) 2022 Yasuhiro Matsumoto, verified at `https://raw.githubusercontent.com/mattn/go-localereader/master/LICENSE`); `proxy.golang.org/…/@v/list` has **only v0.0.1**, so no tagged version carries the file | ⚠️ no license file in the shipped tag — retain the MIT grant in the third-party notices; pin a tag that carries `LICENSE` if one is ever published (none today), otherwise vendor/patch |
| `git.sr.ht/~jackmordaunt/go-toast` | v1.1.2 | Unlicense **OR** MIT (dual) | `…/go-toast@v1.1.2/LICENSE` (SPDX: `Unlicense OR MIT`) | ✅ Either is fine; pick MIT for consistency |
| `github.com/modelcontextprotocol/go-sdk` | v1.9.0 | Apache-2.0 (new code) + MIT (pre-transition code); CC-BY-4.0 for docs | `…/go-sdk@v1.9.0/LICENSE` — "licensing transition from the MIT License to the Apache License, Version 2.0"; docs excluding specs are CC-BY-4.0 | ✅ Permissive; CC-BY-4.0 only matters if docs are shipped |
| `gopkg.in/yaml.v2` | v2.4.0 | Apache-2.0 + MIT (split by file) | `LICENSE`, `LICENSE.libyaml`, `NOTICE` | ✅ Retain both texts + NOTICE |
| `gopkg.in/yaml.v3` | v3.0.1 | Apache-2.0 + MIT (split by file) | `LICENSE` (libyaml-ported files are MIT), `NOTICE` | ✅ Retain both texts + NOTICE |
| `go.yaml.in/yaml/v3` | v3.0.6 | Apache-2.0 + MIT (split by file) | `LICENSE`, `NOTICE` | ✅ Retain both texts + NOTICE |
| `go.yaml.in/yaml/v4` | v4.0.0-rc.2 | Apache-2.0 + MIT (split by file) | `LICENSE`, `NOTICE` | ✅ Pre-release; same obligations |
| `go.opentelemetry.io/*` (12 modules) | v1.44.0 / v0.67.0 / v0.66.0 | Apache-2.0 + BSD-3-Clause | each `LICENSE`: Apache-2.0, then "Copyright 2009 The Go Authors" BSD-3-Clause for certain files | ✅ Retain both texts |
| `google.golang.org/genai` | v1.63.0 | Apache-2.0 + BSD-3-Clause | `libs/go-genai/LICENSE` (local fork; Apache-2.0 body + Go Authors BSD-3) | ✅ Retain both texts |
| `gvisor.dev/gvisor` | v0.0.0-20260413194555-9680d69bf798 | Apache-2.0 + MIT + BSD-3-Clause | `LICENSE` — Apache-2.0, "Some files carry the BSD license…", plus MIT portions | ✅ Retain all three texts |
| `github.com/aws/aws-sdk-go-v2`, `github.com/aws/smithy-go`, `google.golang.org/grpc` | v1.47.8, v1.28.8, v1.82.1 | Apache-2.0 **with NOTICE** | `NOTICE.txt` / `NOTICE` in each module | ✅ Propagate NOTICE text in binary distributions |

All NOTICE-bearing modules (7): `github.com/aws/aws-sdk-go-v2`, `github.com/aws/smithy-go`,
`go.yaml.in/yaml/v3`, `go.yaml.in/yaml/v4`, `google.golang.org/grpc`, `gopkg.in/yaml.v2`,
`gopkg.in/yaml.v3`.

Both "README-only" modules are compiled in / reachable:

- `github.com/tingly-dev/weixin/v2` is imported by `imbot/platform/weixin/*` (see
  `imbot/platform/weixin/adapter.go:9`, `imbot/platform/weixin/weixin.go:17`), so it ships
  in WeChat-enabled builds.
- `github.com/mattn/go-localereader` is required by `charmbracelet/bubbletea@v1.3.10`
  (`key_windows.go`), so it ships in the **Windows** desktop build; on Linux/macOS it may
  not be compiled.

### go-localereader: evidence and recommended handling

- **Shipped code:** the licensed module is `github.com/mattn/go-localereader@v0.0.1`
  (resolved from `go.sum`; required by `charmbracelet/bubbletea@v1.3.10`, imported from
  `key_windows.go`). It is linked into the Windows desktop build through Bubble Tea.
- **No license file in the module:** the module zip
  `$GOMODCACHE/cache/download/github.com/mattn/go-localereader/@v/v0.0.1.zip` lists six
  files (`README.md`, `cmd/acptee/main.go`, `localereader.go`, `localereader_test.go`,
  `localereader_unix.go`, `localereader_windows.go`) and no `LICENSE`/`COPYING`/`NOTICE`.
  The extracted module directory contains the same set, so this is not a cache artifact.
- **License grant exists in text:** `README.md` has a `## License` section that says
  `MIT`, and the upstream repository's current `master` carries an MIT `LICENSE`
  (`The MIT License (MIT)`, Copyright (c) 2022 Yasuhiro Matsumoto). Verified with
  `curl https://raw.githubusercontent.com/mattn/go-localereader/master/LICENSE` (HTTP 200);
  there is no `main` branch file (HTTP 404). The proxied version list contains only
  `v0.0.1`, so the tag cannot be bumped to one that ships the file today.
- **Recommended handling:** (a) keep the upstream MIT copyright/license text in the
  third-party notices that ship with Windows builds (this satisfies the MIT notice
  requirement even though the file is absent from the module), and (b) when upstream
  publishes a tag that includes `LICENSE`, bump to it; until then, vendor/patch the MIT
  text if a standalone license file is required by release tooling. This is a low-risk
  finding: both the README shipped in the module and the upstream repository grant MIT.

## 6. Summary by license over the full 226-module set

License text was read for every module; dual-licensed modules are counted once per
distinct expression.

| Detected license expression | Modules |
|---|---:|
| MIT | 101 |
| Apache-2.0 | 49 |
| BSD-3-Clause | 41 |
| Apache-2.0 + BSD-3-Clause | 13 |
| BSD-2-Clause | 10 |
| Apache-2.0 + MIT | 4 |
| ISC | 3 |
| MIT (README only — no license file) | 2 |
| MIT OR Unlicense | 1 |
| Apache-2.0 / MIT + CC-BY-4.0 (docs) | 1 |
| Apache-2.0 + MIT + BSD-3-Clause | 1 |
| **Total** | **226** |

By category: **226 / 226 permissive**, **0 weak-copyleft**, **0 strong-copyleft**,
**0 unknown** (2 modules have a README license statement rather than a license file).
Direct dependencies: 65; indirect named in a `go.mod`: 122; go.sum/go.work.sum-only: 39.

### Direct dependencies grouped by license

- **MIT (29):** `Code-Hex/vz/v3`, `alecthomas/kong`, `anthropics/anthropic-sdk-go`,
  `bmatcuk/doublestar/v4`, `charmbracelet/bubbles`, `charmbracelet/bubbletea`,
  `charmbracelet/lipgloss`, `gin-gonic/gin`, `go-telegram/bot`, `gobwas/glob`,
  `golang-jwt/jwt/v5`, `google/jsonschema-go`, `larksuite/oapi-sdk-go/v3`,
  `mark3labs/mcp-go`, `mattn/go-sqlite3`, `open-dingtalk/dingtalk-stream-sdk-go`,
  `pelletier/go-toml/v2`, `robfig/cron/v3`, `sirupsen/logrus`, `stretchr/testify`,
  `tidwall/gjson`, `tidwall/sjson`, `tiktoken-go/tokenizer`, `wailsapp/wails/v3`,
  `yuin/goldmark`, `uber.org/goleak`, `natefinch/lumberjack.v2`, `gorm.io/driver/sqlite`,
  `gorm.io/gorm`
- **BSD-3-Clause (10):** `bwmarrin/discordgo`, `fsnotify/fsnotify`, `google/uuid`,
  `golang.org/x/crypto`, `golang.org/x/net`, `golang.org/x/oauth2`, `golang.org/x/sync`,
  `golang.org/x/sys`, `golang.org/x/time`, `google.golang.org/protobuf`
- **Apache-2.0 + BSD-3-Clause (10):** 9 `go.opentelemetry.io/otel/*` modules +
  `google.golang.org/genai`
- **Apache-2.0 (7):** `cloud.google.com/go/auth`, `cloud.google.com/go/auth/oauth2adapt`,
  `aws/aws-sdk-go-v2`, `aws/aws-sdk-go-v2/credentials`, `openai/openai-go/v4`,
  `spf13/cobra`, `go.opentelemetry.io/proto/otlp`
- **BSD-2-Clause (4):** `gen2brain/beeep`, `pkg/browser`, `pkg/errors`, `slack-go/slack`
- **Apache-2.0 + MIT (2):** `go.yaml.in/yaml/v3`, `gopkg.in/yaml.v3`
- **Apache-2.0 / MIT + CC-BY-4.0 (1):** `modelcontextprotocol/go-sdk`
- **Apache-2.0 + MIT + BSD-3-Clause (1):** `gvisor.dev/gvisor`
- **MIT, README only (1):** `tingly-dev/weixin/v2`

## 7. Red flags and action items

1. **Add a `LICENSE` file to `github.com/tingly-dev/weixin/v2`** (MIT per its README) and
   publish a new tag. Until then the shipped v2.4.12 module contains no license file, so
   automated scanners will report it as unknown. This is the user's own GitHub org, so it
   is a quick fix.
2. **Handle `github.com/mattn/go-localereader@v0.0.1`** (Windows desktop build, via
   Bubble Tea's `key_windows.go`): the tagged module ships no license file — MIT is stated
   only in its `README.md`, and upstream `master` later added an MIT `LICENSE`
   (Copyright (c) 2022 Yasuhiro Matsumoto). Recommended handling: keep that MIT
   copyright/license text in the third-party notices shipped with Windows builds; pin a
   tag that carries `LICENSE` when one exists (none today — the proxy lists only v0.0.1);
   otherwise vendor/patch the text if release tooling requires a standalone file. Low risk
   because both the shipped README and the upstream repo grant MIT.
3. **Ship third-party notices.** Apache-2.0 requires preserving license/`NOTICE` text for
   binary distributions; MIT/BSD/ISC require the copyright + permission notice. The
   repository `NOTICE` currently covers only the Inter font. Generate a combined
   third-party-notices file (for example with `google/go-licenses` or
   `go-licence-detector`) and include it with the desktop/CLI installers. At minimum,
   propagate the 7 modules that ship a `NOTICE`.
4. **Add a CI license gate** with an allowlist (`MIT`, `Apache-2.0`, `BSD-2-Clause`,
   `BSD-3-Clause`, `ISC`, `Unlicense`) that fails on GPL/AGPL/LGPL/unknown. This prevents
   regressions as dependencies are bumped. (Separate piece of work; see coordinator note.)
5. **Record dual-license choices** in the third-party notices: choose MIT for
   `git.sr.ht/~jackmordaunt/go-toast` (or Unlicense); keep both the MIT and Apache-2.0
   texts for the yaml modules; keep Apache-2.0 + BSD-3 for OTel/gvisor/genai. The
   `modelcontextprotocol/go-sdk` CC-BY-4.0 term applies to documentation, not code.
6. **No action needed for** the 39 `go.sum`/`go.work.sum`-only modules or the
   Http/tooling-only modules (e.g. `x/telemetry`, `x/tools`, `kisielk/errcheck`): all are
   permissive, and several are only in the module graph rather than the compiled binary.

## 8. Verification notes

- Project license: read `LICENSE.txt`, `LICENSE-COMMERCIAL.txt`, `NOTICE` in the repo root.
- 233 license/NOTICE files from 224 module directories/zips were read; the other 2
  modules (`tingly-dev/weixin/v2`, `mattn/go-localereader`) ship no license file and were
  resolved through their README and, for `go-localereader`, the upstream repository's
  `LICENSE`.
- Every module@version examined is listed in `go-dependency-licenses.tsv` with its
  detected license and direct/indirect/transitive status. The module cache paths use Go's
  case-escaping (e.g. `github.com/!azure/...` for `github.com/Azure/...`).
- No file in the repository was modified by the audit; only the module cache was
  populated by `go mod download` for modules that were missing.
