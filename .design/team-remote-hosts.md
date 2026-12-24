# Team on remote hosts

> Status: **T1–T5 decided and built** (user: no compatibility layer, the
> Team API moves to `/api/v2/teams`). **T6 decided (user, "L2"):** the rest
> of Team's feature area (member usage, the Dashboard's Team scope, Team keys
> in Credentials) moves in too, and v1 stops writing Team data. **Decided (user):** this box may manage
> a remote host's Team rules and Sharing Keys; that host's providers stay
> read-only (T4). The gateway (§3) and UI (§4) are built on that basis; Q2–Q4
> are decided with the recommended answers (§6).
> Builds on [remote-hosts.md](./remote-hosts.md) (D14 gateway) and
> [team.md](./team.md) (Team, Sharing Keys). Endpoint audit:
> [.research/team-endpoints-inventory.md](../.research/team-endpoints-inventory.md).

## 1. Context

Remote hosts already give Projects one API across machines: an entity of a
remote host is `<host>~<id>`, and the gateway on Projects' route group sends a
request naming that id to the host over SSH, strips the prefix on the way out
and adds it to the ids that come back (remote-hosts.md D14).

The user wants the same for **Team**: manage the Teams of another tingly-box
(their rules, Sharing Keys, limits, usage) from this one. Team cannot reuse
the gateway as it is, because the Team UI is not one API. Of the ~57 routes
the Team pages call, 7 are under `/api/v1/teams`; the rest come from 13 other
modules (sharing, limits, rule, scenario, usage, webui logs, provider, probe,
providerquota, mcp, configapply, oauth, onboarding). Many name the Team only
indirectly: a scenario string `team:<uuid>`, a `team_id` query, or just a rule
or token uuid.

So the work has two halves: first give Team one API of its own (§2), then put
the gateway in front of it (§3).

Scope: control plane only. Team members keep calling the remote's
`/tingly/team[/v1]` directly with their Sharing Key; model traffic never goes
through the tunnel.

## 2. Decisions: the Team API

### T1 — Every call the Team pages make lives under `/api/v2/teams` (decided)

The Team pages (Team page, Team Keys, the Team limits and log dialogs) call
only `/api/v2/teams…`. A new version, not `/api/v1/teams`: the API change is
allowed, so Team gets a clean surface instead of v1 routes plus aliases.
Shared components (rule cards, plugin row, model picker, log dialog, quota
rings) take their calls from a scope (`features/scenario/scopeApi.tsx`): a
Team page provides the Team's, every other page keeps the scenario routes.
`UseTeamPage.requests.test.tsx` renders the Team and Team Keys pages on the
mock server and fails on any `/api` request outside `/api/v2/teams` (bundled
provider-catalog data aside), so a borrowed route cannot slip back in.

Why: the gateway works by route group and route table (D14). One prefix means
one group to mount it on and one table that names every forwardable route, the
way `/api/v1/projects` does for Projects.

### T2 — Team-rooted addressing: the Team id is in the path of every Team-scoped route (decided)

Each Team route names its Team in the path, and the server derives everything else
from it:

| Alias | Replaces |
|---|---|
| `GET/POST /teams/{team_id}/rules`, `PUT/DELETE /teams/{team_id}/rules/{rule_id}`, `POST /teams/{team_id}/rules/reorder` | `/rules?scenario=`, `/rule`, `/rule/:uuid`, `/rules/reorder` |
| `GET/PUT /teams/{team_id}/scenario`, `GET /teams/{team_id}/flags`, `GET/PUT /teams/{team_id}/string-flags/{flag}` | `/scenario/:scenario…` |
| `GET /teams/keys` (all Teams), `GET/POST /teams/{team_id}/keys`, `DELETE /teams/{team_id}/keys/{key_id}`, `PUT …/enable·disable`, `PUT …/move` `{team_id}`, `PUT/DELETE …/permissions/{p}` | `/tokens…` |
| `GET /teams/{team_id}/limits?kind=team\|team_member`, `PUT /teams/{team_id}/limits/{team\|team_member}`, `GET/PUT /teams/{team_id}/keys/{key_id}/limits`, `GET /teams/keys/limits`, `GET /teams/limits/status` | `/limit-policies…`, `/limits/status` |
| `GET /teams/{team_id}/usage/records·stats` | `/usage/records·stats?scenario=` |
| `GET /teams/{team_id}/requests`, `…/requests/{request_id}`, `…/requests/{request_id}/trace` | `/requests?scenario=`, `/requests/:id`, `/traces/:id` |
| `GET/POST /teams`, `PUT/DELETE /teams/{team_id}`, `…/enable·disable`, `…/duplicate` | `/api/v1/teams…` (removed) |

The scenario (`team` for the default Team, `team:<uuid>` otherwise, team.md
§5) is computed by the server from `team_id`; the client never sends it.

Why: (1) the host is decided by one path segment, `<host>~<team_id>`, so rule,
token and request ids inside a Team route can stay the host's own (§3 G2);
(2) it removes the composite `team:<uuid>` string, which the gateway's
whole-value id strip cannot see into; (3) it lets each route check ownership
(the rule is in this Team's scenario, the key belongs to this Team, the
request record was this Team's), which the borrowed routes never did because
they take any uuid.

### T3 — Team routes delegate to the borrowed routes' handlers; no compatibility layer (decided)

`internal/server/module/team` (`api.go`) adds only what is Team's: resolve the
Team, derive the scenario, check ownership, overwrite the scope in the
path parameters, query or JSON body (a client-sent `scenario`, `team_id` or
limit `ref` is replaced, never trusted), and then run the handler of the
borrowed route, found in the engine's route list by method and path on first
use. A request-log record is read through its handler and refused unless its
scenario is the Team's; its trace is reached only through such a record.
`TestAliasTargetsExist` fails when a borrowed route leaves the root spec.

The borrowed routes stay as they are for every other page (Agent pages,
Credentials, Dashboard, CLI). Only `/api/v1/teams…` is removed, with no
alias: it was Team's alone.

Rejected: injecting each borrowed handler into Team (a dozen constructor
arguments from modules built in different places, for the same behaviour);
moving the handlers into Team (the other pages still need them); registering
the same handler on a second path (keeps the scenario a client parameter and
skips the ownership checks).

### T4 — A small read-only "machine catalog" under `/teams/catalog` (decided)

A Team rule points at the providers of the machine the Team lives on, so the
rule cards need that machine's provider list and models. Team gets read
routes for exactly that:
`GET /teams/catalog/providers[/{uuid}]`, `GET/POST /teams/catalog/providers/{uuid}/models`
(POST refetches from upstream), `POST /teams/catalog/provider-quota[/{uuid}/refresh]`,
`GET /teams/catalog/rule-flags`, `GET /teams/catalog/mcp`,
`GET /teams/catalog/webtool`.

Provider **writes** (add, edit, import, OAuth, probe, onboarding paste) get
no Team route. On a local Team they keep using today's routes (the shortcut to
add a provider from a rule card stays); on a remote Team those shortcuts are
hidden and the page says providers are managed on that host. The bundled
provider catalog and icons stay local (shipped data, not machine state); the
global HTTP-log tab and the instance model token are not Team data and are
dropped from the remote page.

Why: provider writes carry API keys and OAuth runs a callback server on the
machine that handles it; forwarding them widens the trust boundary far beyond
"manage Teams" (risk R1) and remote-hosts.md §10 keeps provider
configuration out of scope.

### T5 — Spec and codegen (decided)

