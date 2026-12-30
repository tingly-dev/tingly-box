# 响应式 token — 盘点、断点表与规则

状态：已实现（`packages/ui/src/theme/responsive.ts`）。守卫：`scripts/check-style-literals.mjs` 的 `breakpoint` 规则（无基线）。

## 1. 规则

1. **页面级布局用 viewport 媒体查询，卡片/分栏里的组件用容器查询。** 导航抽屉、侧栏折叠、窄屏改结构（`useNarrow`）、对话框全屏、页面网格列数——看窗口；表格折叠列、日志分栏、工具栏换行、Team 向导——看自己所在容器的宽度（侧栏、抽屉、对话框都会让容器比窗口窄得多）。
2. **宽度阈值不写数字。** 视口取 `breakpoint.*` / `media.*`；容器取 `container.below|atLeast(tier)`；确需按控件实测宽度定的阈值（Dashboard 筛选条）用 `container.max|min(px)` 并在本地命名常量。
3. **改结构用 `useNarrow()`，只差几行 CSS 用 sx 断点。** `useNarrow()` = 手机壳 或 视口 < `breakpoint.sm`。
4. **网格**：固定列数 `grid.cols(n)`（`minmax(0, 1fr)`），卡片墙 `grid.fill(minPx)`（窄于一列时单列占满），最小列宽取 `gridMin.*`。
5. **新增宽度阈值先看下表**，能归到已有档位就不要新建；`responsive.ts` 之外出现 `(min-width: 数字` / `(max-width: 数字` / `innerWidth >= 数字` 会让 `pnpm lint` 失败。

## 2. 断点表

视口（`breakpoint`，px；前五档就是 MUI 默认，`theme.breakpoints` 与 sx 的 `{xs, sm, md, lg}` 与之一致）：

| 名 | 值 | 含义 | 使用处 |
|---|---|---|---|
| `xs` | 0 | 手机 | — |
| `sm` | 600 | 窄屏：改结构（`useNarrow`）、对话框全屏、`PHONE_QUERY` | `useNarrow`、`mobile.ts`、各 `*GuideDialog`、`ChatManageDialog`、`BotChatTable`、`InlineAlias`、`Composer` |
| `md` | 900 | 低于它导航成抽屉；侧栏折叠带的下界 | `Layout`、`useSidebarCollapsed`、`ProjectSettingsDialog`、`ModelProfileSelect`、`SvgEditor`、`ImageGenLightbox` |
| `lg` | 1200 | 低于它侧栏窗格堆叠/变抽屉；折叠带的上界 | `PaneLayout`、`SplitView`、`useSidebarCollapsed` |
| `xl` | 1536 | 未使用 | — |
| `wide` | 1280 | 仪表盘汇总行放 400px 侧栏 | `DashboardPage` |

容器（`containerTier`，px，容器内容盒宽度；比视口档低，因为容器还要让出侧栏与页边距）：

| 档 | 值 | 含义 | 使用处 |
|---|---|---|---|
| `xs` | 380 | 表格再折一档（名称整行） | `CredentialTable` |
| `sm` | 500 | 表格/行进入堆叠形态 | `CredentialTable`、`RequestJourney` |
| `md` | 760 | 表格去掉次要列；两栏表单变一栏 | `CredentialTable`、`NotifyGuide`、`RequestJourney` |
| `lg` | 900 | 列表/详情分栏堆叠（= 视口 `md`） | `LogSplitView` |
| `xl` | 1350 | 详情窗格宽布局 | `LogSplitView` |

`gridMin`：`tile` 140（平台选择）、`thumb` 168（图片库）、`card` 220（状态卡）、`wideCard` 460（凭证卡）。

## 3. 盘点结果（落地前）

- **字面量视口阈值**：`useSidebarCollapsed` 的 `900/1199.95`、`DashboardPage` 的 `1280`、`SvgEditor` 的 `760`、`ImageGenLightbox` 的 `innerWidth >= 900`、`mobile.ts` 的 `599.95`、`useNarrow` 里自己拼 `down('sm')`。
- **字面量容器阈值**：凭证表 `759/499/379`、`NotifyGuide` `760`、`LogSplitView` `899/1350`、`RequestJourney` `480/700`；`StatusBoard` `640`、Dashboard 筛选条 `519/960/980/1100`（本地常量）、`imageGenSession` 按列宽算出的阈值。
- **同一件事不同写法**：`759`（凭证表）与 `760`（NotifyGuide）是同一档的两种写法；`899`（LogSplitView）就是视口 `md`；`480/700`（RequestJourney）与 `500/760` 是近似档；`760`（SvgEditor）是 `md` 的变体。
- **`theme.breakpoints.down('sm'|'md'|'lg')`** 约 15 处，已是 token（与 `media.down` 等价），保留。
- **`containerType: 'inline-size'`** 8 处，统一为 `...containerRoot`（凭证表、NotifyGuide、StatusBoard、Dashboard 筛选条、LogSplitView）。
- **网格**：`repeat(auto-fill, minmax(min(…), 1fr))` 的 7 种手写形式（`min(100%, N)` / `min(N, 100%)` / 无 `min`）收进 `grid.fill`（凭证卡、平台选择、图片库、图片生成画廊/结果条、素材选择、状态卡）。`xs/sm/md` 对象写法的列数（ImageHome 3/5、UsageViews 2/n、ConnectProviderDialog 1/2/3 等）没有跨页面一致的"档位"，按页面保留。

## 4. 行为变化（已核对）

| 位置 | 之前 | 之后 | 影响 |
|---|---|---|---|
| 容器阈值 `max-width: 759/499/379/899` | 整数 px | `…-0.05px`（与 MUI `down()` 同） | 仅小数像素宽度的边界 |
| `RequestJourney` | 480 / 700 | 500 / 760 | 详情抽屉 480–500、700–760 宽时提前进入窄布局 |
| `SvgEditor` | 视口 ≤760 窄 | 视口 < 900 窄 | 760–900 宽的窗口里 SVG 编辑器默认只显示源码（可手动切分屏） |
| `AssetPicker` 等 `minmax(N, 1fr)` | 无 `min(100%, …)` | 有 | 仅容器窄于一列时（原来会溢出） |

其余替换逐字等价（`useNarrow`、侧栏折叠带、1280、凭证表、`LogSplitView`、`StatusBoard`、Dashboard 筛选条）。

## 5. 特例（不收进 token）

- **ResizeObserver / `useElementWidth` 的 JS 阈值**（`infoRail` 的 `minPanel`、`SplitView` 尺寸、`TokenHeatmap`、`CardGrid`）：按内容测量，不是布局档位。
- **`PHONE_QUERY`** 在 `mobile.ts`，由 `media.down('sm')` 加 `(pointer: coarse)` 拼成。
- **按列宽算出的容器阈值**（`wrapCardSpanSx`）：由 `WRAP_COLUMN_MIN` 推出，用 `container.min(px)`。
- **指针/悬停/动效偏好**（`(hover: none)`、`(pointer: coarse)`、`prefers-reduced-motion`）不是宽度，不在本规则内，守卫也不拦。
