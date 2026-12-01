# Composer control rows — redesign for desktop

> Status: **design + implementation on this branch** (2026-11-30); not merged,
> no PR. Prototype pages live in `.design/composer-redesign/`; rendered
> screenshots are in the project library
> (`outputs/redesign-composer-control-rows/`), light zh only. The live-app
> screenshot is `impl-desktop.png`; §8 lists the implementation and its
> deliberate deviations.
>
> Scope: the **desktop** composer of a Projects thread / folder session. The
> phone composer is deliberately unchanged (see `.design/mobile-session.md`
> and §4.5). The redesign covers the model/profile identity, the effort /
> permission / auto-answer controls, and the status line currently under the
> box.
>
> Screenshots: `scheme-a.png`, `scheme-b.png`, `scheme-c.png` (wide + narrow),
> `ring-detail.png` (the existing quota ring's states + the click-through
> detail), `naming.png` (length-based truncation), `impl-desktop.png`,
> `impl-desktop-multiline.png`, `impl-desktop-narrow.png`,
> `impl-desktop-menu.png` and `impl-desktop-profiles.png` (the implementation in
> the mock app: single-line, wrapped, the mid bucket, the model menu with the
> profile second level, and that level). The
> HTML is the source of each design image.

## 0. Recommendation in one paragraph

