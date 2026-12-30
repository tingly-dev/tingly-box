# 视觉规范与整体升级 — 审计、目标规范、分步计划

> 状态：**第一轮已合并（#2518–#2527，2026-11-13）；第二轮见 §6**。本文不含代码改动。决定见 §5。
>
> 衔接：[`ui-redesign.md`](./ui-redesign.md) 把视觉列为最后一层（P5「在现有主题系统上统一 token、密度、字号」），信息架构与导航那几层已落地，现在轮到这一层。方向沿用 [`projects-visual.md`](./projects-visual.md)（Projects 已定的「安静工作台」语言），把它推广到整个 Tingly Box。判断标准见 [`ux-principles.md`](./ux-principles.md) P9；[`ux-review.md`](./ux-review.md) 的 D3/D5/E1/F3/F4 是本文的一部分个案。
>
> 证据：mock 模式 1440×900 截图（light / dark，另有 sunlit / claude / ds 各两页），以及 2026-11-12 `main`（d566a330a）上的代码统计。截图随第一个实施 PR 一起放进描述。

> Lint 守卫总表与 token 对照表：[`token-lint.md`](./token-lint.md)。

## 0. 结论先行

1. **先定规范，再整体升级。** 现在的问题不是某一页难看，而是没有一套能约束所有页面的规则：同一件事（选中、状态、卡片、标题）在每页各写一遍。先把规范写下来、落成主题里的 token 和少量组件，再一页页迁移；顺序反过来只会多一套新的不一致。
2. **规范收在一个地方。** 现在 5 套主题各自手写约 25 个 MUI 组件的覆盖（约 460 个颜色字面量），改一处视觉要改 5 遍。先把主题改为「语义 token → 一个组件工厂」，不改外观；之后任何视觉调整都只改 token。
3. **方向：安静、统一的工作台。** 中性的底，主体（规则、凭证、会话）当视觉锚点；颜色只放在标记（点、图标）上，文字保持中性。导航（rail + 侧栏）**保留现在的实心强调色**选中，品牌蓝的其余用途收到每个区域唯一的主操作上。Projects 页已经按这个方向收过一轮，是现成的参照。
4. **重点是统一，不是换风格。** 导航观感、密度保持不变；变化集中在：一套 token、字号层级、圆角 / 阴影、状态用色、页头和容器结构。
5. **每一步都是可单独合并的小 PR，带截图。** 下线 sunlit → token 重构（看不出变化）→ 字号 / 圆角 / 阴影 / 西文字体 → 选中与强调 → 状态与配色 → 页面骨架 → 去掉卡片套卡片 → 暗色修复 → claude / ds 预设 → lint 守门。

---

## 1. 现状审计

### 1.1 主题结构：同一套规则写了 5 遍

- `packages/ui/src/theme/` 有 5 套主题（light / dark / sunlit / claude / ds），每套都是 `palettes/<x>.ts` + `components/<x>.ts`。10 个文件里共约 **460 个十六进制 / rgba 字面量**（组件覆盖约 250 个，调色板约 210 个）。
- 每套主题都重写同一批组件：`MuiOutlinedInput`、`MuiButton`、`MuiCard`、`MuiMenu`、`MuiTooltip`、`MuiTabs`、`MuiDrawer`、`MuiDialog`…… 约 25 个，值是写死的颜色（如 light 的边框色 `#e2e8f0` 在组件文件里写了 6 次、主色 `#2563eb` 写了 5 次），而不是从 palette 推导。
- `index.ts` 用浅合并 `{...baseComponents, ...components}`：某个主题一旦覆盖 `MuiButton`，`base.ts` 里同名的规则整块失效。
- 死代码：5 个主题里都有 `MuiListItemButton` 的 `.nav-item-active` 规则，但没有任何组件用这个 class（侧栏选中样式实际在 `Sidebar.tsx` 里内联）。
- 后果：`theme.md` 里两次修复（DS 主色、禁用态）都要逐个主题改；本次任何视觉调整同样要 ×5。

### 1.2 字号与字重：小字太小，正文是灰色，层级太多

基于 `base.ts` 的 typography 和全仓统计：

