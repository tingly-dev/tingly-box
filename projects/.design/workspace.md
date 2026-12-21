# 线程工作区：从原始目录出发，共享的东西放在一处

> 状态：草案，对应 TEP（见 PR 描述）。**2026-11 更新**：本文件的“默认用 worktree、不提供设置”和无仓库项目 cwd 决定已被下方「项目目录与逐目录模式」取代；旧线程 cwd 不变。取代 [projects.md](./projects.md) §4.1 里“每个线程一个 worktree，放在 Projects 数据目录”的做法，
> 并回应 [#2084](https://github.com/tingly-dev/tingly-box/issues/2084)（每个线程都开 worktree 未必合适）。
> 相关：[../../.design/projects-sessions.md](../../.design/projects-sessions.md)（统一 Thread 模型）、
> [../../.design/projects-attachments.md](../../.design/projects-attachments.md)（上传）。
> 验证：2026-10-25，Claude Code 2.1.310，`claude -p`。

## 问题

每个项目线程启动时 `git worktree add -b tp/<slug>-<id6> <data>/projects/<p>/threads/<id>`，cwd 因此每个线程都不同。结果：

1. **共享信息被切碎。** 凡是以 cwd 为键的东西（Claude Code 的转录、非 git 目录的原生记忆、本地设置、被忽略的 `.env`）每个线程一份。
2. **上传不共享。** 文件夹项目的上传是 per-thread（`UploadOwner` 返回线程自己，`_sessions/<thread>/`），同一文件夹的线程互相看不到。
3. **worktree 离开了仓库。** 分支在用户的仓库里，工作目录却在另一个应用的数据目录里，难发现、难清理。

另外要为多容器留余地：到那时 cwd 和数据目录都是容器内的本地路径。

## 结论

线程的行为尽量简单，由三条组成：

1. **线程从项目的原始目录出发，cwd 在整个生命周期里不变。** 有仓库时，新线程默认在仓库的 `.claude/worktrees/<slug>-<id6>` 里（Projects 自己 `git worktree add`，分支名仍是 `tp/<slug>-<id6>`）；没有仓库时是项目专属的空目录。
2. **共享的信息放在仓库之外，启动时注入。** 记忆经 `--settings` 的 `autoMemoryDirectory` 指到项目 `memory/`；上传和产出在项目 `library/`；多个目录用 `additionalDirectories` 授权。
3. **上传共享。** 文件夹项目的上传改成 per-folder，和项目一样放在 `library/uploads/`。

不新增工具，不做写前拦截钩子。启动 prompt 里加一句话，告诉 agent 它的工作区在哪、共享目录在哪、需要隔离时可以自己用 `EnterWorktree`。

“默认用 worktree”先不做成设置项；以后需要“就地编辑”再加（见后续）。

## 项目目录与逐目录模式（2026-11）

项目可配置 Git 仓库和普通目录。每个 Git 目录分别选 `worktree`（每线程独立分支）或 `shared`（直接在现有 checkout 工作）；普通目录只能 `shared`，多个线程可能同时修改同一批文件。每个有目录的项目有一个主目录：未指定目录的新线程使用它，项目对话里的工作区模式和首次提示修改的也是它；其他目录的模式不随之改变。没有目录时仍用每线程 scratch，允许先创建空项目。

旧项目没有新字段时，目录类型视为 Git、模式继承旧 `disable_worktree`、主目录为第一项；读取时不重新检查磁盘。旧客户端的全局开关仍统一作用于 Git 目录（无法表达混合模式），普通目录始终 shared。修改目录、主目录或模式只影响新线程；已有线程保留自己的 cwd 和分支。删除目录配置只是移除引用，绝不删除共享目录中的文件。检查目录会解析符号链接；Git 子目录沿用仓库根，普通目录保留选定路径；不接收与 Projects 数据根重叠的目录。

启动线程按**目录本身**核对选择：配置路径 realpath 归一（符号链接、`..`、尾部斜杠是同一个目录），shared 线程只要求目录还在——`git init`、`.git` 被删、外面新建仓库都不改变目录身份；worktree 线程还要求它仍是 Git 仓库根，否则提示改成 shared 或重选目录；目录不存在时提示到设置里重选。

没有任何提交的 Git 仓库（刚 `git init`，或 clone 了空仓库）仍算 Git 目录，可以直接添加：它的 HEAD 未出生但分支名已知，默认模式取 `shared`（worktree 需要基线提交才能切分支），inspect 返回 `empty` 供 UI 提示。显式要求 `worktree` 时拒绝并说明“先做一次初始提交，或改用 shared”，而不是把 git 的 `rev-parse` 报错抛给用户；已有线程若因配置或仓库被清空而落到这种状态，启动时给出同样的提示。

项目对话中的模式选择只提交主目录路径与新模式，由服务端读取最新配置后修改该项；若主目录已改变则返回冲突，避免旧页面覆盖别的目录。项目设置保存完整列表时仍是整体替换，不解决多个设置页面同时编辑的冲突。

**保存只检查变化的目录（2026-12）。** 整表保存里，按已保存路径列出、模式也未变的目录原样沿用（类型、基线分支、模式），不再跑 git；只有新加的目录和改了模式的目录会被检查（`rev-parse` 三次，不跑 `git status`——Dirty 只有 inspect 接口给 UI 提示用）。检查在全局 `updateMu` 之外进行，锁内若发现目录列表已被别的请求改过就重算。设置页只有目录列表改动时才发送 `directories`。因此加一个目录的代价与已有目录数无关；一个已消失的目录不再挡住其他修改，它在线程启动时由上面的核对报错。测量与根因见 `../.research/directory-add-scaling.md`。

**远端网页链接（2026-12）。** 检查新目录时顺带读它的远端（`git config --get-regexp '^remote\..*\.url$'`，优先 origin，否则第一个；只读配置、不联网），由 `WebURL` 规整成网页地址存进 `Repo.RemoteURL`：`git@host:org/repo.git`、`ssh://…`、带凭据的 `https://token@…` 都变成 `https://host/org/repo`，凭据、query、fragment 一律丢掉；本地路径、file://、非 22 端口的 ssh、ssh 别名（`github.com-work`）、Azure DevOps 的 ssh 形式等认不出网页的一律不给链接。为了不让每次加目录多一次 git，`HEAD` 的两次 `rev-parse`（`--verify` + `--abbrev-ref`）合成了一次（`--abbrev-ref` 只在未出生 HEAD 时失败），所以加目录仍是三次 git 调用；线程启动的核对不读远端。地址只在加入（或切换模式）时算一次，不自动重算、也不做后台迁移：功能上线前保存的目录、或之后改过远端的目录，由用户在设置页「工作目录」卡片上点刷新按钮手工补（`POST /projects/{id}/directories/remotes`，对当前存在的 Git 目录各读一次，远端没了就去掉链接，目录不在时保留原值），只写 repos 列（`SetProjectRepos`），不算设置变更、不通知协调者。设置页目录行在分支 chip 旁显示外链图标（tooltip 为地址）；GitHub 的分支 chip 本身链到 `/tree/<branch>`。

线程的其他项目目录继续通过 additionalDirectories 授权，因此模式只决定选中目录的线程 cwd，不为其他目录提供隔离。shared 线程必须协调并发改动；UI 和启动提示明确说明这一点。

## 验证与事实依据

| # | 事实 | 依据 |
|---|---|---|
| F1 | 原生 auto memory 在 `~/.claude/projects/<project>/memory/`。git 仓库的子目录、仓库外的 worktree、**建在 `repo/.claude/worktrees/` 下的 worktree** 都落到仓库根那一份；非 git 目录按 cwd | memory 文档；实测 |
| F2 | `--settings` 里的 `autoMemoryDirectory` 对 git 和非 git 目录都生效 | 实测 |
| F3 | `EnterWorktree` 在 `.claude/worktrees/<name>` 建 worktree，分支 `worktree-<name>`，转录迁到新 cwd 名下 | worktrees 文档；实测 |
| F4 | 对已进入 worktree 的会话 resume，从仓库根或从 worktree 路径启动都回到该 worktree，历史完整 | 实测 |
| F5 | 隔离时对**主 checkout 路径**的 Edit/Write 被拦，即使目录在 `additionalDirectories`；仓库外目录可写 | 实测（仓库内 `.tingly/` 被拒，仓库外共享目录可写） |
| F6 | 在 worktree 之外的路径调用 `EnterWorktree` 每次弹审批，仅 `bypassPermissions` 跳过 | worktrees 文档 |
| F7 | `PreToolUse` 钩子的拒绝文案可以引导 agent 自己调用 `EnterWorktree` | 实测（本方案不采用，见下） |
| F8 | 官方 Projects：项目记忆是独立文件，与本机 auto memory 分开；本机文件夹线程的 worktree 是每线程的可选项 | claude-projects 文档 |

实测方式：`claude -p`，用 `env -u` 去掉托管会话的标识，`CLAUDE_CODE_DISABLE_AUTO_MEMORY=0` 打开 auto memory，让模型报告系统提示里的记忆目录，用 `git worktree list` 和转录目录核对。**当时未测**的常驻流式进程，实现后已补测，见下一节。

### 实现后的验证（2026-10-25，#2252、#2253）

| 验证 | 方式 | 结果 |
|---|---|---|
| 新线程的 worktree 位置、分支名、`git status` | 真 git 仓库起两个线程；单元测试 `TestThreadWorktreeIsInTheRepository` | 在 `<repo>/.claude/worktrees/<slug>-<id6>`，分支 `tp/...`，`git status` 为空，exclude 只有一行 |
| 记忆目录 | 真 `claude` 2.1.310（`-p`）加载线程实际生成的 settings，从 worktree 1 写文件，换到 worktree 2 读 | 两个 worktree 都报告项目 `memory/`，文件互通 |
| 常驻流式进程下的 resume | 真 `claude`，`--input-format stream-json --output-format stream-json`，同一 worktree cwd，`--session-id` 起一轮，`--resume` 再来一轮 | 第二轮记得第一轮内容，记忆目录仍是 `autoMemoryDirectory`（取代上面“未测”） |
| 仓库只读时的回退 | `unshare -m` 里把仓库的 `.claude` 以只读 bind mount，真跑 `Threads.Start` | git 报 Read-only file system；线程落到数据目录并记一条系统事件；回退不撞分支名 |
| 失败后残留分支 | 同上 | `git worktree add -b` 失败会留下分支，`AddWorktree` 现在删掉它；单元测试 `TestThreadWorktreeFallsBackToDataDir` |
| 文件夹上传共享、旧位置回退 | HTTP 层 `TestFolderThreadsShareUploadsOverHTTP` | 同文件夹两个线程互相读到上传；旧 `_sessions/<id>` 里的文件只对该线程可读 |
| 真实进程池整条链路 | 一次性测试（未提交，需要本机已登录的 `claude`）：`ClaudeAgents()` 的常驻进程池，真仓库、真 `claude`。`Start` → 第二轮在常驻进程里读到第一轮写的文件 → `Resolve`（回收进程）→ `Reopen` → 再发一轮 → `Merge` | cwd 在 `.claude/worktrees/`；重开后的轮次记得最初的任务（resume 成功）；合并后主仓库有 feature.txt、`git status` 为空 |
| 整体 | `projects/` 下 `go test ./... -count=1` | 全过 |

没有验证、也无法在当前环境验证的：
- Windows：没有 Windows 环境。路径全部用 `filepath` 拼接，exclude 行固定写正斜杠（git 的格式），但未实跑。
- NFS / 容器共享卷上的 `git worktree`：环境里没有这类挂载。`git worktree` 在网络盘上的锁语义由 git 决定，放到多容器那一步（本设计之外）再验。
- 线程里 agent 自己调用 `EnterWorktree`：本设计不依赖它，只在提示里留了说明，未验。

## 讨论中放弃的方向

| 方向 | 为什么不 |
|---|---|
| 共享目录放仓库里（`.tingly/`） | F5：线程在 worktree 里写不进去 |
| worktree 放兄弟目录或 TB 目录 | F6：`EnterWorktree` 每次审批；本方案不用 `EnterWorktree`，但 `.claude/worktrees/` 是官方默认位置，工具和用户都认 |
| 写前拦截 + 按需 `EnterWorktree`（lazy worktree） | 能用（F3、F4、F7），但要钩子、新字段和流式模式验证，复杂度不匹配当前收益；留给“就地编辑”设置之后再看 |
| tingly-fuse 作为隔离机制 | 视图路径固定在它的状态目录，与 `.claude/worktrees/` 惯例不兼容；等它的“宿主可见”落地再看 |
| 项目数据做成 Server tool | 另线讨论；本方案的接口（逻辑地址）可以以后直接暴露 |
| 共享内容放 `.git/` 内 | 无仓库项目没有 `.git` |

## 与已有决定的关系

- **[TEP-2112](https://github.com/tingly-dev/tingly-box/issues/2112)**（已关）：把 Projects 数据根移到 `~/.tingly-project`，使线程 cwd 的上级目录不含 Tingly Box 的密钥；其中“把 worktree 放进项目目录”被否决，理由是污染仓库、且无仓库项目不适用。本设计改变了前半个理由：`.claude/worktrees/` 通过 `.git/info/exclude` 忽略，不出现在 `git status`，也不改用户的 `.gitignore`；后半个理由仍成立，所以**无仓库项目的 cwd 仍在 Projects 数据目录**。安全上的出发点（cwd 上级不含 TB 密钥）依然满足：worktree 的上级是用户自己的仓库。
- **[#2084](https://github.com/tingly-dev/tingly-box/issues/2084)**：提出的 A（lazy worktree）、B（`.worktreeinclude`）、C（就地编辑）。本设计第一步只做位置与共享；A 经本次验证可行但不进第一步；B、C 作为后续。
- **[projects-attachments.md](../../.design/projects-attachments.md)**：文件夹线程的上传“每线程一块、互相看不到”是当时有意的（也避免落进用户仓库）。现在改为 per-folder：仍在 Projects 数据目录里（不进用户仓库），但同一文件夹的线程共享。

## 设计

### 磁盘布局

```
~/.tingly-project/projects/<p>/          （仓库之外）
├── memory/                  项目记忆；autoMemoryDirectory 指向这里
├── library/uploads/         上传（项目与文件夹项目一致）
├── library/outputs/<slug>/  无仓库线程的产出
├── library/.tmp/<thread-id>/ 线程的 TMPDIR（Library 页不显示，resolve 时清理；Library 树见 library-tree.md）
├── library/.cache/          项目共享的工具缓存（GOMODCACHE/GOCACHE/npm/pip，见 thread-cleanup.md §3.10）
└── threads/<id>.settings.json

<repo>/.claude/worktrees/<slug>-<id6>/   新线程的 cwd（有仓库）
<data>/projects/<p>/threads/<id>/        无仓库线程的 cwd（空目录，与现在相同）
```

- 建 worktree 时，把 `/.claude/worktrees/` 写入 `<repo>/.git/info/exclude`（对所有 worktree 生效，不动用户的 `.gitignore`）。
- 仓库不可写或建失败时，回退到 `<data>/projects/<p>/threads/<id>/`（旧位置），并在线程里记一条系统事件。
- `.worktreeinclude` 由 Claude 自己创建的 worktree 才处理；我们自己建的需要自己复制，列为后续。
- 老线程的 `cwd` 不动。归档仍只归档不清理（后续单独处理）。

### 启动设置

`threads/<id>.settings.json` 现在只有 `permissions.additionalDirectories`。新增：

```json
{
  "autoMemoryDirectory": "<data>/projects/<p>/memory",
  "permissions": { "additionalDirectories": ["<library>", "<memory>", "<其他仓库>…"] }
}
```

### 共享上传目录（library）的授权

library 就是共享上传目录（`library/uploads/` 上传，`library/outputs/<slug>/` 线程产出），项目线程和文件夹线程用同一套授权（`library_access.go` 的 `addDirectories` / `grantLibrary`，三处 settings 生成都走它）：

- `permissions.additionalDirectories` 加 library：只放宽 acceptEdits 下文件工具能到的范围，不够。
- `permissions.allow` 加 `Read(//<library>/**)`、`Edit(//<library>/**)`：任何权限模式下读写 library 都不再询问，范围只限这个目录。
- `autoMode.environment` / `autoMode.allow` 各加一条（以 `$defaults` 开头，保留内置规则）：告诉 auto 模式的分类器 library 是被认可的写入目标，否则从 `/tmp` 往里 `cp` 会被分类器拒绝。
- `send_file` 只收工作目录和 library 里的文件。因此线程提示词（项目线程）和 `send_file` 的工具描述（两种模式都有）都要求：截图、报告等直接存到 `library/outputs/<slug>/` 再发送，不要先放 `/tmp` 再拷；被拒绝时的错误信息也给出该目录。

### 线程临时目录（TMPDIR）

每个线程的 `TMPDIR` / `TMP` / `TEMP` 指向共享 library 里自己的目录，不再用全局 `/tmp`：`<library>/.tmp/<thread-id>/`（`Layout.TmpDir`；`Threads.withTmpEnv` 在每次 turn 启动前建目录并写进 env，项目线程、profile 线程、文件夹线程都走这一处，profile 自带的 env 保留）。

- **为什么在 library 下**：library 已有 `Read`/`Edit` 授权和 auto 分类器条目（上节），`send_file` 也收 library 里的文件；临时文件落在这里就不需要拷贝，也就没有“从 /tmp 拷进 library 被拒”的问题。
- **为什么用 `.tmp/<thread-id>/`，不用 `outputs/<slug>/tmp/`**：`ListLibrary` 跳过点开头的目录，草稿文件不会出现在 Library 页；thread id 唯一，而标题 slug 会重复。`outputs/<slug>/` 保持“要给用户看的产出”。
- **提示词**：`ArtifactGuidance`（项目线程的系统提示词和 `send_file` 的工具描述，所以文件夹线程也看得到）告诉线程不要用 `/tmp`，草稿放 `TMPDIR`，要给用户看的放 `outputs/<slug>/`。
- **清理**：线程被 Resolve、Archive 或 Delete 时 `cleanTmp` 删除该目录；`send_file` 已经把文件复制进 `uploads/`，发出去的文件不受影响。Reopen/Restore 后下一个 turn 重建。
- **未解决**：从未 resolve 的线程留下的目录不会被回收（没有按时间的清理）；Claude Code 自己也读 `TMPDIR`，它的内部临时文件会落在同一目录，resolve 时一起清掉。

### 共享工具缓存（`.cache`）

`<library>/.cache` 是项目统一缓存。提示词让线程**用机器上已配置的缓存**（与其它线程、CI 共享），按原样跑仓库自己的构建/CI 脚本，**不自己设置或新建缓存目录**（不按 worktree、不按次、不换名），路径看着不对就在报告里说（2026-12-17 改，见 thread-cleanup.md §3.10）。**不预设启动 env、不加逻辑特例**；缓存按项目共享、不进 Library 树/zip/fork、不随线程 Archive/Delete 删除。理由和度量见 [thread-cleanup.md](../../.design/thread-cleanup.md) §3.10。

`autoMemoryDirectory` 对所有项目线程设置（有仓库的也设），让一个项目只有一份记忆：Projects 自己的 `MEMORY.md` 机制与 Claude 的原生 auto memory 指向同一目录。

### 上传

`UploadOwner` 对所有项目返回 `t.ProjectID`，文件夹项目也一样；草稿区 `_sessions/_new` 不再需要（上传直接进文件夹项目的 library）。旧线程的 `_sessions/<thread>/` 里的文件继续可读：解析附件时先找新位置，找不到再找旧位置。

### 启动提示

线程 prompt 的规则里按情况加一条：

- 有 worktree：已有的“你在自己的 worktree 和分支上”。
- 无 worktree 但有仓库（后续的就地编辑）：说明当前在主 checkout；需要隔离时可以用 `EnterWorktree`，且共享目录在仓库之外。
- 共享目录：记忆、上传、产出的绝对路径（现在已有），并说明它们对同项目的所有线程相同。

## 影响面

- `projects/internal/project`：`Layout`（新增 worktree 路径）、`Threads.Start`、`writeSettings`、`AddWorktree` 周边（exclude、回退）、`prompts.go`、`attachment.go`、`sessions.go`、`bind.go`。
- `projects/internal/server/module`：附件接口读取旧位置的回退。
- 前端：无界面变化。
- 数据库：无变化。
- 文档：本文件；`projects.md` §4.1 加一行指向本文件；`projects-attachments.md` 更新文件夹上传一段。

## 分步

| 步骤 | 内容 | 验收 |
|---|---|---|
| 1 | 本设计与 TEP | 评审 |
| 2 | 共享层：`autoMemoryDirectory` 注入；上传 per-folder，旧位置回退 | 同项目两个线程读到同一份记忆；同文件夹两个线程互相看到上传；旧线程的旧上传仍能打开 |
| 3 | worktree 位置：`.claude/worktrees/`、exclude、回退、提示更新 | 新线程在仓库下建 worktree 且 `git status` 干净；仓库只读时回退；resume 正常 |
| 后续 | 就地编辑设置；`.worktreeinclude`；归档清理 worktree；常驻流式模式下的 `EnterWorktree` 验证 | — |

## 风险

- F1、F2、F4 最初只用 `claude -p` 验证；实现后用流式输入输出补测了 resume 与记忆目录，一致（见“实现后的验证”）。
- `autoMemoryDirectory` 需要 Claude Code 2.1.x 的较新版本，旧版本会忽略该键，退化为按仓库/ cwd 的原生记忆，Projects 自己的 `MEMORY.md` 机制不受影响。
- 仓库内的 `.claude/worktrees/` 对用户可见（`ls`），也会被 IDE 的文件监听扫到；这是与官方一致的取舍。
- 多个线程共用一个仓库的 `.git`：并发 `git worktree add` 由 git 的锁处理，已有行为不变。