Keep the message in its **own bordered box** and put **one quiet toolbar
outside it, below**: a **model selector** on the left (the profile is a
second level inside its menu), the **behaviour** on the right
(`effort · permission · auto-answer`), and the **quota ring** pinned at the
far left, immediately before the model selector (the `+` column below it). The input box holds only the message, the `+` attach at its left,
and the send / mode / stop group at its right; when the text wraps, the `+`
and the send group move to their own bottom row inside the box, while the
text keeps one left edge (the `+` column stays reserved). The toolbar adapts
to the composer's width: all three behaviour controls on a wide pane;
`auto-answer` folds into **更多** first, then `effort`; `permission` and the
model stay visible; the ring and the send group never move. Long model names are cut by a
**fixed character budget** — the last N characters — measured against the
rendered width, applied identically to any name, with the full value in the
tooltip and the model menu (no provider/segment parsing). The status line
under the box is replaced by the **existing `QuotaRing`** (the one already used
by the credential tables, the rule graph's service node and the quota menu):
one arc of the tightest quota window's *remaining* share, the same traffic
light, size and faint track; hover lists the windows, click opens the old
status line's full content (route, context, tokens, every window, balance).
Thread state stays where it already is — the thread header — not inside the
ring. This is option **C** below.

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
read **occasionally**, not every message. The one failure-critical figure is
the quota; that is the one the ring carries (§4). The rest stays one click
away in the detail, and in the info rail's context/session cards.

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
**where the ring lives** and **how much the control row shows**. The ring is
the same existing `QuotaRing` in every option.

### Option A — two rows, everything visible

```
[ textarea ]
[ profile  ·  model                      ]   model row (full width)
[ attach · effort · permission · auto-answer ···· ◔  send ]   control row
```

- Model row: `profile + model`, full width, never wraps; truncates only
  when needed.
- Control row: all four controls, then the ring, then Send/Stop.
- Status line under the card: removed.
- **Pro:** the literal split the task asks for; every control is one click;
  ordering changes the least.
- **Con:** the control row can wrap again at medium widths, which recreates
  the present bug (just moved down); the ring sits right next to Send and
  competes with it; the model row's right side is wasted.

### Option B — compact control row

```
[ textarea ]
[ profile · model ······························· ◔ ]   identity row + ring
[ attach · permission · auto-answer · 更多 ······· send ]   control row
```

- Model row: identity + ring on the right.
- Control row: only the two **autonomy** controls (permission, auto-answer)
  + **更多**; effort (and optionally message detail) live in the menu.
- **Pro:** one control line at any width; the ring is clear of Send; less
  noise.
- **Con:** effort is hidden even when there is plenty of room; every effort
  change costs a tap; choosing "the two" is arbitrary (see §6).

### Option C — message box + one outside toolbar (recommended)

```
┌──────────────────────────────────────────────┐
│ +  Steer this thread…          ↑  ⌄  ■       │   input box (message only)
└──────────────────────────────────────────────┘
   ◔   ✦ claude-sonnet-4-5 ⌄     Default effort ⌄  Auto ⌄  No auto-answer ⌄

wrapped (the text column does not move):
┌──────────────────────────────────────────────┐
│    Steer this thread…                         │
│    …the next line…                            │
│ +                                  ↑ ⌄ ■      │   independent bottom row
└──────────────────────────────────────────────┘

narrow:  ◔   ✦ …v4p1-flash-1017 ⌄   Auto ⌄  更多 ⌄
```

- The input box holds the message, the `+` attach (far left) and the
  send / mode / stop group (right); the `+` moves to its own bottom row when
  the text wraps, but its column stays reserved so the text keeps one left
  edge. Send/mode/stop stay together: the chevron still switches
  insert-now vs send-after-this-turn.
- The **model selector** names the model; the **profile is a second level in
  its menu** (the first row opens the profile list, a back row returns).
  Picking a profile starts from that profile's default model.
- The **behaviour group** is effort / permission / auto-answer;
  `auto-answer` folds into **更多** below ~560 px, then `effort` below
  ~440 px; `permission` stays. The **quota ring** leads at the far left, before
  the model selector, in the same column as the input's `+`.
- **Pro:** one quiet toolbar, not two rows of settings; the model is one
  selector; wide panels show every control; narrow panels fold in a clear
  order; the ring and the send group never move.
- **Con:** the model shares the row with the behaviour group and truncates
  earlier than it would alone; the **更多** content changes with width.

### Control ownership

| Control | A | B | C (recommended) |
|---|---|---|---|
| Profile | model row | identity row | inside the model selector (second level) |
| Model | model row | identity row | toolbar, left |
| Effort | control row | **更多** | toolbar, right → 更多 < 440 px |
| Permission | control row | control row | toolbar, right (always) |
| Auto-answer | control row | control row | toolbar, right → 更多 < 560 px (first) |
| Attach | control row, left | control row, left | inside the input, far left `+` |
| Send / Stop | control row, right | control row, right | inside the input, right |
| Quota ring | control row, before Send | identity row, right | toolbar, far left (before the model); shares the `+` column |
| Message detail | above the card (unchanged) | above (or 更多) | above the card (unchanged) |
| Links strip | above the card (unchanged) | above (unchanged) | above the card (unchanged) |

### Wrap and narrow behaviour (C)

The composer's **measured width** (a `ResizeObserver` on its box; the CSS
alternative is a container query on the card) chooses the bucket; the thread
can be a side pane or a floating window inside a wide screen. The measured
width is the card width minus its 28 px horizontal padding.

| Composer width | Toolbar row |
|---|---|
| ≥ 560 px | model selector + effort + permission + auto-answer + ring |
| 440–559 px | model selector + effort + permission + **更多** (auto-answer) + ring |
| 360–439 px | model selector + permission + **更多** (effort + auto-answer) + ring |
| < 360 px | model selector (tail) + permission + **更多** + ring |

Rules that do not change with width:

- The toolbar is one row; it never wraps. Overflow **moves controls into
  更多**, in this order: auto-answer first, then effort. Permission and the
  model selector always stay; the ring leads at the far left.
- The model selector truncates its label by the length budget; the profile is
  inside its menu, so the menu item can show the full profile name.
- The attach `+` and the send group are inside the message box; they move to
  the box's bottom row only after the text wraps, and the text keeps the
  same left edge (the `+` column stays reserved in both states).
- **更多** is a text button (not a bare `⋯`) so it is discoverable; its
  popover names what it holds and shows the current value of each.
- On a coarse pointer every control is ≥44 px; the phone itself never uses
  this layout (settings sheet instead).

## 3. Name truncation — length only

The example id is **50 characters** (`accounts/fireworks/models/deepseek-v4p1-flash-1017`).
Provider ids have no common structure — some are paths, some are aliases,
some are bare names — so **nothing is parsed**. The rule is one function
applied to every name:

```
if (value.length <= budget) return value;
return '…' + value.slice(-(budget - 1));   // keep the last budget-1 characters
```

`budget` is the number of characters that fit the measured label width (the
existing `CopyValue` probe already measures the rendered column, `infoRail.tsx:120-158`);
the character count is derived from the mono advance, so it adapts to CJK/Latin
and to the pane width. Seed 32, floor 14. The cut may land inside a segment —
that is expected and accepted; the full value is always in the tooltip and
the menu.

`keepTail` itself is **path-aware** (it keeps trailing directories whole,
`infoRail.tsx:95-111`), which is that rejection in code. The composer uses a
new length-only sibling (`keepTailChars`) and reuses only `keepTail`'s
measurement approach, not its separator logic.

| Approach | Same 30-char budget | Verdict |
|---|---|---|
| **Last N** (front ellipsis) | `…dels/deepseek-v4p1-flash-1017` | **Recommended.** One cut point, one rule for every name; the version / size / variant tail (the distinguishing part) is always kept. It can start mid-word (`dels/`) — harmless, and cheaper than segment tricks. |
| **Middle ellipsis** | `accounts/firew…v4p1-flash-1017` | Allowed, same budget: keeps both ends, but the tail loses `deepseek-` (it starts at `v4p1`), two ellipses are harder to scan, and it needs two cut points. Use only if a value's head is known to matter as much as its tail. |
| **Hierarchical fold / provider label** | — | **Dropped.** It needs provider-specific parsing (`accounts/<provider>/models/…`), which does not generalise and manufactures exceptions. The product decision is a length budget, not a structure parser. |

**Width / character budget** (seed then measured; do not hard-code characters
alone):

| Element | Max width | Floor | Rule |
|---|---|---|---|
| Model selector label | 60 % of the toolbar, ≤ 320 px | 14 chars | last N, measured; tooltip + menu full |
| Profile (settings forms) | 160 px | icon + chevron | same last-N rule; the composer's profile is a menu item, not a toolbar label |
| Effort | 120 px | `…` | end ellipsis, tooltip |
| Permission | 140 px | `…` | end ellipsis, tooltip; short labels recommended |
| Auto-answer | 150 px | `…` | end ellipsis, tooltip |

**Full name is always reachable**: the trigger's tooltip; the model menu
already lists every id in full (`ModelPicker.tsx:77-90`); the profile menu
lists full names (`ProfileSelect.tsx`). No extra "expand" control is needed.

**Multiple long names.** The composer toolbar has only the model selector;
the profile is a menu item, so the last-N rule applies to the model there. In
the settings forms that still show a profile picker beside a model, the model
gets the larger share (60 %, ≤ 320 px) and the profile the rest (≤ 160 px),
both with the same last-N function; the profile can drop to its icon. In the
toolbar's behaviour group, the fold priority is auto-answer > effort >
permission (permission always stays).

**Short labels (content change, decision).** The current permission labels
can be long (`由 Claude Code 判断`, `编辑直接执行，其他操作问你`). To keep the
control row one line, use short forms in the trigger and the full sentence in
the menu: e.g. `自动 / 每次都问 / 编辑放行 / 从不询问`; auto-answer
`5 分钟后` (the menu already explains it). This is an i18n change, no logic.

## 4. The ring — reuse the existing quota ring

### 4.1 What already exists

`frontend/src/components/credential/QuotaRing.tsx` is the product's quota
ring. It is used by the credential tables (`QuotaCell.tsx:350`, size 14), the
rule graph's service node (`ServiceNodeQuota.tsx:103`, size 20) and the
quota menu (`QuotaMenu.tsx:37`, size 18). Its look and behaviour:

- **One arc**, clockwise from 12 o'clock, of the **remaining share** of the
  **tightest** countable quota window.
