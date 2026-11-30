# Composer control rows — redesign for desktop

> Status: **design only** (2026-11-30). No product code was changed and no PR
> was opened. Prototype pages live in `.design/composer-redesign/`; rendered
> screenshots are in the project library
> (`outputs/redesign-composer-control-rows/`), light zh only.
>
> Scope: the **desktop** composer of a Projects thread / folder session. The
> phone composer is deliberately unchanged (see `.design/mobile-session.md`
> and §4.5). The redesign covers the model/profile identity, the effort /
> permission / auto-answer controls, and the status line currently under the
> box.
>
> Screenshots: `scheme-a.png`, `scheme-b.png`, `scheme-c.png` (wide + narrow),
> `ring-detail.png` (states + expanded popover), `naming.png` (three
> truncation rules). The HTML is the source of each image.

## 0. Recommendation in one paragraph

Keep the input at the top of the composer card and split the area under it
into **two rows**: a **model row** (`profile + model`, right end = the status
ring) and a **control row** (`attach · effort · permission · auto-answer … send`).
The control row adapts to the composer's width: all four controls on a wide
pane; `auto-answer` folds into **更多** first, then `effort`; `permission`
stays visible; the ring and Send never move. Long model ids keep **their tail**
(the version/variant) via the existing measured `keepTail` helper, with the
full id in the tooltip and the model menu. The status line under the box is
replaced by a **24 px ring**: arc = context fill, track = quota health, centre
= the existing `ThreadStateMark`; click opens the old status line's full
content in a popover. This is option **C** below.

## 1. Current state

### 1.1 Every control in the composer area

| # | Control | Component | What it sets | How often it changes |
|---|---|---|---|---|
| 1 | Text + Send/Stop | `Composer.tsx` | the message | every turn |
| 2 | Attach | `Composer.tsx:343` | files for this message | often |
| 3 | Profile (配置) | `ProfileSelect.tsx` / `ThreadSettingsPickers show="model"` | which Claude Code profile routes the turn | rarely (per thread) |
| 4 | Model | `ModelSelect.tsx` / `ModelPicker.tsx` | tier / concrete model id (`--model`) | rarely (per thread) |
| 5 | Effort (推理力度) | `EffortPicker.tsx` | thinking budget | occasionally, per task |
| 6 | Permission (权限) | `PermissionModeSelect.tsx` | how far the agent goes without asking | occasionally, safety-critical |
| 7 | Auto-answer | `AutoAnswerSelect.tsx` | whether/when a suggested answer is taken | set once, safety-critical |
| 8 | Message detail (详细/简洁) | `MessageDetailControl` | how much the transcript shows | rarely |
| 9 | Issues / PRs strip | `ComposerStrip.tsx` | the thread's links | rarely, conditional |
| 10 | Status line | `SessionStatusLine` → `RouteStatusLine` | route, context, tokens, quota | read after a turn |

Today the desktop composer passes controls **3–7 as one `leftSlot`**
(`ThreadPanel.tsx:696-716`, rendered at `Composer.tsx:519`), in one wrapping
flex row under the textarea. There is no distinction between "identity"
(3–4) and "behaviour" (5–7). The screenshot in the task shows the result:
profile + model + effort + permission fill the row, and auto-answer wraps to a
second line because the model id is long.

The phone already solved this differently: one settings icon
(`ThreadPanel.tsx:692-695`) opens a sheet with 3–7, and the composer keeps
only attach / settings / input / send (`.design/mobile-session.md` §4).
This redesign brings the desktop to a comparable hierarchy without hiding
the controls behind a tap on wide screens.

Frequency, in product terms:

- **Every turn**: text, send/stop, attach.
- **Every glance**: the model identity and the session's health.
- **Occasionally change**: effort, permission, auto-answer (all per thread;
  permission and auto-answer also decide what runs without the user).
- **Rarely / at setup**: profile, model.
- **Reference, not control**: message detail, links strip, status line.

### 1.2 What the status line is

