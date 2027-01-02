# 聊天与 Composer Token

会话内容区（Transcript、消息气泡、Markdown、代码块、工具/思考卡片、决策与提问卡片、附件）、会话页头部、Chat 页和输入区（Composer、加号菜单、模型 / 模式选择、附件预览）的尺寸常量集中在 `frontend/packages/transcript/src/chatTokens.ts`。间距、文字、圆角、图标、动效、阴影和断点仍用全局 token（`space`、`textRole` / `fontWeights`、`radius`、`iconSize`、`motion`、`elevation`、`responsive`），颜色走 palette；这里只放聊天自己的行高档、阅读宽度、滚动上限、小标记和触摸行高。全局 token 的语义不改；严格守卫 `scripts/check-style-literals.mjs` 照常覆盖。会话呈现的总原则见 [conversation-surface.md](./conversation-surface.md)。

## 盘点结论

守卫已保证的部分（颜色、圆角、字号、字重档、图标、动效、间距、z-index）此前基本达标：消息间距 `messageSpacing`、用户气泡 `userBubble`、Markdown 样式 `conversationMarkdown` 都集中在 `transcript/conversationStyles.ts`，Composer 的纸面、圆角、阴影用 `radius.card` / `elevation.faint`。守卫不覆盖的尺寸类字面量散落在十余个文件，现已归口：

| 项 | 之前 | 现在 |
|---|---|---|
| 阅读行高 | `1.65` 写在 conversationText、conversationMarkdown、Composer 输入、Chat 页气泡四处；代码 `1.55` 写在两处；提示行 `1.4` 三处 | `chatLeading.reading / code / meta` |
| 用户气泡 | Transcript 用 `userBubble`（80%、py 1.25、右下 4px 尖角）；Chat 页自己一份（85%、py 1、无尖角） | 两处都用 `userBubble`（见下「观感变化」） |
| 阅读列宽 | `80%`、Chat 页 `780`、空会话 `650`、附件 chip `240` | `chatColumn` |
| 消息内可滚动块的最大高度 | 220 / 200 / 160 / 260 / 240（Transcript）、480（Markdown 回退代码）、210（手机代码块） | `chatScroll` |
| 左侧规线宽度 | `borderLeft: 2`（详情）、`3`（引用） | `chatRule.nest / quote` |
| 触摸行高 | `minHeight: 44` 六处，头部 `52`，会话条 `40`，卡片头 `24` | `chatRow.touch / header / bar / cardHeader` |
| 小标记 | 打字点 7、编号徽标 22、清单状态槽 16×20、标记 12、环线 1.5、附件缩略图 28、转圈 18 / 14 | `chatMark` |
| 折叠渐隐 | `26px`（代码）、`30px`（折叠文本） | `chatFade` |
| 淡出 | `0.4`（时间标记线）、`0.55`（已回答 / 过期选项） | `chatOpacity`（disabled 仍用颜色，不用 opacity） |
| 聚焦环 | 跳转高亮的卡片 `2px`（Composer 的 `3px` 在 `@tingly/composer` 的 `composerTokens.focusRing`） | `chatFocusRing.card` |
| 选择器与菜单宽度 | 模型 320 / 280 / 420、自动回答 340、更多 240、折叠条 320、命令名 200（Projects 自己的 `components/composerPicker.ts`）；悬浮预览 240 + 640 | `chatPicker`、`chatPreview` |
| 字重 | `fontWeight: 600 / 500` 字面量 | `fontWeights.semibold / medium` |

## 不属于聊天 token 的

Markdown 标题、段落、列表的 `mt/mb` 在 `conversationMarkdown`，已走 space 阶梯，保留；详情 Markdown（`conversation={false}`）故意用更大的标题，由 ConversationPane 测试固定，不动。代码配色用 prism 的 `github`（亮）/ `vsDark`（暗），代码块头与行内 code 用 `action.hover`，两个主题下均可读，保留。

## 观感变化

- Chat 页的用户气泡改用会话的 `userBubble`：最大宽度 85%→80%，上下内边距 8→10px，右下角 4px 尖角，与会话页一致。
- 其余替换保持数值不变，无观感变化；`chatPicker.modelLabel` 同时用于模型按钮与面板内容，两处原本都是 320。

## 例外

标题行高 `1.35`（`conversationMarkdown`）、斜杠命令名的 `maxWidth: '40%'`、Chat 页标题的 `maxWidth { xs: 200, md: 420 }` 是各自一处的局部值，不抽档；`chatPicker.modelLabel` 同时给按钮标签和面板内容用，若两者要分开再拆。动画 `pulse` 的 keyframes、`contain: 'inline-size'`、`calc(100vw - 32px)` 这类相对视口的上限留在原处；`messageSpacing = 3` 沿用 `conversationStyles.ts`。

## 包的边界（2026-12-31）

`chatTokens.ts` 随 transcript 一起进了 `@tingly/transcript`（`.design/transcript-package.md`）。它不再读 `@tingly/composer`：两包平级、互不依赖。两边共用的只有正文行高 1.65（`chatLeading.reading` 与 `composerTokens.leading`），Projects 的 `components/chatTokens.test.ts` 检查两者相等。只服务于 Projects 输入条的 `chatPicker` 移到 `packages/projects/src/components/composerPicker.ts`；没人用的 `chatColumn.attachmentChip`、`chatMark.thumb / spinner`、`chatFocusRing.composer` 删掉（composer 用自己的 `composerTokens`）。

