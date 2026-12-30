# 卡片与容器 token

`@tingly/ui/theme/card.ts`（卡片的内边距、外形、嵌套、标题条）+ `theme/elevation.ts`（阴影阶梯）。表格卡（`tableCardSx`，见 `table-tokens.md`）是同一张卡加 `overflow: hidden` 与 0 内边距，语义不变。

区块卡（头部条 + 分割线 + 内容，表格卡的通用化）见 `section-card.md`。

## 盘点（统一前）

- **圆角**：已经全部走 `radius.card`（守卫严格拦字面量）；唯一裸写的是主题里 `MuiCard` 的 `12`，现改为 `radiusPx.card`。
- **边框**：`1px solid` + `divider` 的写法有三种拼法（`border: 1` / `border: '1px solid'` / `variant="outlined"`），`UnifiedCard`、`Surface`、`CollapsibleSectionCard`（已并入 `SectionCard collapsible`，见 `section-card.md`）、`PerformanceSummary`、`StatCard` 各自重写一遍。
- **内边距**：`UnifiedCard` 24（手机壳 16）；`Surface` 与 `content.space.card` 是 `{xs 16, sm 20}`；嵌套面板 `p: 2`（guardrails 编辑器、Group 页、配额历史约 17 处）；行级卡 `p: 1.5`（机器人行、日程、BotAccess）；`Paper` 设置块 `{xs 2, md 3}`。
- **阴影**：页面上的卡一律 `none`（主题 `MuiCard`）。调用处残留 MUI 数字档 `boxShadow: 1/2/3/4/24` 共 15 处（toast、悬浮按钮、"回到最新"、图片边缘、对话框……），含义不一。`UnifiedCard` 的 `elevated` 变体其实不生效（`boxShadow` 被后一行的 `undefined` 覆盖）。
- **hover**：`StatCard`、`ProjectCard`、对话线程卡 hover 时边框变 `text.disabled`，违反 `states.ts`（hover 只用背景状态层）。`ModelTestPage` 卡 hover 上浮 + `boxShadow: 4`。
- **标题条**：`UnifiedCard` 的 h4 / 600、`mb` 2、副标题间距 1 是对的但写在组件里；表格卡的头部条（56px，`tableHeaderBarSx`）是另一套，保持。

## token

### 内边距（MUI 间距单位，1 = 8px）

| token | 值 | 用在 |
|---|---|---|
| `cardPadding.page` / `pagePhone` | 3 / 2 | 页面上的区块卡 `UnifiedCard`（手机壳 2） |
| `cardPadding.panel` | `{xs 2, sm 2.5}`（= `space.card`） | 单独的朴素卡 / `Surface` / 设置块 |
| `cardPadding.inset` | 2 | 卡里嵌套的面板（编辑器分组、设置块） |
| `cardPadding.row` | 1.5（= `space.cardCompact`） | 行级小卡（机器人行、日程、提示条） |

> `panel` / `row` 直接引用 `space.card` / `space.cardCompact`（`spacing-tokens.md`）；`page` / `inset` 是这里自己的两档（24 / 16）。设置块的 `Paper` 用 `space.panel`（`{xs 2, sm 3}`），不在这四档里。

### 外形

| token | 内容 |
|---|---|
| `cardSx` | `1px solid divider`、`radius.card`、`background.paper`、无阴影 —— 页面上每张卡的外形（`UnifiedCard`、`Surface`、`CollapsibleSectionCard`、`StatCard`、`PerformanceSummary` 都展开它） |
| `cardPanelSx` | 嵌套面板：同样的边框和圆角，不带自己的底色（透出外卡），`inset` 内边距 |
| `cardRowSx` | 行级嵌套小卡：同上，`row` 内边距 |
| `cardInsetSx` | 卡里的安静块（提示、摘录）：`action.hover` 底、无边框 |
| `cardHoverSx` | 可点击的卡：hover 只给 `action.hover` 背景，边框不变 |
| `cardHeader` / `cardTitleSx` | 标题条：与正文间距 2、标题与副标题 1、标题与行内动作 1；标题 h4 / 600 / `text.primary` |

### 阴影阶梯（`elevation`）

| 档 | 值 | 用在 |
|---|---|---|
| `flat` | `none` | 页面上的卡、面板、表格卡：边框，不带阴影 |
| `raised` | 小 | 开关滑块、徽标、图片缩略边缘、卡角小按钮 |
| `floating` | `0 4px 12px` 14% | toast、悬浮状态钮、"回到最新"胶囊、浮动工具条、浮出的预览 |
| `lifted` | `0 8px 24px` 10% | hover 上浮的卡、`UnifiedCard variant="elevated"` |
| `popover` | 深色 | 深色 hover 浮层（热力图提示） |
| `overlay` | `0 8px 32px` | 对话框纸面 |

菜单和 tooltip 的阴影仍由主题 `t.shadow.menu` / `t.shadow.tooltip` 提供。MUI 数字档（`boxShadow: 3`、`theme.shadows[2]`）被守卫拦下，没有基线。

## 嵌套卡片如何保持层次

保留嵌套（用户偏好）。层次靠**边框与留白**，不靠阴影或逐层变深：

1. 最外层是页面上的区块卡（`UnifiedCard`，24px 内边距）。
2. 里面的面板（`cardPanelSx`，16px）：同样 12px 圆角、`divider` 边框、透出外卡底色。
3. 再里面的行（`cardRowSx`，12px）或安静块（`cardInsetSx`）。
4. 每深一层内边距只减不增（24 → 16 → 12），圆角不变；表格嵌进卡里用 `tableFrameSx`。
5. 阴影只出现在浮起来的东西上：卡不管套几层都是 `flat`。

## 观感变化

- `UnifiedCard variant="elevated"` 现在真的带 `lifted` 阴影（之前无效）；当前无调用点。
- `StatCard` / `ProjectCard` / 对话线程卡 hover：边框变深 → 背景状态层（`ProjectCard` 的 `CardActionArea` 本来就有）。
- toast、"回到最新"、悬浮状态钮等的阴影由 MUI 数字档换成 `floating`（略浅、略短）；`SecretValueModal` 的 24 档换成 `overlay`；`ModelTestPage` hover 的 4 档换成 `lifted`。
- 其余（嵌套面板、行级卡的外形与间距）等价替换，观感不变。

## 未动 / 建议

- 路由图节点卡（`cardStyles.ts`、`styles.tsx`）有自己的选中 / hover 光环，属于图编辑器语言，未并入。
- `ModelProfileSelect`、各类 pill 的 hover 边框属于表单 / 按钮线程。
- 仍有 ~150 处手写 `border + divider + radius.card` 的面（对话框内的块、Image / Projects 的面板）未逐一改，新代码用 `cardPanelSx` / `cardRowSx`；其中 Projects 包的 `Paper variant="outlined"` 与 `Box border` 两种写法可逐步收。
