# Agent / Team 页面内容区 token — 盘点与提案

> 状态：**§5 的决定已做（Q1 保持、Q2 接受、Q3 B、Q4 A、Q5/Q6 如下），第一批实现随同一个 PR 落地（§6）。** 范围只含 Agent 与 Team 页面的**内容区**（页头、卡片、表格、列表、chip、图标、间距、动效、手机端）；rail、外层 layout、左侧两级栏由另一线程「Rail 与布局交互 token」负责，本文不动。
>
> 衔接：[`visual-system.md`](./visual-system.md) §2 已经定了颜色 / 字号 / 圆角 / 阴影的规范，并有 lint（`check-style-literals.mjs`）守着。本文的结论是：**那一层已经基本做完，剩下的缺口在「间距、图标尺寸、chip 尺寸、动效」这几个没有 token 的维度，以及「组件级」复用（同一个组件被复制了两份）。** 所以提案不是另起一套，而是在现有体系上补缺口。
>
> 证据：mock 模式（light / en）1440×900 与 390×844 截图（`agent-team-token/`），以及 `main`（ba3e3d03d）上对相关文件的统计。

## 1. 范围

| 区域 | 路由 | 主要文件 |
|---|---|---|
| Agent | `/agent/:id`（Claude Code、OpenAI、Codex… 约 20 个，共用 `AgentPage`） | `scenario/AgentPage.tsx`、`scenario/components/{AgentAccessSection,AgentStatusRow,AgentInstallRow,ScenarioCardHeader,ProviderConfigCard,CompactConfigCard,TemplatePage}.tsx`、`routing/RuleCard` |
| Team 详情 | `/agent/team[/:slug]` | `scenario/UseTeamPage.tsx`、`scenario/components/TeamKeysOverview.tsx` |
| Team Keys | `/agent/team/keys` | `scenario/TeamKeysPage.tsx`、`team/{SharingKeysTable,SharingKeysList}.tsx` |
| Team 远端 | `/remote-hosts/*` | `remoteHosts/*` |

Team 详情页其实就是 Agent 页的变体（同一个 `TemplatePage`、同一个 `agentPageHeaderSx`），Team Keys 页是唯一结构不同的一页。

## 2. 盘点

### 2.1 已经 token 化的（保留，不用动）

- 颜色：`palette` + `ThemeTokens`；状态色 `status.ts`；选中 `selection.ts`；色调 `tone.ts`。两页范围内 **0 个 hex / rgba 字面量**（lint 保证）。
- 字号 / 字重：`fontSizes`、typography 变体；裸数字 `fontSize` 只剩个位数（如 `AgentStatusRow` 的 `fontSize: 11`；其余多是图标尺寸，见 §2.2；未逐一核对），字重只用 400/500/600。
- 圆角：`radius.card/row/chip`；范围内 **0 个**裸 `borderRadius: <数字>`。
- 表格外框：`tableFrameSx`；卡片：`Surface` / `UnifiedCard`，无阴影 + 1px `divider`。
- 手机外壳：`usePhoneShell()`，不是散落的 `useMediaQuery`。

### 2.2 没有 token 的维度（缺口）

