# Library 目录树

Overview 的 Library 页把项目资料库显示成可展开的目录树，而不是平铺的文件列表。

## 决定

1. **逐层懒加载。** 只在打开文件夹时请求它那一层。资料库里有很多线程产出时，不再一次遍历整棵树。
2. **新接口 `GET /projects/:id/library/tree?path=<dir>`**，返回 `{dir, path, entries[]}`，`entries` 是该目录的直接子项（`name`、`path`、`kind: dir|file`、`size`、`updated_at`、`origin`）。文件夹在前，之后文件，各按名字排序（服务器只保证这一种稳定顺序；显示名、搜索与排序在前端做，见“上传的显示名、搜索与排序”）。旧的平铺 `GET /library` 仍在（上传接口还用它的返回形状），前端不再调用。
3. **访问检查**（`Layout.ListLibraryDir`；2026-12-06 起见第 7 条“什么都不藏”）：
   - 路径各段不能是空、`.`、`..`；点开头的段（`.tmp`、`.cache`、`.env`、`.tmp/x/.git`）是普通名字。
   - 经 `os.Root` 解析（拒绝逃出资料库根），路径上任何一级是符号链接都拒绝。
   - 符号链接作为 `kind: "link"` 列出（带 `target`），不跟随、不展开、不服务。
   - 开头的 `/` 被去掉，仍落在资料库内（`/etc` 等于资料库里的 `etc`，不存在则 404）。
   - 错误：越界 / 隐藏 400，不是目录 400，不存在 404。资料库目录尚不存在时根目录为空列表。
4. **`.tmp` 子树可见（2026-11-17 改动，取代原“沿用隐藏”的决定）。** 线程留在 TMPDIR 里的文件此前在 UI 里完全不可见——“草稿”被划成了“看不见”。现在树里列出 `.tmp/`（每线程一个文件夹，`origin: "scratch"`），文件可以预览、下载、删除；`.tmp/<thread>` 文件夹在树里显示线程标题（handler 按 id 查线程），路径仍是真实路径。上传仍拒绝写入 `.tmp`（草稿归线程所有）。平铺 `GET /library` 同样列出（`origin: "scratch"`）。zip 下载按请求的路径生效：zip `.tmp/t` 可以，但根 zip 的扫描跳过点条目，所以交付物 zip 不会被 scratch 撑爆（200 文件 / 40 MB 限制只对直接请求的 scratch 文件夹生效）。~~其他点文件（`.hidden`、`outputs/.x`）同样隐藏。~~（2026-12-06 取消，见第 7 条。）
5. **来源 chip 去掉。** 平铺列表里每行一个“上传/线程产出”标签；树里 `outputs/` 目录本身已说明来源，标签只会增加噪音。`origin` 字段仍由接口返回。**2026-11-17：**`origin: "scratch"` 在树里重新用一个标签（“线程临时文件”），因为 scratch 的来源从路径看不出来了（见第 4 条）。
6. ~~**`.cache` 不列出（2026-11-17）。**~~ 项目共享的工具缓存按约定住在 `library/.cache/`（线程按提示词使用已配置的共享缓存，见 [thread-cleanup.md](../../.design/thread-cleanup.md) §3.10）。2026-12-06 起列出（`origin: "cache"`，标签“共享工具缓存”），见第 7 条；上传仍拒绝写入。
7. **什么都不藏（2026-12-06，取代第 3、4 条里的隐藏规则和第 6 条）。** 用户要求资料库视图不隐藏任何内容。此前的过滤（逐一核对过）：树和搜索跳过除根 `.tmp` 外的一切点条目（`.cache`、`.env`、`outputs/.x`）、所有符号链接和 FIFO/套接字/设备；`.tmp` 里的点目录（`.tmp/x/.git`）会被列出但点开报 400；平铺 `GET /library` 跳过 `.cache`；协调者的 `list_shared_files` 只给前 200 条，之后一句“… more entries omitted”且无法翻页；前端整树搜索只取前 200 条，没有“显示更多”。现在：
   - **树 / 搜索 / 平铺列表**列出一切：点目录与点文件；符号链接是 `kind: "link"`，带 `target`（`Readlink` 读出，只显示），不跟随、没有行内操作、不能展开；FIFO 等是 `kind: "other"`（“特殊文件”），不能打开。下载、删除对点文件照常可用；经过链接的路径仍一律拒绝（安全规则不变：`os.Root` 防逃逸 + 任何一级是链接都拒绝）。隐藏链接原本是为了“线程不能把隐藏目录别名到可见位置”，现在没有隐藏目录了，这个理由不再成立。
   - **写入**仍拒绝任何点段（`.env`、`.tmp/…`、`.cache/…`）：点目录归线程和它们的工具，不归上传。
   - **弱化而不隐藏**：前端排序时每组（文件夹 / 文件）里点条目排在最后，名字用次要文字色；`.cache` 根标“共享工具缓存”，`.tmp` 照旧标“线程临时文件”。
   - **大 `.cache` 不拖垮搜索**：搜索遍历时每层先走非点条目、点条目最后，结果排序里点目录下的命中也排在同级之后——一个上万条目的模块缓存只会在用户自己的文件都看过之后才耗掉 `MaxSearchVisited` / `MaxSearchCollected` 的预算。树本来逐层懒加载，`.cache` 不展开就不花任何代价。
   - **没有静默截断**：树每层本来就全量返回（无上限，1200 条的文件夹也整层列出）；整树搜索有 `next_cursor` 时显示“显示更多”分页追加；遍历本身被上限截断（翻到空页）时才显示“仅显示前 N 条”。`list_shared_files` 每页 200 条，末尾写“… N more entries: list again with offset K”，工具多了 `offset` 参数；链接显示为 `name -> target`。
   - **zip 不变**：zip 是下载不是显示；根 zip 扫描仍跳过点条目（交付物 zip 不被 scratch/cache 撑爆），直接请求某个点目录（`.cache/x`）可以打包。

