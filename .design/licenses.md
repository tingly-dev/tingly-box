# Go 依赖许可证

Tingly Box 本体是 MPL-2.0（`LICENSE.txt`）+ 商业授权（`LICENSE-COMMERCIAL.txt`）。
第三方 Go 依赖必须全部是宽松许可证，否则二进制分发会带上 GPL/AGPL 一类义务。
本仓用一道 CI 门禁 + 一个生成的 notices 文件守住这件事。

审计基线（2026-12-08，226 个模块全部宽松）：`.research/go-dependency-licenses.md`。

## 决策：google/go-licenses

工具是 [`google/go-licenses`](https://github.com/google/go-licenses) v2（`script/ci/checks/go-license.sh` 里固定版本）：

- `check` 就是门禁：`--allowed_licenses` 之外的许可证一律失败，没找到许可证（unknown/missing）默认也算失败；`go-licence-detector` 的 allowlist 检查是生成器的附赠能力，它的主输出是按模块挑一个许可证的 NOTICE，且不带 Apache 的 `NOTICE` 文件。
- 一次 `./...` 覆盖 workspace 里 11 个模块的**实际会链接**的包；`GOOS=linux/windows/darwin` 各扫一遍，所以只在 Windows/macOS 编译的模块也被检查到。
- `report` 给出每个库的模块/版本/许可证和许可证文件 URL，notices 表格与 `check` 用同一次扫描，不会和门禁漂移；表格只引用许可证文件，不复制原文（7 个带 NOTICE 的模块另给 NOTICE 链接）。
- 它没有 release 二进制，脚本用 `go install` 把固定版本装进 `CI_CACHE_DIR`，再以原生二进制运行（不能用 `go run`：`GOOS` 会把工具本身也交叉编译）。

## Allowlist

```
MIT, Apache-2.0, BSD-2-Clause, BSD-3-Clause, ISC, Unlicense, MPL-2.0, LicenseRef-MIT-Lucent
```

- **MPL-2.0 允许**：本仓自己就是 MPL-2.0（文件级 copyleft，只约束 MPL 覆盖的文件），MPL 依赖不引入项目尚未承担的义务。显式列出，让新增 MPL 依赖成为一次有意识的 allowlist 修改。
- **LicenseRef-MIT-Lucent 允许**：`github.com/dop251/goja/ftoa`（#3247 引入）里的 Lucent dtoa 许可声明，与 MIT 同类（可使用/复制/修改/分发，保留声明，不得用 Lucent 名义背书），不增加义务。
- 其余是审计里出现过的全部许可证类型。审计范围内没有 GPL/AGPL/LGPL/SSPL/BUSL/Elastic/Commons-Clause。
- 新增依赖若不在表内（或没有许可证文件），`go-license` 在 PR 上失败；确认可以接受后同时改脚本和本文。

## 文档化的例外

`go-licenses` 读不到 tagged 模块里的许可证文件，用 `--ignore` 跳过（不在门禁范围内，但表格里仍有一行，链接指向它自己的许可证）：

| 模块 | 原因 | 处理 |
|---|---|---|
| `github.com/mattn/go-localereader` v0.0.1 | tag 里没有 LICENSE；upstream master 有 MIT LICENSE | 表格行链接 upstream master 的 LICENSE |
| `github.com/segmentio/asm` v1.2.1 | LICENSE 是 MIT-0（"MIT No Attribution"，SPDX `MIT-0`）：比 MIT 更宽松（连保留声明的义务都没有），但 go-licenses 的分类器不认，报 `Did not find license`（v1.1.3 是标准 MIT，升到 v1.2.1 后 CI 变红；经 `segmentio/encoding` ← MCP go-sdk 进入） | 表格行 License 列写 `MIT-0`，链接 v1.2.1 的 LICENSE；升级该模块后需复核许可证仍是 MIT-0 |

`github.com/tingly-dev/weixin/v2`：main 上仍是 v2.4.12，tag 里没有 LICENSE（README 声明 MIT）。脚本只在**固定版本没有 LICENSE 文件**时临时 `--ignore` 它，并在表格里给一行（链接 upstream main 的 LICENSE）；PR #3147 把版本升到 v2.4.13（upstream 补了 MIT LICENSE）后，这个条件自动失效，门禁开始检查它自己的 LICENSE，不需要改脚本。

另有 `gopkg.in/yaml.v2`：在模块图里但没有任何代码 import（没有链接进二进制），包扫描看不到它，但它带 Apache `NOTICE`；表格里手动补一行，链接 upstream 的 LICENSE 和 NOTICE。

本仓自己的 11 个 workspace 模块也 `--ignore`：它们是第一方代码，不是第三方。

## Notices

`THIRD_PARTY_NOTICES.md`（仓库根）由同一脚本生成：一张表，列出实际会进入 CLI/桌面端的模块及其版本、许可证类型，以及**指向该模块自己 LICENSE / NOTICE 文件的链接**（upstream URL，或仓库里 vendored 的 `libs/*`）。不在文件里复制许可证原文，避免一个几 MB、每次升级都整份变动的文件。Inter 字体说明仍在 `NOTICE`。

```bash
script/ci/checks/go-license.sh            # 门禁；--full 或 CI 里还会校验 notices 是否过期
script/ci/checks/go-license.sh --update   # 改依赖后重写 THIRD_PARTY_NOTICES.md
```

CI（`verify-ci.yml` 的 `go-license` job）在改动 `**/go.mod`、`**/go.sum`、`go.work(.sum)`、notices 或检查脚本时运行：完整模式会重新生成表格并 diff，过期就失败，提示跑 `--update`。

## 分发位置

许可证义务要求在分发二进制时带上 notices，所以它跟着二进制走：

| 包 | 位置 |
|---|---|
| CLI release zip | zip 顶层，与 `tingly-box` 并列（`release-cli.yml`） |
| GUI Linux GTK3 zip | zip 顶层，与 `tingly-box-gui` 并列（`release-gui.yml`） |
| GUI Windows zip | zip 顶层，与 `tingly-box-gui.exe` 并列（`release-gui.yml`） |
| GUI macOS app | `TinglyBox.app/Contents/Resources/THIRD_PARTY_NOTICES.md`（`build/darwin/Taskfile.yml`，签名前写入） |
| GUI deb/rpm | `/usr/share/doc/tingly-box-gui/THIRD_PARTY_NOTICES.md`（`build/linux/nfpm/nfpm.yaml`） |
| npm 平台包 / npx | 平台包内嵌 release zip 原样不变，shim 解压全部条目，所以随 zip 一起到达 |

Docker 镜像没有改（镜像里是二进制/install 后的 npm 包）；如果要在镜像里也带 notices，在 `build/docker/docker.build.Dockerfile` 里 `COPY THIRD_PARTY_NOTICES.md` 即可。
