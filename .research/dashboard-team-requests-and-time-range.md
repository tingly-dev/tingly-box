# Dashboard: requests for Teams, and the time-range control

> Status: **decided 2026-12-09 — B + V2**, implemented; the current behaviour is
> described in `.design/usage-analytics.md`. The A/C prototypes and the
> `?teamProto` / `?rangeProto` switch were removed. This note keeps the
> options and why B and V2 won. Screenshots: project library
> `outputs/improve-dashboard-team-requests/` (`before/`, `proto/`, `range/`,
> `final/`).

## Part 1 — why "Team usage" cannot show requests

| | Usage (`/dashboard/:range`) | Team usage (`/dashboard/users`) |
|---|---|---|
| Question | what happened, where to look | who used the shared access |
| Filters | Agent, Provider, Model, Identity (one `user_id`) + range | axis toggle (account / model / provider) + range |
| Requests | "By request" tab, `RequestsView` → `GET /usage/records`, server-paged; only today/yesterday | **none** — the detail card is a per-model (or per-account) breakdown |
| Team level | Identity menu groups keys under Team headers, but a Team is not selectable | **none** — a Team shows only as a suffix in the key's name (`Platform CI · Platform`) |

So it is **both**:

- **UI**: Team usage has no request list, and nothing anywhere scopes to a whole Team.
- **API**: `usage_records.team_id` exists, is indexed and is already allowed by the
  store (`usageFilterColumns`), but `GetRecords` / `GetStats` / `GetTimeSeries` /
  performance handlers never read a `team_id` query param. Per-key requests
  already work (`user_id`). Adding `team_id` is ~4 handler lines + swagger + codegen.
  Rollup tables have no team column, so a `team_id` stats query falls back to a raw
  scan (`usage_rollup.go:60`) — correct, slower over 90 days. Records carry the
  Team at request time, so a key moved between Teams keeps its history in the old Team.
- The "requests only for today/yesterday" rule dates from the 500-row prefetch;
  the table is server-paged now (limit/offset, timestamp index), so it can list
  any range. Worth a quick bench (COUNT(*) over 90d) before lifting it.

## Options

**A. Drill-down inside Team usage** (`proto/a*`). Team select in the toolbar →
account row → detail card gains tabs `By model · N | Requests`; Requests shows a
breadcrumb `Team Platform › Platform CI` and an `Account | Whole team` switch.
- Consistency with All: medium — the same table, but a second place with its own filters/range.
- Reuse: `RequestsView` (flush mode) as is.
- Backend: `team_id` on `/records`.
- Scale: one Team select + paged roster; fine for many keys.
- Cost: two request views to keep in sync; Team usage grows a third level.

**B. Team is a scope of the one request view** (`proto/b*`) — *recommended*.
The Identity filter on Usage makes each Team header selectable
(`Whole team · Platform`) above its keys; the request table gets an Account
column. Team usage keeps answering "who", and its detail card links out:
`View requests →` (key) and `Whole team · Platform` (Team) open
`/dashboard/<range>?user=<id|team:id>&view=requests`.
- Consistency with All: highest — one request table, one filter bar, one range.
- Reuse: everything; Team usage only gains a link.
- Backend: `team_id` on records + stats + timeseries + performance (so the cards and chart follow the scope).
- Scale: the Identity menu is already grouped by Team; add search when it grows past ~20 keys.

**C. Redesign: Team usage folds into Usage** (`proto/c*`). Usage gets a
`By account` tab: Teams as group rows with their keys; any row is a scope and
opens its requests. The separate Team usage page (and its own range control)
could then go, or keep only the model/provider "who used this" axes.
- Consistency: high, one fewer page. Cost: the largest change; the model/provider
  reverse axes of Team usage need a new home; a nav item disappears.

Recommendation: **B now** (small, no new concepts, fixes the gap), and treat C as
the later direction if Team usage keeps overlapping Usage.

## Part 2 — time-range controls

Found today (`range/t0-*`):

| Page | Control | Presets |
|---|---|---|
| Usage | Select with clock icon, radius 12px | Today, Yesterday, 3d, 7d, 30d, 90d (6) |
| Team usage | ToggleButtonGroup, default size — taller than the view toggle beside it | Today, 7D, 30D, 90D |
| Quota history | ToggleButtonGroup | 5H, 1D, 7D, 30D (rolling, different on purpose) |
| Guardrails history | Chips | All, 1h, 24h, 7d |

Problems: three looks for the same job; the Usage select hides the choice behind a
click; the filter selects use the card radius (12px) where `radius.ts` says inputs
are 8px; Team usage's two toggles have different heights.

Shared `TimeRangeControl` (segmented, 36px = select height, short labels `7天`/`7D`):

- **V1 — four presets**: `Today | 7D | 30D | 90D` everywhere. Drops Yesterday and
  3D from Usage (old URLs would need a redirect).
- **V2 — three presets + More** (recommended): `Today | 7D | 30D | More ▾`
  (Yesterday, 3D, 90D). The More segment shows the chosen range (`90天 ▾`) while
  one of its ranges is active. Every existing `/dashboard/<range>` URL keeps
  working; Team usage gains Yesterday/3D for free.

Quota history keeps its own rolling presets but should use the same component.
Guardrails history is a log filter, out of scope here.

Cost: the segmented control is wider than the select. At 1440px with a filter
active the toolbar fits on one row (`range/t2-usage-filtered`), but in
`proto/c2` (Team scope selected, clear-filter button shown) the "Auto" label
wraps to two lines — the final version should shorten or drop that label.