## 上传的显示名、搜索与排序（2026-11-26）

**问题。** 上传以 `uploads/<12 位十六进制 id>-<原文件名>` 落盘（`SaveAttachment`，id 只为保证唯一），树直接显示了磁盘名，列表全是 `013afc52a43f-pasted-text.txt` 这类前缀；文件顺序固定按名字，看不出时间，也搜不了。

**分工：后端原样，前端派生。** 2026-11-25 曾在后端加 `displayLibraryName` 和 `sort`/`order` 参数；2026-11-26 回退：列表接口返回真实的 basename（`entries[].name`），`path` 不变。显示名、搜索、排序都在浏览器完成。纯函数在 `frontend/packages/projects/src/components/project/library/libraryEntries.ts`（可单测），`Library.tsx` 使用：

- **显示名** `displayName(path)`：`uploads/` 下**直接**放着、匹配 `^[0-9a-f]{12}-[^/]+$` 的**文件**去掉一个前缀。只去**一个**：`SaveAttachment` 总是写 `<id>-<原名>`，所以原名本身以“12 位十六进制-”开头时存成 `<id>-<12 位>-…`，去掉第一个正好还原原名。`uploads/` 之外不动（例如线程自己的 `outputs/0123456789ab-x.txt` 保持原样）。文件夹不剥（`.tmp/<thread>` 仍由 handler 换成线程标题）。
- **下载名**：后端 `DownloadName` 继续为下载剥前缀（既有行为）；前端行内下载直接用行上的显示名。
- **搜索** `matchesQuery(name, query)`：名字子串匹配，大小写不敏感（中文按原样匹配），空查询不过滤。前端在**已加载**的层上过滤：文件按名字保留；文件夹在自身匹配、或已加载的子层里有匹配时保留；有命中的已加载文件夹会自动展开，已展开状态不丢；根层没有命中时显示“没有匹配的文件”。未展开的层不为了搜索去预取。
- **排序** `sortLibraryEntries(entries, sort)`：文件夹在前；`time` 时文件按 `updated_at`、文件夹按名字；`name` 时文件夹与文件都按显示名，方向随选择；同键按 `path`，结果稳定。默认“最新优先”，偏好记在 `localStorage['tingly-project.library.sort']`。排序作用在已加载的列表上，切换排序不重新请求。
- **性能**：每层过滤 O(n)、排序 O(n log n)（n 是一层的条目数），且只有已加载的层参与；树本身逐层懒加载。当前规模不需要虚拟化或防抖；单层上千条再评估。

**接口变化。** 去掉 `sort`/`order` 查询参数（对外无兼容负担）；列表按名字稳定排序；`entries[].name` 回到磁盘 basename。`LazyTree` 新增可选的 `sortItems` / `filter` / `noResults`，默认不改变原有行为。

## 前端

- `components/common/LazyTree.tsx`：通用的懒加载树。`load(dir)` 返回一层节点，已展开的路径由父组件持有（受控），所以可以记忆。遵循 WAI-ARIA tree：单个 tab stop（roving tabindex）、上下箭头移动、右箭头展开/进入第一个子项、左箭头收起/回到父项、Home/End、Enter/空格切换文件夹或触发 `onActivate`。
- 展开状态按项目存在 localStorage（`tingly-project.library.expanded.<projectId>`），重新进入时先加载根，再沿已记住的路径逐层加载；已不存在的路径在父目录加载后被清掉。
- 刷新（上传、删除后）重新请求所有已加载的目录，期间保留旧行，不闪烁。手动刷新见“刷新与删除文件夹”。
- 行内操作：文件有下载、删除；文件夹有刷新、“下载为 zip”（见“文件夹下载为 zip”）、删除文件夹（见“刷新与删除文件夹”；`.tmp` 根没有删除）；鼠标悬停或键盘聚焦时替换右侧的大小和时间。不可见时不接收点击；触屏设备没有 hover，操作一直显示。键盘上只有当前行的操作在 tab 顺序里。
- 与“添加目录”选择器（`DirectoryPicker`）的关系：它是按列钻取的对话框，不是树，且只浏览服务器 home，不能直接复用成树。这里沿用它的图标（Folder / ChevronRight）、加载/错误/重试的交互和 i18n 词汇；`DirectoryPicker` 本身未改动。