`WorkdirPage.tsx:395-398` renders `SessionSlots.statusLine` in
`ThreadPanel`'s `belowComposer` (`ThreadPanel.tsx:745`), so it exists for
**folder sessions only**; project threads show quota/context in the info rail
(`QuotaCard.tsx`) instead. It is:

- **Route** — the requested model, then `→ provider_model @ provider_name`
  and the scenario in the tooltip (`RouteStatusLine.tsx:73-83`).
- **Context** — an 8-cell bar and `%` of the latest turn's context window
  (`:84-96`).
- **Session tokens** — `↑ input+cache ↓ output · cache %` (`:97-102`).
- **Quota windows** — each non-balance window's text, amber at ≥80 %, red at
  ≥90 % / limit reached, reset time in the tooltip (`:103-112`).
- **Balance** and **quota exhausted** (`:113-123`).

**Refresh:** usage is totalled from the transcript's `usage` events, one per
turn; the route is re-fetched when `profile`, `tier`, `lastModel` or the
number of usage events changes (`SessionStatusLine.tsx:26-36`). So it is a
**per-turn snapshot**, not a live meter: it updates when a turn ends, and
when the launch changes. The rail's quota card uses the same data re-read
after each turn.

**When the user needs it:** after a turn (what did it route to, how much
context is left, did it cost a lot), before sending a long task (will it
compact?), and when requests fail or slow down (quota near/exhausted). It is
read **occasionally**, not every message — which is exactly why it can move
behind a glyph, provided the alarm states (context ≥80 %, quota ≥80 % /
exhausted) stay visible without a click.

### 1.3 What breaks today

1. **One row for four controls + one hidden wrap.** The model id is the
   longest item and it pushes auto-answer onto a second line. Longer
   permission labels make it three rows.
2. **The wrong end is kept.** `ModelPicker.tsx:61` uses CSS
   `textOverflow: ellipsis`, so a clipped id keeps
   `accounts/fireworks/models/…` and loses `deepseek-v4p1-flash-1017` — the
   part that identifies the model.
3. **The status line is a separate multi-segment caption under the card.**
   At narrow widths it wraps; it is read only occasionally; it competes with
   the composer's bottom edge, and its alarms are buried in body text.
4. **The data is duplicated** with the rail's quota/context cards, in a less
   legible form.
5. **The phone does not have this problem**, because it moved the controls
   into a sheet; the desktop did not follow.

## 2. Layout options

All three keep the input first (the current muscle memory), never wrap the
model row, and move the status line out of `belowComposer`. They differ in
**where the ring lives** and **how much the control row shows**.

### Option A — two rows, everything visible

```
[ textarea ]
[ profile  ·  model                      ]   model row (full width)
[ attach · effort · permission · auto-answer ···· ◔64%  send ]   control row
```

- Model row: `profile + model`, full width, never wraps; truncates only
  when needed.
- Control row: all four controls, then the ring + `%`, then Send/Stop.
- Status line under the card: removed.
- **Pro:** the literal split the task asks for; every control is one click;
  ordering changes the least.
- **Con:** the control row can wrap again at medium widths, which recreates
  the present bug (just moved down); the ring sits right next to Send and
  competes with it; the model row's right side is wasted.

### Option B — compact control row

```
[ textarea ]
[ profile · model ······················· ◔64% ]   identity row + ring
[ attach · permission · auto-answer · 更多 ····· send ]   control row
```

- Model row: identity + ring on the right.
- Control row: only the two **autonomy** controls (permission, auto-answer)
  + **更多**; effort (and optionally message detail) live in the menu.
- **Pro:** one control line at any width; the ring is clear of Send; less
  noise.
- **Con:** effort is hidden even when there is plenty of room; every effort
  change costs a tap; choosing "the two" is arbitrary (see §6).

### Option C — identity row with the ring + adaptive control row (recommended)

```
wide:      [ textarea ]
           [ profile · model ·············· ◔64% ]   identity row
           [ attach · effort · permission · auto-answer ···· send ]
narrow:    [ profile▾ · …v4p1-flash-1017 ······ ◔ ]  identity row
           [ attach · permission · 更多 ·········· send ]
```

