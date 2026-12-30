# 页面结构 token 与共享组件

状态：已实现（token `theme/page.ts`，组件在 `@tingly/ui`）。范围只含页面结构：容器、页头、分区标题、工具栏、加载 / 空 / 错误状态。浮层、断点、表单控件、按钮、卡片、文字角色各有自己的文档，这里直接引用：间距走 `space`，文字走 `text` 角色，图标走 `iconSize`。

## 1. 盘点（改动前）

| 部分 | 现状 | 问题 |
|---|---|---|
| 主站内容区 | `layout/styles.ts` `contentSx` = `space.page`，不设 maxWidth | 已统一，不动 |
| 手机壳内容区 | `MobileShell` 内联 `px: 2, py: 2` | 与 `space.page` 无关联 |
| Projects 页容器 | 四个页各写 `maxWidth` + `mx:auto` + `projectsPageInset`：Settings 760、Chats **860**、Projects 1040、IM 1040 | 860 没有依据；每页重复三行 |
| 远程主机页 | `p: space.panel, maxWidth: 1200` 套在主站内容区里 | 双重内边距，别的主站页没有 |
| 页头 | `PageHeader` 已是共享组件（17 个页用），但内部写死 `gap 2 / pb 2.5 / columnGap 1.25 / 72ch / gap 1.5` | 数值散在组件里 |
| 页头下间距 | `PageLayout` 用 `space.header`（2）；Projects 页手写 `mb: 3` | 同一个间距两种值 |
| 分区标题 | 远程主机页用 `subtitle1 + fontWeight 600` 手写两处 | 不是 `sectionTitle` 角色（h4） |
| 工具栏 | 各页手写 `Stack direction=row mb 2.5` | 间距不统一 |
| 空状态 | `EmptyState` 已共享，但内部 56 / 28 / `py 6 / 4` 写死；Projects 页调用处传 `fontSize: 40 / 32` 覆盖图标大小 | 同一个图标 28 / 32 / 40 三种 |
| 加载 | 页级 `PageLoading`（minHeight 400）；各页手写 `Box py:4 + CircularProgress`；骨架屏各页自建 | 手写 spinner 块 |
| 错误 / 重试 | 各页手写 `<Alert severity="error">` + 自己的 Retry 按钮 | 没有共享的重试形态 |
| 返回 / 面包屑 | 只有远程主机页有一个页头下的"返回"按钮；其余页靠侧栏导航 | 特例，见 §5 |

## 2. Token（`@tingly/ui/theme/page`）

| 名称 | 值 | 用途 |
|---|---|---|
| `pageWidth.form / default / wide` | 760 / 1040 / 1200 | 受限宽度页 |
| `phonePageInset` | `px 2, py 2` | 手机壳内容区 |
| `pageHeader` | `pb 2.5`、`gap = space.stack`、`titleGap 1.25`、`subtitleMt 0.5`、`subtitleMaxWidth 72ch`、`actionsGap = space.inlineLoose` | 页头内部 |
| `pageSection` | `headGap = space.inlineLoose`、`titleGap = space.inline` | 分区标题行 |
| `pageToolbarSx` | 单行 flex、`wrap` 仅在放不下时、`gap = space.inlineLoose`、`mb = space.header` | 列表上方筛选行 |
| `pageState` | `loadingMinHeight 400`、`loadingBlockPy 4`、`emptyPy {6, 4}`、`emptyIconTile 56`、`emptyIconSize 24`（= `iconSize.xl`） | 三种状态块 |

页头到正文的间距统一为 `space.header`（2）；区块之间 `space.stack`（2）；大分组之间 `space.section`（3）。页头标题是 `pageTitle` 角色（h1，h3 变体），分区标题是 `sectionTitle`（h2，h4 变体）。

## 3. 组件

| 组件 | 入口 | 说明 |
|---|---|---|
| `PageHeader` | `@tingly/ui/components/PageHeader` | 不变，内部改用 `pageHeader` token |
| `PageLayout` | 同前 | 不变；`PageLoading` 改为 `LoadingState` 的包装 |
| `PageContainer` | `…/PageContainer` | `width`（`pageWidth`）+ `inset`：`host`（默认，只限宽）、`embedded` / `standalone`（Projects 页，用 `projectsPageInset`） |
| `PageSection` | `…/PageSection` | 标题（h2）+ 可选 hint + 右侧 actions，下接正文；actions 留在标题行，不折到下面 |
| `PageToolbar` | `…/PageToolbar` | 筛选行，`role="toolbar"` |
| `LoadingState` | `…/LoadingState` | `variant="page"`（整页高度）/ `"block"`（卡片或列表） |
| `EmptyState` | 同前 | 不变 API，尺寸取 `pageState` |
| `ErrorState` | `…/ErrorState` | Alert + 可选 Retry（`onRetry`、`retryLabel`、`retrying`） |

窄屏规则：页头沿用 `PageHeader`（< sm 时标题和 actions 上下排，actions 靠左）；工具栏和分区标题行是单行，工具栏只在放不下时换行（吸取 ConfigRow 教训：不无故折行）；触摸目标沿用按钮 / 表单 token 的 44px，不在这里重复定义。

## 4. 迁移

已迁：
- Projects 包：Projects / Chats / IM 设置 / 设置页 → `PageContainer`；页头下间距 `mb: 3` → `space.header`；EmptyState 图标去掉 40 / 32 覆盖。
- 远程主机页 → `PageContainer width="wide"`（去掉双重内边距）、两个分区标题 → `PageSection`、加载 / 错误 → `LoadingState` / `ErrorState`。
- Bots 概览页手写 spinner → `LoadingState block`；用户用量页 Alert + Retry → `ErrorState`。
- 图片库筛选行 → `PageToolbar`。
- 手机壳内容区 → `phonePageInset`。

观感变化：Projects 页头下间距 24 → 16px；Chats 页宽 860 → 1040；Projects 空状态图标 40 / 32 → 28；远程主机页少一层 24px 内边距；其分区标题 14 → 16px；用户用量页 Retry 变成 Alert 内小按钮。

## 5. 特例与未迁

- Dashboard、Logs、Settings（System / AccessControl）、Image 的 Playground 等工作台式页面自带版式（Logs 整页是一张表格卡，高度 `calc(100vh - 48px)`），不套页头。
- 远程主机页的"返回工作区"按钮仍在页头下；其余页没有返回按钮，没有共享的面包屑。需要时再加 `PageHeader` 的 `back`。
- 图片库两处纯说明文字的空状态没有标题，`EmptyState` 要求 title，暂留。
- 骨架屏（`ScenarioPageSkeleton`、Dashboard、Projects 卡片）各按真实版式写，不统一。
- 页内其它手写 `CircularProgress` 多在按钮和对话框里，属于按钮 / 浮层，不在本期。
