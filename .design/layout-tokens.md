# Rail 与布局 token（盘点 + 提案）

状态：Q1–Q4、Q6 与图标尺寸已实现（见 §6；全站图标尺寸推广与展示档 xl / display / hero 见 `visual-system.md` §2.5）；页面内 hover / disabled 与导航特例已实现（§7）；Q5 已按统一方案实现；动效 token 全站推广与折叠的宽度过渡见 §8，其余为提案。

范围（第一期）：左侧两级栏——一级 rail（`ActivityBar`）、二级侧栏（`Sidebar` / `GroupedNav`）——以及整体 layout 外壳（折叠、抽屉、手机壳）。涵盖主站、Projects 宿主模式（`ProjectsSidebar`，装在主站的二级栏里）、Projects 独立模式（`packages/projects/src/layout/Sidebar.tsx`），以及手机壳（`usePhoneShell` + phone CSS 层，见 `mobile-ui.md`）。

已定的前提（不再讨论）：导航选中保持**实心主色**；风格安静统一，不用 sunlit，字体 Inter；保持现有信息密度；保留卡片嵌套；颜色走 token（R5 守卫）；见 `visual-system.md`。

## 1. 现状盘点

代码位置：`frontend/src/layout/{constants,styles,ActivityBar,Sidebar,GroupedNav,Layout}.ts(x)`、`frontend/src/shell/*`、`packages/ui/src/theme/{nav,zIndex,mobile,phone,radius,fonts,viewport}.ts`、`packages/projects/src/{layout,components}/`。

截图（单语言单主题：en / light，mock 数据）：`inv-1-main-expanded`（主站）、`inv-3-projects-host`（Projects 宿主）、`inv-4-collapsed`（折叠）、`inv-8-rail-states`（hover / 键盘焦点）、`inv-6-phone-workspace`、`inv-7-phone-gateway`（手机壳）。独立模式需要 Projects 后端，没有截图，盘点来自代码。

### 1.1 已经 token 化的（好的底子）

| 类别 | 位置 | 内容 |
|---|---|---|
| 尺寸常量 | `layout/constants.ts` | rail 88、侧栏 200、头/脚 60、折叠条 48、rail 项高 48、图标 20 |
| 导航行几何与选中 | `ui/theme/nav.ts` | `NAV_ROW_SX`（52）、`NAV_ROW_COMPACT_SX`（32）、`navRowSelectedSx`（rail、侧栏、Projects 宿主共用的实心选中） |
| 圆角 | `ui/theme/radius.ts` | card 12 / row 8 / chip 6 / pill |
| 字号 | `ui/theme/fonts.ts` | micro 11 … display 24；`check-style-literals` 禁止字面字号 |
| 层级 | `ui/theme/zIndex.ts` | `Z_INDEX` |
| 手机 | `ui/theme/mobile.ts`、`phone.ts` | 触控 44/48、底栏 58、行 56、`PHONE_QUERY` |

### 1.2 硬编码、重复、不一致

**A. 状态（hover / selected / focus / disabled）——最需要收的一块**

| 位置 | rest | hover | selected | focus-visible | disabled |
|---|---|---|---|---|---|
| rail 主项（`ActivityBar`） | `text.secondary` | 底 `action.hover` **+ 字变 `primary.main`** | 实心主色 | `railFocusSx`：2px `text.primary` 环 | 无 |
| rail 的 Help / Star / 齿轮 / 离线 | 同上 | 同上 | Help、齿轮有 | **无**（没有套 `railFocusSx`） | 无 |
| 二级侧栏行（`Sidebar`） | `text.secondary` | 底 `action.hover` + 字变 **`text.primary`** | 实心主色 | MUI 默认 | 无 |
| Projects 宿主行（`sidebarRowSx`） | 同侧栏 | 同侧栏 | 同 | MUI 默认 | 暂停态 `opacity: 0.45`，hover 回 1 |
| Projects 宿主：NavTree 的线程行 | 无 | `action.hover`（字不变） | **`action.selected` 浅底**（不是实心） | MUI 默认 | — |
| Projects 独立（`layout/Sidebar.tsx`） | 无 | MUI 默认 | MUI `selected`（浅底，**不是**实心主色） | MUI 默认 | — |
| `SidebarGroupHeader` 按钮 | `text.secondary` | 字变 `primary.main` | — | MUI 默认 | — |