- Model row: identity + ring at the right end (like B).
- Control row: all four at wide; `auto-answer` folds into **更多** below
  ~560 px, then `effort` below ~440 px; `permission` stays; Send stays.
  The ring and Send never move.
- **Pro:** wide panels get A's discoverability; narrow panels get B's
  compactness; the ring is with the identity, not with Send; no third row.
- **Con:** needs container queries and two breakpoints; the **更多** content
  changes with width (test both).

### Control ownership

| Control | A | B | C (recommended) |
|---|---|---|---|
| Profile | model row | identity row | identity row |
| Model | model row | identity row | identity row |
| Effort | control row | **更多** | control row → 更多 < 440 px |
| Permission | control row | control row | control row (always) |
| Auto-answer | control row | control row | control row → 更多 < 560 px |
| Attach | control row, left | control row, left | control row, left |
| Send / Stop | control row, right | control row, right | control row, right |
| Status ring | control row, before Send | identity row, right | identity row, right |
| Message detail | above the card (unchanged) | above (or 更多) | above the card (unchanged) |
| Links strip | above the card (unchanged) | above (unchanged) | above the card (unchanged) |

### Wrap and narrow behaviour (C)

The composer card becomes a **container** (`containerType: inline-size`) and
the breakpoints are **container widths**, not viewport widths — the thread
can be a side pane or a floating window inside a wide screen. Container
queries are already used in this codebase (`StatusBoard.tsx:71`,
`DashboardFilterBar.tsx:145`).

| Composer width | Model row | Control row |
|---|---|---|
| ≥ 560 px | profile full + model (tail kept) + ring + `%` | attach + effort + permission + auto-answer + send |
| 440–559 px | profile short + model tail + ring + `%` | attach + permission + auto-answer + **更多** + send |
| 360–439 px | profile icon only + model tail (≥14 chars) + ring | attach + permission + **更多** + send |
| < 360 px | icon + model tail + ring | attach + permission + **更多** + send (or the phone-style single settings icon if it still does not fit) |

Rules that do not change with width:

- The model row is `nowrap`; only its labels truncate. It never becomes a
  second line.
- The control row is one line; overflow **moves controls into 更多**, it
  never wraps. (A wraps; that is its main weakness.)
- The ring and Send/Stop are `flex: none`; they never shrink or move.
- **更多** is a text button (not a bare `⋯`) so it is discoverable; its menu
  names what it holds and shows the current value of each.
- On a coarse pointer every control is ≥44 px; the phone itself never uses
  this layout (settings sheet instead).

## 3. Name truncation

The example id is 44 chars; the row starts at ~800 px and can shrink to
~360 px in a side pane.

| Approach | Result for the example | Verdict |
|---|---|---|
| **Tail kept** (front ellipsis) | `…deepseek-v4p1-flash-1017` | **Recommended fallback.** The version / size / variant is the distinguishing part. The repo already has `keepTail` (`infoRail.tsx:95-111`) and a width-measuring wrapper (`CopyValue`, `:120-158`) that never lets a second, silent CSS ellipsis eat the end. |
| **Middle ellipsis** | `accounts/firew…v4p1-flash-1017` | **Not the default.** Keeps both ends, but needs two measured cut points; two ellipses are harder to scan; the middle is often the variant (`deepseek-v4p1`), so it is not the least valuable part. Reserve it for a non-path id where both the provider and the version genuinely distinguish. |
| **Hierarchical fold** | `<provider icon> deepseek-v4p1-flash-1017` + `Fireworks` | **Recommended first pass** when the id matches `accounts/<provider>/models/<name>`: drop `accounts/` and `models/` (pure noise), keep the short name and show the provider as an icon/label. Falls back to tail-kept for arbitrary ids. Requires parsing + a provider label; no new backend field (the provider is already in the menu and route data). |

**Recommended order: fold → tail → tooltip.** Concretely:

1. If the id matches `^accounts/([^/]+)/models/(.+)$`, display `<name>`
   (and the provider as the picker's label/icon); keep the raw id in the
   tooltip and the menu.
2. Otherwise display the id; if it does not fit, `keepTail` against the
   **measured** row width (seed budget 40 chars, floor 14).
3. Profile names are human-typed: keep the **head** (end ellipsis) rather
   than the tail, because many share the tail (`…账号`, `…生产`); at narrow
   widths collapse to the icon only, with the full name in the tooltip/menu.

**Width / character budget** (proposed, seeded and then measured; do not
hard-code characters alone):

| Element | Max width | Floor | Rule |
|---|---|---|---|
| Model label | 60 % of the model row, ≤ 320 px | 14 tail chars | fold → `keepTail` → tooltip |
| Profile label | 160 px | icon + chevron | full name ≥560; short 440–559; icon-only <440 |
| Effort | 120 px | `…` | end ellipsis, tooltip |
| Permission | 140 px | `…` | end ellipsis, tooltip; short labels recommended |
| Auto-answer | 150 px | `…` | end ellipsis, tooltip |

**Full name is always reachable**: the trigger's tooltip; the model menu
already lists every id in full (`ModelPicker.tsx:77-90`); the profile menu
lists full names (`ProfileSelect.tsx`). No extra "expand" control is needed.

**Multiple long names on one row.** The model has priority: the profile
shrinks first (full → short → icon-only), the model keeps at least 14 tail
characters, and each keeps its own tooltip. If both still do not fit, cut the
model further to the floor and let the profile stay an icon — the model row
still never wraps. In the control row, the priority is permission >
auto-answer > effort; the lower-priority ones move to **更多**.

**Short labels (content change, decision).** The current permission labels
can be long (`由 Claude Code 判断`, `编辑直接执行，其他操作问你`). To keep the
control row one line, use short forms in the trigger and the full sentence in
the menu: e.g. `自动 / 每次都问 / 编辑放行 / 从不询问`; auto-answer
`5 分钟后` (the menu already explains it). This is an i18n change, no logic.

## 4. The ring replaces the status line

### 4.1 Channels

One 24 px ring, three independent channels (see `ring-detail.png`):

| Channel | Meaning | Normal | Warning | Error |
|---|---|---|---|---|
| **Arc** (2.5 px, from 12 o'clock) | context window used in the latest turn | `text.secondary` | ≥80 % `warning` | ≥90 % `error` |
| **Track** (the unfilled circle) | quota health of the routed provider | `divider` | any non-balance window ≥80 % `warning` | ≥90 % / limit reached / exhausted `error` |
| **Centre** | thread state, reusing `ThreadStateMark` (`threadStatus.tsx:39-68`) | idle / ready = small neutral dot (the existing mark's dashed circle would double the ring) | waiting dot (amber) | failed dot (red); working = spinner; queued = dashed ring; resolved = check |

- The **arc is a value**, so it must not animate; the working cue is the
  existing spinner in the centre (`spin 1s linear`, `threadStatus.tsx:45`).
  Respect `prefers-reduced-motion` for that spinner; the ring itself has no
  animation.
- The **track** is the quota alarm: at 24 px a separate second ring or a
  badge would be noise; colouring the track keeps the alarm visible without
  a click and does not distort the context arc. The tooltip/popover names
  which window is tight.
- **No numeric queue badge.** Queue is already the centre's dashed ring and
  the header's `ThreadState`; a count inside a 24 px ring would be
  unreadable. (If we later want a count, it is a separate badge, not the
  ring.)
- **Not colour alone**: the centre mark and the tooltip word carry the state;
  the trigger is a real button with `aria-label` (`会话状态：运行中，上下文
  64%，5 小时额度 42%`) and `aria-haspopup`/`aria-expanded`.
- **Label**: a mono `64%` next to the ring (the arc is precise only to a few
  percent); hide the label below 440 px, keep the ring.

### 4.2 Hover and click

- **Hover**: one-line tooltip — `上下文 64% · 缓存 87% · 5h 额度 42%`; on an
  alarm, the alarm first (`额度 92%，2h 后重置`).
- The **model row is the configured launch** (what the next turn asks for);
  the ring's **route is the last turn's observed route**. They can differ
  (alias, rule change, provider fallback) — that difference is exactly the
  diagnostic value, so keep the two labels distinguishable.
- **Click**: a popover above the ring (the composer is at the bottom) with
  the **old status line's full content**, not a new summary:
  - header: state word + context %,
  - route: requested model → provider model @ provider, scenario,
  - context: bar + `used / window · %`,
  - session: `↑ input+cache ↓ output · cache %`,
  - each quota window: bar + `% · resets in …`, coloured like today,
  - balance,
  - `额度已耗尽 — 换个配置` when `limit_reached`, with a **更换配置** action
    that opens the profile picker (the old line's "pick another profile
    above").
  - footer: **在详情中查看** → opens the info rail (where the quota/context
    cards already live).
- Implementation can **reuse `RouteStatusLine`** inside the popover (the
  host owns it); the ring only needs `contextPct`, `quotaTone`, the state,
  a summary string and the detail node. No data is lost.
- **Empty state**: no route and no usage → render nothing (today's status
  line returns `null`). Unknown context window (`context_window` absent) →
  ring with a neutral track and no arc, label hidden, tooltip `ctx 12k`.

### 4.3 Alignment and touch

- Placed at the **right end of the model row**, vertically centred, 8 px
  from the row end; visual 24 px. Desktop hit target 28 px (a little padding
  around the glyph); on coarse pointers 44 px (the layout is only used with
  a mouse by default; a touch tablet that gets the desktop composer gets the
  44 px rule). The `%` label is 11 px mono, 5 px to the right.
- **If the ring is placed in the control row instead (option A):** align it
  to the row's vertical centre, 8 px before Send, with the same hit target;
  it is its own button, not inside any picker's hover pill. This is what A
  shows; C moves it to the model row to keep it away from Send.
- It is a sibling of the model pickers, not inside one; clicking it never
  opens the model menu.
- The popover anchors above the ring, right-aligned, with a caret; width
  380 px; it must not cover the input line more than necessary.

### 4.4 Where the data comes from

`SessionStatusLine` already computes `usage` from `events` and fetches the
route. Split it into `useSessionStatus({profile, tier, model, events})`
returning `{usage, route}`; the host renders `<ComposerStatusRing …>` with
the detail. Refresh stays **per turn** (usage events) and on launch change —
no polling, no new endpoint.

### 4.5 Mobile

The phone is unchanged: composer = attach · settings · input · send; the
four pickers are in the settings sheet; model/tokens/context are read-only in
the info sheet (`.design/mobile-session.md` §4, §7). The ring is **not**
rendered on the phone (no room, and the phone's job is the conversation).
The phone's **过程一行** reports the *turn's process*, not context/quota, so
there is no overlap to reconcile. If a quota alarm should be glanceable on
the phone later, put a 6 px dot on the settings icon — a separate, small
follow-up, not part of this layout.

## 5. Recommendation and cost

**Recommend C**: the model row keeps the identity whole and never wraps; the
ring sits with the identity and stays clear of Send; wide panes show all four
controls; narrow panes fold by priority into one line. It reuses the two
pieces the repo already has (`keepTail` + the measured width wrapper;
`ThreadStateMark`) and can reuse `RouteStatusLine` inside the popover, so
the data, wording and alarms do not change.

Compared with A: A's single control row still wraps at medium widths (the
same bug, one row lower) and puts the ring next to Send. Compared with B: B
hides effort even when there is room and makes every effort change a tap; C
is as compact as B only when it needs to be.

### Cost breakdown

| Slice | What changes | Files | Cost |
|---|---|---|---|
| **Pure layout** | Two slots in the composer (identity row, control row), `containerType` + two breakpoints, ring placement, no wrap; remove the status line from `belowComposer` | `Composer.tsx`, `ThreadPanel.tsx`, `composerPicker.ts` | S (~0.5 d) |
| **Component regrouping** — ring | New presentational `ComposerStatusRing` (SVG + tooltip + popover trigger); refactor `SessionStatusLine` into a hook; reuse `RouteStatusLine` as the popover body; host slot `statusLine` → `statusRing` | `SessionStatusLine.tsx`, new `ComposerStatusRing.tsx`, `sessionSlots.tsx`, `ThreadPanel.tsx` | S–M (~1 d) |
| **Component regrouping** — names | Extract `keepTail` + the measured `CopyValue` logic into a reusable tail-text; use it in `ModelPicker`/`ModelSelect`; profile short/icon fallback; optional short labels | `infoRail.tsx` → shared, `ModelPicker.tsx`, `ModelSelect.tsx`, `ProfileSelect.tsx`, i18n | S–M (~0.5–1 d) |
| **Wiring, tests, i18n** | Pass the ring through `SessionSlots` (and on the project page if that scope is chosen); update `Composer.test.tsx`, `ThreadPanel.details.test.tsx`; add ring/truncation tests; en/zh/ru strings | projects + frontend tests/locales | M (~0.5–1 d) |
| **Backend** | **None.** Route/usage/quota already exist; refresh stays per turn | — | 0 |
| **Optional** | Show the ring on **project** threads too (same route read, profile from `profile_override ?? project.thread_profile`); share/cache the route with the rail's `QuotaCard` | `ProjectPage.tsx`, `QuotaCard.tsx` | +0.5 d |

Total ≈ **2–3 frontend days**, no API/DB change. If we do folder sessions
only, the ring is a straight replacement of the existing status line; if we
do project threads too, the ring becomes a consistent desktop affordance but
adds the route sharing above.

### Risks

- **Three channels at 24 px** may be subtle. The `%` label and the tooltip
  carry the numbers; the states strip in `ring-detail.png` is the review
  aid. If it reads as a spinner, drop the centre to a dot only for idle and
  keep the spinner only while working (already the plan).
- **Container queries** are the right tool but must be set on the composer
  card, not the page; verify with the side pane and the floating window
  (not just the wide thread).
- **The model id is data, not a UI string**: folding `accounts/…/models/`
  must be a display rule with the raw id preserved (tooltip, menu, copy).
- **Permission/auto-answer labels** are long today; without short labels
  the wide row can still overflow. This is a content decision (§6).
- **Route fetch duplication** if the ring is added to project threads: the
  rail's `QuotaCard` fetches the same route; share it or accept one extra
  GET per open thread.

## 6. Decision points

1. **Layout:** C (adaptive; recommended) vs A (all controls with the ring,
   may wrap) vs B (always compact). If B, which two stay visible —
   permission + auto-answer (recommended, the two autonomy controls) or
   permission + effort?
2. **Ring scope:** replace the status line for folder sessions only
   (parity, cheapest) or show the ring on **all** desktop threads
   (recommended for consistency; +0.5 d)?
3. **Truncation:** may we (a) fold `accounts/<provider>/models/` into a
   short name + provider label (recommended), and (b) shorten the permission
   labels to `自动 / 每次都问 / 编辑放行 / 从不询问` and auto-answer to
   `5 分钟后`?
4. **Ring content:** context arc + quota track + `ThreadStateMark` centre
   (recommended). Keep the thread state out (header only), or add a numeric
   queue badge?
5. **Scope boundary:** leave `MessageDetailControl` and `ComposerStrip`
   above the card (recommended, a later thread) — or fold message detail
   into **更多** now?

## 7. Prototypes and how they were checked

- Static HTML prototypes in `.design/composer-redesign/` (`scheme-a.html`,
  `scheme-b.html`, `scheme-c.html`, `ring-detail.html`, `naming.html`,
  `proto.css`), using the light palette / radii / font sizes from
  `@tingly/ui`. Rendered with the Playwright headless shell at 2× in light
  zh; cropped to content. They are **prototypes, not the running app**: the
  breakpoints and character floors are proposals to be measured in the real
  composer (the repo's `keepTail`/`CopyValue` already measures the rendered
  width, which is the intended mechanism).
- No product code, tests or generated files were touched in this round.