| 维度 | 现状（范围内） | 全站参照 |
|---|---|---|
| **图标尺寸** | 裸数字 `13 / 14 / 15 / 16 / 18 / 20`（`SharingKeysTable` 一张表里就有 13、15、16、20 四种；行内操作图标 `TeamKeysOverview` 14 与 16 混用）；`fontSize="small"` 37 处 | 全站 `sx={{fontSize:N}}`：16×48、20×31、14×27、18×19、22×14、13×7、12×6 — 七档以上 |
| **Chip / 徽标高度** | `TeamKeysPage` 计数 chip 20，`TeamKeysOverview` / `SharingKeysList` 的 inactive chip 18，表格里的权限 chip 是另一套（`Read quota`） | 全站 `height:` 16×4、18×17、20×11、22×11、24×9 |
| **间距** | 全是 `sx` 乘数，无命名：卡片内边距 `Surface padding {xs:2, sm:2.5}`，折叠卡 `px:2 py:.5`、行 `minHeight:44`，页面栈 `spacing={2}`（Agent）/ `2.5`（Team Keys）/ 内部 `3`；行内 gap 0.5 / 0.75 / 1 / 1.5 混用 | visual-system §2.3 只写了「4px 网格、分区 24、卡片内边距 20」，没有落成常量 |
| **动效** | 展开箭头 `transition: 'transform 0.2s'` 复制了 4 份；折叠 `Collapse timeout={0}`；hover 透明度 `opacity 120ms / .15s / 0.15s` | 全站 transition 写法 ≥ 8 种（120ms / .15s / 0.15s ease / 0.16s / 0.2s / 0.2s ease-in-out …） |
| **宽度** | `SCENARIO_HEADER_CONTENT_MAX_WIDTH = 960` 是唯一命名的；Tooltip 380、列表 `maxHeight 360`、表格列 `168px` 裸写 | — |
| **断点** | 范围内只有 `xs/sm/md/lg` 的响应式对象（`agentPageHeaderSx` 的 `md|lg` 参数、行 `gridTemplateColumns {xs, sm}`）+ `usePhoneShell` | 手机外壳判断已集中（好）；但同一个页头在 Agent 用 `md`、Team 用 `lg` 折行，各自传参 |
| **状态（hover / selected / focus / disabled）** | 行 hover：`action.hover`（折叠卡整行、表格行）；图标按钮 hover：`text.disabled → text.primary`（`iconButtonSx` 在 `TeamKeysOverview` 内联，`SharingKeysTable` 又写一遍 `{p:.25,color:'text.disabled','&:hover':…}`）；删除图标 `opacity .75 → 1` 与 `quietDangerIconSx`（灰→红）**两种**做法并存；disabled 用 `opacity .55` 与 `text.disabled` 混用 | — |

### 2.3 重复定义（组件级）

1. **`AgentAccessSection` 与 `TeamKeysOverview` 是同一个组件写了两遍**：同样的 `Card`（`position:relative` + `radius.card` + 1px `divider` + `boxShadow:none` + `background.paper`），同样的 `CHEVRON_GUTTER = 6` / `PHONE_CHEVRON_GUTTER = 4`，同样的 chevron（`fontSize:18`、`transition: transform 0.2s`），同样的「展开时悬浮 chevron 按钮 `top:12 right:22`、折叠时整行是按钮」，同样的「折叠 / 展开之间交接键盘焦点」的 `useRef/useEffect`（逐行相同）。再算上 `RuleCard` 头部的折叠控件，是第三份同类。
2. **页头 `title + info + 图标按钮 + 状态` 行**：`UseTeamPage` 内联了 6 个 `IconButton size="small"` + `fontSize="small"` 的图标，每个自己写颜色（`text.secondary`、hover `primary.main`、`color="error"` 各不相同）；Agent 页是 `TitleIconButtons`。
3. **Chip 三套样式**：计数（outlined primary，h20）、inactive（outlined warning，h18）、权限（表格里的描边小标 + 勾）；token 单元格是第四套（`action.selected` 底 + `radius.row` 的药丸）。

### 2.4 Agent ↔ Team 不一致

| 项 | Agent 页 | Team 详情 | Team Keys |
|---|---|---|---|
| 页头底线 | 无（`agentPageHeaderSx` 去掉了 `borderBottom`） | 无 | **有**（`PageHeader` 默认 1px divider + 副标题） |
| 页头折行断点 | `md` | `lg` | `sm`（PageHeader 默认） |
| 页面纵向间距 | `Stack spacing={2}` | 同 Agent | `spacing={2.5}`，内部 `3` |
| 外层容器 | 折叠卡（`Card`） | 折叠卡 ×2 | `Surface`（padding 2/2.5）+ 内嵌 `tableFrameSx` 表 |
| 计数 / 状态标记 | 状态点（8px 圆点） | 状态点 + 开关「Enabled」 | chip（h18/h20） |
| 密钥列表 | — | `TeamKeysOverview` 自绘 grid 行（168px 列） | `SharingKeysTable`（真表格），列宽 / 图标 / 行内容各自一套 |
| 手机端密钥 | — | `SharingKeysList`（分组列表） | **仍是表格，列被裁切**（见 `phone-team-keys.png`，Permission 列已不可见） |

### 2.5 手机端额外观察