要点：同一个"hover"有三种写法（变主色 / 变深字 / 只加底）；"选中"在主站是实心、在 Projects 独立模式是浅底、NavTree 线程行也是浅底——后两种与"导航选中 = 实心"的既定规则不符，需要确认是有意还是漏网。

**B. 尺寸**

| 项 | 值 | 问题 |
|---|---|---|
| 二级栏宽度 | 主站/宿主 **200**；独立模式 `SIDEBAR_WIDTH` **272** | 两个常量、两个包，互不引用 |
| 抽屉宽度 | `activityBarWidth + sidebarWidth`（在 `Layout.tsx` 内联计算） | 无命名 |
| 折叠条 | `collapsedNavSize` 48，同时当**宽度**（折叠竖条）和**高度**（<md 顶栏） | 一个值两种含义 |
| 菜单按钮 | 44×44 写在 `menuButtonSx` | 应取 `mobile.tapMin` |
| 行高 | 52（默认）/ 32（紧凑）/ **44、50**（Gateway 行，`Sidebar.tsx` 内联 `minHeight`）/ 28、24（NavTree 内联） | Gateway 的 44/50 与 52 的差别没有依据 |
| 行内边距 | `mx` 1、`pl` 2 / `2.5` / `'10px'` / `SESSION_INDENT`… | `'10px'` 是 px 字符串，与 4px 网格并存 |
| 分隔线 | rail `mx:2 my:0.75`（重复 4 处）；侧栏 `mx:2 my:0.75/1`；`SIDEBAR_DIVIDER_SX` mx2 my1 | 同一条线三种垂直间距 |
| 头部 | rail logo 格 60、侧栏头 60、独立模式 `pt1.5 pb1`（无固定高） | 独立模式头部高度不与 rail 对齐 |
| logo | 36×36 内联两次 | |

**C. 圆角**

rail 项与导航行用 `borderRadius: 1.25`（**10px，不在 radius 三档里**）；Gateway 行同；NAV_ROW_COMPACT 用 `1`（8）；独立模式行用 `radius.card`（12）；NavTree 用 `radius.row`（8）。同样是"一行导航"出现 10 / 8 / 12 三种。

**D. 图标**

`navIconSize` 20（rail、标准行）；紧凑行 16；Gateway 行 `ListItemIcon minWidth 26/32` 配 20；操作按钮 18；展开箭头 14；Help / Star 的 `fontSize: 22` **是死代码**（`activityItemSx` 的后代选择器 `.MuiListItemIcon-root .MuiSvgIcon-root { fontSize: 20 }` 优先级更高）；Projects 独立模式用 MUI `fontSize="small"`（20）与 16 混用；菜单按钮图标 22。图标尺寸有 14 / 16 / 18 / 20 / 22 五档，没有命名的阶梯。

**E. 字号**

rail 标签没设字号，落到 `caption` = **12px**，而 `fonts.ts` 注释写"rail 标签 = micro 11"；离线项用 `micro`。侧栏主文 14（`navRowTextSlotProps` 里写的是字面 `'0.875rem'`，绕过 `fontSizes.base`）、副文 `'0.6875rem'`（字面，等同 micro）。Projects 独立模式 `fontSizes.base`。

**F. 颜色**

- 选中副标题 `rgba(255,255,255,0.7)`（`nav.ts`）和 `overlay.onDark.textSoft`（`Sidebar.tsx`）：同一用途两个来源，前者是**字面颜色**。
- 选中态里品牌图标白底垫 `bgcolor: 'white'`（字面）。
- 侧栏滚动条 `grey.300 / grey.400`：**不随主题变**（深色下是亮条），而内容区滚动条用的是 `divider / text.disabled`。
- 滚动阴影 `shadow` 用 `alpha(common.black, 0.5/0.12)`——可接受，但是写在 `styles.ts` 里的私有常量。

