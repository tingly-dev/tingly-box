# Bot Architecture — resource, channel, consumers (+ naming)

> Reading boundary: resource/channel wiring and the original consumer vocabulary.
> The current Capability, DirectChat, Group and Actor authorization contract is
> [bot-capability-access-control.md](./bot-capability-access-control.md). Its resource
> model supersedes the old combined-chat/mount policy here; general HTTP interaction
> state is tracked in [bot-interaction-api.md](./bot-interaction-api.md).

The design record for the bot subsystem after the capability-decoupling work:
the three-layer model, the wiring diagrams, the mount semantics, and the
naming decisions (including known debts and the agreed target vocabulary).

Contents:

1. Problem
2. The model — resource, surface, purposes (big map)
3. The switch ladder — enabled → mounted → attached → running
4. Mount semantics + decision table
5. Scenarios column anatomy
6. Inbound dispatch
7. Flows — notify/prompt and chat control round trips
8. The three "Manager"s
9. Naming — decoder ring, debts, target vocabulary
10. Frontend IA — mirror the model
11. Notes / trade-offs
12. Tests

## 1. Problem

A bot used to be hard-wired to one purpose: remote control of Claude Code.
`bot.Manager` required the agent service + session manager, and the
`remote.channel.Channel` serving `/tingly/:scenario/notify` scenario plugins
was a side effect of the remote-agent handler: registered in its `Attach`,
powered by *its* IMPrompter, with reply routing buried inside its
`HandleMessage`. Consequences:

- A bot could not exist as a pure notification/interaction surface. Turning
  the remote_agent mount off took the whole bot — and the channel — offline.
- The channel's lifetime and the agent machinery were welded together even
  though they are orthogonal (UX principle: separate orthogonal axes).

An intermediate design modeled the channel as a consumer/mount of its own,
which read as "channel is one of the bot's purposes" — wrong layer. The final
model below fixes that: the channel is the bot's usage surface; purposes are
users of the channel.

## 1.5 Code layout — host and purposes are separate packages

The three-layer model from §2 is mirrored in the package tree: the host
layer knows nothing about any purpose's machinery, and a purpose plugs in
by implementing `bot.Consumer`. Since the 2026-08 consolidation the whole
subsystem lives under `remote/` — the runtime/purpose layer moved out of
`internal/remote_control/` into `remote/control/`, so `remote/` is the
single home for both the library leaves and the host glue.

```
remote/control/bot/             HOST: Manager (lifecycle supervisor),
                                 Consumer seam, notify consumer,
                                 BotSetting / Chat (domain type) /
                                 ChatStoreInterface / SettingsStore,
                                 prompt-reply router (prompt_reply.go),
                                 pairing aliases
remote/control/remoteagent/     PURPOSE remote_agent: bot.Consumer impl,
                                 BotHandler (inbound catch-all), slash
                                 commands + adapter, agent router and
                                 the @cc/@tb executors, streaming chat
                                 renderer, file store, test harness
remote/control/feature/         chat features (action menu, directory
                                 browser) shared by the purpose layer
remote/control/adapter/         HOST↔MAIN-MODULE BRIDGE: the only place
                                 internal/data/db types meet remote
                                 interfaces (persistence.go maps db.Settings
                                 → binding.BotInfo; settings.go maps
                                 db.Settings → bot.BotSetting; session_bridge
                                 holds the agentboot LifecycleStore assertion)
remote/control/service.go       NewCore: the one call a host makes to stand
                                 up the session manager + agent service
```

The runtime packages (`bot`, `remoteagent`) import no `internal/` package;
`../internal/db` implements `bot.ChatStoreInterface` / `session.SessionStore`
against the remote-owned domain types directly (the dependency runs
`db → remote`, never the reverse — same shape as `remote/session`). The host
exports the shared prompt-reply mechanics (`bot.HandlePromptCallback` /
`bot.HandlePromptTextReply` / `bot.ForwardReplyContext`); the standalone
(host-less) BotHandler paths in `remoteagent` delegate to them, so behavior
is identical either way (§6).

## 2. The model — resource, surface, purposes

Three layers, strictly ordered. A **bot** is a connection resource. Its
**channel** is the one usage surface a running bot exposes — host-owned
infrastructure, not a purpose. **Consumers** are the channel's users; they
mount onto the bot and point in opposite directions:

```
                 ┌──────────────────────────────────────────┐
                 │              BOT (resource)               │
                 │   imbot conn · chat store · pairing ·     │
                 │   audit · supervised lifecycle            │
                 └────────────────────┬─────────────────────┘
                                      │ exists iff running
                                      ▼
                 ┌──────────────────────────────────────────┐
                 │            CHANNEL (surface)              │   host-owned
                 │  · remote.channel.Channel in Registry     │   (runBotWithSettings)
                 │  · ONE shared IMPrompter                  │
                 │  · promptReplyRouter (replies come home)  │
                 └──────┬─────────────────────────┬─────────┘
                        │ used by                 │ used by
                        ▼                         ▼
        ┌──────────────────────────┐  ┌──────────────────────────┐
        │ consumer: notify          │  │ consumer: remote_agent   │
        │ app ➜ human               │  │ human ➜ app              │
        │ scenario notifications /  │  │ control @cc / @tb        │
        │ interactive prompts       │  │ BotHandler · agent router│
        │ (no wiring of its own —   │  │ · SmartGuide · sessions  │
        │  it is a REASON TO RUN)   │  │ prompts via shared       │
        └────────────┬─────────────┘  │ prompter like everyone   │
                     ▲                └────────────┬─────────────┘
        routed to by │                             ▼
        ┌────────────┴─────────────┐  ┌──────────────────────────┐
        │ /tingly/:scenario/notify  │  │ agentboot (Claude exec)  │
        │ plugin ── binding.Resolver│  │ approval asks ──► shared │
        │ ── channel.Registry.Get   │  │ prompter                 │
        └──────────────────────────┘  └──────────────────────────┘
```

Key consequences:

- The channel has **no mount of its own** — every running bot registers
  exactly one (on start) and unregisters it (on stop). One prompter per bot
  means one reply namespace and one "Always Allow" whitelist; no
  claim-ordering tricks between prompters.
- `notify` (`consumer_notify.go`) carries no wiring at all; its mount is
  purely the *reason to run* for a bot whose only job is scenario traffic.
- `remote_agent` (`remoteagent/consumer.go`) owns the agent service,
  sessions, and SmartGuide; its `BotHandler` is the inbound catch-all and
  sends approval/ask prompts through the shared prompter like everyone else.
  In standalone mode (CLI `remote`, test harness — no host) it creates a
  private prompter and routes replies itself via the same shared mechanics in
  `prompt_reply.go`.

## 3. The switch ladder — enabled → mounted → attached → running

Two config switches and two runtime states, in strict order. Each level only
matters if the one above is true.

```
   Bot.Enabled                      config: the resource may run
        │ true
        ▼
   Consumer.Mounted(setting)        config: a purpose is switched on
        │  remote_agent: ScenarioMounted(scenarios,"remote_agent")
        │  notify:       OutboundScenarioMounted(scenarios)
        │ ≥1 consumer mounted            ("no mount, no bot")
        ▼
   Consumer.Attach(...) → Attached  runtime: consumer wired to the live bot
        ▼
   running                          runtime: goroutine up, imbot connected
        └─ CHANNEL comes with this level — registered on start,
           unregistered on stop; it has no mount of its own
```

Consumers are attached once, when the bot starts, so a mount that changes
while the bot runs needs a restart. `Manager.Remount` restarts a running bot
whose mounted set differs from the one it started with; `Sync` calls it for
every running bot, and the capability switch (`PUT
/bots/:bot/capabilities/:capability`) calls it at once. Before this, turning
Remote Control on for a bot already running for Notify left its chats with no
handler until the server restarted: messages passed the gate and nothing
answered.

A running bot can also be **paused**: still connected, but holding off its
platform until a set time. Today only WeChat does this — on errcode -14
(session expired) it stops polling and sending for `sessionPauseSeconds`
(default 1h, as openclaw-weixin does), then polls again. The pause is in the
platform bot's `core.BotStatus` (`Error` + `PausedUntil`); `remote/bot.Manager.BotStatus`
exposes it, `GET /imbot-settings` returns it under `statuses`, and the bot
table shows "Session expired · retrying at …" under the bot. Restarting the
bot retries at once: `Connect` drops any pause the SDK still holds.