- Team Keys 在手机外壳里用表格，横向溢出（已修，见 §6）；Team 详情已有 `SharingKeysList`，Team Keys 页没复用。注意：窄屏的桌面外壳（宽 < 600 但没开手机外壳）不是手机外壳，评审手机端要用 `?ui=mobile`。
- Model Rules 头部三个按钮（Test All / Connect AI / +）在 390 宽下换行、「+」被裁（`phone-team.png`）。属共享的 `TemplatePage` 头，Agent 页同样出现。
- 折叠卡内「Base URL / Plugins」标签的左缩进（45px）与内容（33px）不对齐（`phone-team.png`）；桌面端对齐。（观察到的现象，根因未查。）

### 2.6 截图（最终态，en / light，mock 数据）

![Agent 桌面](agent-team-token/desktop-claude-code.png)
![Team 桌面](agent-team-token/desktop-team.png)
![Team Keys 桌面](agent-team-token/desktop-team-keys.png)
<img src="agent-team-token/phone-team.png" width="280"> <img src="agent-team-token/phone-team-keys.png" width="280">

## 3. 提案

### 3.1 分层与命名（已与 Rail/Layout 线程的 `layout-tokens.md` 对照）

对照对象：分支 `tp/rail-token-9ddfc8`（366a3735d）的 `.design/layout-tokens.md`（未进 main）。结论：**分层、落点一致，采用它的方案；有 3 处差异需要两边定一个写法（见下表）。**

```
L0 基础值   radius · fontSizes · elevation · 【共用】iconSize · motion · breakpoint   ← 它新增，本线程复用
L1 语义     导航项状态色（ThemeTokens.nav，它的）  ·  内容区沿用 palette / status / tone / selection（现有）
L2 组件     rail · sidebar · header · navRow（它的）  ·  collapsibleCard · chip · keyRow（本线程）
```

| 项 | 它的提案 | 本线程原稿 | 处理 |
|---|---|---|---|
| 落点 | TS 常量 + `ThemeTokens` 的 `nav` 槽，不用 CSS 变量 | TS 常量模块 | **一致**。内容区的新增值（图标、chip 高、动效、间距）都不随主题变，所以只进 TS 常量，**不扩 `ThemeTokens`**；颜色仍走现有 palette / `status.ts` / `tone.ts` |
| 图标 | `iconSize = { caret 14, row 16, action 18, nav 20 }`（按导航用途命名） | `icon.xs/sm/md/lg = 14/16/18/20` | **数值完全相同，只是键名不同。** 采用同一个 `iconSize` 对象与数值，不另起 `icon`。差异：它的键名带导航语义（`nav` = 20），内容区用的是「行内操作 16 / 折叠箭头 18 / 标题旁 20 / 数据附注 14」。**待定：** 保留它的键名并让内容区按用途映射（`row` 16、`action` 18、`nav` 20 用于标题 / 空状态略别扭），还是改成尺寸中性的 `xs/sm/md/lg`，两边一起改（推荐后者；两个线程各自实现前先定） |
| 动效 | `motion.duration = { fast 120, base 180 }`，`easing.standard` | `fast 120 / base 200` | 采用它的 **120 / 180**，内容区展开箭头的 0.2s → 180ms（不可察觉）；折叠 `Collapse timeout={0}` 保持不动画 |
| 断点 | `breakpoint = { drawer 900, autoCollapse 1200 }` | `agentPageHeaderSx` 传 `'md'|'lg'` | 页头折行 md(900) / lg(1200) 与它的 `drawer`/`autoCollapse` 数值相同，可引用同一常量；不另加 |
| 文件 | 新增 `@tingly/ui/theme/layout.ts`（L0 的 motion/icon + L2 的布局尺寸） | 新增 `icon/chip/motion/space` | `iconSize`、`motion`、`breakpoint` 放它的文件（谁先合谁建）；本线程只新增内容区文件 `theme/content.ts`（`chip`、`space`、`layout.contentMax`），**不重复定义**共用项 |
| 状态规范 | hover = 底灰 + 字变深（`text.primary`）；focus = 2px 环；disabled 不用 opacity、改 `inkDisabled`；偏好选中实心 | 内容区行内图标按钮 hover → `text.primary`、disabled 用 `text.disabled` 不降 opacity | **方向一致**；内容区的 hover / disabled 规则沿用同一句话，焦点环内容区仍用 MUI 默认（它的提案只管导航元素） |