**G. 阴影 / 边框**

rail 右边界用 `::after` 伪元素并在 `footerHeight` 处截断（所以 rail 底部那一格没有右线，图里可见），侧栏用真实 `borderRight`；独立模式 `borderRight: 1`。同一条"栏与内容之间的线"三种实现，且 rail 底部断线是否有意没有记录。

**H. 动效**

只有零星几处：logo `opacity 0.18s ease-out`、固定钮 `opacity 0.12s`、Projects 行 `opacity 120ms`、版本号 `0.2s ease`。**没有 token**（时长、曲线各写各的），折叠 / 展开 / 抽屉没有过渡（折叠是瞬时切换）。

**I. 断点与折叠行为**

| 条件 | 行为 | 出处 |
|---|---|---|
| `< md`（900） | 导航变抽屉，顶部 48px 菜单条 | `Layout.tsx` |
| 900–1199，且用户有过偏好 | 默认折叠成 48px 竖条，本会话可手动展开 | `useSidebarCollapsed`（字面 `'(min-width:900px) and (max-width:1199.95px)'`） |
| `≥ 1200` | 按保存的偏好展开/折叠 | 同上 |
| 手机 `PHONE_QUERY`（<600 且触屏） | 目前 **不会自动**进入手机壳（`MOBILE_AUTO=false`），只能 `?ui=mobile` 或"更多"里切换 | `uiShell.ts` |

问题：900 / 1200 是字面量，与 MUI 断点和 phone 的 `599.95px` 各成体系；折叠把**两级栏同时**折掉（只剩一个菜单钮），与 VS Code / Material rail 的"只折二级"不同。

**J. z-index**

`Z_INDEX.main` 10、`drawer` 100，但 `Layout.tsx` 里 `Z_INDEX.drawer + 1`、`zIndex: 1`、Projects 独立模式 `zIndex: 2` 是裸数字/运算。

**K. 手机端对应**

手机壳的三 Tab（Workspace / Gateway / 更多）由 `useActivityItems` 的同一份数据构成，这一点是对的（rail 项即 tab）。但底栏的选中色、标签字号（`fontSizes.micro` + 600）、高度（`mobile.bottomNavHeight`）与桌面 rail 的选中/标签规范是**各写各的**，没有共享"导航项状态"token。`phone.ts` 把触控目标放大到 44 的规则对 rail/侧栏行**没有专门的 token**，靠全局 `.MuiListItemButton-root { minHeight: 44 }`。

**L. 重复实现**

`activityItemSx` 与 `activityBottomItemSx` 几乎一样；rail 的 `<ListItemIcon sx={{ minWidth:0, color:'inherit', justifyContent:'center' }}>` 在 `ActivityBar.tsx` 内重复 7 次；`'&:hover': { bgcolor:'action.hover', color:'primary.main' }` 重复 6 次。

## 2. 提案：token 分层

三层，由下往上，上层只引用下层：

```
L0 基础值    spacing(4px 网格) · radius · fontSizes · elevation · 新增 motion · 新增 iconSizes
L1 语义      navItem 状态色（rest / hover / selected / focus / disabled）· navSurface · navDivider
L2 组件      rail · sidebar · header · navRow · phoneTab  的尺寸与间距（引用 L0/L1）
```

### 2.1 放在哪里：选项

| 选项 | 做法 | 优点 | 缺点 |
|---|---|---|---|
| **A（推荐）：TS 常量 + MUI theme 派生** | 新增 `@tingly/ui/theme/layout.ts`（L0 的 motion/icon + L2 尺寸），状态色走现有 `ThemeTokens`（加一个 `nav` 槽）并由 `theme.palette` 读取 | 与现有 `radius.ts`/`fonts.ts`/`tokens.ts` 同构；尺寸需要在 JS 里做算术（抽屉宽 = rail + 侧栏、`calc`）；5 个主题已有 `ThemeTokens` 表，加字段是机械改动；R5 守卫天然适用 | 状态色要经过 theme 才能用，写 `sx` 稍绕 |
| B：CSS 变量 | `:root { --rail-w: 88px … }`，`GlobalStyles` 注入 | 运行时可改、可被非 MUI 代码用 | 与现有体系割裂；5 个主题 × 深浅要产生变量；JS 算术拿不到值；R5 守卫要另做 |
| C：只做 MUI theme `components.styleOverrides` | 靠 `MuiListItemButton` 覆盖 | 页面端零改动 | rail 项不是标准 ListItemButton 行为（竖排图标+标签），覆盖会变成大量选择器；尺寸仍得有常量 |