| 问题 | 证据 |
|---|---|
| `caption` 只有 **10.4px**（`0.65rem`），却是第二常用的字体变体 | `variant="caption"` 407 处；侧栏栏目名、表单 label、元信息都落在 10–11px |
| `body1` / `body2` 默认颜色是 `text.secondary` | 正文整体发灰，靠每个调用处再写 `color: 'text.primary'` 拉回来 |
| `h6`（14px）与 `body1` 同字号，只靠字重区分 | 标题层级在 14px 上挤成一团 |
| 字重 5 档 | `600`×256、`500`×79、`700`×23、`bold`×8、`650`×7（主题标题也是 650） |
| 绕开 `fontSizes` 的字面量 | `13`、`15`、`0.875rem`、`1.05rem`、`0.9375rem`、`0.8125rem` 等仍有上百处 |
| 页面标题 22px / 650 | `PageHeader` 用 `h3`；Agent 页标题在 Linux 上又粗又宽（见 §1.8） |

### 1.3 选中与强调：蓝色太多，抢了主体

- 导航的实心选中（rail 当前项、侧栏当前行）是用户习惯的样式，**保留**（§5 决定 1）。问题不在它本身，而在页面里还有更多实心蓝和它抢：
- 一屏里有多个实心主按钮：工作区首页三个分区各一个（新建项目 / 新建工作目录 / 绑定聊天），加上导航两块，一屏 5 块实心蓝；Agent 页 Slots 的当前项、机器人页的能力标签也是实心蓝。
- 同一个「选中」有四种写法：rail 在 `ActivityBar.tsx` 内联实心蓝，侧栏行在 `Sidebar.tsx` 再内联一份（带给品牌图标垫白底、清 filter 的补丁），设置齿轮用 `action.selected` 浅底，`@tingly/ui` 的 `navRowSelectedSx` 是第四份（Projects 侧栏在用）。外观接近，实现各写各的，改一处漏三处。
- 主按钮是渐变（`buttonVariants.ts`），与其余扁平的控件不是一个时代。

### 1.4 颜色使用：状态色当装饰

- 机器人页（`features/bots/BotTable.tsx`）：每行一个绿色实心「On」徽标（和旁边的开关重复，即 ux-review F4），两个蓝色实心能力标签（像按钮，F3），刷新 / 编辑图标蓝色、删除图标红色——5 行就是 25 个彩色元素。
- Guardrails：「Blocked」「Masked」计数是红 / 橙实心徽标，与「Allow」的描边徽标不是一套。
- 凭证表：开关绿色、到期时间前的时钟也是绿色——「正常」不需要颜色。
- Projects 已经定下「颜色只给『需要你』（琥珀）和『失败』（红）」的预算；宿主页面没有这条规则。

### 1.5 结构：卡片套卡片，页头各写各的

- **卡片套卡片**：
  - 凭证页：`Surface`（带边框）→ 表格容器（带边框、圆角）→ 每行的操作按钮组（又一个描边框）。
  - Agent 页「模型规则」：外层卡片 → 每条规则一张卡片 → 每个路由节点一张卡片，三层边框。
  - 机器人页：外层卡片 → 灰底表头的表格。
  - 帮助页：每个折叠项都是一张独立的卡片。
- **页头不统一**：凭证、机器人、帮助、Guardrails 用 `PageHeader`（标题 + 副标题 + 分隔线）；Dashboard 没有标题，第一行就是筛选条；系统页没有页标题，每个分区自己是一张带大标题的卡片；Image 实验台的标题在卡片里面；Agent 页标题和状态挤在一行、没有分隔线。
- **内容宽度**：工作区首页居中限宽（约 1000px），其余页面铺满。
- **圆角三套**：`radius.ts` 定义了 12 / 8 / 6，但 `Surface` 和 `UnifiedCard` 用 `borderRadius: 2`（=16px），`MuiCard` 是 12，按钮和输入框 6，Chip 4；代码里 `borderRadius: 1`×107、`2`×89、`1.5`×39、`3`×21，用 `radius.*` 的只有 70 处。
- **阴影**：`MuiCard` 带阴影（工作区卡片看起来浮着），`Surface` / `UnifiedCard` 不带；调用处另有 62 个 `boxShadow` 字面量。