仍需两边共同确认的只剩两点：`iconSize` 键名（上表）；谁先合并 L0 的 `iconSize / motion / breakpoint`（建议 Rail/Layout 先合，本线程 PR 1 基于它）。

### 3.2 内容区新增 token（数值取现有最常见值，不改观感）

| token | 值 | 取代 |
|---|---|---|
| `iconSize`（共用，见 3.1） | 14 / 16 / 18 / 20 | 范围内 13/14/15/16/18/20（全站还有 22）→ 4 档；行内操作 16，折叠箭头 18（与 `RuleCard` 头一致），标题旁 / 空状态 20，数据附注（眼睛、复制、时钟）14 |
| `motion`（共用） | 120 / 180ms | 展开箭头 4 份 `0.2s`、hover `opacity 120ms/.15s` 等 |
| `content.chip.height` | `sm 18 / md 20` | 范围内 18/20，全站 16–24 五档 |
| `content.space.card` | `{xs:2, sm:2.5}`（= `Surface` 默认） | 折叠卡 / Team Keys 各自的内边距 |
| `content.space.stack` | 页内卡片之间 2；分区 3 | Agent 2 / Team Keys 2.5 / 内部 3 |
| `content.maxWidth` | 960（= `SCENARIO_HEADER_CONTENT_MAX_WIDTH`） | 已有，改名上移 |

### 3.3 组件 token + 抽取

- **`CollapsibleSectionCard`（已并入 `SectionCard collapsible`，见 `section-card.md`）**（`@tingly/ui/components/cards`）：吃掉 `AgentAccessSection` 与 `TeamKeysOverview` 的外壳（Card 样式、chevron、焦点交接、gutter、`top:12 right:22`），两处各自只保留「折叠态行 / 展开态内容」。预计去掉约 80 行重复，并让 `RuleCard` 头部将来可接入。
- **`iconActionSx`**（`theme/selection.ts` 旁）：统一「灰→主文字」的行内图标按钮，另有 `quietDangerIconSx` 已存在；删掉 `opacity .75` 那种第三做法。
- **`CountChip` / `StatusChip`**：把计数、inactive、权限三套 chip 收为两个，高度取 `chip.height`。
- **页头**：Team Keys 与 Agent 页头统一（见 §5 Q1）。

### 3.4 内容区交互规范（建议写进 `ux-principles.md` / `visual-system.md` §2.4）

1. 折叠卡：折叠时整行可点（hover `action.hover`），展开时仅 chevron 可点；展开状态记住（现状已如此），键盘焦点跟随按钮（现状已如此，抽组件后保持）。
2. 行内图标按钮：静态 `text.disabled`/`text.secondary`，hover 变 `text.primary`；危险动作静态中性，hover 才红（沿用 §2.4-4）；统一 `icon.sm`，点击区 ≥ 24px（现 `p:.25` + 16px = 24，保持）。
3. disabled：一律 `text.disabled` + 不降 `opacity`（目前 inactive 行 `opacity .55` 是例外，需决定，见 Q3）。
4. 手机端：同一数据在手机上用列表而非表格（Team Keys 页应复用 `SharingKeysList`）；页头按钮不换行，放不下时整体折到标题下（`agentPageHeaderSx` 已如此，Model Rules 头同理待修）。
5. Chip：只用于「需要注意」的状态（inactive、未启用）和计数；正常状态不上 chip（§2.4-3 已有）。

## 4. 实现拆分（确认后，每步可单独合并；不改观感，除非 §5 有选「改」）

1. （基于 Rail/Layout 线程先合并的 `iconSize` / `motion` / `breakpoint`）新增 `content.chip` / `content.space` 并把 Agent+Team 范围内的裸值替换；lint 增加「范围内图标尺寸不得裸写」的规则（先只守这两页，其余冻结基线）。
2. 抽 `CollapsibleSectionCard`，改 `AgentAccessSection` / `TeamKeysOverview`；`iconActionSx`、chip 收敛。
3. Team Keys 页对齐（页头、间距、手机端复用 `SharingKeysList`），Model Rules 头手机端换行修复。
4. 更新本文与 `visual-system.md` / `ux-principles.md`，截图（最终态，单语言单主题）随 PR 描述。

