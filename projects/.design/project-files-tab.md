# 项目库（Project files）标签

2026-12-20。用户：“新增 projects tab，项目库，和文件库类似，但专门用于查看所覆盖目录的文件（尽可能预览，避免总是下载）”，并强调“注意安全性”。之后：“最好是加个开关，可以关闭这个功能，避免对敏感性有要求的用户要面对数据风险？且默认可以关掉”。

## 决定

0. **每个项目一个开关，默认关闭。** `config.project_files`（项目宽配置 `config_json` 的一个布尔，见 `notification-settings.md`；不加列）。关闭时 Overview 没有这个标签（记住的“项目库”选择回落到 Threads），两条路由整体 403，服务器什么都不读。在 项目设置 → 基础 → 工作目录 卡片里打开（开关就放在它读取的目录旁边）。和 `config` 的其他设置一样，不进项目默认值、不随 Fork 复制：每个项目都要单独决定是否让应用读它的目录。旧项目没有这个键，读作关闭。
1. **复用资料库的树和预览，不建新组件。** Overview 多一个标签 `files`（en Project files / zh 项目库 / ru Файлы проекта），内容是 `<Library source="dirs">`：同一个 `LazyTree`、同一个 `LibraryPreview`、同一组预览按钮（下载 + 会话的 ⋯ 菜单）。`source="dirs"` 只读：没有上传、删除、文件夹 zip、整棵树搜索；搜索框只筛选已展开的文件夹（`library-tree.md` 的“当前目录”模式）。展开状态单独记忆（`dirs.expanded.<projectId>`）。
2. **覆盖目录** = 文件夹项目的 `path` + 项目的 `repos[].path`（git 仓库和普通目录），按项目里的顺序，去重（`project.WorkspaceDirs`）。树的第一层就是这些目录，右侧显示绝对路径并可复制。
3. **两条新路由，不改资料库的**：
   - `GET /api/v1/projects/{id}/dirs/tree?path=`：空 path 列出覆盖目录；`<index>/<相对路径>` 列一层。
   - `GET /api/v1/projects/{id}/dirs/file?path=`：下载/预览一个文件，`module.ServeDownload`（`attachment` + `nosniff`，`http.ServeContent` 流式发送）。
   认证与资料库相同：挂在宿主的 `/api/v1` 组上，`h.project(c)` 校验项目存在。远程主机：路由带实体 id，注册时声明 `swagger.WithRemoteClass(swagger.RemoteRewrite)`（`x-remote: rewrite`），网关转发给远端，由远端自己的同一套检查把关；前端不需要 `onHost`。下载走 #3305 的签名链接：`/dirs/file` 登记在宿主 `download_link.go` 的 `downloadRoutes` 里，签名只代替令牌，路由自己的检查（开关、`blocked`、`os.Root`）照常执行。
4. **客户端从不指定目录。** path 的第一段是覆盖目录的下标（严格十进制，`00`、`-1`、越界都是 400），所以请求只能落在本项目自己的目录里；换一个项目 id，下标指向的是那个项目的目录。
5. **路径边界沿用资料库的策略**（`library_root.go`，抽出 `listRootDir` / `openRootFile` 两边共用）：每次请求在覆盖目录上 `os.OpenRoot`，`..`、绝对路径、NUL、Windows 保留名在 `cleanLibraryRel` 拒绝；路径上任何一段是 symlink 都拒绝（链接只列出、显示目标，从不跟随）；只服务普通文件；打开后再 `Lstat` 比对，防止检查与打开之间被换成链接。

## 不打开的条目（`blocked`）

列出但不展开、不预览、不下载（服务器 403；条目不带大小和链接目标）。前端显示锁图标和原因，预览框只显示说明，没有下载按钮。

| 原因 | 规则 |
|---|---|
| `app-data` | 实际路径（覆盖目录先 `EvalSymlinks`）在受保护目录之内：宿主传入的 Tingly Box 配置目录（`cfg.ConfigDir`，含凭据和数据库）和 Projects 自己的数据目录（`DataDir`，含 tingly-project 数据库、各项目资料库）。覆盖目录本身在其中时整个目录都关闭。除路径比较外，还对路径每一段（以及覆盖目录的各级上级）用 `os.SameFile` 与受保护目录比身份，所以大小写不敏感的文件系统上 `.Tingly-Box` 也挡得住。 |
| `sensitive` | 路径任一段是 `.git`、`.ssh`、`.gnupg`、`.aws`、`.azure`、`.kube`、`.docker`、`.password-store`；文件名是 `.env`、`.env.*`（`.env.example/.sample/.template/.dist` 除外）、`.netrc`、`.npmrc`、`.pypirc`、`.git-credentials`、`.htpasswd`、`.pgpass`、`credentials(.json)`、`id_rsa/id_dsa/id_ecdsa/id_ed25519`；扩展名 `.pem/.key/.p12/.pfx/.jks/.keystore/.kdbx/.ppk`。大小写不敏感。 |

**为什么连下载也不给**：这个标签的用途是“看文件”，而这些文件的价值几乎都在机密本身；用户真要用，可以在本机直接打开。`.git` 关闭是因为 `.git/config` 的远程 URL 可能带令牌，且 git 内部文件对“看文件”没有用处。规则是名单，宁可少关也不误关普通文件；`id_rsa.pub` 不在名单内（公钥）。

## 预览

见 `library-tree.md`“文件预览”：任何文件都打开预览框，HTML/SVG 只显示源码，Markdown 走 safe 模式，PDF 用浏览器查看器（魔数校验），大小上限按树里的 `size` 先判断。

## 测试

- Go：`internal/db/project_config_test.go`（默认关闭、稀疏存储、保留其他设置）；`internal/server/project_dirs_test.go`——关闭时两条路由 403，打开后：`..`、绝对路径、symlink（目录和文件，指向外部）、越界/非规范下标、另一个项目、`.env`/`.pem`/`.git` 403 且不泄露内容、HTML 以 `attachment` + `nosniff` 返回；受保护目录在覆盖目录（家目录）之内、经 symlink 别名、覆盖目录本身在受保护目录内。
- 前端：`OverviewPane.test.tsx`（关闭时无标签、记住的选择回落）；`ProjectSettingsDialog.test.tsx`（默认关、只发 `config.project_files`）；`ProjectFiles.test.tsx`（只读、走 `/dirs/`、代码高亮、Markdown 无脚本、不可预览不下载、密钥不请求）；`LibraryPreview.test.tsx`（HTML/SVG 源码不成标记、不可预览打开对话框且点击不下载）；`attachments.test.tsx`（不再 `window.open(blob:)`、PDF 魔数）。

## 没做

- 整棵树搜索（仓库可能很大；资料库的服务端搜索可推广到覆盖目录，需要同样的 blocked 检查和遍历上限）。
- 文件夹 zip 下载、写操作。
- 全局开关或“项目默认值”里的开关：`config` 不进默认值；需要的话另议。
- 文件夹项目（WorkdirPage）没有 Overview，不显示这个标签。
- 线程 worktree 里的文件（只看覆盖目录本身）。
