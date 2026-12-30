# Mobile UI: a phone-native surface for AI Gateway and the Projects workspace

> Status: **in progress** (TEP-2558, issue #2558). Rolled out as stacked PRs, all behind an explicit opt-in (`?ui=mobile`, or 界面 in Settings); nothing changes by default. Implemented so far: tokens, `useIsPhone`, the shell preference, the phone shell with the 更多 page, the interface picker, the sub-page switcher, the phone layer for configuration pages, the model picker sheet and the Agent, Team and Image configuration pages. Not yet: the workspace screens, the viewport script (see Rollout).
> Prototype: `.design/mobile-prototype/index.html` (static, clickable, mock data; `?theme=dark`, `?frame=0`, deep-link states via `?s=tab,screen,thread,sheet,ptab`).
> Audit and mockups: `pr-assets/tep-mobile/` (`raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/tep-mobile/...`).

## The problem

The workspace is what people use on a phone most; the **Agent** pages come second. The two things people want from a phone are the **Agent** pages (is a client connected, copy a URL or key, glance at rules) and the **Projects workspace** (what needs me, answer an approval or a question, review a finished thread, send one instruction). Both are desktop UIs: a nav rail, nested cards, a board, a side pane, an info rail, a routing graph, three rows of composer pickers.

Shrinking them is not enough. The audit at 390×844 and 360×800 found no horizontal overflow, only desktop interaction on a phone: four stacked bars take ~28 % of a thread screen and the composer ~23 %; the board is behind a 30 px icon; the rule graph is 852 px wide inside a 268 px window; 16 of 18 visible controls on the workspace page and 35 of 36 on an Agent page are under 36 px; `.row-menu` / `.pin-star` exist only on hover. Visible area and interaction both change, so the phone gets its own style.

## What a phone is for (and not for)

| Phone: triage, respond, review, glance | Desktop only |
|---|---|
| Is anything blocked on me? Answer it | Compose a long brief, paste stack traces |
| Send one instruction to the coordinator or a thread | Drag/reorder rules, edit the routing graph |
| Read a thread's report and a change summary; resolve | Full diffs, side-by-side panes, floating windows |
| See that a client is connected; copy the URL / key | Provider/credential bulk editing, tables |
| Occasional management: copy/enable a team key, see a provider's status, re-authorise; change a rule's target model, enable/disable | Board orientations, layout/placement choices |

## Decisions

1. **A phone shell, not a squeezed desktop shell.** Same URLs, API client, stores, i18n and theme; different layout components. Automatic selection below `sm` on a coarse pointer is a rollout goal, not the default (`MOBILE_AUTO = false`). See Rollout for opt-in and switching back.
2. **Shared data and domain layer, separate presentation.** The mobile pages reuse the Projects data hooks and transcript model (`useProjectList`, `useProjectEvents`, `useTranscript`, `threadRequests`, `transcript/model`) and the generated API client. They do not reuse `ProjectPage`, `PaneLayout`, `ThreadPanel`, `StatusBoard` or the rules graph. Anything the data hooks don't export yet is exported from `@tingly/projects` (`embed.ts`) first.
3. **Fallback tier.** A route with no mobile page renders its desktop page inside the mobile frame (compact top bar, bottom tabs), i.e. today's responsive behaviour. Mobile pages replace this fallback one route at a time, so the shell can ship before every page exists.
4. **Workspace-first home (target).** The workspace is the main phone use, so the home tab is the workspace: **需要你回答** (approvals, questions, with inline buttons) first, then folded **可以 review** and **进行中** groups (the shared Disclosure pattern), then 项目 and 工作目录. It is cross-project, built from the project list and each project's threads/events (an aggregate endpoint is an optimisation, not a prerequisite). The tab badge counts what needs an answer. There is no separate inbox tab.
5. **工作区 · 智能网关 · 更多.** 更多 (`/more`) lists Dashboard, Design (drawings and optional Tingly-Design projects), and Credential, followed by System, preferences, Help and the desktop switch. Workspace and Design stay visible even when their power-ups are off. IM Bots belongs to Workspace, not 更多. Management stays two taps away. Team, MCP, Image API and Power-ups belong to Gateway. Bench is always listed under Power-ups with an Experimental badge; the Power-ups **settings** menu is available via 更多 → preferences.
6. **Docked actions in the thumb zone.** An approval or question docks above the composer with 48 px buttons (allow / deny; recommended answer / refuse). The less common choices ("本线程都允许 Bash…", "其他选项…") open a sheet. A finished thread docks "标记为已解决 / 继续追问". Nothing needed to answer scrolls out of sight.
7. **One-line composer; settings behind a sheet.** Attach, field, send/stop. Profile, model, effort and permission live in the thread menu → settings sheet. The composer must follow the on-screen keyboard (`visualViewport`, `100dvh`), and the tab bar hides while it is open.
8. **Concise by default.** The transcript defaults to the concise view on phones (tool runs folded to one line); details are one tap away. Thread info (branch, changes, context, tokens) is a sheet, not a rail. Changes are a read-only file summary; full diffs stay on the desktop. The per-segment layout, the two options and the recommendation are in `.design/mobile-session.md` (design approved; implementation pending).
9. **Agent: status first.** A stat strip (requests, error rate, latency) and a log link, then connection values as tap-to-copy rows (the full value, wrapped), then the rules as a list; a rule opens a sheet with its IF-steps stacked vertically and "更换目标模型". Graph editing and reordering stay on desktop (the page says so).
10. **One surface level.** Grouped lists (a rounded container, hairline-separated rows) replace nested cards on phones, so content keeps ~358 of 390 px instead of ~268. This departs from the desktop "keep card nesting" preference and is called out as an open question in the TEP.
11. **Sub-pages: a switcher bar, not a sidebar.** With at least two listed pages, tap the 44 px bar above the page to open the sheet. It shows the current page, subtitles and a check mark; choosing a page closes it. Workspace has its own navigation. [Gateway](./ui-redesign.md#智能网关导航) shares desktop order, pins and saved folds. The eye edits visibility in place. [Team](./team.md) is built in and always available, with Team Keys first. Its heading only folds the group; there is no global switch. Pinning is desktop-only. [`mobileSubPages.ts`](../frontend/src/shell/mobileSubPages.ts) skips `#add-profile` and `#add-team` actions, not real routes such as `/mcp/profile/new`. A route alone does not add a row.

## Sizes

Phones range from 320×568 (small, short) to 430×932 and beyond, with foldables and tablets above 600 px. The shell is fluid, not tuned to one size; there are no pixel-perfect device frames. The prototype (`?w=&h=`) and the viewport script check the matrix 320×568, 360×640, 375×667, 390×844, 412×915, 430×932, 844×390 (landscape) and 768×1024.

| Class | Rule | What changes |
|---|---|---|
| compact | width < 360 | gutters 12, 26 px large title, tighter buttons; nothing else |
| regular | 360–427 | the reference layout |
| large | 428–599 | gutters 20, 32 px large title; content still one column (a wider column, never a second one) |
| short | height < 700 | large titles shrink and drop the subtitle; dock, composer and tab bar tighten; the transcript keeps ≥ 40 % |
| wide | width ≥ 600 (foldable, tablet portrait, landscape phone) | tab bar becomes a left rail; **master-detail**: list left (340 px), thread or project right; no Back button; sheets become centred dialogs |
| flat | height < 500 | approval dock goes inline (question next to the buttons), composer and bars compact |

Rules that hold at every size: nothing overflows horizontally (long values wrap; code blocks scroll inside their own box), the approval buttons and composer always stay on screen, targets stay ≥ 44 px, and text never goes below 12 px. Sizes are decided with CSS media/container queries (and `100dvh`), not user-agent sniffing; the shell switch only decides *which* shell, the size class decides how it lays out.

## Style

- Type: 16 px body (also avoids iOS input zoom), 14 secondary, 12 caption minimum, 30 px large titles on tab roots, 17 px compact titles on pushed screens.
- Targets: ≥ 44 px everywhere, 48 px for primary and for docked buttons; rows ≥ 60 px with two lines.
- Status never relies on colour alone: glyph + word + colour (waiting, ready, running).
- Gutters 16 px; sheets with a 24 px top radius; segmented control (not underlined tabs) for 对话 / 线程 / 文件库.
- Colours, status colours and radii come from the existing theme and `@tingly/ui` tokens; the mobile kit adds tokens (`tapMin`, `tapPrimary`, `bottomNavHeight`, `sheetRadius`, safe-area helpers) there, so the strict style-literal guard still holds.
- No hover: anything hover-only becomes visible (the `LazyTree` `@media (hover: none)` pattern); tooltips are off on touch.
- Real routes: the browser/OS Back pops a screen; sheets push a history entry so Back closes them.
- Safe areas (`viewport-fit=cover`, `env(safe-area-inset-*)`), `theme-color`, `overscroll-behavior`, reduced-motion respected.

## Mobile kit (`@tingly/ui`)

`BottomTabs`, `LargeTitleHeader`, `CompactHeader`, `GroupedList` / `ListRow`, `DockedActions`, `BottomSheet`, `SegmentedControl`, `Toast`, plus `useIsPhone`. Built on MUI primitives, tested with a `matchMedia` stub.

## Configuration pages on a phone (Agent, Team, Image, the model picker)

The shell made every page reachable (decision 11); the configuration pages themselves still rendered their desktop layout in a 390 px column: a rule graph 600+ px wide cut off on the right (the target model, the one thing you would change, was off screen), vertical one-character buttons in the rules header, connection values cut to "http://l…", a keys table wider than the screen, 30 px icon buttons, and centred desktop dialogs. This section is how those pages work in the phone shell. **Nothing here changes the desktop**: every rule below applies only inside `MobileShell`.

### Pages

| Section | Pages (route) | On a phone |
|---|---|---|
| Agent | Claude Code (`/agent/claude_code`), its profiles (`…/profile/:id`), Claude Desktop, Codex, OpenCode, Pi, WorkBuddy, DeepSeek, Xcode, VS Code, Cursor, Custom | header + status, connection rows, rules list; config dialogs (自动配置 / 配置指南) as sheets |
| Agent · SDK | OpenAI, Anthropic, VModel, Embedding, Decisions | same template: connection rows (if any) + rules list |
| Agent · rules | the rule card list and the rule editor (targets, tiers, plugins, conditions) on every page above, Team and Image API | phone rule card (below) |
| Team | a Team (`/agent/team`, `/agent/team/:teamSlug`), Team Keys (`/agent/team/keys`) | header actions, keys as a grouped list (copy / reveal / limits / move / delete), Team settings and key dialogs as sheets |
| Image | [New drawing](./image-workspace.md) (`/image/playground`), recent drawings (`/image/profile/:profileId`), prompt assistant (Idea to Prompt and Image to Prompt), Library | Forms one column; Library a two-column grid |
| Model picker | the dialog that opens from a rule's target, "+ 模型", "新建模型" (and every other `ModelSelectDialog` host) | full-screen sheet, two steps (below) |

### One phone layer instead of per-page phone copies

Most of these pages are one template (`TemplatePage`: header, connection card, rules) and a handful of shared parts (`ConfigRow`, `UnifiedCard`, `RuleCard`, dialogs). The phone treatment lives in those shared parts and in a theme layer the shell adds, so a page gets it without a phone copy of itself:

- **`usePhoneShell()`** (`@tingly/ui/hooks/usePhoneShell`): true inside `MobileShell`. Components switch on it, not on the viewport: `?ui=mobile` on a laptop must look like the phone, and a narrow desktop window must not. (`useIsPhone` still only decides which shell `auto` mounts.)
- **Phone theme layer** (`@tingly/ui/theme/phone`), applied by `MobileShell` over the app theme: dialogs open as **bottom sheets** (full width, 24 px top corners, at most the visible height, actions pinned at the bottom above the home indicator); `fullScreen` dialogs stay full screen. Buttons, icon buttons, toggle buttons, tabs and menu items get a **44 px** minimum; text inputs a 44 px row and **16 px** text (no iOS zoom); a small control drawn over something else (a thumbnail's remove ×) opts out with `PHONE_COMPACT_CLASS`, since a 44 px button would cover what it sits on.
- **Keyboard**: the shell tracks `visualViewport` and sets `--phone-viewport-height` (and the visible area's top); dialogs and sheets size to it, so the field you type in and the sheet's Save stay above the keyboard; a focused field scrolls into the middle of the page.
- **Sticky actions**: a sheet's actions are its last row and never scroll away. Pages save as you change things (rules, flags, toggles, Image profiles), so pages have no Save bar; a page whose main action sits under a long form (Image's Generate) keeps it stuck to the bottom of the screen while the form scrolls.
- **Destructive actions confirm** (delete rule, delete target, revoke key, delete profile) through the existing confirm dialogs, which are sheets here.
- **No hover-only controls**: what desktop shows on hover (a target's tier arrows, delete, limits) is in the phone rule card's row menu.

### Model picker: a full-screen sheet in two steps

A sheet, not a page: it is opened from a dozen places, each with its own context (which rule, which target, add or replace, one or several models), and returns to the same scroll position; a route would have to serialise all of that. It is a full-screen dialog, and the system Back closes it (it pushes a history entry while open).

```
 Step 1: providers              Step 2: models (opens here when a model is already chosen)
┌──────────────────────────┐   ┌──────────────────────────┐
│ ✕   选择模型              │   │ ✕   选择模型              │
│ [🔍 搜索凭证           ]  │ ← │ ‹ OpenAI · Key       ⟳ ✎ │  ‹ = back to providers
├──────────────────────────┤   │ [🔍 搜索模型           ]  │  sticky
│ API Key (3)               │   ├──────────────────────────┤
│ ◎ OpenAI           ✓  ›  │   │ 最近                      │
│ ◎ DeepSeek            ›  │   │  gpt-5.6-sol          ✓   │  56 px rows, check = selected
│ OAuth (2)                 │   │  gpt-5.6-luna             │
│ ◎ Claude Code         ›  │   │ 全部 · 24                 │
│ …                         │   │  + 自定义模型             │
│                           │   │  gpt-5.6-terra            │
│                           │   │  …          ‹ 1 / 3 ›     │
│                           │   ├──────────────────────────┤
│                           │   │ 额度  5h ▓▓▓░ 62%  ⟳     │  quota, pinned
└──────────────────────────┘   └──────────────────────────┘
```

- It opens on the models of the selected provider (else the last used one; with neither, on the provider list); "‹ provider" goes back to the provider list. A check marks the selected provider and the selected model.
- Search stays at the top while the list scrolls; models are one column of 56 px rows (the desktop card grid, one card wide); the new / recent / starred sections stay; quota stays pinned under the list.
- Multi-select (新建模型 → 多选) keeps its count and "添加" in the bottom bar.

### Agent page

```
┌──────────────────────────┐
│ ✳ Claude Code   智能网关 ⌄│  sub-page switcher (exists)
│ Claude Code  ⓘ ⧉          │
│ ● 已接入 · 今日 1842 次     │
│ [日志] [快速开始] [自动配置] │
│┌────────────────────────┐│
││ Base URL     ⧉ [Local|Docker]│ label row: name, copy, switch
││ http://localhost:12580/  ││ the full value, wrapped
││ tingly/claude_code       ││
││ API Key            ⧉ 👁  ││
││ mock-model-token         ││
│└────────────────────────┘│
│┌ 模型规则 ⓘ ─────────────┐│
││ [⚡测试全部][🔑连接 AI][+ 新建模型]│ actions wrap under the title
││┌──────────────────────┐││
│││ claude-sonnet-5  ⚡ ⋯ │││  rule: name, probe, menu
│││ [1M: Off][Endpoint: Auto]│││
│││ IF 1                  │││  a condition, read-only
│││ token ge 60000        │││
│││ deepseek-v4-pro     ⋯ │││
│││ + 添加模型             │││
│││ (条件请在桌面版编辑)    │││
│││ Others · T0           │││
│││ gpt-5.6-sol         ⋯ │││  target row → model picker
│││ ◎ OpenAI              │││  ⋯ = tier up/down, credential, limits, delete
│││ + 添加模型             │││
│││ + 兜底层               │││
││└──────────────────────┘││
│└────────────────────────┘│
└──────────────────────────┘
```

- **Connection rows** (`ConfigRow`): the label, copy and switches (Local | Docker, 官方源 | 镜像源) on the label line, the full value wrapped below it; tapping the value copies it too.
- **Rules header** (`UnifiedCard`): the actions wrap below the title instead of squeezing it.
- **Phone rule card**: the rule's header (name, 1M, Endpoint, plugins, probe, "⋯" menu: enable/disable, plugins, delete) stays; the graph becomes a list: tiers T0, T1… with one row per target (provider logo, provider, model); tapping a target opens the model picker on it; its "⋯" moves it between tiers, edits the credential, sets limits, deletes it (confirmed); "+ 添加模型" per tier, "+ 备用层级" under the last. Smart conditions show as stacked IF steps, each with its targets (tap to change the model); adding or editing a condition, and reordering rules (drag), stay on the desktop (the card says so).
- Claude Code's 使用方案 / Slots / Plugins chips wrap as they do; the profile page's 启动 | 设置 row follows the `ConfigRow` rule.

### Team

- A Team page is the Agent template plus the Team header (per-team enable switch, scope, guide, limits, settings, duplicate as 44 px icon buttons that wrap) and the Team keys section.
- **Team Keys**: per Team a grouped list instead of the table: the key's name and user, the masked key with reveal and copy, a "⋯" with limits, move to another Team, delete (confirmed); "创建令牌" stays per Team. Creating, the limits editor, moving and Team settings are sheets.

### Image

- Image API (`/image/api`) is the Agent template under Gateway → API.
- Playground, profiles, Idea to Prompt, Image to Prompt: already one column; the phone layer sizes their controls. The prompt field's buttons (copy, snippet, open file, expand) take a row above the text instead of a column beside it, and Generate stays at the bottom of the screen while the form scrolls.
- Library: a two-column grid of thumbnails (it was one column, a screen per image); deleting a snippet asks first (desktop keeps one tap).
- Desktop-only: the inpainting canvas and drag-to-reorder references (they render, but are not tuned for touch).

### Desktop-only on a phone

Editing and reordering smart conditions, dragging rules, the rule flags raw editor, provider bulk editing, the routing guide animations. Their entry points stay visible where they are cheap (they open as sheets and work, just not tuned), and the rule card tells you where to go for conditions.

## Narrow layout and mobile tokens

Two things are "mobile": the **phone shell** (`?ui=mobile`, `usePhoneShell()`) and the **narrow layout** — the desktop app in a window or browser narrower than MUI's `sm` (600px), which is what a real phone browser shows by default (`MOBILE_AUTO` is off). Both obey one rule, so the narrow layout never needs a second copy of a page.

### The principle: keep the row, fold the actions into a menu

The user's direction (2026-12-30): mobile is special only in that its secondary actions are *collapsed*, not re-laid-out as a second design. A row keeps the shape it has on the desktop — name (and its chips) on the left, one primary control at the right — and every other action moves into a single ⋯ menu. No page grows a "controls on their own line" row.

Below `sm` (and in the phone shell, whatever the window width):

1. **The row stays one row.** Name and chips wrap *within the title area* (a chip line under the name is fine); the actions never share that wrap, so nothing overlaps.
2. **Visible: only what the row is for** — the primary action (Create token), a state switch (bot on/off), the expand arrow.
3. **Folded into ⋯ (`useNarrow()`):** test, plugins, restart, settings, delete, and the like. The menu is the one that already exists on the desktop (`GraphSettingsMenu`) or a small one built from the same items; a result that used to appear as a pill opens in the details dialog instead.
4. **A value gets the full width** under its label (`ConfigRow`): label and its actions share line one and the value wraps on line two instead of being cut to `http://l…` — a long value genuinely needs the line; its copy / mode controls are the value's own, not secondary actions.
5. **A different structure beats a squeezed one:** a table becomes a list, the rule graph becomes `PhoneRuleTargets`.

From `sm` up nothing changes: all actions inline.

### Tokens

| Token | Where | Decision |
|---|---|---|
| Narrow breakpoint | MUI `sm` (600px); `PHONE_QUERY` = `sm` + touch for the shell default | Kept. Rail/sidebar geometry keeps its own 900/1200 (`layout-tokens.md`); there is no separate "phone" breakpoint in layout code. |
| `useNarrow()` | `@tingly/ui/hooks/useNarrow` | Phone shell or viewport < `sm`. This is *the* switch for "collapse into the menu" and for list-vs-table structure; `usePhoneShell()` stays for things only true in the shell (bottom sheets, 44px targets, safe area). |
| Card header | `UnifiedCard` | Wraps below `sm` (title line, page actions line); page-level actions stay visible. |
| Rule header | `ModelRequestHeader` + `GraphSettingsMenu` | One row: name · ⋯ · expand; chips (1M / Endpoint) on a line under the name; Plugins chip, ⚡ test and the drag handle fold into ⋯ (Quick test, Plugins, Pin to top). |
| Touch target | `mobile.tapMin` 44 / `tapPrimary` 48 | 44px minimum for buttons, icon buttons, tabs, menu items when the pointer is coarse and the width is below `sm` (`narrowTouchStyles`, `PHONE_QUERY`) — in the shell and in a phone browser alike; a mouse keeps compact controls. Sheets and 16px fields remain shell-only. |
| Tab bar | `tabBarActionSx` in `theme/mobile.ts` | Height (`bottomNavHeight`), label (`micro`, semibold when selected) and keyboard focus (`navFocusSx`) are one token, not written in `MobileTabBar`. Selected = primary text/icon colour, not the rail's solid fill (decided). |

### Inventory (390px, narrow layout and phone shell)

Fixed through the principle: **Model Rules rows** (name and controls overlapped → one row, actions in ⋯); **Bot rows** (switch + name stay, restart / settings / delete fold into ⋯); **Team keys** (wide table → list; the Team's name is the link, so "Open Team" goes, and "Create token" stays); **ConfigRow** on the narrow layout (value cut to `http://l…` → wraps on its own line).

Checked, fine: Credentials rows, Dashboard header and stat cards, MCP tool headers (wrap acceptably), UnifiedCard headers (Claude Code, VModel), System preferences.

Not changed: the Credentials, Guardrails and Logs tables scroll sideways inside their frame (a known, accepted table behaviour; list variants are a later per-table decision).

### Entering the phone shell

Today only `?ui=mobile` or 界面 → 手机版 enters it. Recommendation: **do not auto-enter yet.** The narrow layout is now usable on its own, so a phone browser works without a mode switch, and `MOBILE_AUTO` should wait until the workspace screens (rollout 2–3) exist. When it is turned on, `PHONE_QUERY` (≤ 599px **and** coarse pointer) is the trigger, with the 界面 switch still overriding it.

### Decisions (user, 2026-12-30: "按你推荐来")

1. **Touch minimum outside the shell: yes**, for a coarse pointer below `sm` (`narrowTouchStyles`); a mouse in a narrow window keeps compact controls.
2. **Tab bar selected tab: quiet colour change**, not the rail's solid fill.
3. **Phone shell stays opt-in** (`?ui=mobile` / 界面 switch); revisit auto-entering (`MOBILE_AUTO`, `PHONE_QUERY`) when the workspace screens (rollout 2–3) land.

## Rollout

0. Foundations: mobile tokens, `useIsPhone`, the shell switch (an explicit `?ui=mobile`; `auto` stays desktop until `MOBILE_AUTO` is turned on in `src/shell/uiShell.ts`), the viewport screenshot script. No change by default. *Tokens (`@tingly/ui/theme/mobile`), `useIsPhone` and the switch (`src/shell/uiShell.ts`) are in; the script is next.*
1. Shell (implemented): `Layout` mounts `MobileShell` on opt-in. Choose 界面 → 手机版 in System › Preferences or the rail preferences menu, or use `?ui=mobile`. 更多 → 使用桌面版界面 or `?ui=desktop` switches back. `ui.shell` is per browser, not synced. The workspace tab shows a dot, not yet a count. See decisions 5 and 11 for navigation.
2. Workspace home: needs-you with inline approve/answer, folded groups, projects and folders, new-task sheet.
3. Workspace screens: project (对话 / 线程 / 文件库), folder session, thread page with docked actions, sheets, keyboard handling, master-detail at ≥ 600. *The thread page's transcript layout is designed in `.design/mobile-session.md` (approved; implementation pending).*
4. Review: report + change summary, resolve, follow-up.
5. Agent and 更多: Agent list, status, copy rows, rule sheet; Team and Credentials phone pages. *Configuration pages (see "Configuration pages on a phone"): the phone layer (`@tingly/ui/theme/phone`, `usePhoneShell`, `useBackToClose`), the model picker sheet and the Agent pages (stacked `ConfigRow`, wrapping `UnifiedCard` headers, `PhoneRuleTargets` in place of the graph) the Team pages (`SharingKeysList` in place of the keys table and grid rows) and the Image pages (prompt toolbar row, sticky Generate, two-column Library) are in.*
6. Sweep and install: remaining routes, web app manifest and icons. Push notifications are a separate decision.

## Testing

- A viewport script (Playwright against `pnpm dev:mock`; Chrome setup as in the `ui-preview` skill) walks the phone routes over the size matrix above, light and dark, and asserts: no horizontal page overflow, interactive elements ≥ 44 px, thread transcript ≥ 60 % of the viewport with no dock open; it saves the PNGs for the PR. It also runs a keyboard-open state (emulated `visualViewport`).
- vitest component tests with a `matchMedia` stub (as `Composer.test.tsx` does) for the shell switch and each mobile page's behaviours (inline approve, sheet open/close on Back).
- Desktop regression: 1440×900 screenshots before and after each phase; the desktop bundle must not grow (mobile pages are lazy chunks).

## Open questions

The list in TEP-2558 is authoritative; at the time of writing: tablet portrait (proposed: master-detail at ≥ 600), how a phone reaches the box (LAN / tunnel / IM only, HTTPS for install), Web Push, rule editing depth on phones, and whether the grouped-list surface should replace nested cards on phones.
