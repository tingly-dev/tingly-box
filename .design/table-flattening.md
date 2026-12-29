# 表格扁平化：去掉"卡里的卡"（提案，待讨论）

状态：**已实现**（2026-12-29：AI keys 页先做；用户看图确认后继续做完全部页面，PR #3461）。依据：#3459 的表格 token（`packages/ui/src/theme/table.ts`）已经把表格的尺寸、头部条、空状态收成 token；这份稿子只讨论**表格外面的卡片层数**。

已定的前提不变：用户喜欢卡片嵌套（`visual-system.md` §5 决定 6），**非表格**的卡片嵌套（页面卡片里的规则卡、路由节点卡、统计卡等）一律保留；颜色走 R5 守卫、字体 Inter、安静统一的风格。这里只针对"表格外面再套一层带边框和 20px 内边距的卡片，里面再套一层 `tableFrameSx` 的边框"这种结构。

现状截图（左列 before）与建议态（右列 after）是真实页面在浏览器里用 CSS 覆写模拟的（en / light，mock 数据，1440×900），不是最终实现。

## 1. 问题

现在的表格分两种：

- **已经是"卡片即表格"**（一层）：仪表盘的 Usage by Model、Requests、用量 roster 与明细，Bots 的每个 bot 卡，Projects 的用量卡。表格直接铺满卡片，行 hover 顶到卡片边缘，头部条和表格同宽。
- **卡里再套一层表格边框**（两层）：凭证（AI keys / System / Tools）、Team keys、Guardrails 历史、虚拟模型、日志。外层卡片有 20–24px 内边距和边框，里面的表格又有一圈 12px 圆角边框。

两层带来的具体问题（从截图量出来的）：

1. **双框**：同一张表外面两道 1px 边框，间距 20–24px、圆角一样，底部形成"卡里一个盒子"。凭证页、Team keys 一张页面能看到 3–4 个这样的双框。
2. **两级内缩吃掉宽度**：外卡内边距 20 + 内框边线 + 单元格 12 → 表格内容比"卡片即表格"少左右各约 20px（共 40px）。Requests / roster 这类宽表本来就要横向滚动；手机外壳下内容区 324px，40px 很明显。
3. **行交互被内框截断**：行 hover / 选中底色停在里层边框，外层卡片里留出一圈白边，读起来不像一个整行的列表；卡片即表格时行底色铺到卡片边。
4. **标题、表头、第一列三个左边缘**（凭证 before）：`OAuth` 标题在 x=333，内框在 333，表头文字在 350，第一列图标在 348。卡片即表格只有"头部条 20px"和"单元格 12px"两条边。
5. **头部不一致**：仪表盘用 `tableHeaderBarSx`（56px），凭证用 `SectionTitle`（标题 + 计数）贴在卡片内边距上，虚拟模型 / 护栏 / 日志用 `UnifiedCard` 的标题（内边距 24，标题 16–20px），同一个"表格标题"已经有四种位置和字号。
6. **滚动条/粘性表头被内框框住**：日志表格的滚动区和边框都是里层盒子，粘性表头贴里层盒子的顶；贴外层卡片时更自然，也少一层圆角裁剪。

## 2. 现状盘点

