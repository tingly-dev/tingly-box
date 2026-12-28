# CI

仓库里**唯一**的 CI 文档：哪些 workflow 在什么时候跑、为什么这样排、改的时候守什么规矩。
单个子系统的细节留在各自的文档里（见末尾“相关文档”）；写 workflow 本身的语法坑见
[`.github/workflows/AGENTS.md`](../.github/workflows/AGENTS.md)，改 `.github/` 前先读它并用
`actionlint` 检查。

## 一句话

**PR 上只跑前端检查；Go 侧编译、测试和 harness 每天在 `main` 上跑一次；发版时 release 再全量把关。**
`main` 没有 required checks（分支保护 404，两个 ruleset 都是 `disabled`），所以所有 CI 都是信号而不是门；
唯一的硬门是 release 里的 harness。

| 层 | 何时 | 跑什么 | Workflow |
|---|---|---|---|
| PR | 每次 push（只在改到前端时） | 前端 build / lint / `@tingly/projects` 检查 | `verify-frontend.yml` |
| PR | 改到 `go.mod` / `go.sum` / `go.work(.sum)` / notices / 许可证脚本时 | Go 依赖许可证门禁（另加 CI 自身的 lint） | `verify-ci.yml` |
| PR | 每次 push（不限路径，秒级） | 只差大小写的路径冲突（`case-collisions`） | `verify-repo.yml` |
| 每日 | 03:23（UTC+8），`main` 与上次绿色 run 同一提交则跳过；可手动触发 | cli / gui 编译、根模块 / projects / remote / sandbox / ai / afk / agentboot / imbot / swagger 测试与边界检查、所有 Go 模块的 tidy（sandbox 装上 bubblewrap 跑一致性测试；microVM 的一致性测试 runner 上没有 KVM 环境，跳过，本地跑）、IM 集成测试、catalog check、完整 harness | `daily.yml` |
| 发版 | tag `v*` 或手动 | 前端构建 → 完整 harness（门禁）→ CLI 与 GUI 全平台构建（macOS 在配了 `APPLE_*` secrets 时 Developer ID 签名并公证，否则 ad-hoc，见 `macos-signing.md`）、发布、发布后校验 | `release.yml` → `release-cli.yml` / `release-gui.yml` / `verify-release-*.yml` |
| 手动 | `workflow_dispatch` | npm 发布、npm 发布演练、源码镜像、harness 子集 | `npm.yml`、`harness-npm.yml`、`docker-source.yml` |

## Workflow 清单

| 文件 | 触发 | 状态 |
|---|---|---|
| `verify-frontend.yml` | PR：`frontend/**`（不含 md）、`openapi.json`、`setup-frontend`、自身 | 在用 |
| `daily.yml` | 定时 + 手动 | 在用 |
| `memory.yml` | 定时（04:47 UTC+8）+ 手动；PR 只在改到它自己或 `.github/scripts/duo-memory-*.sh` 时 | 在用：duo 内存阶段 + duo 内存 Go 测试，失败时开 / 更新一个跟踪 issue，转绿时关闭 |
| `release.yml` | tag `v*` + 手动 | 在用，不要改名 |
| `release-cli.yml`、`release-gui.yml`、`build-frontend.yml`、`harness-template.yml` | `workflow_call`（`release-*` 也可手动） | 在用 |
| `verify-release-cli.yml`、`verify-release-gui.yml` | release 之后 / 手动 | 在用 |
| `npm.yml` | 仅手动 | 在用；**文件名和 `production` 环境绑定了 npm Trusted Publishing，不能改名** |
| `harness-npm.yml`、`docker-source.yml` | 仅手动 | 在用 |
| `verify-repo.yml` | 每个 PR（无 paths 过滤）+ 手动 | 在用：`case-collisions`，仓库级的廉价检查放这里 |
| `verify-config-apply.yml` | PR：config apply 相关路径（`configapply`、`scenario` 模块、`internal/agent`、`internal/config/apply_config*`、`ai/agent`、Agent 页前端与 `frontend/e2e` 等） | 在用：`harness-config-apply`，经真实路由把 Claude Code / Codex / OpenCode 的 apply 写进隔离 HOME 再校验；`e2e-config-apply`，真实二进制（内嵌 Web UI）+ 隔离 HOME + 转发端口后的 headless Chromium 点 Apply、改名、1M 开关，再与 CLI `agent apply` 比对文件 |
| `verify-ci.yml` | PR：`.github/` 下的 workflow / action / script，`script/ci/`，`go.mod` / `go.sum` / `go.work(.sum)` / `THIRD_PARTY_NOTICES.md` | 在用（actionlint + shellcheck，0.2 分钟；Go 依赖许可证门禁） |
| `harness-docker.yml` | PR / push main：`build/docker/**` | 在用（只在 docker 路径变化时，<5 分钟） |
| `homepage.yml` | PR / push main：`homepage/**` | 在用 |
| `issue-area.yml` | issue 打开 | 在用 |
| `verify-imbot-projects.yml`、`harness-pr.yml`、`harness-matrix.yml` | PR / 合并后 / `ci/**` | **应在 Actions 里停用**：内容已由 `daily.yml` 接手。文件暂留，便于恢复；确认稳定后可删 |