### 1.6 暗色模式

- **彩色品牌图标变成白块**：`BrandIcons.tsx` 在暗色下对彩色 logo 做 `grayscale(100%) brightness(1.6)`，有底色的 logo（Codex、WorkBuddy、微信、企业微信、Telegram）被压成白色方块 / 圆块，在 Agent 侧栏和机器人页最明显。
- 主内容区滚动条用 `grey.100 / grey.300`（`layout/styles.ts` 的 `mobileContentSx`），只适配亮色。
- 禁用的主按钮两种模式不一致：亮色下几乎看不见（Image 实验台「生成」），暗色下看起来像可点。

### 1.7 次要主题

- sunlit 的 `background.default` 是 `transparent`，paper 是半透明白，加一层渐变；ds 也有背景渐变。实际效果是 rail / 侧栏与内容区的底色关系每套主题都不同。
- 5 套主题意味着每个视觉改动都要验证 5 次；若没有 token 层，这个成本会一直存在。

### 1.8 字体（环境相关，需确认）

`fontSans` 里没有 Linux 上常见的字体（Inter / Noto Sans / Cantarell），在 Linux 和 WebKitGTK（Wails）下西文会落到 DejaVu Sans：字面宽、粗体很重。截图环境就是这种情况，所以截图里的粗重感有一部分来自字体；macOS / Windows 上会轻一些。是否打包一款西文字体是待定问题（§5）。

### 1.9 已经做对的部分（保留）

- `@tingly/ui` 已有 `fontSizes`、`radius`、`elevation`、`status.ts`（固定的状态色）、`nav.ts`（导航行几何）、`PageHeader` / `Surface` / `EmptyState`——基础件都在，问题是没被强制使用。
- Projects 包几乎没有颜色字面量（全包 1 个 hex），`fontSizes` 用得最多，状态语言已经定过一轮（`projects-visual.md`）。
- 路由图（规则 → 节点）是 Tingly Box 的辨识度，保留；本次只调它外面的容器和字体，不改图本身的表达。

---

## 2. 目标规范

规范只做两件事：**定 token**（数值），**定用法**（什么时候用什么）。数值落在 `@tingly/ui/theme`，用法写在这里并在 PR 评审中检查。

### 2.1 字号（基准 14px，只用 400 / 500 / 600 三档字重）

| Token | 尺寸 / 行高 / 字重 | 对应变体 | 用于 |
|---|---|---|---|
| page-title | 20 / 28 / 600 | `h3` | 页标题（`PageHeader`） |
| section-title | 16 / 24 / 600 | `h4` | 分区标题（「模型规则」「服务器状态」） |
| title | 14 / 20 / 600 | `h6` | 卡片标题、行标题 |
| body | 14 / 22 / 400，`text.primary` | `body1` | 正文 |
| body-sm | 13 / 20 / 400，`text.secondary` | `body2` | 次要正文、表格单元 |
| meta | 12 / 18 / 400，`text.secondary` | `caption` | 元信息、表单说明、表头 |
| micro | 11 / 16 / 500 | `overline` / 徽标 | 只用于徽标、计数、rail 标签 |
| code | 13，等宽 | — | URL、Key、命令、模型名 |

`fontSizes` 与上表同一套步进：`micro 11 / sm 12 / md 13 / base 14 / title 16 / lead 18 / heading 20 / display 24`，另有相对单位的 `inlineCode`（0.85em，行内代码）；旧别名 `xs`、`lg` 已删除（第二轮 R4）。图标尺寸取 `iconSize`（§2.5），不算字号。

这些步进被收成语义角色（pageTitle、cardTitle、caption、eyebrow、mono 等），见 [`text-roles.md`](./text-roles.md)。

### 2.2 颜色（语义 token，每套主题只填这一张表）