| 页面 | 现在的层级（页面 → 外卡 → 表框） | 标题 / 过滤 / 操作的位置 | 嵌套是否合理 |
|---|---|---|---|
| 仪表盘 — Usage by Model | 页面 → `tableCardSx`（表即卡） | `tableHeaderBarSx`：标题左 | 已经是目标形态 |
| 仪表盘 — Requests | 页面 → `tableCardSx` | 头部条：标题 + 总数左，状态筛选（All/Success/Error）右；分页在卡底 | 已是目标形态 |
| 仪表盘 — 用量 roster / 明细 | 统计卡一行 → 两个 `tableCardSx` | 头部条：搜索右；明细卡：标题 + View requests | 已是目标形态 |
| 日志 | 页面 → `UnifiedCard`（内边距 24）→ 圆角框（`radius.row`）内 table | 卡标题 "Logs" + Debug 开关；页签（Model / HTTP requests）和过滤条在卡片里、内框外 | 外卡有理由（页签 + 工具栏 + 右侧详情 SplitView 共享）；**内框多余** |
| 凭证 — AI keys | PageHeader → `Surface`（内边距 20）→ 2 个分区（`SectionTitle` + `tableFrameSx`） | 分区标题 + 计数贴内边距；全局排序 / 视图切换 / Connect AI 在页头 | 外卡承担"OAuth + API Keys 是一组"的分组；内框多余 |
| 凭证 — System | PageHeader → `Surface` → 3 个分区（Access tokens / Sharing keys / Remote hosts） | 同上，3 个分区标题 | 同上 |
| 凭证 — Tools | PageHeader → `Surface` → 分区 + 表 | 同上 | 同上 |
| Team keys | PageHeader → Alert → `Surface`（内边距 20）→ 每队一块（标题行 + `tableFrameSx`） | 每队标题行：队名、slug、计数、Open Team、Create Token；在 `Surface` 内 | 外卡承担"所有队在一组"；每队自带标题和操作，本身就像一个卡片头 |
| 虚拟模型 | PageHeader → `UnifiedCard`（标题 + 内边距 24）→ `tableFrameSx` + 底部说明 | 标题 "Virtual Models (4)"；说明在表下 | 外卡只装了这一张表和一行说明 |
| 护栏历史 | PageHeader → `UnifiedCard`（标题 "Events (N)"，内边距 24）→ 过滤条 → `tableFrameSx` | 标题；两行过滤（Verdict / Time）在卡片内、内框上方 | 外卡有理由（标题 + 过滤 + 表共享）；内框多余 |
| Bots | PageHeader → PlatformPicker → 每个 bot 一张卡（卡头 + 表格直接铺在卡面） | bot 卡头：开关、平台、别名、操作；表紧跟其后 | 已经是"合并"形态；卡里还有 Notify 设置等非表格内容，属于选项 C |
| Projects 用量 | 设置对话框（Paper）→ `UsageCard`（`tableCardSx` + 头部条） | 头部条：标题 + 计数 | 已是目标形态 |

## 3. 选项

### A. 彻底扁平：页面 → 一行标题 + 带框表格（不再有外卡）
- 做法：`PageHeader` 下直接是"标题行 + `tableFrameSx` 表"。
- 优点：最少的边框、最大宽度；像 VS Code / Linear 的设置列表。
- 缺点：页面底色是浅灰，表格仍然是白底带框的一张"卡"，只是少了分组语义；凭证的 OAuth + API Keys、Team keys 的多队会散成互不相干的块；和仪表盘/Projects 现有的"卡片即表格"不统一；也偏离用户"喜欢卡片"的偏好。

### B. 合并两层：卡片即表格（`tableCardSx` + `tableHeaderBarSx`）— **推荐默认**
- 做法：一张表 = 一张 `tableCardSx`；标题、计数、操作进 `tableHeaderBarSx`（已经是 56px 的 token）；表格铺满到卡片边；额外内容（说明、过滤条）作为卡内一条带内边距的工具栏/页脚行。
- 优点：只有一道边框、一个 12px 圆角；表格拿到全部宽度；行 hover / 选中铺到边缘；与仪表盘、Bots、Projects 用量已经在用的形态一致，**纯 token 级改动**（`tableCardSx`、`tableHeaderBarSx`、`tableTitleSx`、`tableEmptySx` 已有）；"还是卡片"，不违背卡片嵌套的偏好——嵌套的是内容卡，表格不再假装是一张内容卡。
- 缺点：一个外卡里装多张表的页面（凭证、Team keys）要改成"每个分区/每队一张卡"（见下）；卡片之间用 16–24px 间距代替分隔线。