## 4. Mount semantics + decision table

Each consumer decides for itself whether it is mounted, from the bot's
`Scenarios` list (`remote/binding`):

| Consumer     | Predicate | Absent binding | Malformed blob |
|--------------|-----------|----------------|----------------|
| remote_agent | `ScenarioMounted(s, "remote_agent")` | mounted (legacy default-on) | mounted (fail open) |
| notify       | `OutboundScenarioMounted(s)` — any binding named ≠ remote_agent, not disabled | NOT mounted (nothing to route) | not mounted |

A bot runs iff `Enabled && at least one consumer mounted`, applied uniformly
in `Manager.Start`, `Manager.Sync`, and the imbot `UpdateSettings` reconcile.
The channel is registered in every non-OFFLINE cell:

```
                          notify mount (outbound bindings: claude_code…)
                          none / disabled          present + active
                        ┌───────────────────────┬───────────────────────────┐
   remote_agent   ON    │ agent bot              │ dual-purpose bot          │
   (absent = ON,        │ BotHandler attached;   │ both consumers attached;  │
    legacy default)     │ channel registered but │ one prompter serves agent │
                        │ nothing routes to it   │ asks AND scenario prompts │
                        ├───────────────────────┼───────────────────────────┤
   remote_agent   OFF   │ OFFLINE                │ notify-only bot  ★        │
   (explicit            │ resource idle,         │ notifications + prompts,  │
    enabled:false)      │ "no mount, no bot"     │ zero agent commands       │
                        └───────────────────────┴───────────────────────────┘
```

★ = the capability this design unlocked: `remote_agent: false` + an active
outbound binding = a bot that delivers notifications and interactive prompts
and routes the answers back, with no agent commands exposed.

The asymmetric defaults (remote_agent fails open, notify fails closed) are a
known semantic debt — see §9.

## 5. Scenarios column anatomy — one list, two kinds of rows

```
db.Settings.Scenarios  (JSON string, per bot)
│
│   [
│     {"name":"remote_agent","enabled":false},          ─┐  MOUNT ROW
│                                                        │  no chat_id, no plugin;
│                                                        │  read by ScenarioMounted
│                                                        ─┘
│     {"name":"claude_code",                            ─┐  ROUTE ROW (real scenario)
│      "chat_id":"dm:ops",                               │  read by binding.Resolver
│      "events":["Stop"],                                │  to route (scenario,event)
│      "permission_policy":{…}}                          │  → this bot + chat
│   ]                                                   ─┘
│
└── same list, two species — "scenario" only truly describes the second
```

## 6. Inbound dispatch — host router first, then consumers

Every reply to a prompt comes home to the ONE shared prompter, so the host
claims the whole "perm" namespace before any consumer runs. Fixed order:

```
 imbot.Manager.OnMessage(msg)
        │
        ▼
 [0] promptReplyRouter (HOST) ────────── claims:
        │ false                            · any "perm" callback (unknown ID
        │                                    → "expired", still claimed)
        │                                  · text that answers a pending
        ▼                                    request in this chat
 [1] notify consumer ─────────────────── no OnMessage (nothing to claim)
        │
        ▼
 [2] remote_agent consumer ───────────── always true (terminal catch-all):
                                           gates · commands · agent routing
```

Standalone mode (CLI `remote`, test harness): no host, no router — the
BotHandler creates a private prompter and routes replies itself through the
same `prompt_reply.go` mechanics.

## 7. Flows

### Flow A: notify/prompt round trip

Works with **zero remote-agent machinery** (remote_agent mount off):

```
 Claude Code hook (Stop / PermissionAsk …)
        │  HTTP POST /tingly/claude_code/notify
        ▼
 scenario plugin (claudecode) ── runtime ── binding.Resolver
        │                                     scans enabled bots' Scenarios,
        │                                     matches (scenario, event)
        │                                     → {botUUID, chat_id, options}
        ▼
 channel.Registry.Get(botUUID) ──► imchannel.Channel (the bot's channel)
        │
        │ Send(target, notification)          one-way: bot.SendMessage, done
        │
        │ Prompt(target, interaction)         interactive:
        ▼
 shared IMPrompter
        │  registers pending[reqID] · sends prompt msg (+keyboard)
        ▼
 human sees prompt in chat ──► taps button / types "y"
        │  inbound message
        ▼
 [0] promptReplyRouter claims it ──► SubmitDecision
        ▼
 Prompt(...) returns Reply ──► plugin ──► hook HTTP response
```