| Token | Light | Dark | 说明 |
|---|---|---|---|
| `bg.canvas` | 同 `bg.surface` | 同 `bg.surface` | 页面底。页面与卡片同色，靠卡片边框区分；由主题的 `body` 底色统一给出，各外壳和页面不自己铺底（ds 保留渐变底） |
| `bg.surface` | `#ffffff` | `#11141c` | 卡片、表格、对话框 |
| `bg.subtle` | `#f3f4f6` | `rgba(255,255,255,.04)` | 代码块、分段控件底、表头（可选） |
| `bg.raised` | `#ffffff` | `#181c26` | 菜单、弹层 |
| `border` | `#e6e8ec` | `rgba(255,255,255,.09)` | 唯一的常规边框色 |
| `border.strong` | `#d4d7dd` | `rgba(255,255,255,.18)` | 输入框、描边按钮 |
| `text.primary / secondary / tertiary` | `#111827 / #5b6472 / #9aa1ac` | `#f3f5f9 / .72 / .45` | 三档文字 |
| `accent` | `#2563eb` | `#3b82f6` | 主按钮、链接、焦点环 |
| `accent.soft` / `accent.ink` | `accent` 9% / `accent` | `accent` 18% / `#9ec1ff` | 内容区选中底 / 选中文字（导航不用，见 §2.4-2） |
| 状态色 | 沿用 `status.ts` 固定集 | 同左 | 只用在点和图标上 |

组件覆盖（`MuiButton`、`MuiOutlinedInput`、`MuiMenu`……）由一个 `createComponents(tokens)` 生成，主题文件里不再出现组件级颜色。

### 2.3 形状、阴影、间距

- 圆角三档：**12**（卡片、面板、对话框）、**8**（按钮、输入框、行、分段控件、Tab）、**6**（徽标、Chip、行内代码）；圆点用 50%。另有 `radius.mark`（2px）只给数据标记（热力图格子、裁切参考线），`radius.pill` 给胶囊、进度条和滚动条滑块；非 `sx` 场景（图表 tooltip、canvas、内联 style）用 `radiusPx` 的同名 px 值。`Surface` / `UnifiedCard` 从 16 收到 12，按钮和输入框从 6 改到 8，Chip 从 4 改到 6。
- 阴影：页面上的面一律平面 + 1px `border`；阴影只给浮层（菜单、弹出层、对话框、Tooltip），用 `elevation.ts` 的阶梯（flat / raised / floating / lifted / popover / overlay），卡片的内边距、外形和嵌套见 `card-tokens.md` · `section-card.md`。
- 间距：4px 网格；页面左右 24（md 以上）；分区之间 24；卡片内边距 20（窄屏 16）；表格行高 44–48；侧栏行几何沿用 `NAV_ROW_SX`（52px，两行文字）；Projects 侧栏的单行条目（项目、工作目录、IM）用 `NAV_ROW_COMPACT_SX`（32px），三类行同高，带副标题的行才会撑高。 数值与语义别名（`space.page`、`space.card` 等）及守卫见 `spacing-tokens.md`。
- 宽度：表格、路由图、看板铺满；表单和设置类页面正文限宽 960，标题行仍铺满。

### 2.4 用法规则