## 5. 需要你决定的

**Q1 Team Keys 页头（已决定：A 保持现状）**：A) 保持现状（有底线 + 副标题，它是管理页不是工作页）；B) 对齐 Agent / Team（去底线，副标题移到页头状态位）。*推荐 A：副标题承载「共 3 个 / 4 个 Team」这类信息，Agent 页没有对应物；只统一折行断点和纵向间距。*

**Q2 图标 4 档收敛（已决定：A 接受）**会让个别图标 ±1–2px（如 13→14、15→16、22→20）。A) 接受；B) 保留 13 和 15 的特例。*推荐 A。*

**Q3 inactive 行的弱化（已决定：B 文字变 `text.disabled`）**：A) 沿用 `opacity .55`；B) 改为文字 `text.disabled` + 保持 chip。*推荐 B，与 disabled 规范一致，但会让 inactive 行略清晰一点。*

**Q4 Team Keys 手机端（已决定：A 用 `SharingKeysList`）**：A) 改用 `SharingKeysList`（推荐，消除裁切）；B) 保持表格，加横向滚动。

**Q5 token 落点**：已与 Rail/Layout 提案对齐为「TS 常量 + 颜色走现有 theme」，内容区新增值不扩 `ThemeTokens`。除非你反对，这一项视为已定。

**Q6 `iconSize` 键名（已决定：A 中性 `xs/sm/md/lg`，两边共用）**（3.1 表）：A) 尺寸中性的 `xs/sm/md/lg = 14/16/18/20`，两个线程一起用（推荐）；B) 沿用 Rail 线程的 `caret/row/action/nav`，内容区按用途映射。另：L0 常量由 Rail/Layout 线程先合并，本线程 PR 1 基于它，是否同意？

## 6. 已实现（第一批）

新增（`@tingly/ui`）：`theme/iconSize.ts`（14/16/18/20）、`theme/motion.ts`（`motion`、`transition()`）、`theme/content.ts`（`chipHeight`、`space`、`maxWidth`）、`components/cards/CollapsibleSectionCard.tsx`（含 `useChevronGutter`）、`selection.ts` 的 `iconActionSx`。因 Rail/Layout 线程还没有代码，`iconSize` / `motion` 先放在这里的独立文件里，Rail/Layout 实现时应直接复用（或从自己的 `layout.ts` re-export），不要另建同名对象。

迁移：
- `AgentAccessSection`、`TeamKeysOverview` 改用 `CollapsibleSectionCard`（外壳、chevron、焦点交接、gutter 只剩一份）。
- Agent / Team 范围内的图标尺寸裸数字改为 `iconSize.*`（13/14→14，15/16/17→16，18，20）；chip 高度取 `content.chipHeight`；展开箭头与拖拽把手的 transition 取 `motion`；Team Keys 页间距取 `content.space`。
- 行内图标按钮用 `iconActionSx`；删除图标改为 `quietDangerIconSx`（静态中性、hover 才红，visual-system §2.4-4；原为静态红 + opacity .75）。
- inactive 的 key：不再整行 `opacity .55`，改为文字 `text.disabled`，操作图标保持可读（表格与手机列表一致；Team 卡里原有的 inactive chip 保留）。
- Team Keys 页在手机外壳里用 `SharingKeysList`。
- lint：`check-style-literals` 新增 `iconSize` 规则（非严格，基线冻结），裸写 `<Icon sx={{ fontSize: N }}>` 的数量只能下降。**后续（已完成）：** 全站推广，规则改为 AST、严格、无基线，见 `visual-system.md` §2.5。

可察觉的观感变化：删除图标不再预先标红；inactive 行文字变灰而不是整行变淡；图标个别 ±1px（13→14、15→16、17→16）；手机外壳里 Team Keys 页由表格变列表。

未做（后续）：`space` 的其余用法与行内 gap 的收敛；Model Rules 头部在手机上按钮换行；折叠卡内 Base URL / Plugins 标签的左缩进（手机外壳里仍可见，Team Keys 标签 45px / 内容 33px，根因未查）；`motion` 在其余页面的迁移（只迁了本范围内两处）。