`harness-matrix.yml` 与 `harness-pr.yml` 停用后，harness 的三层漏斗（PR → 合并后 → 发版）收缩为
“每日 + 发版”两层：每日跑的就是 `harness-template.yml`（和发版门禁同一份定义），所以覆盖面没有少，
只是发现问题的时间从“合并时”推迟到“当天夜里”。`catalog check` 原来只在 `harness-pr.yml` 里，
现在放在 `daily.yml` 的 `catalog-check` job。

## 为什么这样排

2026-11-05 → 11-19（14 天，711 个 run，约 14 个 PR/天）的度量：

- PR 触发的 CI 约 **54 job-hours**：Verify Compile 40.2（gui 14.7、cli 10.6、frontend 8.0、
  projects 6.2）、IM 集成测试 9.1、Harness PR 4.3；合并后 Harness Matrix 另有 4.0。
- 平均每个分支 push 约 2 次（最多 13 次），约一半的 run 是被后一次 push 取代的重跑；
  `cancel-in-progress` 有效，但每次 push 的最终 run 仍然全跑。
- 没有 runner 排队（job 1–3 秒内启动），仓库公开所以 Linux runner 免费，单次 run 中位数不到 4 分钟——
  **代价是噪音和注意力，不是延迟或钱。**
- Verify Compile 失败率 9.5%，其中前端 25 次（`Projects web UI` 14、`Lint` 10）；另有 13 个 job 死在
  `Checkout code`，是基础设施抖动。前端是 PR 上唯一经常抓到真问题的检查，所以保留。
- `compile-gui` 命中 73/150 个 PR（49%），和 `compile-cli` 编译几乎同一棵 Go 树，还要装 GTK/WebKit。
- draft PR 只占 2/150，draft 过滤几乎没有收益；文档改动早已被 paths 过滤掉。
- 缓存：`main` 上没有任何 cache（Go 的 workflow 从不在 `main` 跑），PR 的首次 run 都是冷的；
  cache 总量曾达 11.2 GB，超过 10 GB 上限。

所以决定：PR 只留前端；其余 Go 侧检查挪到每日 run，发版的全量构建和 harness 门禁保持不动。
没有选的方案：merge queue（要先启用 required checks，还会在合并后那次 run 之外多跑一次）；
按标签 / ready 才跑重检查（没有 required checks，就没人强制合并前跑过）。合并后的 harness 则改成了每日跑。

## 规则

- **新检查放哪**：先问“只在改到它自己那块时才有信号吗？”是 → 做成按路径触发的 PR 检查，并且要便宜
  （经验线：中位数 <3 分钟）；否 / 偏重 / 偏集成 → 放进 `daily.yml`，让发版去兜底。不要再加“每个 PR 都跑一遍
  Go”的 job。Go 依赖的许可证门禁（`go-license`）按这条放在 `verify-ci.yml`：只在 go.mod/go.sum、notices
  或脚本改动时触发，不编译不测试，缓存热时几十秒（详见 [licenses.md](./licenses.md)）。
- **路径过滤**：workflow 自身的文件、它用到的 composite action 都要在 `paths` 里，否则改了它却不验证。
  `paths` 里的否定模式（`!…`）要放在它所否定的模式之后。
- **并发**：PR 级 workflow 用 `concurrency: <name>-${{ github.ref }}` 加 `cancel-in-progress: true`；
  `daily.yml` 用固定组且不取消。
- **新增 harness 的 section** 要同时在 `harness-template.yml` 加一条 leg，没有任何检查强制这个对应关系
  （见 [`cli/harness/README.md`](../cli/harness/README.md) 的 CI 一节）。
- **跳过的上游 job**：`needs` 到可能被跳过的 job，下游要写显式状态判断，见 `AGENTS.md`。
- **定时任务**：minute 不要选 0 或 30；定时 run 只在默认分支上执行，GitHub 会在失败时通知定时任务的
  所有者，目前没有别的告警渠道。
- **缓存**：只用 `setup-go` / `setup-frontend` 自带的缓存，不再手写 `actions/cache` 条目。
  PR 引用上写入的 cache 只有该 PR 自己能读；`daily.yml` 在 `main` 上写入的 cache 才能被所有分支读到。
- **检查逻辑写在 `script/ci/checks/`**：新检查先写成一个脚本，workflow 只调用它（见下节）；
  YAML 里只留 checkout、工具链、缓存、`sudo apt`、secrets、matrix、artifact 和 step summary。

## 本地跑 CI：`script/ci`

CI 的检查逻辑以前只存在于 workflow YAML 里，想在本地复现只能照抄，于是大家等 GitHub。现在每个检查是
`script/ci/checks/<name>.sh` 一个脚本，workflow 调用同一个脚本，本地和 CI 跑的是同一份代码。
用法见 [`script/ci/README.md`](../script/ci/README.md)：

```bash
script/ci/run list              # 所有检查
script/ci/run changed           # 本分支改到的路径对应的检查（对比 origin/main 的 merge-base，含未提交和未跟踪文件）；快速模式、3 个并行
script/ci/run changed --full    # 同样的检查，按 CI 的方式完整地跑
script/ci/run frontend-lint go-projects --dry-run
```

### 放在哪

用户最初的提议是 `.local/ci/`，核实后有两个具体问题：

- `.gitignore` 的 `*.local`（为 `.env.local` 之类准备）也匹配 `.local` 本身（glob 的 `*` 可以匹配空串），
  目录里的文件根本提交不上去；