推荐 A；CSS 变量仅保留现有的手机视口变量（`--phone-viewport-height`），因为那是运行时测量值。

### 2.2 命名草案

```ts
// L0 — 新增（其余沿用 radius/fontSizes/elevation）。
// iconSize 与 motion 由并行的「Agent 与 Team 页面 token」线程新增（theme/iconSize.ts、theme/motion.ts，
// 用户已同意中性键名）；本线程直接复用或在 layout.ts re-export，不另建同名对象。
// iconSize = { xs: 14, sm: 16, md: 18, lg: 20, xl: 24, display: 32, hero: 48 }   // xs 展开箭头；sm 紧凑行；md 操作按钮；lg 导航（rail / 标准行）；去掉 22
// motion   = { duration: { fast: 120, base: 180 }, easing: { standard } }   // fast: hover 淡入；base: 折叠与抽屉
export const breakpoint = { drawer: 900, autoCollapse: 1200 } as const;  // 取代字面 media query

// L2 — 布局尺寸（现有 constants.ts 迁入并命名统一）
export const layout = {
  rail:    { width: 88, itemHeight: 48, itemRadius: 'row' },
  sidebar: { width: 200, wideWidth: 272 /* 独立模式，见 §6 Q2 */ },
  header:  { height: 60 },
  collapsed: { railWidth: 48, topBarHeight: 48 },    // 拆成两个名字
  navRow:  { default: 52, compact: 32, gateway: { plain: 44, withSubtitle: 50 } /* §6 Q5 */ },
} as const;
export const navZ = { drawer: Z_INDEX.drawer, nav: Z_INDEX.drawer + 1 }; // 取代 +1 / 裸数字

// L1 — 状态：一张表，rail、侧栏、Projects 行、phone tab 都读它
interface NavItemTokens {
  ink: string; inkHover: string;               // 默认 / hover 字色
  bgHover: string;
  bgSelected: string; inkSelected: string; inkSelectedSoft: string;  // 取代 rgba(255,255,255,0.7)
  focusRing: string;                           // rail 现在用 text.primary
  inkDisabled: string;
}
```

共享的样式工厂：`navItemSx(state)`，让 rail 项、侧栏行、Projects 行、手机 tab 共用一份状态逻辑；`activityItemSx` / `activityBottomItemSx` 合并；rail 的图标格抽成 `<RailIcon>`。

### 2.3 R5 / 守卫

新增颜色全部进 `ThemeTokens.nav`，每个主题一行；`rgba(255,255,255,0.7)` 与 `'white'` 垫底改为 token（`inkSelectedSoft`、`brandTile`）。`check-style-literals` 的基线（`style-literals-baseline.json`）随之下降。

## 3. 交互规范（草案）

**状态**（rail 项、侧栏行、Projects 行一致）：

| 状态 | 规范 |
|---|---|
| rest | 字 `text.secondary`，图标同色 |
| hover | 底 `action.hover`；字 `text.primary`（见 §6 Q1） |
| selected | 实心主色 + `primary.contrastText`；副文 `inkSelectedSoft`；`aria-current="page"` |
| focus-visible | **每一个可聚焦导航元素**Material 式状态层：底色 `action.focus`（选中项则主色加深一档 `primary.dark`），**无环、无边框**；只在键盘焦点（`.Mui-focusVisible`）出现，hover 与鼠标点击后不出现（rail、侧栏行、固定钮、折叠钮、Help/Star/齿轮） |
| disabled / paused | 降到 `inkDisabled`，不用 opacity；暂停行 hover 恢复 |
| attention | 右上角小圆点（warning），不改变选中/hover |