1. **一个区域一个实心主按钮。** 其余用描边或文字按钮。页头的主操作和分区里的主操作不同时出现。
2. **两种选中，各用一处。** 导航选中（rail、侧栏、Projects 侧栏）= **实心主色**，保持现状，收为一份 `navRowSelectedSx`（含品牌图标垫白底）。内容区选中（分段控件、Tab、可选列表行、筛选 Chip、Slots）= 浅底 + 主色文字（`accent.soft` + `accent.ink`）。实心主色只用于导航选中和主按钮。
3. **颜色只给标记，文字保持中性。** 状态 = 点或图标 + 中性文字。实心彩色徽标只用于「需要你处理」和「失败」的计数。「正常 / 已启用」不上色。
4. **危险操作不预先标红。** 行内的删除图标是中性色，悬停和确认弹窗里才是红色。
5. **保留卡片嵌套，不再去掉外层卡片。**（第二轮修订，见 §5 决定 6）页面 = 页头 + 卡片；页头是唯一不在卡片里的东西。卡片里再放带边框的卡片或表格是有意的设计（凭证页的外层卡片 + 带框表格、模型规则的外层卡片 + 每条规则一张卡 + 路由节点），不要压平；统一的是卡片本身的样子（圆角、边框、无阴影），不是层数。
6. **每页都有页头。** `PageHeader`（20/600 标题、可选副标题、右侧操作）。Dashboard（第一行是工具栏）与 Agent 页的页头是 `ux-review.md` 定下的方案，保持不动（§6）。
7. **不在调用处写颜色和字号。** 颜色用 palette / token，字号用变体或 `fontSizes`，圆角用 `radius`。主题目录（`packages/ui/src/theme/`、`src/theme/`）以外一律不许写 hex / rgba 颜色、圆角和 400/500/600 以外的字重，lint 直接拦下，没有存量基线；字号只有一个冻结的例外（Projects 详情 Markdown 标题，有测试钉着）。真正固定的颜色放进有名字的模块：品牌色 `brand.ts`、图表 / 热力图 / 二维码 `dataviz.ts`、路由图 `routeGraph.ts`、图片和暗色面上的遮罩 `overlay.ts`、阴影 `elevation.ts`、tint + 墨色的组合 `tone.ts`；画布包（`@tingly/vision`、`@tingly/mannequin`）各有一个自己的 `colors.ts`；mock 示例数据放 `src/mocks/`。
8. **表格即卡片。**（2026-12-29 修订，`.design/table-flattening.md`）表格默认以 `tableCardSx` 出现：卡片边框就是表格边框，标题、计数、过滤、说明各占卡内一条带内边距的横条（`tableHeaderBarSx` / `tableToolbarSx` / `tableFooterSx`），表格铺到卡片边缘——仪表盘、用量、日志、凭证、Team keys、护栏历史、虚拟模型、Projects 用量都是这种。表格和别的内容共享一张卡时（Bots 的 bot 卡：卡里还有设置）才保留外卡，表格直接铺在卡面；不在卡片里再套一层 `tableFrameSx` 内框。非表格的卡片嵌套（规则 5 / 决定 6）不变。 两种形状共用的尺寸与外壳 token 见 `table-tokens.md`（`tableCardSx`、`tableHeaderBarSx`、`tableCell`、`tableEmptySx`）。 响应式断点、容器查询档位与网格列数规则见 `responsive-tokens.md`（`theme/responsive.ts`）。

---

### 2.5 图标尺寸（`@tingly/ui/theme/iconSize`，全站已落地）

`iconSize = { xs: 14, sm: 16, md: 18, lg: 20, xl: 24, display: 32, hero: 48 }`，写法 `sx={{ fontSize: iconSize.sm }}`。七档，按用途选：

| 档 | px | 用途 |
|---|---|---|
| `xs` | 14 | 行内 / 数据附注：文字旁的小图标、复制 / 眼睛 / 时钟、展开箭头、徽标里的图标 |
| `sm` | 16 | 行内与表格里的操作图标、紧凑行、输入框内的装饰图标 |
| `md` | 18 | 操作图标（按钮、IconButton）、卡片折叠箭头；MUI `fontSize="small"` 即此档 |
| `lg` | 20 | 标题自带的图标、导航图标；MUI 不写尺寸的默认图标（原 24）即此档 |
| `xl` | 24 | 展示图标·小：Alert / 横幅 / 状态条里的图标、空状态色块（`pageState.emptyIconTile`）里的图标、节点上的加号 |
| `display` | 32 | 展示图标·中：对话框的状态图标、主图标 / hero mark、较小的空状态图标、图库悬停操作 |
| `hero` | 48 | 展示图标·大：空面板里的大图标、二维码授权成功标记 |

24 及以上是「展示图标」，单独成档，不再裸写字面数字。盘点前这一段有 11 个值（24 / 26 / 28 / 30 / 32 / 36 / 42 / 44 / 48 / 60 / 64），同类图标互不一致；归并规则：24 / 26 / 28 → `xl`，30 / 32 / 36 → `display`，42 / 44 / 48 / 60 / 64 → `hero`。**没有例外清单**：真正一次性的超大装饰图都应是 SVG 资源（`<img>` / `<svg>` 自带尺寸），不走图标 `fontSize`。MUI `fontSize="large"`（35）不再使用，需要大图标时写 `iconSize.display`。