- **Traffic-light colour** by remaining (`quotaTone`, `@tingly/ui/theme/status.ts:35-36`):
  ≤20 % red (`#ef4444`), ≤50 % amber (`#f59e0b`), >50 % green (`#10b981`).
  These are the existing ring's thresholds (remaining ≤50 is already amber);
  they are deliberately **not** the old status line's used≥80/90 thresholds —
  matching the ring is the point. The popover still shows each window's exact
  used/left figures.
- A **faint track** in the same hue at 0.25 opacity (`QuotaRing.tsx:36`),
  2.5 px stroke, size 20 by default; **no centre, no label, no second ring**.
- **Button behaviour** (`ServiceNodeQuota.tsx`): `aria-label` “left N %”,
  hover tooltip listing every window + reset times, dimmed when stale,
  spins a fixed quarter arc while refreshing (`quotaRingSpinSx`), returns
  nothing when the provider reports no comparable figure.
- No arc at all at 0 % remaining (a round cap would look like “a little
  left”, `QuotaRing.tsx:37-49`).

### 4.2 The composer ring

Use the **same component**, size 20, with `remaining` = the tightest
non-balance window of the route the status line already fetches:

```
remaining = limit_reached ? 0 : clamp(100 - max(used_percent), 0, 100)
```

- **Placement:** far left of the composer toolbar, immediately before the
  model selector; its centre sits in the same left column as the input's `+`.
  Vertically centred in the row; 28 px hit target on desktop, 44 px on coarse
  pointers. It is a sibling of the model selector, not inside one.
- **Hover:** the same content as `ServiceNodeQuota`: each quota window with
  its remaining share and reset time; on an alarm the tightest window is
  emphasised. Plus “点击查看会话状态”.
- **Click:** opens the detail popover (below), **not** a refresh. This is a
  deliberate difference from the credential tables, where the click
  refreshes: here the ring is the status line's entry point. The popover
  carries a **刷新** action that re-reads the route (and spins the ring's
  quarter arc while it runs) if we want parity with the existing behaviour.
- **Why quota and not context:** the existing ring's established meaning is
  quota remaining — it has a traffic light, a tooltip pattern and a place in
  the credential tables and the rule graph. Context has no such glyph;
  inventing one would add a second visual language. Quota is also the
  failure-critical figure (requests fail when it is exhausted), while context
  is visible through compaction and in the rail's context card. Context and
  tokens stay in the click-through detail.
- **Thread state is not in the ring.** The thread header already shows
  `ThreadState` (working spinner, waiting amber dot, failed red dot) and the
  composer shows Stop while a turn runs. If a live cue is ever wanted next to
  the ring, it is a **separate** small `ThreadStateMark` to its left — never
  a centre dot inside the ring. This change does not add one.
- **No quota / no countable window:** render no ring (exactly
  `ServiceNodeQuota` returning `null`). Route/context/tokens stay reachable
  in the info rail's cards; the ring is the quota glance, not the only way to
  the data. If the detail must be reachable without quota later, use a small
  info button — do not fake a ring value.
- **No label** next to the ring (matching `ServiceNodeQuota`). The numbers are
  in the tooltip and the popover; the coloured arc + faint same-hue track is
  what makes it read as a gauge rather than a loader.

### 4.3 The click-through detail

A popover above the ring (the composer is at the bottom), width 380 px,
right-aligned, with a caret, containing the **old status line's content** —
not a new summary:

- header: “会话状态” + the tightest window's remaining share;
- route: requested model → provider model @ provider, scenario;
- context: bar + `used / window · %`;
- session tokens: `↑ input+cache ↓ output · cache %`;
- every quota window: bar + remaining `% · resets in …`, in the same
  traffic-light colours;
