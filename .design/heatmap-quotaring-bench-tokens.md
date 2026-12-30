# Heatmap / QuotaRing / Hub、Projects 深层页面、Bench 的 Token

`chart-tokens.md` 明确没动的三块：手绘图形（Token 热力图、QuotaRing、规则图箭头、Hub 页）、Projects 包里聊天和 composer 之外的页面、实验性的 Bench。这里盘点它们对已有 token 的覆盖，补齐缺的部分。观感基本不变。

## 盘点（改动前）

| 区域 | 已走 token | 仍是字面量 / 不一致 |
| --- | --- | --- |
| Heatmap | 配色 `dataviz.ts`（数据编码色）、圆角 `radius.mark`、动效 | 格子间距 / 最小最大边 / 星期列宽 / 图例色块 / hover 描边写在文件里；**tooltip 是一块写死的深灰卡（`grey.900`、`grey.700`、`common.white`、`overlay.onDark.*`）**，亮色主题下和 Dashboard 图表 tooltip（浅色 paper）不一致；统计条与标题重复写字号字重 |
| QuotaRing | 配色 `status.ts`（红黄绿） | 尺寸 20 / 18、线宽 2.5、轨道透明度 0.25、刷新态四分之一弧 25 散在 5 个文件 |
| 规则图箭头 `ArrowNode` | 颜色走 `text.secondary` | 盒 32、线宽 1.75、长 30、箭头 5、透明度 0.7 为默认参数字面量 |
| Hub 页 | 图标 `iconSize`、状态色 | 品牌图 28、状态点 6、字重字面量；QuotaRing 本身见上 |
| Projects 深层页 | 颜色 / 圆角 / 间距 / 图标已被严格 lint 覆盖；z-index、动效已走 token | 字重 400/500/600 字面量约 70 处；弹出面板宽度（300/320/440/480/500/520）和 `92vw` / `75vh` 上限在 10 个文件里各写一遍；小图标按钮 28、文件 tile 36、步骤徽标 22、浮窗 pill、设置对话框导航 200 / 标签 104、用量条 64 / 42 等 |
| Bench | 颜色 / 圆角 / 间距 / 图标已走 token | caption 上重复的 `lineHeight: 1.4`、overline 上重复的 `fontSize`（变体本身已是该值）、字重字面量 |

暗色主题：QuotaRing / 箭头 / 热力图格子在暗色下可读（见 PR 截图）；唯一的问题是热力图 tooltip 与主题 tooltip 不一致（下文）。

## Token

- `@tingly/ui/theme/chart`（只新增导出，已有值未动）
  - `heatmapGrid`：`cellGap` 3、`minCell` 10、`maxCell` 16、`dayLabelWidth` 34、`legendCell`（= `chartSwatch.tooltip`）、`hoverOutline` / `hoverOffset`、`rows` 8。
  - `quotaRing`：`size` 20、`sizeCompact` 18（rail 菜单触发器）、`stroke` 2.5、`trackOpacity` 0.25、`refreshingShare` 25。
  - `graphArrow`：`box` 32、`stroke` 1.75、`length` 30、`head` 5、`opacity` 0.7。
- `packages/projects/src/theme/tokens.ts`（Projects 包自己的，不进全局）
  - `panelWidth`（compact 300 / notice 320 / requests 440 / list 480 / peek 500 / wide 520）、`panelMax`（`92vw`、`75vh`、预览 `72vh`）、`panelSx(step)`。
  - `projectsBox`（actionButton 28、fileTile 36、stepBadge 22、resizeGrip 18）、`settingsLayout`、`floatingPill`、`usageRow`、`linkRow`、`libraryBox`。
  - 数值沿用页面原来的，没有合并档位；以后要收敛宽度档在这里改一处。

文字：字重一律 `fontWeights.regular / medium / semibold`；`fontSize: sm + lineHeight: 1.5` 换成 `textRole.caption`；变体已带的字号 / 行高（h6、overline、caption）不再重复写。

## 迁移清单

- Heatmap：`TokenHeatmap.tsx`、`DashboardHeatmapSection.tsx`（h6 的重复覆盖去掉）。
- QuotaRing：`QuotaRing.tsx`，调用方 `QuotaMenu`、`ServiceNodeQuota`、`SessionQuotaRing`（只换刷新态 25）。
- 箭头：`components/graph/ArrowNode.tsx`。
- Hub：`HubPage.tsx`。
- Projects：pages、notifications、`components/{project/{library,settings,links,diff,threads 的 popover 外壳},workdir,home,usage,panes,common,im}`；聊天消息渲染、composer、`ChatPage` 不动。
- Bench：`features/bench/*`。

## 本次可见变化

- 热力图 tooltip 由写死的深灰卡改为图表 tooltip 外壳（`chartTooltipSx`：paper 底、divider 边、`radius.row`、`elevation.floating`），文字走 `text.primary / secondary`，总量取 `getReadableAccent('success')`。亮色下变浅、与 Dashboard 其他图 tooltip 一致；暗色下仍是深色。
- Bench 提示文字行高 1.4 → 1.5（caption 变体的值）。
- 其他是纯等值替换，没有视觉差异。

## 留下的

- 一些 `lineHeight: 1.4` 在 Projects 链接行（`LinkItem`、`linkView`）保留：它们是刻意更紧的密集行，改成 caption 的 1.5 会改变信息密度。
- 手绘 SVG 不在 chart lint 范围；本次没有新增守卫（`QuotaRing` 只有一个文件含 `<svg>`，价值低）。