The Team routes are ordinary swagger routes (tag `teams`) on a `/api/v2`
group of Team's own (so a gateway middleware can sit on Team alone) in the
root `openapi.json`; the frontend client is regenerated. Nothing changes in
`projects/openapi.json`. The Team list model is `TeamListResponse`: a bare
`ListResponse` collided with the credentials module's in the spec.

### T6 — Team is a complete API domain: the rest of its feature area moves in, v1 stops writing Team data (decided)

Decided by the user ("L2: complete API domain"): beyond the Team pages, every
screen that reads or changes Team data does it through `/api/v2/teams`, and
the v1 routes no longer change Team data. Out of scope (L3/L4): handlers keep
delegating (T3), no Team store of its own, no separate module.

**Moved in.** Member usage is "what a Team's keys used", by the Team a
request was *recorded* under (`team_id` on the usage record). That is a
different filter from the Team's routing scope (`scenario`), which the
Team page's own `/usage/*` routes keep.

| Route | For | Delegates to |
|---|---|---|
| `GET /api/v2/teams/members/usage/stats` | Team usage, all Teams (`/dashboard/users`) | `GET /api/v1/usage/stats` |
| `GET /api/v2/teams/{team_id}/members/usage/stats` | one Team's member usage; Dashboard scoped to a Team | `GET /api/v1/usage/stats?team_id=` |
| `GET /api/v2/teams/{team_id}/members/usage/timeseries` | Dashboard chart and heatmap scoped to a Team | `GET /api/v1/usage/timeseries?team_id=` |
| `GET /api/v2/teams/{team_id}/members/usage/performance` | Dashboard performance summary scoped to a Team | `GET /api/v1/usage/performance?team_id=` |
| `GET /api/v2/teams/{team_id}/members/usage/records` | Dashboard requests list scoped to a Team | `GET /api/v1/usage/records?team_id=` |
| `POST /api/v2/teams/{team_id}/keys/{key_id}/regenerate` | Credentials: rotate a Team key | `POST /api/v1/tokens/{token_id}/regenerate` |

`group_by` on the member routes is `team_user`, `user`, `model` or
`provider`; `user_id` narrows to one member. The Dashboard's and Team
usage's key roster is `GET /api/v2/teams/keys` (this box's keys only).
Credentials lists Team keys from the same list and rotates them with the
route above, and reveals one through `POST /api/v2/teams/{team_id}/keys/{key_id}/reveal` (lists carry no key strings, [team.md](./team.md) §14).

**v1 after the change** (the API break). Reads stay as they are; writes
refuse a Team scope with `403` and a pointer to `/api/v2/teams`. A
request the Team API itself delegates does not pass through the check.