**键盘**：rail 已有 `onRailKeyDown`（上下方向键在 rail 项间移动）。提案把它扩展到二级栏（行间上下、Enter 打开、`←` 回到 rail），并在规范中写明 Tab 顺序：rail → 二级栏 → 内容。

**可点区域**：rail 项整格可点（88×48），侧栏行整行可点；行内的次要动作（置顶、折叠箭头）≥ 28px 点击区并在 hover/focus 才显示，触屏常显（Projects 行已经这么做，推广到主站侧栏的置顶钮）。手机：≥ 44px，沿用 `mobile.tapMin`。

**折叠**：见 §6 Q4。动效：宽度 `motion.base` 过渡，`prefers-reduced-motion` 下取消。

**手机对应**：rail 项 ↔ 底部 tab；二级栏 ↔ 页顶的 `SubPageSwitcher`；Projects 宿主行 ↔ Workspace tab 内的列表。三者共用 `NavItemTokens`（选中色、标签字号 micro/600、图标 20→22 的手机例外要写成 token `phoneTab.iconSize`）。

## 4. 对比示意（草案：hover 统一）

```
现在  rail:  [ 图标+标签 ]  hover → 底灰 + 字/图标变蓝
      侧栏:  [ 行        ]  hover → 底灰 + 字变深
      独立:  [ 行        ]  hover → MUI 默认

提案  三处统一：hover → 底灰（状态层，无边框）+ 字变深（选中仍是实心蓝，蓝只表示"我在这里"）
```

截图对比等 Q1 定了再补（只放最终态）。

## 5. 实现拆分（确认后）

1. **PR 1 — 常量与状态 token**：`layout.ts`、`breakpoint`（`iconSize`、`motion` 复用并行线程的 `theme/iconSize.ts`、`theme/motion.ts`）；`ThemeTokens.nav`；`navItemSx`；合并重复；不改观感（§6 里同意的改进另列）。
2. **PR 2 — Projects 独立模式 / NavTree 收敛**：行几何、选中、hover、圆角取共享值。
3. **PR 3 — 折叠与键盘**：折叠方式、二级栏键盘导航、动效（仅当 Q4 决定改）。
4. **PR 4 — 手机壳**：tab 与 rail 共用状态 token。
每个 PR 同步更新本文档；截图单语言单主题，推到 `pr-assets`。

## 6. 决定

| # | 决定（2026-12-29） | 实现 |
|---|---|---|
| Q1 hover | 按推荐：rail 与侧栏统一为"底灰 + 字变深" | `navHoverSx`（`ui/theme/nav.ts`），rail 的 6 处内联写法删除 |
| Q2 Projects 独立模式 | 按推荐：改用共享行，选中变实心，圆角取共享值，宽度命名 | `navCompactRowSx`、`SIDEBAR_WIDTH_STANDARD`(200) / `SIDEBAR_WIDTH_WIDE`(272) |
| Q3 焦点 | 所有导航元素同一个键盘焦点；**用户反馈（2026-12-29）：不要边框/环，hover 只有背景状态层**，改为 Material 式 `action.focus` 状态层 | `navFocusSx`；rail 全部项（含 Help/Star/齿轮/Quota/Mock）、侧栏行、Projects 宿主行、独立模式行 |
| Q4 折叠 | 保持现状（整体折成 48px）；宽度过渡见 §8 | `useRailMotion` + `Layout.tsx` |
| Q5 非标准值 | 统一方案（2026-12-29）：圆角全部 `radius.row`(8px)；行高三档 compact 32 / regular 44 / twoLine 52（Gateway 带副标题 50→52）；rail 标签明确取 `fontSizes.sm`(12px)，改正 `fonts.ts` 注释 | `NAV_ROW_HEIGHT`、`activityItemRadius = radius.row` |
| Q6 侧栏滚动条 | 按推荐：随主题 | `sidebarListScrollSx` 改用 `divider` / `text.disabled` |
| 图标 | 复用并行线程的 `theme/iconSize.ts`（xs/sm/md/lg = 14/16/18/20）：rail、侧栏、折叠条、手机 tab 的图标全部取阶梯，22 并入 lg（rail 内本来就被压成 20，手机底栏 tab 与「更多」图标 22→20） | `iconSize.*`；`navIconSize = iconSize.lg` |
| 动效 | 复用 `theme/motion.ts`：rail logo、侧栏置顶钮、Projects 行的 hover 淡入取 `transition()`；折叠/展开的宽度过渡仍未做（折叠是条件渲染，需单独设计） | `transition('opacity', 'fast'｜'base')` |