- `.local` 的约定含义是“本机的、不入库的”（`.env.local`、`~/.local`）；HOME 指向工作树时还会和
  XDG 的 `~/.local/share` 撞在一起。

用户随后定为 **`script/ci/`**（2026-12-06）。`script` 在 `.gitignore` 里同样是被忽略的（个人脚本放那里），
所以只放开 `/script/ci/`，`script/` 下其他东西仍然不入库；`lib/` 也被 Python 模板忽略，所以公共函数是
`script/ci/lib.sh` 而不是 `lib/` 目录。没选的：Taskfile 目标（项目规则不随便加 Taskfile；Taskfile 的
`{{` 转义让 shell 难读；runner 上也没有 `task`）；`.github/scripts/`（那里是只给 workflow 用的、依赖
`gh`/npm/`GITHUB_*` 的脚本，保持不变）。

### 原则

- **一个检查一个脚本**，名字即检查：`frontend-lint`、`go-projects`、`boundary-remote`…… 第 2 行是一句话说明，
  `# CI:` 写哪个 workflow job 调它，`# paths:` 写 `run changed` 匹配的路径。
- **本地和 CI 一样跑**：差异只通过环境变量：`CI`（GitHub 自动设置：报错变成 `::error::`，不做本地修补）、
  `CI_WORKERS`（vitest worker 数；本地默认随空闲核数变化，见下文“并行”）、`CI_SHARD`（vitest `--shard`，CI 拆 job 用）、`CI_DRY_RUN` / `--dry-run`（只打印命令）、`CI_CACHE_DIR`。
- **CI 专属的留在 YAML**：checkout（含 submodules）、setup-go / setup-node 与缓存、`sudo apt-get`、
  secrets / OIDC、matrix、artifact、`$GITHUB_STEP_SUMMARY`、跳过逻辑（`gate`）。
- **处理已知的本地坑**：`libs/*` submodule 为空时，Go 检查把锁定的提交浅拉到 `CI_CACHE_DIR/libs`，
  生成一个外置 go.work 用 `replace` 指过去（不改工作树；仓库 go.work 里指向 `./libs/<name>` 的 replace
  原地改写成锁定副本，每个模块只留一条，否则 Go 报 “conflicting replacements”；由 `go-workspace` 检查兜底）；跑 Go 测试、catalog、swagger 时 HOME 指向临时目录
  （保留 Go 的缓存和 env 文件），不碰真实的 `~/.tingly-box`；vitest 本地 worker 数按空闲核数取 2–8；`node_modules`
  是软链时提示 “Denied ID”；本地 Go 版本与 go.work 不同时提示；本地 `GOCACHE`/`GOMODCACHE` 落在检出目录里时提示
  （那是每个 worktree 一份的重复缓存，应使用主机共享的缓存）。
- actionlint / shellcheck 按固定版本下载（本地和 CI 同一版本），PATH 上版本一致时直接用。

### 清单

每个 workflow 实际检查了什么、脚本化到哪一步（“现在”= 本 PR 已抽出并由 workflow 调用）：