| v1 route | Team scope means | After |
|---|---|---|
| `GET /api/v1/rules`, `GET /api/v1/rule/{uuid}` | `scenario` is `team` / `team:<id>` | read-only (unchanged) |
| `POST /api/v1/rule`, `POST /api/v1/rules/reorder` | body `scenario` is a Team's | refused |
| `POST`, `DELETE /api/v1/rule/{uuid}` | the rule is a Team's, or the body moves it into one | refused |
| `GET /api/v1/scenario/{scenario}[/…]` | `{scenario}` is a Team's | read-only (unchanged) |
| every `POST`/`PUT`/`DELETE` under `/api/v1/scenario/{scenario}` | `{scenario}` is a Team's | refused |
| `GET /api/v1/tokens`, `GET /api/v1/tokens/{token_id}` | every Sharing Key belongs to a Team | read-only; lists carry no key strings ([team.md](./team.md) §14) |
| `POST /api/v1/tokens`, `DELETE /api/v1/tokens/{token_id}`, `PUT …/enable`, `…/disable`, `…/team`, `PUT`/`DELETE …/permissions/{permission}`, `POST …/regenerate` | same | refused |
| `GET /api/v1/limit-policies`, `GET /api/v1/limits/status` | `kind` team, team_member, user | read-only (unchanged) |
| `PUT`, `DELETE /api/v1/limit-policies/{kind}/{ref}` | `kind` is `team`, `team_member` or `user` (a key's holder) | refused; `model` unchanged |
| `GET /api/v1/usage/stats`, `/timeseries`, `/performance`, `/records`; `DELETE /api/v1/usage/records` | a `team_id` filter, or `group_by=team_user` | refused; the same queries without them unchanged |
| `GET /api/v1/requests`, `/requests/{id}`, `/traces/{trace_id}` | `scenario` is a Team's | read-only (unchanged) |
| `GET /api/v1/credentials` | the `sharing` rows | no longer listed |
| `POST /api/v1/credentials/reveal`, `/rotate` | id `sharing:<n>` | refused |

Why reads stay: they are instance-wide views (the Dashboard's totals by
scenario, the request log) where Team data is one slice among others;
refusing them would break those views for no gain in ownership. The usage
`team_id` / `team_user` queries are the exception because they exist only
for Team usage, which now has its own routes.

Why one check in front of v1 rather than in each handler: the Team API calls
the v1 handlers directly (T3), so a check in a handler would refuse the
Team API too; a middleware on the v1 groups sees only v1's own callers. The
list above is that middleware's table, and its test walks it.

## 3. Decisions: the Team gateway

### G1 — One gateway engine, two route tables (decided)

The gateway's dispatch and forwarding (`remotehosts/engine.go`) take a
`gatewayAPI`: a route table plus how ids travel (prefix the answer, strip or
keep the body, refuse a body, passive reads, the path an older host serves,
what to do after a create). Projects is one such policy, with its table and
behaviour unchanged (its table is `projectsRoutes` together with
`hostProjectsRoutes`, the routes Tingly Box adds to Projects' group); Team is
the other, with `teamRoutes`. Team's routes sit
on their own `/api/v2` group (as Projects' do), so the Team gateway runs only
on them, after user auth. With the `remote_hosts` flag off it does nothing.

Route classes as in D14: `routeRewrite`, `routePlain`, `routeLocal`
(this box's only; `403` for a remote id). `TestRouteTableMatchesTeams`
reads the root `openapi.json`, takes every `/api/v2/teams…` route and fails
on a route missing from the table or listed but gone.

### G2 — Only Team ids carry the host prefix (decided)

Dispatch is D14's: a path segment `<host>~<team_id>` sends the request to that
host; `?host=` sends a route without a Team (`GET/POST /teams`,
`/teams/keys`, `/teams/catalog/*`) there. Two hosts in one request: `400`.

The id policy differs from Projects: the gateway prefixes **`team_id` fields
everywhere and `id` only in Team objects** (`TeamInfo`), nothing else. Rule,
token, user, provider, request and trace ids stay the host's own: every route
that names them also names the Team (T2), so the path already says which host.
A `TestTeamIDFieldsAreClassified` walks the answer schemas of the Team routes
and fails on an id-named field the policy does not classify.

Why not Projects' rule (every `id`/`*_id`): it would prefix provider uuids that
the same page then sends back inside rule bodies, and the token/user ids the
limit routes use as refs; each would need its own strip rule. Narrower is
simpler and auditable.

Slugs (`t1`, `default`) are unique only per machine. A remote Team's page is
`/agent/team/<host>~<slug>`; the frontend builds it from the row's `origin`.

### G3 — Merged lists: Teams and Team Keys (decided)

`GET /api/v1/teams` and `GET /api/v1/teams/keys` answer this box's list plus,
per host, the **chosen** Teams (G4) with `origin: {host_id, host_name,
state}`, like D14's project list. A chosen Team on an offline host stays as a
row with its state. ETag/304 do not apply to the merged answer. A Team created
through `POST /teams?host=` is added to the host's chosen Teams. Nothing else
is merged: usage, logs and limits are per Team and so per host.

### G4 — Chosen Teams: a per-host subscription list, like chosen projects (decided)

`remote_hosts[].teams` in `config.json`: `{id, name, slug}` refs, set by
`PUT /api/v1/remote-hosts/{id}/teams`, picked on the host page with the same
dialog as chosen projects. Local state only; choosing never writes the remote.

Why: same model as D12 (offline rows render from the last known name; nothing
of the remote is mirrored). The alternative, "every Team of every connected
host", was rejected in Q2.

### G5 — Polls do not hold a tunnel open (decided)

The Team page polls (observation 30 s, logs 5 s, limits status 4 s). These
are passive reads (`_background=1`, as the Projects sidebar does since the
idle-disconnect change): they use an open connection but neither open one
nor extend the 15-minute idle timer. Opening the page, and any write, is a
foreground access.

### G6 — What is per host and what is local (decided)

| Per host (forwarded) | Local only |
|---|---|
| Teams, their rules, scenario flags and plugin settings | Host config, SSH secrets, the remote token |
| Sharing Keys, their permissions and limits | Chosen Teams list |
| Team and member limits, limit status | UI state (folds, expanded sections) |
| Usage, request logs, traces of the Team | Provider catalog data and icons (bundled) |
| That host's providers and models (read-only, T4) | Provider writes, OAuth, probes, onboarding |

### G7 — Version skew: a host without `/api/v2/teams` is "too old", no translation (decided)

A remote whose tingly-box predates T1 answers a Team route with its catch-all
`404` ("API endpoint not found"), which no Team route of its own returns. The
gateway turns that answer into `501` "this host's tingly-box has no Team
API; update it", so the page can say so instead of "not found". No probe is
needed: the answer itself tells. It does **not** translate Team routes back to
the old ones: that would put the composite scenario back on the wire and lose
the ownership checks of T2. A newer remote with extra routes is fine: this box
forwards only what its own table lists.

### G8 — A host with Projects off is still usable for its Teams (decided)

On connect, a `404` from the remote's Projects used to put the host in an
error state ("Projects is off"). It now connects when the remote answers
`GET /api/v2/teams`, so someone using a host only for Teams need not switch
its Projects on. A host with neither stays in the error state.

### G9 — Team remote has its own switch (decided)

Two power-ups, not one: `remote_hosts` (**Remote · Projects**) keeps the
Workspace side, and `team_remote_hosts` (**Remote · Team**) switches the Team
side on: the Team gateway, the remote tree in the Team sidebar and the Teams
block of the host page. Host management is one and the same under either
switch (decided by the user): the same hosts, host page, dialog, secrets and
connections, on while either switch is; a switch only turns its side's
features on, never moves or forks the management of hosts. It also lets each
trust path (running threads on a host, editing its routing and keys) be
turned on alone.

## 4. UI (decided)

Reuses existing pieces; no new components.

- **Team sidebar**: this box's Team rows stay exactly as they are (flat,
  slug captions, Add Team adds a Team to this box). With **Remote · Team** on,
  a **Remote** tree follows them in the same scroll: the Workspace sidebar's
  Remote section (status dot, host name linking to the host page, fold, an
  **Add remote** "+"), with each host's chosen Teams under its header and
  **Add teams** (to the host page) when none are chosen. Decided by the user:
  remote Teams get a tree like Projects', the local list is not changed. The
  tree is a section footer of the rail's Team section, drawn by the Projects
  sidebar component, lazy like the Workspace sidebar. Dashboard, usage and
  identity filters list this box's Teams only (Q4).
- **Host page** (`/remote-hosts/{id}`): each block follows its switch, the
  Projects block **Remote · Projects** and the Teams block **Remote · Team**.
  It is the one host page whichever switch is on, under Workspace in the
  nav; with only Team's switch on it opens even while the Projects power-up
  is off. The Workspace sidebar's Remote section still shows only with
  **Remote · Projects** on (decided by the user: a side that is off shows
  nothing). The Teams block has
  **Add/Manage teams** (the chosen-projects dialog, given `kind="teams"`) and
  **New team** (the name dialog of Duplicate; `POST /api/v2/teams?host=`,
  which the gateway adds to the chosen Teams). The host dialog has an
  optional **Team URL** (Q3).
- **Remote Team page**: the same `UseTeamPage` at `/agent/team/<host>~<slug>`,
  in a Team scope that carries the host. Differences: a banner when the host
  is not connected or no longer lists the Team, with **Open host**; the Base
  URL is the host's Team URL, or a hint to set it; no Connect AI, provider
  edit or probes (T4); no HTTP-log tab; key moves only within the host;
  Duplicate stays on the host.
- **Team Keys page**: the merged key list, grouped by Team; a remote group's
  caption names its host.
- **Mock mode**: `remoteTeamGatewayHandlers` answer a host's Teams from the
  local Team mock (dev-box: Default; gpu-rig, reconnecting: Research), so the
  remote states can be screenshotted.

## 5. Risks

- **R1 — Trust boundary grows.** Today the gateway reaches only a host's
  Projects. With Team it also edits that host's routing and creates Sharing
  Keys whose plaintext crosses this box once. The route table and G2 keep it
  to Team routes; provider writes stay out (T4). Still, a compromised local
  box can now hand out model access on every chosen host. The user accepted
  this for Team rules and keys (status above); remote-hosts.md §10 names it as
  the one exception to "no configuring the remote's gateway".
- **R2 — Local side effects.** OAuth (local callback server), probes and the
  desktop file-save run on whichever machine serves them; they are excluded
  for remote Teams rather than forwarded. Provider-model refresh and quota
  refresh do run on the remote (outbound calls from the remote, using its
  keys); that is intended.
- **R3 — Ownership checks are new behaviour.** The Team routes refuse a rule,
  key or request record of another Team (`404`). The old routes keep accepting any uuid, so the
  other pages are unchanged; only the Team pages get stricter.
- **R4 — Version skew.** Both ends must have T1 (G7). Mixed versions show a
  clear state, not broken pages.
- **R5 — Stale UI after a cross-host mistake.** A key cannot move to another
  host's Team: the gateway refuses a body `team_id` of another host (`400`)
  instead of leaving it to the remote's "not found".
- **R6 — Unverified call.** `useModelDescriptions` fetches
  `/openai/v1/models` and `/anthropic/v1/models`, which appear unregistered;
  check before T1 whether it is dead code or a bug.

## 6. Questions put to the user (decided)

All four are decided by the user: Q1 as asked, Q2–Q4 with the recommended
answer.

- **Q1** May this box manage a remote host's Team rules and keys? Yes; that
  host's providers stay read-only.
- **Q2** Chosen Teams (G4) or every Team of a connected host? Chosen, for
  parity with projects and offline rows.
- **Q3** The member Base URL on a remote Team page: this box only knows the
  remote's loopback endpoint. An optional per-host `team_base_url`, with a
  hint to set it when empty.
- **Q4** `/dashboard/users` (member usage): local in this work; a remote
  Team's usage shows on its own page, in the log dialog's Usage tab. Merging
  hosts there can come later.

## 7. Rejected options

| Option | Why not |
|---|---|
| Forward the borrowed routes as they are | Their scope is a scenario string or a bare uuid; the gateway cannot route them by host, and the table would open half the control plane. |
| A generic `/remote-hosts/{id}/proxy/*` for Team | Removed for Projects for the same reason: an open relay, not auditable. |
| Prefix every `id`/`*_id` as Projects does | Needs strip rules for provider uuids and limit refs; Team-rooted paths make it unnecessary (G2). |
| Translate Team routes to old routes for old hosts | Reintroduces the composite scenario and skips ownership checks (G7). |
| Forward provider writes and OAuth | Widens the boundary to API keys and a remote callback server (T4, R1). |