## 文件预览

点击（或在行上按 Enter）**任何文件**都打开模态预览（`components/project/library/LibraryPreview.tsx`）；**点击从不直接下载**（2026-12-20，用户：“不能预览的，弹出预览框，内容写下载等按钮……避免直接就下载”）。不能预览的类型、超过大小上限、或内容与扩展名不符的文件，在预览框里显示一句“无法预览”，下面是与标题栏同一组按钮：下载 + 会话里文件的 ⋯ 菜单（`attachments.tsx` 的 `PreviewMenu`，复制名称/路径；会话里另有附加到草稿、在资料库中显示）。资料库、项目库（`project-files-tab.md`）、会话附件和已发送文件列表（`PublishedFiles`）都走这一个组件和这一组按钮。`LazyTree` 给文件行加了点击 → `onActivate`；行内的下载/删除按钮不会触发预览。

会话附件和已发送文件列表以前对不可预览的文件调用 `openStored`：`window.open(blob:)`。blob URL 继承应用的源，一个 `.html` 附件会以应用的源运行脚本（能读本地存储）。`openStored` 已删除，这些入口同样只打开预览框。

### 可预览的类型（白名单，按扩展名或文件名，不区分大小写）

| 类别 | 扩展名 | 怎么展示 |
|---|---|---|
| 位图 | png、jpg、jpeg、gif、webp | `<img src=blob:>`（魔数校验） |
| PDF | pdf | 浏览器自带的 PDF 查看器，`<iframe src=blob:>`；blob 类型固定为 `application/pdf`，且文件头须是 `%PDF-` |
| Markdown | md、markdown | 渲染（见下一节“Markdown 预览”） |
| 代码 | go、ts/tsx、js/jsx、json、yaml、toml、ini、py、rs、java、c/cpp、sh、sql、css、**html、xml、svg** 等；Dockerfile、Makefile | 与对话代码块同一个高亮组件（`Markdown.tsx` 的 `CodeBlock`，prism 输出 React 文本节点）；超过 200 KB 不高亮，改为 `<pre>` |
| 纯文本 | txt、log、csv、tsv、rst；README、LICENSE、.gitignore 等无扩展名文件 | `<pre>` 里的 React 文本节点 |

**HTML 和 SVG 只显示源码**，作为高亮的文本，从不作为标记插入页面，也不放进 `<img>` 或 iframe：SVG 可含脚本、`<foreignObject>`、外部引用，依赖宿主（Web、桌面 webview）的 `<img>` 行为无法证明安全。svgz、xhtml、压缩包、其他二进制：显示“无法预览”和下载。

**PDF 的取舍**：iframe 不加 `sandbox`——加了以后 Chrome 不再加载 PDF 查看器。文档由浏览器的 PDF 查看器渲染（独立进程、自己的源），不进入应用的 DOM；PDF 内的脚本只能用查看器有限的 API。魔数不符的 `.pdf` 不会交给 iframe。

### 为什么这样是安全的

1. **不新增后端接口。** 预览走现有的 `GET /library/file`，经 `apiFetch`（宿主的认证照常生效），取回 blob；`Content-Disposition: attachment` 对 `fetch` 没有影响，不需要 inline 模式。路径检查因此是同一套。
2. **类型由我们决定，不信服务器。** 图片的 blob 类型取自白名单里扩展名对应的 MIME（`image/png` 等），不用响应头的 `Content-Type`。
3. **魔数校验（`sniffImage`）。** 在创建 object URL 之前，检查文件头是否真是扩展名声称的格式（PNG 8 字节签名、JPEG `FF D8 FF`、GIF87a/89a、`RIFF…WEBP`）。名为 `.png` 实则是 HTML/SVG 的文件不会交给浏览器，只显示“无法预览，请下载”。
4. **`<img>` 解码失败时安全降级。** `onError` 时去掉图片并显示同样的提示（例如宿主 CSP 不允许 `blob:` 图片时）。关闭后释放 object URL。
5. **文本只作为文本。** 除 md/markdown 外，内容以 React 文本节点放入 `<pre>` 或高亮组件：不解析 HTML、不渲染 Markdown、没有链接，远程图片和链接也不会被加载。含 NUL 字节的“文本”按二进制处理，显示“无法预览”。
6. **大小上限**：图片和 PDF 25 MB，文本和代码 512 KB（按树里的 `size` 判断，超过时不发请求），改为提示“文件太大”并给出下载按钮。服务器用 `http.ServeContent` 从已打开的文件句柄流式发送，内存不随文件大小增长。加载中显示转圈，失败显示服务器返回的错误。
7. **键盘与焦点**：MUI Dialog——Esc 关闭、焦点进入对话框并被限制在其中、关闭后回到触发它的行；头部有下载和关闭按钮。

### Markdown 预览

`.md` / `.markdown` 用与项目对话（`ConversationPane`）相同的渲染器：`components/Markdown.tsx` 的 `<Markdown conversation safe>`（与线程同一个引擎 `@ant-design/x-markdown`，经 `transcript/MarkdownView`；代码块带高亮和复制按钮，样式是 `conversationStyles` 的 `conversationMarkdown`，和线程 Transcript 的 Markdown 是同一套阅读样式，已有测试逐项比对）。仍受 512 KB 上限约束；其余文本类型照旧 `<pre>`。