| Workflow / job | 检查 | 脚本 | 状态 | 依赖 GitHub 的部分（留在 YAML） |
|---|---|---|---|---|
| `verify-frontend`（static + tests 矩阵：2 个套件 × 2 分片） | 安装 + `gen:api`；static：typecheck、build、lint（oxlint + 四个 node 脚本）；projects：`@tingly/projects` 的 vitest 分片，typecheck/build 只在分片 1；unit：主前端 vitest 分片 | `setup/frontend.sh`、`frontend-typecheck` / `-build` / `-lint`、`frontend-projects` / `-test`（`CI_SHARD=K/2`） | 现在 | setup-node、corepack、pnpm store 缓存、matrix |
| `build-frontend`（发版） | typecheck、build | `frontend-typecheck`、`frontend-build` | 现在 | 删 dev 文件、上传 `frontend-dist` |
| `verify-ci` | actionlint（含 run: 的 shellcheck）、shellcheck `.github/scripts`；runner 与 lib.sh 辅助函数的自测（`ci-lib`）；Go 模块 tidy 与 workspace 覆盖、空 `libs/*` 时生成的 go.work；Go 依赖许可证 allowlist 与 notices 新鲜度 | `ci-lint`、`ci-lib`、`go-deps`、`go-workspace`、`go-license`（另有检查 `script/ci`） | 现在 | — |
| `verify-repo`（每个 PR，无 paths 过滤） | 同一目录下只差大小写的路径：任意文件/目录同名（`README.md`/`readme.md`、`Docs/`/`docs/`），以及代码文件去掉最后一个扩展名（`.d.ts` 算一个）后的导入名（`Button.tsx`/`button.ts`、`foo.test.ts`/`Foo.test.tsx`）。只看 `git ls-files`，所以 node_modules、未入库的生成 client、`libs/*` submodule 内容天然不在范围内；可传目录限定范围（递归），全仓约 0.15s；`--self-test` 先用临时 git 仓库 fixture 验证规则（CI 带上） | `case-collisions`（`paths: *`，`run changed` 总会跑） | 现在 | — |
| `daily` compile-cli / compile-gui | `go build` + `go vet` cli / gui | `compile-cli`、`compile-gui` | 现在 | GTK4/WebKitGTK 的 apt 安装 |
| `daily` test-projects / remote / sandbox | 边界检查、vet、`test -race`；sandbox 还断言 bubblewrap 一致性测试没被跳过 | `boundary-*`、`go-projects` / `go-remote` / `go-sandbox` | 现在 | bubblewrap/passt/nftables 安装、sysctl |
| `daily` test-projects 的 "Harness coverage (report)" 步骤 | 进程内 harness 的按区域覆盖表，写进 job summary；`continue-on-error`，只报告不卡 | `harness-projects-coverage` | 现在 | step summary |
| —（CI 里没有，需要 `claude` CLI） | 真实档 Projects 旅程（真实服务器 + 真实 `claude` + vmodel 脚本）全部跑一遍，加按区域覆盖表 | `harness-projects-live`（没有 `claude` 时 skip） | 仅本地；改了 live harness / vmodel/script 或 Claude Code 升级时跑 | CI 装 `claude` 后可进每日 |
| `daily` test-root | 根模块（Tingly Box 本体，不含 gui/wails3）的 vet、`test -race`；测试在一个新建的空 TMPDIR 里跑，跑完有残留就失败（`no_tmp_leaks`：之前每次约 950 个目录、230M 留在 TMPDIR，多半是 `<config dir>-project` 兄弟目录） | `go-root` | 现在 | — |
| `daily` test-agentskills | vet、`test -race` | `go-agentskills` | 现在 | — |
| `daily` test-ai / test-afk | vet、`test -race`（`ai/`、`afk/` 是独立模块，根模块的 `./...` 不进去；2026-12-17 之前没有任何地方测它们）；ai 还有边界检查：不 import 仓库内其他模块，公开的 `ai/agent` 只依赖标准库 | `boundary-ai`、`go-ai`、`go-afk` | 现在 | — |
| `daily` test-agentboot | 边界检查（仓库内只依赖 sandbox）、vet、`test -race`（Projects 之下的 Claude Code 运行时：engine、claude 适配、进程池、进程） | `boundary-agentboot`、`go-agentboot` | 现在 | — |
| `daily` test-imbot-module / test-swagger | `imbot/`、`swagger/` 的 vet、`test -race`（独立模块，根模块的 `./...` 不进去，`imbot-harness` 只跑 `TestTingly`；2026-12-26 之前没有任何地方测它们）；imbot 还有边界检查：不 import 仓库内其他模块 | `boundary-imbot`、`go-imbot`、`go-swagger` | 现在 | — |
| `daily` go-deps | 每个 Go 模块 `GOWORK=off go mod tidy -diff` 与 go.work 覆盖。`verify-ci` 只在 go.mod/go.sum 变动时跑它，而只删 import 的代码改动也会让模块不 tidy（#3395 删 tbclient 后根模块残留 `stretchr/objx`），所以每日再兜一次；本地 `run changed` 改到 `*.go` 也会选它（`libs/*` 为空时 skip） | `go-deps` | 现在 | — |
| `daily` test-imbot | `TestTingly` 集成测试 | `imbot-harness` | 现在 | — |
| `daily` catalog-check | `harness catalog check` | `catalog-check` | 现在 | — |
| `homepage` build | `pnpm install` + build | `homepage-build` | 现在 | Pages 上传与部署 |
| `harness-docker` | 构建镜像 + bind-mount 冒烟 | `docker-smoke build\|npm` | 现在 | — |
| —（CI 里没有） | 重新生成 `openapi.json` 并 diff | `openapi-diff` | 仅本地 | 要进 CI 需先决定放 PR 还是每日 |
| `harness-template`（每日 + 发版门禁） | 21 条 harness leg（matrix / replay / lb / duo / routing） | — | 以后 | 预编译二进制 artifact、matrix、Python/Node 驱动工具链。本地直接 `go run ./cli/harness <leg 的 cmd>` 已可复现 |
| `harness-template` 的 duo-functional leg（`duo --skip-memory` 含多跳 usage 阶段） | 多跳 usage（3 个 tb 串联 + mock provider，每跳记录的 usage 含 cache 读写） | `harness-duo-usage`（只跑 usage 阶段） | 本地现在；CI 仍是 leg | — |
| `harness-template` 的 trio-functional-load leg | client TB → mid TB → upstream TB，18 条功能路径 + 两轮校验响应的并发负载 | `harness-trio` | 本地现在；CI 仍是 leg | 不对共享 runner 的延迟或内存设门槛 |
| `memory` duo-memory / go-test | duo 内存阶段、三条内存回归 Go 测试 | — | 以后 | artifact、step summary、跟踪 issue（`duo-memory-issue.sh`） |
| `verify-release-cli` / `-gui` | 校验和、二进制格式、npx shim 测试 | 已在 `.github/scripts/verify-binary.sh`、`build/npx/test-shim.sh` | 不动 | 下载 release 资产 |
| `release-cli` / `release-gui` / `npm` / `harness-npm` / `docker-source` | 交叉编译、打包、签名、发布 | — | 不动 | secrets、OIDC、`production` 环境、多 OS matrix、artifact |
| `verify-imbot-projects`、`harness-pr`、`harness-matrix` | 已被 `daily` 取代、应停用 | — | 不动 | — |
| `issue-area` | issue 打标签 | — | 不适用 | — |