- balance;
- `额度已耗尽 — 换个配置` when exhausted, with a **更换配置** action that
  opens the profile picker (the old line's “pick another profile above”);
- footer: **在详情中查看** → opens the info rail (where the quota/context
  cards already live), and optionally **刷新**.

The data comes from the same place: `SessionStatusLine` already computes
`usage` from `events` and fetches the route. Split it into
`useSessionStatus({profile, tier, model, events})` returning `{usage, route}`;
the host renders `<ComposerQuotaRing …>` with the `QuotaRing` and the detail.
Refresh stays **per turn** (usage events) and on launch change — no polling,
no new endpoint.

### 4.4 Alignment and touch

- Visual 20 px, 28 px hit target (4 px padding) on desktop; 44 px on coarse
  pointers. The ring is the only thing in its slot; no `%` label.
- If option A is chosen (ring in the control row), align it to the row's
  vertical centre, 8 px before Send, with the same hit target and the same
  `QuotaRing`; it is its own button, not inside a picker's hover pill. C puts
  it at the far left of the one toolbar row, before the model.
- The popover anchors above the ring; it must not cover more of the input
  than necessary.

### 4.5 Mobile

The phone is unchanged: composer = attach · settings · input · send; the
four pickers are in the settings sheet; model/tokens/context/quota are
read-only in the info sheet (`.design/mobile-session.md` §4, §7). The ring is
**not** rendered on the phone. The phone's **过程一行** reports the *turn's
process*, not quota/context, so there is no overlap to reconcile. If a quota
alarm should be glanceable on the phone later, put a 6 px dot on the
settings icon — a separate, small follow-up.

## 5. Recommendation and cost

**Recommend C**: the model row keeps the identity whole and never wraps; the
quota ring sits with the identity and stays clear of Send; wide panes show
all four controls; narrow panes fold by priority into one line. The ring is
the **existing `QuotaRing`** with the existing traffic-light thresholds, so
the composer gains no new visual language; the truncation is one measured
character budget, so no provider special cases.

Compared with A: A's single control row still wraps at medium widths (the
same bug, one row lower) and puts the ring next to Send. Compared with B: B
hides effort even when there is room and makes every effort change a tap; C
is as compact as B only when it needs to be.

### Cost breakdown

| Slice | What changes | Files | Cost |
|---|---|---|---|
| **Pure layout** | Two slots in the composer (identity row, control row), `containerType` + two breakpoints, ring placement, no wrap; remove the status line from `belowComposer` | `Composer.tsx`, `ThreadPanel.tsx`, `composerPicker.ts` | S (~0.5 d) |
| **Ring wrapper** | Render the existing `QuotaRing` (20 px) at the model row's right; a small `ComposerQuotaRing` wrapper for the tooltip + popover; refactor `SessionStatusLine` into a hook; the popover reuses `RouteStatusLine`; host slot `statusLine` → `quotaRing` | `QuotaRing.tsx` (unchanged), new `ComposerQuotaRing.tsx`, `SessionStatusLine.tsx`, `sessionSlots.tsx`, `ThreadPanel.tsx` | S–M (~0.5–0.75 d) |
| **Truncation** | A length-only `keepTailChars(value, budget)` next to `keepTail`; reuse the `CopyValue` probe for the budget; use it in `ModelPicker`/`ModelSelect` and the profile trigger; no parsing | `infoRail.tsx` → shared, `ModelPicker.tsx`, `ModelSelect.tsx`, `ProfileSelect.tsx`, i18n | S (~0.5 d) |
| **Wiring, tests, i18n** | Pass the ring through `SessionSlots` (and on the project page if that scope is chosen); update `Composer.test.tsx`, `ThreadPanel.details.test.tsx`; add ring/truncation tests; en/zh/ru strings | projects + frontend tests/locales | M (~0.5–1 d) |
| **Backend** | **None.** Route/usage/quota already exist; refresh stays per turn | — | 0 |
| **Optional** | Show the ring on **project** threads too (same route read, profile from `profile_override ?? project.thread_profile`); share/cache the route with the rail's `QuotaCard` | `ProjectPage.tsx`, `QuotaCard.tsx` | +0.5 d |

Total ≈ **2–2.75 frontend days**, no API/DB change. Reusing `QuotaRing`
removes the custom SVG/three-channel work from the earlier draft; the only
new visual is the popover around the existing status-line content.

### Risks

- **A bare 20 px ring can read as a loader.** The existing faint same-hue
  track is what distinguishes it from a spinner; keep that exactly, and do
  not add a centre dot. The tooltip and `aria-label` say “剩余 N %”.