文件是别人（线程里的 agent、上传者）写的，所以多了 `safe` 模式；对话里的渲染保持原样，不受影响。与对话渲染的差别：

| | 对话回复 | 资料库预览（`safe`） |
|---|---|---|
| 原始 HTML | 作为文本显示，不执行（x-markdown 的 `escapeRawHtml`） | 相同 |
| 链接协议 | DOMPurify 默认白名单（http、https、mailto、ftp、tel 等，外加相对地址和锚点；`javascript:`、`data:` 去掉目标） | 只有 http、https、mailto；`javascript:`、`data:`、`file:`、`blob:`、相对路径、`//host`、`#锚点` 一律去掉目标，只留文字（渲染成 `<span>`） |
| 链接属性 | `target=_blank rel="noopener noreferrer"` | `target=_blank rel="noopener noreferrer"` |
| 图片 | 照常 `<img>`，会请求远程地址 | **从不渲染 `<img>`，也不发请求**：用斜体的 alt 文字占位（没有 alt 时是 `[image]`），http(s) 的地址只放在 `title` 提示里，不是链接——这样 `[![badge](…)](…)` 也不会出现嵌套 `<a>` |

HTML 标签（`<script>`、`<iframe>`、`<img onerror>`、`<style>`、`<form>`、事件属性）因此只会作为文字出现。测试：`transcript/MarkdownView.safe.test.tsx` 直接测引擎的 `safe`（去掉后 27 条里 21 条失败）；`LibraryPreview.test.tsx` 里有原始 HTML、12 种链接协议变体、远程/内联/相对/引用式图片、嵌套徽章链接的用例；把 `safe` 去掉后这些用例会失败（已手动验证）。

未做：渲染/源码切换。想看原文只能下载。

### 图片切换

打开图片预览后，可在**同一文件夹**的图片之间切换（只算图片，按服务器返回的顺序；浏览器里的排序/搜索不影响这个顺序；其他文件和 SVG 跳过，子文件夹和父文件夹的图片不算）：

- 键盘：← / ↑ 上一张，→ / ↓ 下一张；带 Alt/Ctrl/Meta/Shift 的不处理（Alt+← 是浏览器后退）。非图片预览里方向键不拦截，照常滚动文本。
- 头部有上一张/下一张按钮和“n / m”（`aria-live=polite`）。文件夹里只有一张图时都不显示。
- **到头就停，不循环**：第一张时“上一张”置灰，最后一张时“下一张”置灰，方向键无效。循环会让“我看完了”没有信号，并且 n / m 与按键方向对不上。
- Esc 照常关闭，焦点回到最初打开预览的那一行（不是切换后的那一张）。切换到头时刚点击的按钮被禁用，焦点会被拉回对话框，保证方向键和 Esc 继续有效。
- 切换时前一张的 object URL 被释放；快速连续切换只显示最后一张（沿用 `live` 标志）。
- 兄弟列表由 `Library` 在打开时从 `load()` 缓存的该文件夹列表里取出，`LibraryPreview` 只接收 `siblings` 和 `onNavigate`，不自己请求目录。

## 文件访问：用标准库的 `os.Root`，只在上面加自己的策略

资料库里的文件会被线程（不可信的 agent）写入，线程可以留下符号链接、FIFO、同名替换。所以“请求路径 → 磁盘”这一步不能靠“先检查字符串、再按路径打开”。

### 评估过的标准件（Go 1.26，gin v1.12）

| 候选 | 结论 |
|---|---|
| `os.Root`（`os.OpenRoot`） | **采用。** 在解析路径的同时拒绝 `..` 和指向根外的符号链接（含绝对链接），没有检查与使用之间的间隙（TOCTOU）；Windows 上还拒绝 `NUL` 等保留名。缺口：允许指向根**内**的符号链接，也不挡隐藏目录——这两点是我们的策略，叠在上面。 |
| `os.OpenInRoot` | 等价于 OpenRoot + Open，但每次调用都重开根；我们还要 Lstat/ReadDir/Remove/MkdirAll，直接持有 `*os.Root`。 |
| `filepath.IsLocal` | **采用，仅作词法预检**（拒绝绝对路径、`..`、空、Windows 保留名与盘符）。只看字符串，不看磁盘，所以不能单独用。`Localize` 是把斜杠路径转成 OS 路径，用不上。 |
| `http.Dir` / `http.FS` + `fs.Sub` / `fs.ValidPath` | 不采用。`http.Dir` 会跟随符号链接且文档明说不防逃逸；`fs.ValidPath` 与 IsLocal 等价但更弱（不管 Windows），而且 `http.FileServer` 会把 `/index.html` 重定向。`os.Root.FS()` 也行，但我们不要目录列表、要自己的状态码。 |
| gin `c.File` / `FileAttachment` / `FileFromFS` / `Static` | 不采用。`File`/`FileAttachment` 内部是 `http.ServeFile(path)`：**按路径重新打开**，会把前面做过的检查作废，并对 `index.html` 重定向；`FileFromFS` 取决于传入的 `http.FileSystem`（`gin.Dir` 同样跟随链接）。gin 没有“按已打开句柄发送”的现成方法，所以用 `http.ServeContent`（支持 Range、条件请求）自己写 Content-Disposition。 |