CI 中**没有**前端 client 的生成 diff（`frontend/src/client` 不入库）；style-literal 检查是 `pnpm lint` 的一部分；
Projects / Remote 的 Taskfile `boundary` 任务与 `boundary-*` 脚本重复，可以改为调用脚本。

### `run changed`

取 `merge-base(BASE, HEAD)` 以来的改动、未提交改动和未跟踪文件，与每个检查的 `# paths:` 匹配，
外加检查自身的脚本。PR 级检查的 paths 与 workflow 的 `paths` 一致；每日检查的 paths 是该模块和它在
仓库内依赖的模块。`lib.sh` 改了只提示，不自动跑全部（太重），需要时 `script/ci/run all`。

2026-12-07 的调整（实测见下）。原则：只改本地选哪些检查、怎么报结果，CI 跑的内容一项不少。

- **每个被选中的检查打印原因**：第一个命中的改动文件和命中的 glob，选错一眼可见。
- **文档不触发 Go 检查**：Go 检查的 paths 末尾统一加 `!*.md !*/.design/* !*/.research/*`（含 AGENTS.md、
  CLAUDE.md）；`internal/web/dist/*` 再加回来，因为二进制 `go:embed` 了里面的 PLACEHOLDER.md。之前改一行
  `projects/.design/*.md` 会跑约 11 分钟的 Go 检查。
- **`openapi-diff` 加 `projects/*`**：根 `openapi.json` 含 Projects 的 API，之前 projects 的 API 改动
  （如 #2991 的 `notify_pr_conflicts`）不触发它，main 上的 `openapi.json` 因此过期，后来的分支全被它标红。
- **`# covered-by:`**：`changed` / `all` 里若覆盖它的检查也在跑就略过。目前只有 `imbot-harness`
  （covered-by `go-root`：`go test ./...` 已含 `TestTingly`，之前同一批测试跑两遍，约 45s）。按名字跑仍会跑；
  daily 直接调脚本，不受影响。
- **前端测试拆开**：根 vitest 的 include 含 `packages/*/src`，所以 `frontend-test` 把 `@tingly/projects`
  的 113 个测试文件又跑了一遍（`frontend-projects` 已跑过，约 130s）。现在 `frontend-test` 传
  `--exclude 'packages/projects/**'`；`frontend-projects` 的 paths 收窄到 `frontend/packages/{projects,ui}/`
  和工作区清单（package.json、pnpm-lock.yaml、pnpm-workspace.yaml），因为该包在 `frontend/` 里只 import
  `@tingly/ui`。`verify-frontend` 同一个 job 里两个检查都跑，所以 CI 仍是每个测试文件跑一次。
- **跳过 ≠ 失败**：`lib.sh` 的 `skip`：本机缺环境（`compile-gui` 没有 gtk4；`docker-smoke` 没有 docker、
  免密 sudo 或 `libs/*` submodule；`go-sandbox` 的 bubblewrap 一致性测试被跳过）时退出码 3，`run` 记为
  `skip`、在汇总下单列原因、不算失败。原因经 `CI_SKIP_FILE` 传回，所以别的退出码 3 不会被误判为跳过。
  CI 里（`CI` 已设置）`skip` 等同 `die`：workflow 会装好环境，缺了就是 CI 的问题。

实测（80 核，缓存是热的，同一种改动前后各跑一次 `run changed`）：

| 改动 | 之前 | 之后 |
|---|---|---|
| 一行 `projects/.design/*.md` | 6 个 Go 检查，约 11 分钟 | 只有 `case-collisions`，<1s |
| 一个 Go 文件（`internal/loadbalance`） | 10:33，2 个失败（compile-gui 缺 gtk4、openapi-diff） | 7:39，compile-gui 记为 skip，少跑 imbot-harness；openapi-diff 仍失败（main 上的 openapi.json 过期，需单独 `task codegen`）；其余差别是缓存和机器负载 |
| 一个前端文件（`frontend/src`） | 8:42（frontend-test 285 个文件 286s + frontend-projects 158s） | 4:07（frontend-test 171 个文件 162s，不跑 frontend-projects） |

### 快速模式与并行（第二步，2026-12-07）

本地默认**快速模式**，`--full`（或 `CI_MODE=full`）跑的和 CI 一样；CI 永远是完整模式：workflow 直接调检查脚本、
`CI` 已设置，`lib.sh` 的 `quick` 在 CI 里恒为假，所以 workflow 一行没改。快速模式只改三处，每处在汇总的
note 列写明：

- Go 测试检查加 `-short`：跳过检查 `testing.Short()` 的测试，主要是 Duo 内存回归（go-root 里约 170s，
  `memory.yml` 每天也跑）。`go-root` 的 `internal/protocoltest` 是整个 Go 运行的瓶颈（约 400s），
  按包定向测试救不了它（改 `internal/` 里被广泛依赖的包时它总在受影响范围内），`-short` 能（按包选择见第三步）。
- vitest 加 `--changed <merge-base>`：只跑 import 了改动文件的测试文件（含未提交、未跟踪文件）。vitest 自己
  在 package.json、vite/vitest 配置或 setup 文件改动时退回全跑；`pnpm-lock.yaml` 改了检查脚本也退回全跑；
  找不到 merge-base 时同样全跑。漏掉的是不经 import 关联的测试（例如只靠 mock 路径字符串关联的），由 `--full`
  和 PR 上的 `verify-frontend` 兜底。
