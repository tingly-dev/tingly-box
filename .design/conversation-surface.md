# 对话区底色与消息气泡

> 状态：**已定并实施**（2026-12-15）。范围：Workspace 里协调者对话和线程会话的对话区（`WorkspaceLayout` 主列、`ThreadPanel` 会话列）与用户气泡（`transcript/conversationStyles.ts` 的 `userBubble`）。
> 截图：`pr-assets` 分支的 `pr3199/`（before / after / option-b，en/zh，亮/暗），全表见 PR #3199 评论。例：亮色线程会话 [before](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3199/before-thread-en-light.png) / [after](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3199/after-thread-en-light.png)。

## 问题

对话区一直铺 `background.default`（亮色 `#f8fafc`、暗色 `#07090f`），显得“灰灰的”。这层灰不承担分隔作用：页头、面板、输入框本来就靠 `divider` 细线分开；卡片和工具行都有自己的边框。
用户气泡是 `primary` 8%/16% 的蓝色底加蓝色细边，在灰底上是整屏唯一一块无状态含义的品牌色（违反“不加额外颜色”）。

## 决定

对话区用纸面（`background.paper`，亮色白、暗色 `#11141c`），三类内容各有一种视觉：

| 内容 | 视觉 | token |
|---|---|---|
| 用户说的话 | 中性填充，无边框，右对齐 | `action.hover` |
| 助手回复 | 无气泡，直接排正文 | — |
| 卡片、工具行、线程行、代码块 | 纸面 + 细边框 | `background.paper` + `divider` |

不新增色值，全部复用主题 token，`claude`、`ds` 主题自动跟随（`ds` 的 `action.hover` 本身带淡蓝，属于该主题的中性色）。IM 聊天页（`ChatPage`）的用户气泡本来就是 `action.hover`，现在两处一致。

对比度（WCAG）：正文 `text.primary` 在气泡上 亮 13.4:1、暗 13.7:1、claude 16.0:1、ds 13.8:1；悬停页脚（时间/复制）`text.secondary` 在纸面上 亮 4.8:1、暗 9.8:1。“回到最新消息”是实心主色胶囊，加载胶囊自带边框和阴影，在白底上都清楚。
已知不足：气泡里的说明小字（`message.context`，`text.secondary`）在亮色气泡上 4.3:1，略低于 AA 4.5；与 Issue&PR 区等其他 `action.hover` 底上的次要文字同级，没有单独处理。

## 备选

- **(b) 中性填充 + 细边框**：同上，但气泡加 `divider` 细边。轮廓更清楚，但用户的话和卡片都成了“带边的框”，区分不了“我说的”和“对象”；没采用。
- **维持灰底，只把气泡改中性**：`action.hover`（`#f1f5f9`）放在 `#f8fafc` 上几乎看不出，气泡就得加边或加深，又回到上一条；而且灰底本身就是用户想去掉的。

## 测试

`ConversationPane.test.tsx` 的 “conversation presentation” 断言气泡底色等于 `action.hover`、没有边框；`WorkspaceLayout.test.tsx` 断言主列是 `background.paper` 而非 `background.default`。