### 实现（`internal/project/library_root.go`）

- `cleanLibraryRel`：去掉首尾 `/`，拒绝 NUL、`filepath.IsLocal` 不通过、空/`.`/`..` 段（点开头的段自 2026-12-06 起是普通名字；写入另由 `hiddenRel` 拒绝）。（`%2e%2e` 之类由 HTTP 层解码一次后得到 `..`，同样被拒；解码两次才成立的 `%252e` 只是一个字面文件名，找不到即 404。）
- `noLibrarySymlinks`：路径上**每一级**（含文件本身）用 `root.Lstat` 检查，任何符号链接（包括指回资料库内的）都拒绝：链接只列出、从不跟随。
- `OpenLibraryFile` / `RemoveLibraryFile` / `WriteLibraryFile` / `ListLibraryDir` / `OpenAttachment` 都经过上面两步 + `os.Root`：
  - 只服务/删除普通文件（FIFO 在打开前就被拒，否则会一直阻塞）；打开后再 `Lstat` 一次，用 `os.SameFile` 确认打开的仍是该路径指向的文件（被换成链接则拒绝）。
  - 下载按**已打开的句柄**发送（`module.ServeDownload`）：类型取扩展名、`X-Content-Type-Options: nosniff`、`attachment`，`index.html` 之类也只是普通文件。
  - 写入：`uploads/` 被换成指向外部的链接时，上传和线程附件不会写出资料库；已存在的目标是链接则拒绝；点开头的段（`.env`、`.tmp/…`、`.cache/…`）拒绝并返回 400（点目录归线程和工具）。
- 响应码：路径无效 → 400，不存在/是文件夹/特殊文件 → 404。`DELETE …/library/file` 因此不删文件夹；删文件夹走单独的 `DELETE …/library/folder`（见“刷新与删除文件夹”）。

### 残余风险（已知，接受）

检查之间的窗口里，有资料库写权限的一方可以把某一级换成**指向资料库内部**的链接。`os.Root` 保证这仍出不去资料库，最坏是读到同一资料库里的另一个文件（如别的线程的 `.tmp`）；并且需要已经能写这个资料库。`ReadDir` 的条目信息也都用 `root.Lstat` 取，不走路径。Windows 上 `Root` 另外拒绝保留设备名；Linux 上反斜杠只是普通文件名字符。

### 测试

`library_tree_test.go`：符号链接（绝对/相对/指回库内/目录）、`..` 与编码变体、NUL、绝对路径、Windows 风格路径、大小写、竞态（并发把文件和目录在“普通”与“指向库外的链接”之间来回替换，内容永远不含库外数据；朴素的 `os.ReadFile(路径)` 实现会被这个测试抓到）、写入不穿透链接。`library_archive_test.go`（zip）：恰好在/超过文件数与字节上限、嵌套文件夹与跨文件求和、点开头与符号链接被跳过、条目名安全、路径越界被拒、内容往返、计数后文件变大或被换成链接。`server/library_tree_test.go`：HTTP 层的编码路径、响应头与 Range、`index.html`、非 ASCII 文件名、上传不跟随链接、附件下载拒绝链接。

## 文件夹下载为 zip

文件夹行的行内操作里有“下载为 zip”。资料库根没有行，所以界面上不提供根的下载（后端允许，见下）；决定是不为根做特殊处理，只靠上限。

### 接口

`GET /projects/:id/library/archive?path=<folder>`（`path` 为空是资料库根）。

- **格式只有 zip**，没有 tar.gz。
- **上限（2026-11 从 10 MB / 100 放宽）**：解压后总大小不超过 40 MB，文件数不超过 200。常量是 `project.MaxArchiveFiles` / `project.MaxArchiveBytes`（`internal/project/library_archive.go`），改这里即可。**恰好等于上限允许，多 1 个文件或多 1 字节就拒绝。**
- 先预扫描（`Layout.OpenLibraryArchive`）：数文件、累加大小，**一旦超过任一上限就停止**（所以大目录不会被整棵遍历），然后在发送任何内容之前返回错误。超限是 **413**，消息说明是文件数还是大小以及上限，例如 `this folder has more than 200 files (a zip download is limited to 200 files and 40 MB)`；因为提前停止，消息不含实际总数。错误体仍是 `{"error": "..."}`，前端直接把它当 toast 显示。
- 通过后用 `archive/zip` 直接写入响应（`LibraryArchive.Stream`），不落临时文件。头：`Content-Type: application/zip`、`Content-Disposition: attachment; filename="<文件夹名>.zip"`（根为 `library.zip`；非 ASCII 名由 `mime.FormatMediaType` 编成 `filename*`）、`X-Content-Type-Options: nosniff`。
- 文件夹里没有可下载的文件（只有空文件夹、隐藏项或链接）：**400** `this folder has no files to download`，而不是静默给一个空 zip。
- 其余错误码与目录树一致：路径越界/隐藏/符号链接/不是文件夹 → 400，不存在 → 404。