- **No quota → no ring.** Context/tokens then live only in the rail; acceptable
  because quota is the failure-critical figure, but call it out in review.
- **Container queries** must be set on the composer card, not the page;
  verify with the side pane and the floating window (not just the wide
  thread).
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
3. **Ring click:** open the detail popover (recommended) or match the
   existing credential rings' click-to-refresh? (If refresh, the detail needs
   another entry point.)
4. **Truncation:** last N (recommended) vs middle ellipsis, both within the
   same measured character budget. Seed 32, floor 14 — confirm the numbers.
5. **Content:** shorten the permission labels to
   `自动 / 每次都问 / 编辑放行 / 从不询问` and auto-answer to `5 分钟后`?
6. **Scope boundary:** leave `MessageDetailControl` and `ComposerStrip`
   above the card (recommended, a later thread) — or fold message detail
   into **更多** now?

## 7. Prototypes and how they were checked

- Static HTML prototypes in `.design/composer-redesign/` (`scheme-a.html`,
  `scheme-b.html`, `scheme-c.html`, `ring-detail.html`, `naming.html`,
  `proto.css`), using the light palette / radii / font sizes from
  `@tingly/ui` and the exact `QuotaRing` geometry and status colours. Rendered
  with the Playwright headless shell at 2× in light zh; cropped to content.
  They are **prototypes, not the running app**: the breakpoints and character
  budgets are proposals to be measured in the real composer (the existing
  `CopyValue` probe is the intended mechanism).
- The prototype round touched no product code, tests or generated files; the
  implementation is listed in §8.

## 8. Implementation notes (this branch)

What was built, and where:

- **Two rows**: `Composer` gained a `modelSlot` rendered between the text and
  the action row; the control row stays the existing `leftSlot`. `ThreadPanel`
  builds the model row (model controls + quota ring) and the adaptive control
  row.
- **Adaptive control row**: `useElementWidth` (callback ref + `ResizeObserver`,
  measured before paint) watches the composer box; the content width is the
  box minus the Paper's 28 px padding. Buckets: ≥560 all four controls,
  440–559 `effort` moves into **More**, <440 `effort` and `auto-answer` move
  into **More**; permission stays; the ring and Send never move. A width of 0
  (jsdom, first paint) keeps every control; the real width replaces it before
  paint.
- **More** is a `Popover` holding the actual pickers (not a `Menu`), so each
  picker keeps its own menu instead of nesting menus under a menu.
- **Length truncation**: `TailText` + `keepTailChars` in
  `frontend/packages/projects/src/components/TailText.tsx` (exported from
  `@tingly/projects`). It measures the whole value with a hidden probe in the
  same font and binary-searches the largest prefix-free budget that fits
  (floor 14); the tail is kept and the full value is the tooltip. Used in the
  model trigger (`ModelPicker`, `ModelSelect`) and the profile trigger
  (`ProfileSelect`; capped at 160 px). Nothing parses provider ids.
- **Quota ring**: `frontend/src/pages/projects/session/SessionQuotaRing.tsx`
  reuses `QuotaRing` (20 px, one arc of the tightest window's remaining share,
  the existing traffic light and faint track). Hover lists the windows; click
  opens a popover with the old `RouteStatusLine` content; the footer refreshes
  the route and spins the ring's quarter arc. `SessionSlots.statusLine` became
  `quotaRing`, and `WorkdirPage` passes it into the model row instead of
  `belowComposer`. Folder sessions only; project threads keep the rail card.
  No countable quota → no ring. Thread state stays in the header.
- **i18n**: `composer.more`, `composer.moreTitle` (projects);
  `claudeSession.statusTitle/statusRemaining/statusClick/statusRefresh`
  (host), en/zh/ru.

Deliberate deviations from the design text:

1. **The composer's profile is a menu level, not a toolbar trigger.** The
   settings forms still show the separate profile picker (its label capped at
   160 px and length-truncated); the composer's single model selector keeps it
   one level down.