特例已在 §7 处理：Quota / Mock 的"菜单已打开"态命名为 `menuOpenSx`，离线钮改用 `statusHoverSx('error')`，`SidebarGroupHeader` 的小按钮并入 `quietIconSx`。

## 7. 页面内 Hover / Disabled（2026-12-29）

状态：已实现。token 在 `ui/theme/states.ts`（行内小图标另有 `iconActionSx`，在 `selection.ts`）。

**规则**：hover = Material 背景状态层（`action.hover`），裸图标再把字加深到 `text.primary`；**没有边框、轮廓，也不变主色**（主色只表示"选中 / 我在这里"）。disabled = `text.disabled` / `action.disabled*`，**不用 opacity**。键盘焦点只在 `:focus-visible`，沿用 MUI 默认 / `navFocusSx`。

| 类别 | 以前 | 现在 |
|---|---|---|
| 页面图标钮（折叠钮、编辑钮、Hub / Team / ProjectCard 角钮、结果面板操作、Sidebar 分组头的 ⚙ / +） | 灰 → hover **主色** | `quietIconSx`：灰 → `text.primary` |
| 文本钮（Add image、Connect provider 的返回、面板操作） | 灰 → hover 主色 | `quietTextButtonSx` |
| 带边框的选择卡 / 瓦片（Guardrails 作用域、策略类型、Image 起始卡、姿势 / 视角弹层、问答选项、IM 选项列表） | hover **边框变主色** + 底 | 只加底 `action.hover`，边框不变；选中仍是主色边框 |
| 插件控件（Thinking / Plugin / Record）hover | 选中态 hover 边框变主色；未选 hover 用 `action.selected` | 只用底层（`action.hover`） |
| disabled：Thinking / Plugin / Record 按钮、策略卡、策略行（继承禁用）、IM 选项、问答选项、素材选择瓦片、新会话模式切换 | `opacity` 0.5–0.65 | 字 `text.disabled`、边框 `action.disabledBackground`，不降 opacity |
| Projects 侧栏暂停行 | 整行 `opacity 0.45`，hover 回 1 | 字 `text.disabled`，hover 回 `text.primary`；选中的暂停行保持实心（不再变暗） |
| 版本号文字链接、模型卡复制钮 | 链接 hover 主色 / 复制钮 hover 主色 | 链接保持主色（链接语义，记为合理特例）；复制钮并入 `text.primary` |
| Quota / QuotaCell 文本钮 | hover 主色 | `text.primary` |

**导航特例的结论**

| 项 | 结论 |
|---|---|
| `SidebarGroupHeader` 小按钮 | 并入 `quietIconSx`（hover = 底层 + `text.primary`），与行的 hover 一致 |
| 离线钮的错误色 hover | **合理特例，保留并命名** `statusHoverSx('error')`：静止即是错误色，hover 只加底层并深一档（`error.dark`）；若改成 `text.primary`，指针一过"离线"信号就消失 |
| Quota / Mock "菜单已打开" | **保留为特例，命名** `menuOpenSx`（主色字 + `action.selected`）：它是弹层打开态，不是导航选中（实心），也不是 hover |
| 页面内文字链接 hover 主色 | 保留（链接语义） |

**不改**：`PayloadPanel` 的加载中半透明（内容刷新中，不是 disabled）；`ModelCard` 的 loading 淡出；ChoiceList 的键盘焦点环（键盘专属，已克制）。