### 策略（与文件下载同一套，走同一个 `os.Root`）

- 请求路径经 `cleanLibraryRel` + `noLibrarySymlinks`，与 `ListLibraryDir` 完全一样。
- 遍历时跳过：以 `.` 开头的条目（`.tmp` 等）、符号链接（包括指回库内的）、非普通文件（FIFO、设备）。每个条目都用 `root.Lstat` 判断，不走路径。不含空文件夹（只有文件才进 zip）。
- 条目名相对于所请求的文件夹，用正斜杠，来自实际目录项，所以不含 `..` 或绝对路径；含反斜杠或 NUL 的文件名被跳过（有的解压工具把反斜杠当分隔符，没法安全存放）。顺序按名字排序，输出稳定。
- 预扫描与发送之间文件可能变化：发送时重新 `Lstat`、打开并用 `os.SameFile` 确认仍是计数时的那个普通文件（被换成链接则跳过），并且每个文件最多读取计数时的大小，所以 zip 不会超出已检查的上限。
- 发送已开始后出错：响应头已发出，正常结束会让客户端把截断的 zip 当成功。所以处理函数直接关闭连接（`Hijack` 后 `Close`），下载失败而不是得到一份残缺文件。（`panic(http.ErrAbortHandler)` 也能做到，但 `gin.Recovery` 会吞掉它。）这条路径没有自动化测试：测试里造不出写入中途失败。

### 前端

`Library.tsx` 的文件下载和 zip 下载共用 `save(url, filename)`：经 `apiFetch`（宿主认证照常），失败时把服务器的 `error` 当 toast（`useNotify`），成功则用 blob 触发保存；文件名为 `<文件夹名>.zip`。文案 `library.downloadZip`（en / zh）。上限放宽到 40 MB 后整份读成 blob 仍在可接受范围；若以后继续放宽，需要改成直接的浏览器下载。

### 没做

- 根目录的入口（根没有行）。
- tar.gz；包含空文件夹；进度显示。
- 上限可配置（目前是常量）。

## 整棵树搜索（2026-12-01）

**问题。** 2026-11-26 的搜索只在**已加载**的层上做前端过滤（见上节“搜索”）：没展开的文件夹里的文件搜不到。要搜整棵树，直觉是“一次性把整棵树加载进来再前端过滤”——先量化这一步的代价，再决定。

### 量化（代表性合成库；真实项目库当前都很小，≤5 个文件，不代表目标场景）

“目标场景”是跑了很久、线程产出很多的项目。用 `script`（在临时目录造）生成三档，形状贴近真实：`uploads/` 平铺、`outputs/<run>/…` 每 run 一目录几张表、一个 `outputs/bulk/` 平铺 2000 个文件压单目录、`.tmp/<thread>/` 若干：

| 库 | 目录数（含根） | 文件数 | 总大小 | 单目录最多条目 | 最大深度 |
|---|---|---|---|---|---|
| small | 89 | 383 | 3.7 MB | 125 | 3 |
| mid | 794 | 5755 | 38.5 MB | 2000 | 3 |
| large | 3099 | 17056 | 154 MB | 5000 | 3 |

- **一次全量加载 = 每个目录一个 `GET …/library/tree?path=` 请求**：small/mid/large 分别是 **89 / 794 / 3099 个请求**；返回的 entries JSON 合计 **0.08 / 1.09 / 3.43 MB**。
- **前端过滤+排序耗时**（node 里跑 `matchesQuery` + `sortLibraryEntries` 原函数）：5000 条 **5.7 ms**、20000 条 **24 ms**。

结论很清楚：**瓶颈不是过滤**（两万条也只要二十几毫秒），而是**请求数**（几千个 HTTP 往返，逐个目录、串行展开）和**渲染几千行 DOM**。所以“全加载后再过滤”在中等库上就会卡在 I/O 和渲染上，与文件总量关系不大、与目录数正相关——这正是这个方案要避开的。

### 方案对比