2. **The ring has no `%` label** beside it (matching `ServiceNodeQuota`); the
   numbers are in the tooltip/popover.
3. **The ring popover reuses `RouteStatusLine`**, whose quota text uses the
   old used≥80/90 colours, while the ring itself uses the existing ring's
   remaining≤50/20 thresholds. The exact figures are in both.
4. **No ring for project threads yet** (the status line's scope); the design
   marks this optional (+0.5 d).
5. **`More` is a popover, not a menu** (see above).

Verification on the branch:

- `tsc --noEmit` passes in `frontend` and in `frontend/packages/projects`
  (with the generated `schema.d.ts` present).
- `oxlint src packages`, `check-style-literals`, `check-api-arrays` pass.
- `frontend/packages/projects` vitest: 100 files / 1013 tests pass.
- `frontend` session + picker tests: 3 files / 9 tests pass, including the new
  `SessionQuotaRing` test (ring label + popover; no quota → no ring) and the
  `ModelProfileSelect` test (model trigger; profile second level; back). The
  full root suite's 18 failing files are the known symlinked-`node_modules`
  asset denial (`@lobehub` `.svg?url`), not code assertions; 1831 tests ran
  and passed.
- `impl-desktop.png` is the mock app at 1500×1000 (wide bucket, all controls,
  red 14%-remaining ring); at 900 px the model row's content width is 552 and
  the control row shows permission + auto-answer + More (checked in the
  browser).

Revision after review (same day): **the two rows moved outside the input
box.** The input `Paper` now contains only the message, the `+` attach at its
left and the send / mode / stop group at its right; the model row and control
row are a quiet, borderless toolbar below it (still reusing the width buckets,
TailText and QuotaRing). The attach is a plus inside the box; it is centred with the line while the
text is one line, and once the text wraps it moves to its own bottom action
row (a grid area change measured from the textarea's height — no remount, so
the caret survives). The last text line stays text; it is not mixed with the
`+` / send group. The send / mode
(chevron) / stop group is unchanged and stays inside the box; the chevron
still switches insert-now vs send-after-this-turn. Screenshots:
`impl-desktop.png` (one line) and `impl-desktop-multiline.png` (wrapped). The
scheme-a/b/c boards in `.design/composer-redesign/` show the earlier
inside-the-card options; this revision supersedes the C board's container.


### Final layout (2026-12-01, implemented)

This supersedes the two-row notes above:

- **One outside toolbar row** (borderless, below the input), in this order:
  **quota ring** (far left, in the `+` column), **model selector**, then
  **effort / permission / auto-answer** on the right. The visible
  "Changes apply next turn" caption is removed; the hover tooltip and the
  send chevron still explain the timing.
- **The model is one selector** (`frontend/src/components/claudeCode/ModelProfileSelect.tsx`):
  the trigger names the model (length-truncated); the menu's first row opens
  the **profile** level (Default / project profile / profiles), and a back row
  returns to the model list. Picking a profile starts from that profile's
  default model. The composer and the new-session launch pickers use it; the
  settings forms keep the separate `ProfileSelect`/`ModelSelect`.
- **Fold order:** auto-answer → **更多** first (below ~560 content px), then
  effort (below ~440); permission always stays; the model always stays; the
  ring never moves.
- **Text-edge fix:** the input keeps the same grid column (and the `+` column
  stays reserved) in both states, so the text's left edge does not move. On
  wrap, the `+` and the send group move to an independent bottom row (grid
  row 2), not into the last text line.
- Screenshots: `impl-desktop.png` (single), `impl-desktop-multiline.png`
  (wrapped; the text column does not move), `impl-desktop-narrow.png` (the
  mid bucket with More), `impl-desktop-menu.png` (the model menu with the
  profile row), `impl-desktop-profiles.png` (the profile level).
- Verification: `tsc --noEmit` in `frontend` and `frontend/packages/projects`;
  `oxlint`, `check-style-literals`, `check-api-arrays`; projects vitest
  100 files / 1013 tests; host session + picker tests 3 files / 9 tests. No
  backend change.