### Flow B: chat control round trip

```
 human types "@cc fix the bug" / "/help" / media
        │ inbound message
        ▼
 [0] promptReplyRouter: nothing pending → PASS
        ▼
 [2] remote_agent (catch-all) → BotHandler.HandleMessage:
        │    gates: chat-id lock · pairing (TOFU) · group whitelist
        │    commands: /stop /bind /cd … · handoff @cc @tb
        ▼
 agentRouter ──► agentboot executor (Claude Code)
        │              │
        │              └─ approval ask? → the SAME shared prompter
        │                   prompt msg → user's reply claimed by [0],
        │                   SubmitDecision resolves the ask
        ▼
 streamed responses → bot.SendMessage → chat
```

## 8. The three "Manager"s

```
 module/imbot.BotManager          HTTP facade (server module)
   │  Start/Stop/Restart/Sync API, status, pairing endpoints
   ▼
 bot.Manager                      lifecycle supervisor (this doc's subject)
   │  mount gate · goroutine-per-bot · panic isolation ·
   │  channel ownership · dispatch (router + consumers)
   ▼
 imbot.Manager                    platform connection layer (one per bot run)
      AddBot/Start/GetBot · reconnect · OnMessage plumbing
```

## 9. Naming — decoder ring, debts, target vocabulary

### Decoder ring (current code)

```
"channel"
  ├─ remote/channel.Channel ........ interface: a human-facing message surface
  │                                   (Send one-way, Prompt interactive)
  ├─ remote/channel.Registry ....... uuid → Channel lookup used by scenarios
  ├─ remote/channel/imchannel ...... the imbot-backed implementation of ↑
  ├─ "the bot's channel" ........... this doc's layer-2: registry entry +
  │                                   shared prompter + reply routing, one
  │                                   per RUNNING bot, owned by the host
  └─ (unrelated) Go chan / tingly test transport Channel(chatID)

"scenario"
  ├─ real scenario ................. outbound plugin, e.g. "claude_code";
  │                                   has a Plugin, routed via /tingly/:scenario
  ├─ db.Settings.Scenarios ......... the per-bot JSON list (config column)
  └─ "remote_agent" entry in ↑ ..... NOT a scenario — a mount switch that
                                      happens to live in the same list

"binding"
  ├─ remote/binding.Binding ........ one row of the Scenarios list
  │                                   (scenario name → chat_id/events/options)
  ├─ /bind <code> .................. TOFU pairing command   (unrelated)
  └─ project bind (/cd, PendingBind) chat → project dir     (unrelated)

"agent"
  ├─ remote agent .................. the bot purpose (control CC from chat)
  ├─ agentboot Agent / AgentService  the executor framework (@cc runs here)
  └─ SmartGuide (@tb) .............. the built-in navigator agent

"enabled"
  ├─ Bot.Enabled ................... resource switch: "may run at all"
  └─ Binding.Enabled ............... mount switch: "this purpose is on"
```

### Known debts and target vocabulary

Decisions already taken: the layer fix (channel = surface, not a mount) and
the `notify` consumer name. Remaining debts, with the agreed direction:

| Debt | Today | Target | Cost |
|------|-------|--------|------|
| scenario routes vs mounts share one word | `binding.Binding` in `Scenarios` | **Route** / package `remote/routing`; mount rows stop pretending to be scenarios | code-only rename, cheap |
| server-centric direction words | `OutboundScenarioMounted` | `HasActiveRoutes` (notify's mount predicate) | cheap |
| "Consumer" describes code, not product | `Consumer` | consider **Capability** (matches product framing: a bot's capabilities) | cheap but wide |
| three `Manager`s | `bot.Manager` | `bot.Supervisor` | mechanical |
| two `Enabled`s | `Binding.Enabled` | `active` (or `mounted` after schema work) | schema-touching |
| asymmetric mount defaults | absent → on (remote_agent) / off (notify) | migrate to explicit rows + one uniform default rule | data migration |
| Scenarios column holds two species | one JSON list | split capabilities vs routes in schema + API | expensive, separate project |

Note: the *package name vs UI name* debt (`internal/remote_control` vs the
`remote_agent` UI name) is resolved as of the 2026-08 consolidation — the
runtime layer moved to `remote/control/`, and `remote/` is now the single
home for the whole subsystem. See §1.5.

Note: the *platform*-compatibility debts inside `control` (per-platform
keyboard pre-rendering, capability switches, ownership of platform-specific
code) are a separate, orthogonal project — see
`.design/imbot-platform-seams.md`. Keep the two out of the same PR.

Rules of thumb going forward:

- Name by **product concept**, not by code relationship (UX-first repo).
- One word, one layer: "channel" is reserved for the bot's surface
  (`remote/channel.*`); purposes get purpose names (`notify`, not
  "channel"); routes get "route", pairing gets "pair".
- New direction words are role words (control / notify), never
  inbound/outbound.

## 10. Frontend IA — one rail icon, resource and purposes as siblings

The earlier design (see git history) put the bot resource and its one
purpose in twin sections with identical per-platform pagination, and kept
the resource section hidden until a second purpose shipped. Once notify
was a real second purpose, that shape stopped working: per-platform
pagination means N sidebar rows per section, and "which section do I even
open to connect a bot" only gets worse as purposes multiply. The frontend
now mirrors the model differently — as **one rail icon with the resource
and every purpose as flat sidebar siblings**, platform pushed down into
each page as a filter/tab instead of a nav level:

```
 Remote (rail icon, ONE slot — never grows as purposes are added)
   │  named for the product pillar ("remote control"), not the impl ("Bots").
   │  The nav key stays 'bots' internally; only the label is "Remote".
   ├─ Bots      /bots/overview        resource: every bot, every platform,
   │  "what's connected? add one"     one list by default. The ONLY place a
   │                                  credential (token/OAuth/QR) is typed,
   │                                  rotated, or deleted. Purpose badges per
   │                                  row link out ("Remote Control" / "Notify"
   │                                  chips). Picking a platform tile filters
   │                                  the list AND brings back that platform's
   │                                  setup guide.
   ├─ Remote Control  /remote-agent       purpose: every bot as one card —
   │  "who can control which bot,         status line + switch, a readiness
   │   and where do @tb/@cc go?"          notice with the next step (/bind
   │                                      command, Manage access), and the
   │                                      bot's route graph (below). Connect
   │                                      a bot (shared dialog, platform +
   │                                      setup guide chosen inside it). No
   │                                      platform picker — see below.
   └─ IM Notify /notify                   purpose: every bot as one card,
      "what can I send to, right          same shape as Remote Control —
       now, and does it arrive?"          status line ("2 targets can
                                          receive" / "Notify off") + switch,
                                          and the route graph POST /notify →
                                          platform → reachable chats, each
                                          with its probe bench. No platform
                                          picker.
```

The user-facing name for the remote_agent purpose is **"Remote Control"**
everywhere in the UI (nav row, the BotCard purpose chip, the page title),
aligning with the product description's "remote control" pillar; the
backend keeps the `remote_agent` mount name and the `remoteAgent.*` /
`bots.card.remoteAgentChip` i18n **keys** (values changed, keys stable).
The route is `/remote-agent`; the old `/remote-agent/:platform` and
`/remote-control/*` links redirect to it. No nav label or purpose page ever says
"channel" — that word stays reserved for the backend architecture
vocabulary in §2/§9.
A bot connection is just "a bot"; users pick a platform, not a channel.

**Platform selection lives in the page, as a grid of equal-size tiles** —
on Overview. Remote Control and IM Notify used one too until 2026-09, then dropped it:
platform is a property of a bot, not a question the user brings to that
page; most setups have one or two bots, so the picker mostly made people
choose before they could see anything and advertised empty platforms. Its
cards carry the platform icon instead, and the setup guide moved into
`BotConfigDialog` next to the platform selector (add mode), which is where
a platform actually gets chosen. The two purpose pages share the card
shape (platform icon, bot name, one status line, switch; off = quiet, no
hatch), the "live first, order fixed at first load" list
(`useStableBotOrder`), and a route graph that always runs left to right and
scrolls sideways on its own when the card is narrow. Several earlier approaches didn't survive
contact with real content and narrow viewports:

- MUI `Tabs`: dropped the `active X / Y` count next to each platform, and —
  for Overview specifically — the platform setup guide, since a single
  cross-platform "All" view can't show one platform's guide.
- A vertical `PlatformSideNav` column styled to extend the global Sidebar
  (white background, matching border, `position: sticky`, a header spacer
  for row alignment): fixed the two problems above, but needed three nav
  columns side by side (rail + Sidebar + this), which had no room below
  desktop widths and broke down to visibly misaligned, overlapping content.
- A horizontal `Chip` row: lived in the normal content flow (no breakout
  margins, no sticky positioning), but chips are width-of-their-content, so
  "Lark" ended up tiny next to "WeCom (企业微信)" — a ragged row that read
  as inconsistent with the rest of the app.

The shipped version, `components/bot/PlatformPicker`, keeps what the earlier
cuts got right (per-platform counts, the guide comes back when a specific
platform is picked on Overview) as a responsive `Grid` of equal-size tiles,
one per platform — the same pattern as the dashboard's `StatCard` grid
(`Grid` with `size`, uniform `height: 100%`, tinted-border selected state).
Fixed tiles keep every option the same shape regardless of label length, and
the grid reflows cleanly from 6-up on wide screens to 2-up on narrow ones.
Overview's grid gets a leading "All" tile (no per-platform guide makes sense
there). Selecting
a platform on Overview also locks `BotConfigDialog`'s platform selector
(`lockPlatform={true}`) for that add flow; "All" leaves it unlocked.

**Shared add/edit interaction, unchanged.** The bot-resource form is still
one component (`components/bot/BotConfigDialog`). Overview has no fixed
platform, so it opens the dialog with `lockPlatform={false}` (new prop,
defaults to `true`) so the platform selector is live; Remote does the same.
The add-bot platform list is filtered to `BOT_PLATFORM_IDS`: the backend
still registers Slack and Discord adapters, but the UI doesn't support
them, so they aren't offered.

**Remote keeps its route graph, built from the shared nodes.** Each card
draws `RemoteControlGraph`: AccessNode → ImBotNode → a fork into
@tb (AtNode → AgentNode → BotModelNode) and @cc (AtNode → AgentNode →
CCProfileNode). These are the same node components and visual language
as the Agent and IM Notify graphs. Routing is the product's mental model,
so the one page that configures a route has to show one.

In 2026-09 there were two detours, both reverted. The first replaced the
graph with three setting rows: values were easier to read, but the entry
→ fork → ends structure was lost. The second drew the route with a
one-off node style: that broke consistency with the other graphs. The
original problems were in composition and sizing, not in the node
design, and were fixed in place. BotModelNode's fixed 100px / 70px name
slots, which truncated model ids, now size by content. The graph is
always the full left-to-right route; when a card is narrower than the
route, that card's graph scrolls sideways on its own and never folds into
a vertical stack, because the flow is what it shows. Node type tags share
one style (`NodeTag`: a soft fill in the route-graph accent), and warning
color appears only on a node that needs attention.

**Remote's access dialog is scoped.** `BotAccessDialog` takes
`scope: 'all' | 'remote_control'`. Bots opens `'all'` (UUID, capability
switches, Notify + Remote per chat). The Remote card opens
`'remote_control'`: the revealed `/bind` command as "how to add someone",
one Can control / No access / Blocked choice per direct chat, and only the
Remote Control switch + actors per group — the capability switch already
lives on the card and Notify belongs to its own page. A group counts as a
controller only once it has an authorized actor (Remote allowed on an
empty group still lets nobody in). `?add=1`
on `/bots/overview` still deep-links into the create flow.

**Notify's write-path gap.** `notifyConsumer.Mounted` is implicit — at
least one outbound scenario binding (`claude_code`, …) present and not
disabled (§4) — not a stored boolean like `remote_agent`. There is no
existing UI or API for creating/editing those route rows (they're
currently CLI/config-only), so `NotifyPage` reads real status
(`isNotifyMounted` / `notifyRoutes` in `types/bot.ts`, parsed client-side
from the same `scenarios` JSON the backend already returns; the page and
these helpers were later deleted as dead code) but the
"attach a route" action is a disabled placeholder. Making that real needs
a backend endpoint + swagger definition for outbound route CRUD — not done
in this pass; do that before promising notify configuration in-product.

**Old per-platform Bots pages (`/bots/telegram`, `/bots/weixin`, …) stay
live but out of nav** — same "hidden, not removed" precedent as before,
kept only as deep-link targets so nothing that already links to them
breaks. New work should go through `/bots/overview`.

**Nav active-state matching.** The Sidebar previously matched a row active
by exact pathname equality, which is correct for one-row-per-route items
but breaks for a single row covering several routes (Remote's row used to
cover one route per platform; its legacy redirects still live under it). `NavItem`
gained an optional `match?: (pathname) => boolean` (`layout/types.ts`),
consulted by both `Sidebar.tsx` (row highlight) and `Layout.tsx`
(`activeActivity` detection, which decides which rail icon — and thus which
sidebar — is showing). Remote's row sets `match: p => p.startsWith('/remote-agent')`;
every other nav item is unaffected (defaults to the old exact-match
behavior).

Route history: `/remote-control/*` (original combined) → `/remote-agent/*`
(rename) → twin resource/purpose sections → the Overview/Remote/Notify
siblings above → Remote Control as a single unpaginated page. Legacy
`/remote-control/*` and `/remote-agent/:platform` redirect to `/remote-agent`.

## 11. Notes / trade-offs

- The host router answers prompt replies without the remote-agent pairing
  gate. Prompts only go to operator-configured chats (scenario `chat_id`, or
  chats where the agent is already interacting), and text replies are only
  consumed from the chat holding the pending request, so authorization is
  carried by the prompt's own targeting.
- The host claims the whole "perm" namespace, so `BotHandler`'s own
  perm-reply paths are only reachable in standalone mode. Both delegate to
  `prompt_reply.go`, so behavior is identical either way.
- Because agent approvals and scenario prompts share one prompter, an
  "Always Allow" granted in one flow applies to the other — same semantics
  as before the split, when one prompter served everything.
- A bot with remote_agent mounted but no routes registers a channel nothing
  routes to; harmless, and it keeps "channel comes with running" simple.
- **Wire the channel registry at construction, not with a post-hoc setter.**
  `internal/server/module/imbot.NewBotManager` used to accept the registry
  only via a later `SetChannelRegistry` call from `server_control.go`, after
  `NewHandler` had already returned. But construction also spawns
  `periodicBotSync`'s background goroutine, which runs an *immediate* sync
  that `Start()`s every already-enabled bot right away (bots enabled while
  the server was down). If that goroutine reached a given bot's `Start()`
  before the main goroutine's later `SetChannelRegistry` call landed, that
  bot came up fully connected but with no channel registered — silently
  unreachable from `/tingly/:scenario/notify` and `/api/v1/bots/:bot/*` for
  its entire run, since `Sync` never restarts an already-running bot. Purely
  an initialization-order race (no data race — both sides take the same
  mutex), so it did not reproduce every boot, which made it look like
  notify "randomly" stopped working. Fixed by passing `channelRegistry`
  into `NewBotManager`/`imbot.NewHandler` and wiring it before
  `go bm.periodicBotSync(ctx)` is spawned, so there is no window in which a
  bot can start without it. The now-redundant `SetChannelRegistry` setters on
  `imbot.Handler`/`imbot.BotManager` were removed rather than left as
  dead code — keeping them around would read as "this is still how you wire
  it," inviting a future caller to reintroduce the exact race by calling one
  after construction.

## 12. Tests

- `manager_channel_test.go` — notify-only lifecycle + end-to-end prompt
  answer over the tingly in-process transport; coexistence dispatch (`/help`
  falls through the router to the agent while a scenario prompt is claimed);
  channel-registration-is-host-infra (agent-only bot registers/unregisters).
- `manager_lifecycle_test.go` — mount gate (start suppressed / Sync starts /
  Sync stops without touching `Enabled`); restart/goroutine-leak;
  independence between bots.
- `remote/binding/mount_test.go` — `ScenarioMounted` /
  `OutboundScenarioMounted` / `SetScenarioEnabled` truth tables.