| 方案 | 延迟 | CPU/IO | 内存 | 实现代价 | 失效/一致性风险 |
|---|---|---|---|---|---|
| **A. 服务端搜索**（`GET …/library/search`，后端递归遍历） | 一次往返；遍历整棵树，mid/large 上 ~10–40 ms（见 benchmark），命中即返回首页 | 每次查询重走一遍目录树（readdir+lstat 每个条目）；受 visited 上限与超时约束 | 只收集命中（≤数千条），与库大小弱相关 | 中：一个遍历函数 + 一个 handler + 限流/超时/排序 | **无**：文件系统即真相，线程直接写文件也立刻可见 |
| B. 前端按需全量加载（树小于阈值才一次拉全、前端过滤） | 阈值内一次性拉完很慢（=目录数个请求）；阈值外回退 | 目录数个请求 + 前端 O(n) 过滤；字节不大但往返多 | 整棵树的 entries 常驻前端（万级对象） | 低：复用现有 tree 接口循环拉 | 每次进页面/刷新全量重拉；大库直接放弃；无一致性问题但**规模天花板低** |
| C. 旁路索引（SQLite 表 / sidecar JSON） | 查询最快（索引命中，亚毫秒到几毫秒） | 写入时维护（每条新增/删除/改名都更新），后台重建全量 | 索引本身可常驻 | **高**：schema、增量钩子、全量重建、迁移 | **高**：线程直接写文件绕过所有写入路径，索引立刻与实际文件不一致；需要 fsnotify 或定期重建才可信；删除/改名/跨目录移动都要处理 |
| D. 外部工具（`fd` / `rg --files` / OS 索引如 Spotlight、Windows Search） | 进程启动 + 遍历；`rg --files` 快 | 启动子进程、扫盘 | 子进程 | 中：依赖外部二进制或平台 API | 依赖运行环境有该工具/索引；跨平台不一致；与 `os.Root` 的访问策略（不跟随符号链接、隐藏目录）要对齐，容易越权读到库外 |

### 推荐：A（服务端搜索），并用 B 的关键洞察约束实现

理由：库是“文件系统即真相、线程随时写入”，**只有每次现遍历才不会和磁盘不一致**——这是 A 相对 C 的决定性优势；而 B 说明该省的正是**请求数**：A 把“每目录一请求”压成“每次搜索一请求”，且遍历是本地 readdir，mid/large 也在几十毫秒内。代价用**上限与超时**兜底：限制遍历条目数、深度、命中数，超过就截断并告诉前端（`truncated`），绝不让一次查询拖垮进程。前端默认搜整棵树（A）；保留“仅当前视图”= 在已加载层上做原来的前端过滤（B 的退化形态，零请求、即时），作为快速选项。

**为什么不能简单全加载：** 全加载的成本 ≈ 目录数，而不是文件数/字节数——large 库只有 3.4 MB / 20k 条 entries，却要 3099 个请求，逐个展开、串行返回、再渲染几千行；mid（近 800 目录）已明显卡顿。前端过滤本身只要 ~24 ms，所以真正的代价在 I/O 往返和渲染，全加载等于把这两项按目录数放大。

**搜索的成本上限（A）：** 单次查询在最坏情况下遍历整棵库，但被三道上限截断——访问条目上限（`MaxSearchVisited`）、深度上限（`MaxSearchDepth`）、收集命中上限（`MaxSearchCollected`），外加 3 s 超时。超限即返回已有结果 + `truncated=true`，前端提示“仅显示前 N 条/结果可能不完整”。因此单次成本有硬上限，不随库无限增长。

**未来若要索引（触发条件）：** 只有当“单次遍历”成为瓶颈时才值得上 C，即：库规模到**十万级条目或单目录上万条目**，遍历已稳定超过数百毫秒、且用户高频搜索；或需要跨项目/内容搜索。届时还要先解决一致性问题（fsnotify 监听 + 重建兜底），否则不如现遍历。

## 搜索后定位与打开（2026-12-17）

**问题。** 用户反馈“搜索后会自动展开掉，不能直接查看”：整树搜索点一条命中会清空搜索、重新挂载目录树（根目录再请求一次、先闪一下加载）、把沿途文件夹写进记住的展开状态，然后才定位到行——想看文件还要再点一次；“当前目录”过滤会把有命中的文件夹写进记住的展开状态，清空搜索后树被撑开，回不到原来的样子；定位到的行只有键盘焦点框，鼠标操作后看不出是哪一行。

**改成：**

- **命中直接打开。** 整树搜索里点文件命中：可预览的直接打开预览，搜索结果保留（看下一个只要再点一下）；不可预览的文件和链接在树中定位。点文件夹命中：在树中定位并展开它。文件命中行尾有“在目录树中定位”按钮（悬停/聚焦显示，触屏常显）。
- **树在搜索结果下保持挂载**（只是隐藏），定位不需要重新加载，树保持原样。
- **过滤时的展开不写入记忆。** “当前目录”过滤时，有命中的已加载文件夹在显示上展开（`LazyTree` 内部计算），不调用 `onExpandedChange`；过滤中手动收起的文件夹记在组件内，清空过滤后忘掉。清空搜索，树回到用户自己的展开状态。
- **选中高亮。** `LazyTree` 记住最后打开或定位的行，`aria-selected` + `action.selected` 背景。
- **从外部定位**：`Library` 的 `focus={path, n}` 展开沿途文件夹、定位并选中，可预览的文件随即打开预览；沿途某个已加载的文件夹里没有下一级时提示“资料库中没有该文件”。聊天里的资料库路径就走这里（见 chat-references.md “Library files”）：`ProjectPage` 打开 Library 浮动窗口（Overview 停靠在侧边时也一样），关闭窗口时清掉 focus。

## 刷新与删除文件夹（2026-12-20）

用户：“文件库，增加刷新和目录删除的功能（需要二次确认）”“各级目录都要支持单独刷新列表，其实就是 tree item 多了 Action”。

### 刷新