- `tsc --incremental`，build info 放 `CI_CACHE_DIR/tsbuildinfo/<worktree>/`：结果与完整 tsc 一致，只有
  每个 worktree 的第一次是完整检查。

**并行**：`-j N`（默认 3，或 `CI_JOBS`）个检查同时跑，各自输出到 `$TMPDIR/tingly-box-ci.*/<name>.log`；
失败的检查结束时打印其日志（最后 200 行），最后一张表列出状态、耗时和 note（快速模式的范围、跳过原因、
日志路径）。为了并行安全：

- 开跑前先串行做一次共享的准备（`go_workspace` 拉 `libs/*`、`frontend_ready` 安装依赖），避免几个检查同时
  `pnpm install` 或往同一个 libs 目录 fetch；生成的 go.work 先写临时文件再 `mv`，不会读到半个文件。
- 每个检查在自己的进程组里（`set -m`），`--stop` 或 Ctrl-C 时整组杀掉，不留下 `go test` 子进程。
- 两个 build（主前端 `frontend/dist`、Projects `packages/projects/dist`）写不同目录，且包之间按源码导入
  （exports 指向 `src/`），互不读对方的产物。
- `--dry-run` 一次一个，按顺序打印每个检查的命令。
- **最长的先跑**（2026-12-25）：每个检查结束后把耗时记到 `CI_CACHE_DIR/durations/<mode>/<name>`，下一次按
  上次耗时从长到短启动，短的填空隙；没有记录的（新检查、第一次）排最前，保持原来的字母序。汇总表仍按原顺序。
  跳过的不记。只影响启动顺序，跑哪些检查、退出码都不变。
- **vitest worker 随负载**（2026-12-25）：本机常有多个线程同时跑（load 70–120），固定 4 个 worker 在空闲时
  浪费核（4 → 8 worker，主前端套件 219s → 119s），在满载时又太多（随机超时）。现在默认
  `clamp((nproc − 1 分钟 load) / (2 × 同时跑的测试检查数), 2, 8)`，测试检查数由 `run` 通过 `CI_WORKER_SHARE`
  传入（不超过 `-j`）；`CI_WORKERS` 照旧精确覆盖，CI 里仍用 vitest 自己的默认。选中的值写进汇总的 note。
  `ci-lib` 检查用假负载和 fixture 检查测这些规则、失败/跳过/`--stop` 的退出码和启动顺序。

实测（同一台机器、同样的探针改动，`run changed HEAD`；“之前”= `--full -j 1`，即上一版的行为）：

| 改动 | 之前 | `--full`（-j 3） | 快速（默认） |
|---|---|---|---|
| 一个 Go 文件（`internal/loadbalance`） | 7:23（go-root 423s） | 6:57（瓶颈仍是 go-root） | 2:52（go-root `-short` 171s） |
| 一行 `frontend/src/utils/datetime.ts` | 4:24（frontend-test 172s、typecheck 65s） | 2:46 | 1:07（tsc 首次全量 60s），之后 0:18（vitest 6 个相关文件 17s、tsc 9s） |

### PR 上的前端检查拆成并行 job（2026-12-25）

`verify-frontend` 原来是一个 job 串行五步，7–10 分钟，其中两个 vitest 套件占约 85%（GitHub runner 4 vCPU，
各 160–290s）。现在拆成 static（typecheck、build、lint）和 tests 矩阵（`frontend-projects` / `frontend-test` × 2 分片）共五个 job 并行，vitest 用
`CI_SHARD=K/N` → `--shard=K/N` 按文件分片；`frontend-projects` 的 typecheck 和 build 只在分片 1 跑。每个 job
多一次 checkout + setup-frontend（缓存热时约 15s），公开仓库的 Linux runner 免费，换来墙钟约 3 分钟。`main`
没有 required checks，job 名变了不影响合并。没选：同一个 job 内并行（4 vCPU 已被 vitest 的 worker 吃满）；
CI 缓存 tsbuildinfo（CI 恒为完整模式，且不再手写 `actions/cache`）；`isolate: false`、happy-dom、tsgo
（风险或新依赖，见 `.research/ci-frontend-parallel.md`）。

### 按包选择 Go 测试（第三步，2026-12-17）

之前 Go 检查的粒度停在模块：改 `internal/` 下任意一个文件，`go-root` 就 vet 和 test 整个根模块（129 个测试包），
改 `sandbox/` 就把 root、projects、remote、agentboot 四个模块整个跑一遍；只改 `_test.go` 也会触发
compile-cli / compile-gui / openapi-diff。实测根模块的包依赖图：改一个包，受影响的测试包中位数 11/129，
p75 20/129。所以快速模式下：

- **`go_packages MODULE`**（`lib.sh`）：改动文件映射到包（非 Go 文件归到上方最近的有 Go 文件的目录，
  embed 的资源、testdata 因此也算），模块里**代码或测试** import 了改动包的包都算受影响，只 vet / test 这些；
  一个都没有时检查直接通过，note 写 “no package affected by the change”。依赖图来自每个模块一次
  `go list -test ./...`（热缓存约 1s）。
- **只改测试**（`_test.go`、`testdata/`）只算本包，不扩散到依赖方；compile-cli、compile-gui、openapi-diff
  的 paths 排除这两类文件。