MUI 的 `fontSize` 由主题接管（`theme/base.ts`）：`small` 20→18（md），默认 `medium` 24→20（lg），大号 Button 里的图标 22→20；所以 `fontSize="small"` 与不写尺寸的图标都落在阶梯上，不必逐个替换。

守卫：`scripts/check-style-literals.mjs` 的 `iconSize` 规则是 AST 扫描，**严格、无基线**，范围是整个前端（`src`、`packages/*`，含 Projects；`.ts` 与 `.tsx`）。会拦：多行 `sx`、`'& svg': { fontSize }` 选择器、`<Icon fontSize={N}>`、**任意大小的数字**（含 24+）、响应式 `fontSize: { xs: 16, sm: 20 }`、名字含 `icon` / `svg` 的共享 sx 对象（`const iconSx = { fontSize: 16 }`，`.ts` 里也算）、Tabler 图标的 `size={N}`。没有 14 以下的档，图标写 12 / 13 同样会报（现有站点没有这种图标；真需要时先在 `iconSize` 加档）。共享对象按名字结尾识别（`…Icon` / `…IconSx` / `…Svg`）。已知盲区：把数字放进变量再引用（`fontSize: SIZE`）、名字里不带 icon 的共享对象——这些写法不报，靠评审。

动效守卫的补充（`transition` 规则）：除了字面 `transition: '… 0.2s'` / `transitions.create` / `timeout={300}`，现在还拦对象式 `timeout={{ enter: 300 }}`、`transitionDuration={300}`，以及本文件内 `const` 解析得到时长字面量的 `timeout={D}` / `transition: T`。只拦静态可解析的；跨文件导入的变量不查。

间距守卫的盲区评估：`styled()` 和 `style={…}` 里的间距是原始 CSS 字符串（`'1.5rem'`、`'0 8px'`），没有可靠的「阶梯」判定（rem、多值简写、`calc`），而全站只有约 7 处 px 字符串间距，误报多于收益，所以**不加规则**，仍只检查 `sx` 与组件 props 里的数字（`.design/spacing-tokens.md`）。

## 3. 原型

临时改动，未提交；前后对比图放在本文所在 PR 的描述里。

- **v1**：导航也改成浅底选中。**未采纳**——用户希望导航保留原来的强调色。
- **v2**（以此为准）：导航不动；只改主题层（字号、圆角、阴影、主按钮去渐变）、凭证页去掉外层卡片、机器人页状态与能力标签去色。

v2 可以看到：

- 只改主题层（没动页面布局），正文和元信息可读性明显提高，卡片变平，Agent / 凭证 / 工作区页整体更安静，导航观感与现在一致。
- 机器人页去掉 On 徽标和实心能力标签后，状态仍然一眼能读出（开关 + 绿点 / 虚线标签），彩色元素从每行 5 个降到 3 个（开关 + 两个小绿点）。
- 凭证页去掉外层卡片后少了一层边框，表格直接贴在分区标题下面。
- 原型没有处理：Agent 页规则的三层边框、页头统一、暗色品牌图标、次要主题。这些属于 §4 的后续步骤。

---

## 4. 分步实施（每步一个 PR，可单独合并，可单独回退）

每个 PR 都附固定页面集（Agent / 凭证 / Dashboard / 机器人 / 系统 / 工作区 / 项目页）light + dark 的前后对比截图，图片推到 `pr-assets` 分支 `pr<编号>/` 下并嵌进描述。