### C. 只保留有共享内容的卡，卡内表格铺满
- 做法：外卡只在"表格和别的内容共享一张卡"时保留（日志的页签 + SplitView、Guardrails 的过滤、Bots 的 bot 设置）；但**去掉卡的 20px 内边距和里层表框**：标题走头部条，过滤/说明走卡内带内边距的一行，表格铺到卡边，分区之间用分隔线。
- 优点：保留页面原有的分组（凭证是一张 "AI keys" 卡、Team keys 是一张 "Team keys" 卡）；单边框；适合"一张卡里好几组同质列表"的信息架构。
- 缺点：需要在 token 里多一个"卡内分区"的形态（分区标题行 + 全宽表 + 分隔线），比 B 多一套规则；凭证 / Team keys 用 C 时卡会很长，长列表滚动时标题是否粘性也要再定。

### D. 保持现状，只把内框变浅
- 做法：`tableFrameSx` 在里面改成更淡的边（例如 `divider` 降透明度）或去掉圆角。
- 优点：改动最小。
- 缺点：双框、两级内缩、行底色被截断、左边缘不齐一个都没解决，只是把问题变淡。

## 4. 按页面的推荐与优先级

统一原则：**一张列表 = 一张表卡（B）**；只有"表和非表格内容共享一张卡"时才用 C（Bots 已经是这样）。凭证和 Team keys 的多分组按"每组一张表卡"落地，而不是塞进一张长卡。

| 优先级 | 页面 | 选择 | 理由 / 改法 |
|---|---|---|---|
| 1 | 凭证 — AI keys | B：`Surface` → 两个 `tableCardSx`（OAuth / API Keys） | 访问最多、每页 2 张双框表；分区标题（+计数）进头部条，表格铺满。System（3 张）和 Tools 同一改法 |
| 1 | 凭证 — System / Tools | 同上 | 同上 |
| 2 | 护栏历史 | B：`UnifiedCard` → `tableCardSx` + 头部条（Events (N)）+ 过滤条做成卡内一行带下边线 | 过滤属于表，但不需要另起一层边框 |
| 3 | Team keys | B：每队一张 `tableCardSx`，队名行就是头部条（队名、slug、计数、Open Team、Create Token），没有钥匙的队仍是同一张卡的一行说明 | 一页 3–4 个双框；每队本来就有完整的"头 + 操作"，就是一则卡片 |
| 4 | 日志 | C（外卡保留）：`UnifiedCard` 内边距归零，标题走 `tableHeaderBarSx`，页签和工具栏保留；**去掉里层圆角框**（无边框、无圆角，表格直接铺在卡面） | 页签、工具栏、SplitView 都在这一张卡里，外卡有功能理由；只需要合并里层 |
| 5 | 虚拟模型 | B：`UnifiedCard` → `tableCardSx` + 头部条；说明文字改成卡片页脚（`px 2.5 / py 1.5`，上边线 `divider`） | 外卡只装了表 + 一句说明 |
| — | 仪表盘三张表、Bots、Projects 用量 | 不改 | 已经是 B / C 的形态，作为参照 |

实现时在 `theme/table.ts` 只补两处 token：`tableToolbarSx`（卡内过滤/工具行：`px 2.5`、`py 1.5`、下边线 `divider`）和 `tableFooterSx`（卡内说明行：`px 2.5`、`py 1.5`、上边线 `divider`）。`tableFrameSx` 保留，只在"带框表格嵌在有其他内容的卡里"时用（目前 Bots 用的是无框合并形态，所以实际上会退为备用规则）。`visual-system.md` 规则 8 和决定 6 同步改写：卡片嵌套照旧，表格总是以 `tableCardSx` 出现。

## 5. 前后对比（en / light，1440×900）

### 凭证 — AI keys（选项 B）
`Surface` 去边框和内边距，每个分区成为一张 `tableCardSx`，分区标题进 56px 头部条，内框去掉。