- **退回整模块**：没有 merge-base、改了 go.mod / go.sum / go.work / .gitmodules / `libs/*`、`go list` 失败时。
- **不变的**：检查的选择仍按 `# paths:`（跨模块的选择由 `go_packages` 在检查内部收窄）；`--full` 和 CI 仍是 `./...`。

实测（探针改动，同一台机器）：只改 `internal/loadbalance/breaker_test.go` 时 go-root 从整模块变为 1/160 个包，10s；
改 `internal/loadbalance/breaker.go` 是 81/160；改 `sandbox/exec.go`：root 74/160、remote 7/16、projects 12/18、
agentboot 7/12，afk / ai 不跑；只改 `.design/*.md` 时 Go 检查都不跑。局限：`internal/protocoltest` 是集成测试，
160 个包里有 132 个改了都会波及它，改核心包时墙钟仍卡在它（`-short` 约 170s）；收益集中在叶子包、只改测试和跨模块的改动。

## 待办 / 未决

- 在 Actions 里停用 `verify-imbot-projects`、`harness-pr`、`harness-matrix`，稳定后删除文件，并同步
  更新 `cli/harness/README.md` 的 Triggers 段。
- 每日 run 失败目前只有 GitHub 的默认通知；需要时加 issue / IM 通知（`memory.yml` 已用跟踪 issue，见 [harness-duo.md](./harness-duo.md) §4a）。
- `harness-docker.yml` 的 smoke test 还在 PR 上按路径触发；可并入 `daily.yml`。
- `daily.yml` 只能靠合并后手动触发一次来验证；`actionlint` 由 `verify-ci.yml` 在 PR 上跑。
- `script/ci` 后续批次：harness leg（`harness-template.yml` 的 leg 表移到脚本，YAML 只留 matrix）、
  `memory.yml` 的两个 job、`openapi-diff` 是否进 CI、Projects / Remote Taskfile 的 `boundary` 改为调用脚本。
- 度量的复现方法：

```bash
gh api -X GET repos/tingly-dev/tingly-box/actions/runs -f created=">=2026-11-05" \
  -f per_page=100 --paginate \
  --jq '.workflow_runs[]|[.id,.name,.event,.conclusion,.created_at,.run_started_at,.updated_at,.head_branch,.head_sha[0:8]]|@tsv'
gh api repos/tingly-dev/tingly-box/actions/runs/<id>/jobs      # 单个 run 的 job / step 耗时
gh api repos/tingly-dev/tingly-box/actions/cache/usage         # cache 用量
```

## 相关文档

| 文档 | 内容 |
|---|---|
| [`.github/workflows/AGENTS.md`](../.github/workflows/AGENTS.md) | 改 workflow 的规则和 actionlint 用法（面向 agent） |
| [`script/ci/README.md`](../script/ci/README.md) | 本地跑 CI 检查的用法、环境变量、加检查的步骤 |
| [harness-matrix.md](./harness-matrix.md)、[`cli/harness/README.md`](../cli/harness/README.md) | harness 本身：模式、场景、leg 与 CLI 的对应 |
| [harness-npm.md](./harness-npm.md) | `harness-npm.yml` 演练 npm 发布的做法和限制 |
| [npm.md](./npm.md)、[gui-packaging.md](./gui-packaging.md) | 包怎么构建、怎么发布；GUI 打包与发布后校验 |
| [model-data.md](./model-data.md)、[`internal/catalog/AGENTS.md`](../internal/catalog/AGENTS.md) | `catalog check` 的规则 |

## 附：新增 npm 包的发布流程

`npm.yml` 通过 Trusted Publishing（OIDC）发布，没有 token（原理与背景见
[npm.md](./npm.md) 的 G 节）。本节只记录一件事：**往发布清单里加一个全新的 npm
包时，怎么让 CI 能接手发布**，以及每一步为什么是这个顺序。桌面端打包本身见
[gui-packaging.md](./gui-packaging.md)。

### 为什么新包要先手工占位

Trusted Publisher 只能配置在**已经存在**的包上，而 CI 又只能用 OIDC 发布。所以
一个全新的包名有一个先有鸡还是先有蛋的问题，解法是：

1. 维护者在本机手工发一个**空的占位版本**，只为让包名存在；
2. 在这个包上配置 Trusted Publisher；
3. 之后每个真实版本都由 CI 发布，占位版本不再被碰。

不用 `publish-platform-packages-manual.sh` 去发真实版本：那需要先有 release zip，
而占位的目的就是不依赖 release。该脚本保留给“需要手工补发真实版本”的场景
（`--gui` 对应桌面端的包）。

### 当前的包与 CI 的假设

| 包 | 内容 | 谁发布 |
|---|---|---|
| `tingly-box` | CLI shim | `npm.yml` `publish-cli` |
| `@tingly-dev/tingly-box-<os>-<cpu>` | CLI release zip | `npm.yml` `publish-cli` |
| `tingly-box-gui` | GUI shim | `npm.yml` `publish-gui` |
| `@tingly-dev/tingly-box-gui-<os>-<cpu>` | GUI release zip | `npm.yml` `publish-gui` |

名单的唯一来源是 `build/npx/shared/platform.js`（`PLATFORM_PACKAGES`、
`GUI_PLATFORM_PACKAGES`）。加一个平台只需要改这个文件并按下面的步骤占位，workflow
自己遍历名单。