- **头部**一个刷新图标按钮（与排序、添加文件同一行，带 tooltip），资料库和项目文件页都有：重新请求整棵已加载的树（以及正在显示的整树搜索结果）。按钮在进行中换成小转圈并禁用；树不卸载、不回到整页加载态。
- **每个文件夹行**的行内操作多一个“刷新此文件夹”：只重新请求这一层和它下面已加载的层。刷新期间这一行的文件夹图标换成小转圈。没打开过的文件夹也可以刷新（相当于预取这一层）。
- 实现在 `LazyTree` 的 `handle`（`LazyTreeHandle.refresh(path)`）：**自上而下**——先列这一层，再只列它仍然包含的已加载子文件夹；已经不在的子文件夹直接从树里拿掉，不为它发一个注定 404 的请求。展开状态和选中行在路径仍存在时保留；消失的路径从记住的展开状态里清掉。

### 删除文件夹

- **入口**：文件夹行的行内操作（与文件行的删除同一个图标、同一种 `IconButton`），复用已有的行内操作而不是另做菜单。`.tmp` 根没有这个按钮（服务器也拒绝）。
- **二次确认 = 输入文件夹名**，沿用删除项目的 `DeleteProjectDialog` 模式（`DeleteFolderDialog.tsx`）：对话框写出文件夹名和路径、服务器统计的**文件数、子文件夹数、总大小**（统计提前停止时注明“只多不少”）、“从磁盘删除，无法撤销”，以及“符号链接只删链接本身”。删除按钮（已有的 `color="error"` contained 样式，无新增颜色）在输入与磁盘上的名字一致前一直禁用。要输入的是**磁盘名**（路径最后一段），不是树里显示的名字：`.tmp/<thread>` 显示线程标题，但确认的是线程 id。选“输入名字”而不是“再点一次”：删除不可撤销、可能很大，输入名字的摩擦与后果相称，并且和删除项目一致。
- **成功后就地移除**：`LazyTreeHandle.remove(path)` 从父层拿掉这一行，丢掉它下面已加载的层和展开记忆，不重新请求整棵树。

### 接口

- `GET /projects/:id/library/folder?path=` → `{path, files, folders, bytes, truncated}`。`files` 计入普通文件、符号链接（链接本身）和特殊文件；`bytes` 只累加普通文件；遍历全程 `root.Lstat`，不跟随链接。最多数 `MaxFolderSummaryEntries`（20 万）个条目、3 s 超时，超过则 `truncated=true`。
- `DELETE /projects/:id/library/folder?path=`，body `{confirm_name}`：名字须等于路径最后一段（服务器再核对一次，前端之外的误调用也删不掉）。成功 200，日志 `library folder deleted`（project、path、客户端 IP）；被拒或失败记一条 warn。
- 两个路由与其他资料库路由同一组、同样先 `h.project(c)`（未知项目 404），认证由宿主对整组生效。

### 安全（`internal/project/library_folder.go`）

- 词法：先拒绝看起来是绝对路径的输入（开头 `/`、`filepath.IsAbs`、盘符）——比读取更严格，读取会把开头的 `/` 去掉；再走 `cleanLibraryRel`（拒绝 `..`、`.`、空段、NUL、`IsLocal` 不通过）。
- 拒绝资料库根（空路径）和 `.tmp` 根（所有线程的 TMPDIR 都在下面）。`.tmp/<thread>`、`.cache` 等可以删。
- `noLibrarySymlinks`：路径上任何一级（含文件夹本身）是符号链接都拒绝，包括指回库内的链接；最后一级必须是真正的目录（文件 → 400 `not a directory`）。
- 删除用 `os.Root.RemoveAll`：在根内解析、不跟随链接——文件夹里的链接只删链接本身，目标不动；检查之后某一级被换成指向库外的链接，`os.Root` 也出不去。残余风险同“文件访问”一节：换成指向**库内**的链接，最坏删到同一资料库里的另一个文件夹，且需要已有资料库写权限。
- 并发：同一文件夹同时删多次，每次要么成功要么 404（`RemoveAll` 对已不存在的路径返回成功），不会报别的错。删除中有写入方不断重建子目录时，删除可能失败（`directory not empty`），但不会越出链接。
- 测试：`library_folder_test.go`（`..` 与编码变体、绝对路径、NUL、根与 `.tmp`、指向库外/库内的链接及经过链接的路径、确认名、只删链接不删目标、另一个项目、并发删除、删除中把文件夹及其子目录反复换成库外链接 30 轮）；`server/library_folder_test.go`（HTTP 层：同样的拒绝、未知项目 404、确认名、并发 DELETE 只有 200/404、另一个项目不受影响）；前端 `LazyTree.handle.test.tsx`、`DeleteFolderDialog.test.tsx`、`Library.test.tsx`。

## 没做

- 把 SVG 渲染成图片；预览视频、音频、Office 文档；图片缩放；Markdown 的源码/渲染切换；预加载相邻图片。
- 在某个文件夹里上传（上传仍进资料库根）。
- 索引方案（C）与外部工具（D）未实现，见上节推荐与触发条件。