Before:
![credentials before](table-flattening/credentials-before.png)
After:
![credentials after](table-flattening/credentials-after.png)

### Team keys（选项 B）
每队一张 `tableCardSx`，队名行变成头部条。

Before:
![team keys before](table-flattening/team-keys-before.png)
After:
![team keys after](table-flattening/team-keys-after.png)

### Guardrails 历史（选项 B）
`UnifiedCard` 换成 `tableCardSx`，标题进头部条，过滤条成为卡内一行。

Before:
![guardrails before](table-flattening/guardrails-history-before.png)
After:
![guardrails after](table-flattening/guardrails-history-after.png)

### 虚拟模型（选项 B）
标题进头部条，说明变成页脚。

Before:
![virtual models before](table-flattening/virtual-models-before.png)
After:
![virtual models after](table-flattening/virtual-models-after.png)

### 日志（选项 C，外卡保留）
外卡不变，内边距归零，标题进头部条，页签/工具栏保留，去掉里层圆角框。

Before:
![logs before](table-flattening/logs-before.png)
After:
![logs after](table-flattening/logs-after.png)

## 7. 实现进度（全部完成，PR #3461）

- **凭证 — AI keys**：`Surface` → 两张 `tableCardSx`（OAuth / API Keys），分区标题 + 计数进 `tableHeaderBarSx`；`OAuthTable` / `ApiKeyTable` 去掉 `tableFrameSx`（保留 `containerType: inline-size`）。
- **凭证 — System / Tools**：`Surface` → 每组一张 `tableCardSx`，同样的头部条；`CredentialsKindPage` 去掉 `tableFrameSx`。
- **护栏历史**：`UnifiedCard` → `tableCardSx` + 头部条（`Events (N)`）+ `tableToolbarSx` 过滤行，去掉 `tableFrameSx`。
- **Team keys**：`Surface` → 每队一张 `tableCardSx`，队名行成为头部条；`SharingKeysTable` 去掉 `tableFrameSx`；空队同一张卡的一行说明（`px 2.5 / py 1.5`）。
- **日志（选项 C）**：`UnifiedCard` → `tableCardSx`（`height: calc(100vh - 48px)`，纵向 flex），标题进头部条；`LogExplorer` / `AILogViewer` / `SystemLogViewer` 去掉内层圆角框，工具栏改用 `tableToolbarSx`，页签、工具栏、表格都铺到卡边；SplitView 详情面板保留自己的圆角边框。
- **虚拟模型**：`UnifiedCard` → `tableCardSx` + 头部条，说明改页脚 `tableFooterSx`；`VirtualModelsTable` 去掉 `tableFrameSx`。
- **token**：`theme/table.ts` 新增 `tableToolbarSx`、`tableFooterSx`；`tableCardSx` 自带"末行去下边线"。
- 不改：仪表盘三张表、Bots、Projects 用量（已是目标形态）。

## 6. 需要你决定

1. **默认形态选 B 吗**（一张列表 = 一张 `tableCardSx`，标题进头部条），还是更想要 C（保留凭证、Team keys 那种"一张大卡里分几组"的分组卡，只是去掉里层边框）？推荐 B，和仪表盘 / Projects 用量一致。
2. **凭证的 OAuth 与 API Keys**：分两张卡（B，推荐），还是留一张卡两个分区用分隔线（C）？
3. **Team keys**：每队一张卡（B，推荐），还是一张 "Team keys" 卡里按队分区（C）？
4. **日志**：保留外卡（页签和 SplitView 需要），只去掉里层圆角框（推荐）；还是也把页签挪到页面上、整张卡换掉？
5. **优先级**是否按 §4 的表（凭证 → 护栏历史 → Team keys → 日志 → 虚拟模型）？确认后按这个顺序拆 PR，全部是 `theme/table.ts` token 级别的改动，不碰非表格的卡片嵌套。