**手机端两处修复**（根因在非手机壳的窄屏，即真实手机默认进入的布局；`?ui=mobile` 壳里本来就好）：

- Model Rules 头部的「+」被裁：`UnifiedCard` 头部与 `TemplatePageActions` 只在手机壳里允许换行；窄屏（< `sm`）非手机壳时按钮挤成一行，「New Model」被卡边裁掉。现在 < `sm` 头部、按钮行都可换行，操作条另起一行。
- 折叠卡里 Base URL / Plugins 的标签与内容不对齐：`ConfigRow` 的标签是带 `px: 1.5` 的 `TabButton`（为点击态的底），窄屏标签单独占一行、值没有内边距，文字被推进 12px。窄屏与手机壳里标签容器 `ml: -1.5`，文字与值左对齐，hover 底仍可见。桌面（label 列 168px）不变。

## 8. 动效 token 全站推广（2026-12-29）

`theme/motion.ts` 是唯一的动效来源：

| token | 值 | 用途 |
|---|---|---|
| `motion.duration.fast` | 120ms | hover / 焦点反馈：颜色、边框、背景、透明度 |
| `motion.duration.base` | 180ms | 有位移的变化：箭头旋转、卡片抬起（`transform`）、阴影、rail 宽度、`Collapse` |
| `motion.duration.slow` | 300ms | 整块配置面板展开、额度条宽度 |
| `motion.duration.highlight` | 600ms | "看这里"高亮渐隐（聚焦消息的边框/底色） |
| `motion.easing.standard` | `cubic-bezier(0.2, 0, 0, 1)` | 所有 transition |

`transition(props, speed)` 单速、`transitions({fast: [...], base: [...]})` 混合速度、`cardTransition` 是"悬停变色 + 抬起"的卡片（graph 节点、模型卡、规则卡、Bot 节点共用）。

**盘点（改前）**：手写 transition 约 80 处，时长 0.1 / 0.12 / 0.15 / 0.16 / 0.18 / 0.2 / 250ms / 0.3 / 0.6s 九种，曲线 ease / ease-out / ease-in-out / 无 / `.2s` 缩写 5 种，另有 `theme.transitions.create`（200ms）2 处、`Collapse timeout` 150/200/300、`Fade` 100。

**映射**：颜色/边框/背景/透明度 → fast；`transform`、`box-shadow` → base；宽度（额度条）→ slow；0.6s 聚焦闪 → highlight；`all` → fast。观感变化：0.15–0.2s 的 hover 统一为 120ms（略快）；图片/MCP/Projects 的箭头旋转 0.15–0.2s → 180ms；ImageHome 缩略图缩放 250 → 180ms；SketchCanvas 阴影 120 → 180ms；`all` 的 4 处守卫卡片只补了曲线；Collapse 的 150/200 → 180。
**保留**（不是 transition，不进守卫）：无限循环的 spinner / pulse / `StatusDots` 呼吸、graph 的 spotlight、`ModelsPanel` 延迟淡入、`el.animate` 的一次性描边、recharts 800ms 入场动画。

**折叠宽度过渡**：`Layout.tsx` 桌面 nav 不再在折叠/展开时换元素，而是同一个 `<nav>` 的 `width` 在「展开宽度」与 48 之间 `base` 过渡（`useRailMotion`：只在折叠状态翻转后的 ~200ms 内开过渡并保持展开内容挂载，所以侧栏随路由出现不会被误动画；折叠完成后仍是原来的 48px 竖条 + 菜单钮，停靠态与改前完全一致）。展开内容在折叠时 `fast` 淡出。`prefers-reduced-motion: reduce` 下取消宽度与淡出过渡（Projects 的 `useFoldTimeout` 已有同样约定）。手机壳 / 抽屉不变。

**守卫**：`scripts/check-style-literals.mjs` 新增 `transition` 规则（严格，无基线，基线 = 0）：`transition: '… 0.2s …'` 带时长字面量、`theme.transitions.create`、`<Collapse timeout={数字}>` 都会失败；`timeout={0}`、`transition: 'none'` 允许。`theme/` 目录内不扫描。