| # | PR | 内容 | 用户可见变化 | 风险 |
|---|---|---|---|---|
| 0 | 规范（本文） | 审计 + 目标规范 + 计划 | 无 | — |
| 1 | 下线 sunlit | 删 palette / components / 图标 / 三语文案 / `isSunlit` 分支；存过 `sunlit` 的用户回落到 `light`（而不是 `isThemeMode` 失败后的 `system`） | 主题菜单少一项 | 低 |
| 2 | 主题 token 化 | 每套主题收为一张语义 token 表；`createComponents(tokens)` 生成组件覆盖；删除 `.nav-item-active` 死代码 | **无**（4 套主题逐页像素对比） | 中：改动面大，但纯机械 |
| 3 | 字号 / 圆角 / 阴影 / 西文字体 | 按 §2.1 / §2.3 改 typography、`fontSizes`、`radius`、按钮 / 输入框 / Chip / Card 覆盖；`Surface` / `UnifiedCard` 圆角 12；打包 Inter（woff2，Latin 子集，`font-display: swap`），`fontSans` 首位改为 Inter，中文继续走系统字体 | 全局：字更清楚、卡片变平、西文观感跨平台一致 | 中：`caption` 从 10.4 变 12，需逐页查溢出 |
| 4 | 选中与强调 | rail / 侧栏 / 设置齿轮 / Projects 侧栏统一到一份实心 `navRowSelectedSx`（外观不变，删掉内联副本）；内容区选中（Slots、分段控件）改浅底；主按钮去渐变；每区域一个主按钮（工作区首页等） | 导航不变；页面内实心蓝变少 | 低 |
| 5 | 状态与配色 | `@tingly/ui` 加 `StatusDot`；机器人页、Guardrails、凭证表按 §2.4-3/4 去色 | 机器人 / Guardrails / 凭证 | 低 |
| 6 | 页面骨架 | Dashboard、系统、Image、Agent 页使用 `PageHeader`；按 §2.3 定内容宽度 | 页头一致 | 低–中：Agent 页头有状态行，需保留信息 |
| 7 | 去掉卡片套卡片 | **撤回**：只做过凭证页（#2524），已由第二轮 #2531 原样恢复；见 §5 决定 6 | — | — |
| 8 | 暗色修复 | 品牌图标：彩色 logo 暗色下不再灰度提亮；滚动条跟随主题；禁用主按钮两种模式对齐 | 暗色 | 低 |
| 9 | claude / ds 预设 | 两套主题收为「主色 + 底色」token 预设 | 次要主题 | 低–中 |
| 10 | 守门 | ESLint：主题目录外禁止 hex / rgba 字面量、数字 `fontSize`、`borderRadius` 字面量；存量冻结，只拦新增 | 无 | 低 |

PR 依次堆叠（每个 PR 以前一个的分支为 base），评审和合并按编号顺序。1 先做，是为了让 2 只需要 token 化 4 套主题；2 必须在所有视觉改动之前（之后每一步都只改 token）。

不在本轮范围：密度（行高、侧栏行高维持现状，§5 决定 5）；路由图本身的表达；信息架构与导航结构。

---

## 5. 决定（2026-11-12，用户确认）

1. **风格方向：安静、统一。** 重点是统一工作，不是换风格。**例外：导航（rail + 侧栏）保留原来的实心强调色选中**——用户习惯了；v1 原型里的浅底导航不采纳。
2. **暗色模式：在范围内。** 与亮色共用一套 token，PR 8 修已知暗色缺陷。
3. **主题：下线 sunlit。** 保留 light / dark / 跟随系统，claude / ds 作为「主色 + 底色」预设保留（PR 1、PR 9）。**DeepSeek 的雾状渐变背景保留**——那是这套主题的设计本身（2026-11-13 确认），收成预设时只收颜色，不动背景。
4. **字体：打包西文字体（Inter）。** 中文继续用系统字体。`@fontsource-variable/inter`（SIL OFL 1.1，与 MPL-2.0 及商业授权兼容：可随软件分发，不得单独出售，需附版权与协议），协议全文随 UI 分发在 `/licenses/Inter-OFL.txt`，并记入根目录 `NOTICE`。
5. **密度：先保持当前。** 行高、侧栏行高不动；以后若要收紧，只改 token。
6. **保留卡片嵌套。**（2026-11-13）用户对比了去掉外层卡片前后的效果（凭证、机器人、Team、Agent），结论是嵌套的版本更好看，压平后都更差。所有页面保留现有的卡片嵌套，不再去掉任何外层卡片或表格边框；#2524 去掉的凭证页外层卡片已恢复（#2531）。

---

## 6. 第二轮（2026-11-13，第一轮合并后）

### 决定

- **卡片：保留嵌套，不压平。** 部分卡片嵌套是为了好看，是设计的一部分；只有页头特殊。「模型规则」正是这种结构：外层卡片 + 每条规则一张卡 + 路由节点，保留。规则 5 与 §5 决定 6 已据此改写。
  - 凭证页在 #2524 去掉了外层卡片。按决定 6 原样恢复到 #2524 之前：一张外层卡片里放 OAuth / API Key 两个分区（中间分隔线），每个表格保留自己的边框。