`publish-gui` 对“还不存在于 npm 的 GUI 平台包”的处理是**跳过并告警**，不发布、
也不写进 shim 的 `optionalDependencies`，该平台回退到 GitHub release 下载。所以漏掉
占位不会让发布失败，只会让那个平台用不上 npm 渠道。已存在但没配 Trusted Publisher
的包则不同：`Verify npm OIDC trusted-publisher exchange` 步骤会在任何发布之前失败。

### 步骤

先要求：账号在 `@tingly-dev` 组织里有发布权限，且开启了 2FA（passkey 或 TOTP）。

#### 1. 占位

```bash
npm login
for cpu in x64 arm64; do
  name="@tingly-dev/tingly-box-gui-linux-$cpu"
  dir="$(mktemp -d)"
  cat > "$dir/package.json" <<JSON
{
  "name": "$name",
  "version": "0.0.0",
  "description": "Placeholder. The real releases are published by CI; not meant to be installed directly.",
  "homepage": "https://github.com/tingly-dev/tingly-box",
  "repository": { "type": "git", "url": "git+https://github.com/tingly-dev/tingly-box.git" },
  "license": "MPL-2.0",
  "author": "Tingly Dev",
  "publishConfig": { "access": "public" },
  "os": ["linux"],
  "cpu": ["$cpu"]
}
JSON
  printf '# %s\n\nPlaceholder; installed by the `tingly-box-gui` package.\n' "$name" > "$dir/README.md"
  (cd "$dir" && npm publish --access public --tag placeholder)
done
```

- 版本 `0.0.0` 低于之后任何真实版本；`--tag placeholder` 避免占用 `latest`。
- 平台包的 `os` / `cpu` 取 Node 的 `process.platform` / `process.arch` 命名，与
  `platform.js` 的键一致（`x64`，不是 `amd64`）。
- 名字必须在 `@tingly-dev` scope 下：未加 scope 的一批相似包名会触发 npm 的垃圾
  包检测（见 npm.md G 节）。

#### 2. 配置 Trusted Publisher

`npm trust` 需要 **npm ≥ 11.15**（`npm install -g npm@^11.15.0`；本仓库其他地方
的 11.5.1 门槛只针对 `npm publish` 的 OIDC 交换），账号开 2FA，且不能用带
“bypass 2FA” 的 granular token。

```bash
for cpu in x64 arm64; do
  npm trust github "@tingly-dev/tingly-box-gui-linux-$cpu" \
    --file npm.yml \
    --repository tingly-dev/tingly-box \
    --environment production \
    --allow-publish \
    --yes
  sleep 2
done
```

- 四个字段都是**精确匹配**：workflow 文件名 `npm.yml`、环境 `production`、仓库
  `tingly-dev/tingly-box`。改文件名或环境名会让发布失败，直到这里同步更新。
- 必须带 `--allow-publish`。只给 `--allow-stage-publish` 时 `npm publish` 会报笼统的
  “package not found”。
- 第一次请求要做一次 2FA；网页上有“接下来 5 分钟免 2FA”的选项，勾上后循环里后面的
  包不再询问。
- 一个包只能有一条配置。已存在时会报错，先 `npm trust list <pkg>` 看 id，再
  `npm trust revoke <pkg> --id <id>`，然后重建。

校验：

```bash
npm trust list "@tingly-dev/tingly-box-gui-linux-x64"
```

#### 3. 收紧发布权限

与其他包保持一致：禁止 token 发布。

```bash
npm access set mfa=publish "@tingly-dev/tingly-box-gui-linux-x64"
npm access set mfa=publish "@tingly-dev/tingly-box-gui-linux-arm64"
```

（`mfa=publish` 要求发布时 2FA 并禁用 token 路径之外的免 2FA 发布；该子命令的语义
以 `npm access --help` 为准，npm 12 的文档里只列出了语法。也可以在 npmjs.com 的包
Settings → Publishing access 里选 “Require two-factor authentication and disallow
tokens”。）

#### 4. 标记占位版本（可选）

```bash
npm deprecate "@tingly-dev/tingly-box-gui-linux-x64@0.0.0" "placeholder"
npm deprecate "@tingly-dev/tingly-box-gui-linux-arm64@0.0.0" "placeholder"
```

### 之后的发布顺序

1. 跑 `release-gui.yml`，让 release 上有 `tingly-box-gui-linux-{amd64,arm64}.zip`；
2. `npm.yml` 以 `publish_gui=true` 触发（`release-gui.yml` 会自动 dispatch），在
   `production` 环境审批后：先并发发布各平台包，再把它们按精确版本写进 shim 的
   `optionalDependencies` 并发布 shim。

### 排错

| 现象 | 原因 |
|---|---|
| OIDC exchange 步骤失败 | 包上没配 Trusted Publisher，或字段与 workflow / 环境不一致 |
| `npm publish` 报 “package not found” | Trusted Publisher 没勾 `npm publish`（只允许了 stage publish） |
| CI 告警 “does not exist on npm yet; skipping it” | 该包没占位；平台回退到 release 下载 |
| `npm trust` 提示 unknown command | npm 版本低于 11.15 |
| 创建配置报已存在 | 一个包只允许一条配置，先 revoke 再建 |