- **表头：统一（B）。** 主题里定一种表头：12px、次要色、600、无底色；删掉各表自己的表头覆盖。
- **表格边框：统一。** 用户发现机器人表和凭证表不一致（卡片里直接放无边框的表 vs 带框的表），确认统一成带框的表，见 §2.4 规则 8。
- **字面量：抽取（E）。** 不只冻结，要把主题目录外写死的值抽走：
  - 圆角 → `radius.*`；非 `sx` 的场景（React Flow 节点、canvas、内联 style）用 `radius` 对应的 px 值；
  - 字号 → 排版变体或 `fontSizes`（补上标题和数字所需的大号步进）；
  - 颜色 → 主题：品牌色、图表 / 数据色、路由图、遮罩各有一个具名模块；只在 mock 模式加载的示例数据（Image 页的 SVG 示例图）挪进 `src/mocks/`；
  - 全部抽完后，守门脚本从「冻结存量」改为「主题目录外一律禁止」。
- **不做：** 页头统一（C：Dashboard、Agent 页头是 `ux-review.md` 的决定）；claude / ds 收成预设（D：组件工厂上线后已无可见收益，DS 渐变保留）。窄屏、空状态的审计留到以后。

### 分步（继续堆叠，每步一个 PR，附截图）

| # | PR | 内容 |
|---|---|---|
| R0 | 本节 | 第二轮决定与计划 |
| R1 | 表头 | 主题级表头样式，删除局部覆盖 |
| R2 | 凭证页卡片 | 恢复 #2524 之前的卡片嵌套：外层卡片 + 带框表格 |
| R3 | 圆角 | 圆角字面量 → `radius.*` / 对应 px |
| R4 | 字号 | 字号字面量 → 排版变体 / `fontSizes`；弃用的 `xs` / `lg` 别名删除 |
| R4.5 | 表格边框 | 卡片里的表格统一用 `tableFrameSx`（机器人、Team 密钥补上边框；凭证、虚拟模型、护栏换成同一份） |
| R5 | 颜色 | 颜色字面量 → 主题具名模块（见 §2.4 规则 7）；Image 的 mock 示例数据挪进 `src/mocks/image/`；守门对颜色、圆角、字重改为严格模式（无基线） |



## Hover 与 Disabled（页面内）

按钮尺寸 token 见 `button-tokens.md`；Chip / 徽标 / 标签 token 见 `chip-tokens.md`。

hover 只用背景状态层（`action.hover`），裸图标字深一档到 `text.primary`，不加边框、不变主色；disabled 用 `text.disabled` / `action.disabled*`，不用 opacity。token 在 `ui/theme/states.ts`，决定表见 `layout-tokens.md` §7。

## 表单控件

字段高度（32 / 36 / 40）、菜单项、标签、勾选尺寸都在 `ui/theme/forms.ts`，盘点和取值依据见 `form-tokens.md`。

## 页面结构

页面容器、页头、分区标题、筛选行、加载 / 空 / 错误状态的 token 和共享组件见 `page-structure.md`（`ui/theme/page.ts`）。

## 浮层

浮层（对话框、抽屉 / 底部弹窗、菜单、Popover、Tooltip、Toast）的宽度档、内边距、圆角、阴影、遮罩和 z-index 阶梯在 `ui/theme/layers.ts` 与 `zIndex.ts`，盘点和取值依据见 `overlay-tokens.md`。

图表（recharts）的颜色、字号、边距、高度档、tooltip 和图例在 `ui/theme/chart.ts`，盘点、色板对比度和取值依据见 `chart-tokens.md`。 手绘图形（热力图、QuotaRing、箭头）、Projects 深层页和 Bench 的 token 见 `heatmap-quotaring-bench-tokens.md`。

聊天与 Composer（行高档、阅读列宽、消息内滚动上限、小标记、触摸行高、选择器宽度）在 `projects/src/transcript/chatTokens.ts`，盘点和取值见 `chat-tokens.md`。
