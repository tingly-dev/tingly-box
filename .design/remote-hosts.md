# Remote: a Workspace for tingly-box on another machine

> Status: **implemented**: the Go side in PR #3204 (config, SSH transport,
> the host API and the D14 gateway), the frontend in #3228 (the Remote
> section, the host pages, and the remote's projects in the **same Projects
> pages** as this box's by their `<host>~<id>`, writes included). V1
> (read-only) shipped first and is superseded by D13, D13's client-side scope
> by D14. V3 is still a proposal (§9). This document is
> the ADR for the TEP; the issue carries the short version.
> **Decided (user):** remote projects work like local ones (D13; this replaced
> V1's read-only decision, D3); a separate **Remote** section (远程主机);
> the English name **Remote**; the remote token is entered by the user (no
> pairing flow); SSH auth accepts what the OS `ssh` client accepts — agent, a
> key file with or without a passphrase, and a password. No open questions.
> Implementation reuses **tingly-ssh**'s `pkg/sshclient`, with the upstream
> additions in D11 as its prerequisite. Integration branch:
> [`feat/sshclient-remote-hosts`](https://github.com/tingly-dev/tingly-ssh/tree/feat/sshclient-remote-hosts),
> merged upstream: tingly-ssh #10 and #11 are on main, pinned as
> `v0.1.1-0.20261216060037-b0f7fde71f28`; switch to a tag when tingly-ssh cuts
> one.
> **All Remote PRs are held by the user.**
> Related: [projects.md](./projects.md) (Workspace host integration),
> [workspace-home.md](./workspace-home.md), [projects-panel.md](./projects-panel.md),
> [security.md](./security.md). The IM side, also called "Remote", is a
> different subsystem: see [remote-refactor.md](./remote-refactor.md).

## 1. Background

The Workspace (`projects/`, mounted in Tingly Box at `/workspace`) runs a
coordinator and Claude Code threads **on the machine where tingly-box runs**.
People also work on other machines: a build box, a GPU rig, a staging host.
Today they either SSH in and run a second tingly-box there (two UIs, two
tokens, no shared view) or go without.

The goal: one Workspace that lists projects and workdirs from **remote
tingly-box instances** as well as local ones, reached over SSH by default.
The user configures a host once (username, host, port, auth, tb endpoint) and
the local tingly-box forwards that host's Projects API and event streams.

This is a design for the **transport, config, trust boundary and UI
placement**. V1 was read-only so the trust model could be reviewed first; D13
then made remote projects work like local ones.

## 2. Vocabulary

`Remote` already means **IM remote control** (bots, `remote/`, `.design/remote-*.md`,
the rail's "Remote" item). Decided: this feature is also called **Remote** in
English and **远程主机** in Chinese. The two English "Remote" entries are told
apart by placement — the rail's IM entry is top-level, this one is a section
inside Workspace. In prose, one machine is a **remote host**.

| Concept | Term | Where |
|---|---|---|
| A machine running tingly-box that this tingly-box reaches over SSH | **Remote** (远程主机) | UI section, docs, config key `remote_hosts` |
| The existing IM bot layer | **Remote** (远程) | unchanged; the top-level rail item |
| The local tingly-box | **local** / this box | prose |

Code: `internal/remotehost` and `internal/server/module/remotehosts` (one word,
like `imbot`), never a bare `remote` package. UI: the section is **Remote**
(EN) / **远程主机** (ZH), under Workspace, not a new top-level item.

## 3. Architecture

```
 browser tab (local user token)
        │  /api/v1/remote-hosts/...        (same origin: local tingly-box)
        ▼
 ┌──────────────────────────────────────────────────────────┐
 │ local tingly-box                                          │
 │  internal/server/module/remotehosts  — HTTP, GET allowlist │
 │  internal/remotehost.Manager         — lifecycle, status   │
 │    Host{ sshclient.Client, http.Client }                   │
 │      http.Transport.DialContext ── sshclient.Dial ───┐    │
 │      Authorization: Bearer <remote user token>       │    │
 └──────────────────────────────────────────────────────┼────┘
                                                        │ SSH (one multiplexed
                                                        │ connection per host,
                                                        │ on-demand access)
                                                        ▼
 ┌──────────────────────────────────────────────────────────┐
 │ remote machine                                            │
 │  sshd ── 127.0.0.1:<tb port> ── remote tingly-box          │
 │                                   Projects API + SSE       │
 └──────────────────────────────────────────────────────────┘
```

There is **no new daemon on the remote**: its Projects API already exists and
is served under the same routes the local Workspace uses. The local side adds
a tunnel and a proxy, built on the `tingly-ssh` SSH client (D1).

## 4. Decisions

### D1 — SSH core: reuse `tingly-ssh`'s `pkg/sshclient`

V1 does not import `golang.org/x/crypto/ssh` directly. It depends on
`github.com/tingly-dev/tingly-ssh` (tag `v0.1.0` or later, MPL-2.0) and uses
`pkg/sshclient`, the TCP SSH client that library exports:

- `sshclient.NewClient()` + `Connect(*sshclient.Config)` for the per-host
  connection (30 s connect timeout; `Disconnect` cancels a connect in progress);
- `Client.Dial("tcp", endpoint)` for each HTTP connection and SSE stream, so
  channels multiplex over one SSH connection with no local listener;
- `SetConnectionListener` for keepalive failure and connection loss
  (tingly-ssh sends `keepalive@openssh.com` every 15 s with a 10 s reply
  timeout);
- `IsConnected`, `Disconnect`, `GetServerVersion`, and `Config.Jump` for one
  jump host (V3).

What we do **not** use: the resumable QUIC bridge (`internal/bridge`, the
`tingly-ssh server` daemon and `ProxyCommand`), port forwarding
(`EstablishTunnel`, SOCKS) and the key-generation utilities. The bridge is
internal, needs a daemon and a UDP port on the remote, and has no embeddable
API; V1 uses the plain TCP SSH core.

Why: tingly-ssh already wraps x/crypto/ssh with the pieces this feature needs —
a channel dialer, keepalive and loss callbacks, jump hosts, config validation,
error codes and tests — so tb does not reimplement them. Three gaps block the
security model and are V1 prerequisites **in tingly-ssh itself** (D11): strict
host-key verification (v0.1.0's `KnownHosts` is a stub that falls back to
`ssh.InsecureIgnoreHostKey`), ssh-agent auth and password auth. There is no
private fork; the changes go upstream.

### D2 — The local tingly-box is the trust boundary; the remote token never reaches the browser

The browser keeps authenticating to the local box with the local user token,
exactly as it does for Projects today. The local server stores the remote tb's
**user token** and injects `Authorization: Bearer …` on every tunnelled
request. No local endpoint ever returns the token (the edit view shows only
"set"/"not set").

Why: the remote token is a full control-plane credential on that machine.
Putting it in browser `localStorage` would expose it to any XSS or extension on
the page and force the remote tb to be network-reachable from the browser.
Keeping it server-side means the remote needs only `127.0.0.1` reachability and
the browser sees no new secret.

### D3 — V1 is read-only, enforced at the proxy by a GET allowlist (superseded by D13)

> Superseded: the user asked for remote projects to work exactly like local
> ones (2026-12-16). D13 replaces the GET allowlist with a Projects-API
> allowlist for every method. Kept for the reasoning that still holds: the
> local module is the barrier, not the UI.

V1 proxies only the reads needed to browse: project list/detail, folder list,
thread detail, transcript events, pending requests, and the project event
stream. Every other method or path is refused (`405`/`404`) by the local module,
not merely hidden in the UI.

Why: a read-only proxy is reviewable and small, and it lets the SSH key and
remote token be exercised before any remote write (message, approval, new
thread) exists. Write paths need their own idempotency and failure design (a
dropped tunnel mid-send is not the same as a dropped read).

### D4 — Addressing: remote ids stay opaque; the host id is in the local path (superseded by D14)

> Superseded: D14 gives a remote entity one id, `<host>~<id>`, on the one
> Projects API; the gateway takes the prefix off on the way to the host and
> puts it on every entity id coming back. The route below stays until the
> frontend moves (D14, "Transition").

Local routes are namespaced by host:

```
/api/v1/remote-hosts/{hostID}/proxy/api/v1/projects/{projectID}…
/api/v1/remote-hosts/{hostID}/proxy/api/v1/projects/threads/{threadID}…
```

(the remote's own path after `proxy`, since D13).

The `projectID`/`threadID` are the remote tb's own ids, passed through
untouched. The frontend keys every remote entity by `(hostID, id)`.

Why: ids appear in nested payloads and SSE frames (thread counts, coordinator
events); rewriting them with a host prefix would have to touch every field.
Carrying the host in the route keeps payloads byte-identical to the remote's
and makes "which host" explicit at the call site. Rejected: a flat id prefix
(`host~id`) — fragile and easy to leak into the local DB.

### D5 — Config: a `remote_hosts` list in `config.json`; secrets in a 0600 file

Non-secret host fields live in `config.json` (example in §5). The remote token
and, when used, the SSH key passphrase or password live in
`<config dir>/remote_hosts.secrets.json`, written `0600`, never serialized into
`config.json`, never returned by an API and never logged. `Save()` already
merges unknown keys forward, so the secret file's absence is safe on older
builds.

The token is entered by the user by hand; there is no pairing flow (not
adopted). SSH private keys are **never copied**: `auth: "key"` references an
`identity_file` that is read at connect time, or that tingly-ssh reads once its
identity-file option lands.

Why: `config.json` is written `0644` today; adding a full remote control
credential or an SSH password to it would widen its exposure. A separate file
also makes it obvious what to back up or rotate, and keeps key material and
passwords out of the config the browser edits.

### D6 — On-demand connections and idle expiry

- Enabled hosts start idle. Opening a remote project or folder connects
  only its host. Concurrent requests share one connection attempt. Connect
  and Trust also start a connection explicitly.
- The last foreground request to finish starts a 15-minute idle timer.
  A new request holds the tunnel open until it finishes. Status polling,
  merged lists, sidebar refreshes and SSE retries use existing connections
  without starting or extending them.
- Expiry, manual disconnect and SSH loss return the host to idle. The next
  foreground access can reconnect. Authentication and host-key errors
  require user action. Editing a host closes the old connection.
- On connect, `GET /api/v1/info/health` (public) confirms it is a tingly-box and
  records its version; `GET /api/v1/projects` with the token distinguishes
  "token rejected" (`401`) from "Projects is off" (`404`).
- Status changes are pushed on `GET /api/v1/remote-hosts/events` (local SSE).

### D7 — Host keys: strict by default; first trust is explicit

Default `strict`: the host key is verified against a managed
`<config dir>/remote_hosts.known_hosts` and, if configured, the user's
`known_hosts_file` (read-only). An unknown key is returned with its SHA256
fingerprint and puts the host in `needs_trust`; "Trust and connect" appends it
to the managed file (`0600`). A **changed** key is fatal and never auto-updated.
tingly-ssh performs the check and exposes the key/fingerprint through the hook
added in D11; tb owns the file and the prompt.

Why: the tunnel carries a credential to a shell-capable host; silent TOFU would
turn a MITM into a token leak. Explicit first trust is one extra click, once
per host.

In `pkg/sshclient` v0.1.0, `parseKnownHosts` was a stub that ignored
`Config.KnownHosts`; D11's integration branch replaces it with real
`knownhosts` verification, so tb never uses the stub.

### D8 — UI placement (decided): a **Remote** section in Workspace, not merged into local Projects

- Workspace sidebar, after Projects and Workdirs: **Remote** (远程主机), whose
  header carries **Add remote**. Inside it, each host is a **group header of
  the same line as the local "Projects" header** — status dot first, host name
  linking to the host page, fold button last. Add or remove projects and
  Workdirs only on the host page, including when none are chosen. Expanding
  the host (remembered per browser, open by default) lists **only the
  projects the user chose** (D12). Depth stops at host → projects: a
  project row opens its page, which lists the threads; the sidebar does not
  expand to threads (that would mean a remote read per project on every load).
- Why a separate section rather than putting host headers inside the local
  "Projects" group: the local group is the Projects module's own list (local
  DB, write actions) and mixing machines there would blur which one a row
  belongs to; the shared section API already renders host blocks after
  Projects and Workdirs, and the section header is where Add remote belongs.
  The host header reuses the shared group-header component so it reads
  identically to the local one.
- Host page: `/remote-hosts/{hostID}` (chosen projects + manage/remove, new
  project / new workdir on the host). A remote project or folder opens in the
  ordinary Projects pages by its id (D14): `/projects/{host}~{projectID}`, and
  `/projects/folder?path=…&host={hostID}` for a working folder.
- Workspace home's **Recent** does not list remote threads yet (§9).
- The server's list is merged (D14), but the sidebar keeps the sections apart:
  Projects and Workdirs show this box's entries, each host's group its own
  (by `origin`). Their actions (pause, archive, delete, fork…) run on the
  machine the id names.

Why: local Projects owns worktrees, memory, library, coordinator and IM
bindings on this disk. Mixing remote rows into that list would blur which
machine a thread runs on. A separate section makes the boundary visible and
keeps ids unmixed.

Colour: remote is shown by a text badge and the status dot, not a new accent
colour (the user finds extra colour distracting; status dots already encode
state).

### D9 — Module boundaries

- `internal/remotehost/` (root module): config types, `Manager`, `Host`, the
  proxy client and status. SSH comes from
  `github.com/tingly-dev/tingly-ssh/pkg/sshclient`; tb adds only the host-key
  store and trust prompt, idle expiry and the HTTP/SSE dialer. It needs
  the root config and never imports `projects/`. `go.mod` pins tingly-ssh at
  the pseudo-version of the integration branch (D11); tb does not import
  `golang.org/x/crypto/ssh` directly.
- `internal/server/module/remotehosts/`: the HTTP module, registered in
  `server_modules.go`; feature flag `remote_hosts` (default off, like
  `projects`); off means every route returns `404`. Its switch is a
  power-up row in both the gear menu and System → Experimental
  ([power-ups.md](./power-ups.md)).
- `projects/` and `remote/` are unchanged. The remote tb needs no new code.
- Frontend: the host list, host page and dialogs in Tingly Box's app
  (`frontend/src/features/remoteHosts/`); a remote project or folder is the
  `@tingly/projects` page itself, reached by its `<host>~<id>` (D14). The Workspace
  sidebar gets a **Remote** section whose hosts are group headers
  (`ProjectsSidebar`'s `sections[].groups`).

Why: the tunnel is a host concern (config, SSH, token), not a Projects-module
concern; the standalone `tingly-project` binary must not grow SSH. Keeping the
remote view separate in V1 avoids threading a second base URL through every
mutating Projects call before those calls exist.

**Ownership (decided): tb, not Projects.** The split follows the rule "whoever
holds the credential and the config owns the module": the host list, the SSH
secrets and the remote user token are tb's, so the tunnel, its config and its
routes live in tb; the remote's projects, threads and events stay Projects'
model, read over the proxy; the view primitives both sides share (sidebar group
headers, transcript) live in `@tingly/projects`. `projects/` never learns about
SSH, hosts or another machine's token — putting Remote there would drag both
into the standalone `tingly-project` binary.

When to move it out of root: only if a second consumer or transport appears
(the desktop sidecar, jump hosts as a first-class path, the resumable bridge).
Then `internal/remotehost` becomes its own Go module like `remote/`, with
interfaces for config, secrets and the flag; until then the root module is
simpler.

### D10 — Remote requirement: an ordinary tingly-box with Projects enabled

The remote machine runs a released tingly-box, listens on loopback (default
`127.0.0.1:12580`; `endpoint` must match its `--port`), and has the
`projects` flag on. The user copies that instance's `user_token` into the local
host config. No remote plugin, no extra port, no reverse tunnel, no
`tingly-ssh server`.

### D11 — SSH authentication (decided): agent, key file, or password

V1 accepts what the OS `ssh` client accepts, all entered by the user: the SSH
agent, a key file with or without a passphrase, and a password. No pairing, and
no key copied into tb.

- **agent**: connect to `$SSH_AUTH_SOCK` and offer its keys.
- **key**: `identity_file` is read at connect time; an encrypted key needs its
  passphrase.
- **password**: sent as `ssh.Password` once; no keyboard-interactive prompt in
  V1.

The passphrase and password live only in the `0600` secrets file (D5), are used
at connect time and are never logged or returned by an API. The key file itself
stays where the user put it.

**Importing the local `~/.ssh/config` (decided).** Most users already describe
their hosts there, jump hosts included, and retyping them is both tedious and
easy to get wrong. So a host can be added by **Host alias** instead of by
fields:

- `GET /api/v1/remote-hosts/ssh-config` lists the concrete aliases (Host blocks
  without wildcards) with their resolved `user@host:port` and jump host; the
  Add dialog picks from it. Picking pre-fills the manual fields, and
  "Enter manually" switches back to them.
- The saved host carries `ssh_config_host` (and optionally
  `ssh_config_file`); its host, user, port, identity and `ProxyJump` are
  **re-resolved on every connect**, so an edit to the file takes effect on the
  next connection without touching the saved host.
- Resolution lives in tingly-ssh **`pkg/sshconfig`** (same integration branch,
  D11): `Host` patterns with `*`/`?`/negation, `Include`, first-value-wins per
  keyword, accumulating `IdentityFile`, `%h %n %p %r %d` and `~` expansion,
  `ProxyJump` through the same config. `Match all` applies; other `Match`
  expressions are skipped with a warning; `ProxyCommand` is refused with a
  clear error instead of connecting somewhere ssh would not have gone.
- `ProxyJump` maps to tingly-ssh's one jump hop (`MaxHops` 2); a longer chain
  is an error naming the limit. The jump authenticates with its own
  `IdentityFile`s and the ssh-agent; tb has no separate jump password.
  `Test connection` inspects the target's key **through** the jump
  (`InspectHostKey` opens and authenticates the hops first), so a jump-only
  target can be trusted before its first connect.
- Every `IdentityFile` that exists is offered, in the config's order, like ssh
  trying them until one is accepted (`sshclient.Config.PrivateKeys`; a `Host *`
  default may list the wrong key first, so one is not enough). A key the client
  cannot parse (an encrypted one without a passphrase) is skipped while another
  parses. Nothing is copied.
- A host that names no `IdentityFile` gets ssh's defaults (`~/.ssh/id_rsa`,
  `id_ecdsa`, `id_ed25519`, …), and a running ssh-agent (`SSH_AUTH_SOCK`) is
  offered too, in both the auth modes of an alias and on the jump: plain
  `ssh alias` works that way, and a passphrase-protected key is only usable
  through the agent. The keys and the agent's go in **one** publickey attempt
  (tingly-ssh fix after #11): the Go client tries each method name once, so an
  agent holding some other key used to hide the files and fail with
  "attempted methods [none publickey], no supported methods remain".

**V1 prerequisites in tingly-ssh** (no private fork; the changes are tracked
there and landed as PR #10):

1. **Strict host-key verification** plus a hook that exposes the server key /
   fingerprint for first trust. In v0.1.0 `Config.KnownHosts` is accepted but
   `parseKnownHosts` is a stub returning `ssh.InsecureIgnoreHostKey`.
2. **Agent auth** in `pkg/sshclient.Config`. tingly-ssh already has the logic in
   `internal/auth.NewAgentProver` for its QUIC bridge; it needs to be reachable
   from the plain SSH client.
3. **Password auth** in `pkg/sshclient.Config`.

Optional: an `identity_file` option (so tingly-ssh reads the key itself) and a
configurable keepalive interval. Until 1–3 land, V1 cannot meet the host-key or
auth decisions; tb will use a `replace` to the tingly-ssh checkout during
development, not a fork in its own tree.

**Upstream:** the three changes and `pkg/sshconfig` landed on `tingly-dev/tingly-ssh`
main via [PR #10](https://github.com/tingly-dev/tingly-ssh/pull/10), and
[PR #11](https://github.com/tingly-dev/tingly-ssh/pull/11) added offering every
IdentityFile and inspecting a target's key through its jump hosts.
The implementation pins
`github.com/tingly-dev/tingly-ssh v0.1.1-0.20261216060037-b0f7fde71f28` in
`go.mod`. **All Remote PRs are held by the
user.**

### D12 — Chosen projects: a local subscription list, not a mirror (decided)

After a host connects, the user picks which of its projects appear under that
host. V1 shows **only the chosen ones**, in the sidebar and on the host page;
more can be added and any can be removed at any time.

- **What is stored**: in `config.json`, `remote_hosts[].projects` — an ordered
  list of `{id, name, type}` refs, capped at 200. `id` is the subscription;
  `name`/`type` are the last values the remote reported, so a row still renders
  while the host is offline. Nothing else is copied: no threads, transcripts,
  counts or files.
- **Who is authoritative**: the remote's Projects API. The picker lists live
  candidates through the gateway (`GET /projects?host={id}`); a chosen
  project that has vanished remotely is shown as "not on the host now", and its
  page fails through the gateway like any other unknown id. The sidebar count is
  the local list's length; the host page's thread counts come from the live
  candidates.
- **Why not a DB table or a cached mirror**: the list is small, per-user and
  edited by hand, and belongs next to the host it qualifies; `config.json`
  already persists the host. A mirror would need invalidation, could disagree
  with the remote, and would imply local coordinator semantics that V1 does not
  have (see the rejected "merge remote projects into the local DB"). A new
  table for one short list per host was rejected too.
- **Choosing is local**: choosing projects writes only this box's config; the
  remote's Projects are untouched by it. A folder's ref also keeps its remote
  `path`, so its row opens the folder page directly. The picker needs the host
  online to list candidates; offline it shows the chosen ones so they can be
  dropped.

### D13 — Remote projects work like local ones: one set of pages, a scoped backend (superseded by D14)

> Superseded (2026-12-16, user): a scoped backend in the pages treated a
> remote host as a new kind of target, so every page, cache, route and shell
> check had to learn about it, and a page outside a scope silently talked to
> this box. D14 moves the difference to the server: the pages see one
> Projects. What follows records what was built and measured; its frontend
> parts are undone by the D14 frontend PR.

The user asked (2026-12-16) that a remote host's projects be used exactly like
this box's: the same project page, threads, composer, approvals, folder
sessions, library and settings. So there is no separate remote view any more;
the middle layer is a **backend scope** in `@tingly/projects`.

- **`ProjectsApi`** (`client/index.ts`): `{ key, api, apiFetch }` — the typed
  client and the raw fetch of one backend. `createProjectsApi(key, prefix)`
  makes one whose `/api/v1/…` requests go to `prefix + /api/v1/…`; the host's
  fetch (its auth) still carries them. This box's own is `localApi`.
- **Scope** (`client/scope.tsx`): `ApiScopeProvider` and `useApi()`. Every
  page, component and hook takes its backend from `useApi()`; plain modules
  (thread ops, uploads, saves, the permission-mode list, the event stream)
  take it as an argument. There is no global "current host": two backends can
  be on screen at once (the sidebar lists local projects while the main pane
  shows a remote one), and an in-flight request keeps the backend it started
  with.
- **Caches are per backend**: the shared project list and its event stream
  (`projectListStore`), transcripts, models, skills and permission modes are
  keyed by `ProjectsApi.key`, so ids from two machines never meet.
- **What stays local**: IM bindings and bots (this box's), browser
  notifications (this box's projects), and the folder-session launch slots
  (Claude Code profiles are this box's). A remote host's pages get no `im` and
  no `session` slots; the remote runs threads with its own defaults.
- **Host side** (`ProjectsHost.api`): Tingly Box mounts the same page chunks
  under `/remote-hosts/{hostID}/…` with `RemoteProjectsRoute`, which gives the
  pages the host's backend (`/api/v1/remote-hosts/{hostID}/proxy` + the
  remote's own path), routes under the host, and this box's fetch and toasts.
  It is keyed by host, so nothing of one host's pages carries to another's.
  They get the same content area as local Projects pages (Layout and the
  phone shell treat `/remote-hosts/{id}/projects/…` and `…/folder` like
  `/projects/…`: edge to edge, full height); the project title's way back
  names the host (`paths.listLabel`) instead of "Projects".
- **Mixed split** (`ProjectsHost.places`): split panes name their projects
  by ref — this box's by bare id, a remote host's as `r:<host>:<id>` — and
  `resolve(ref)` gives the host that shows it. A pane of another backend
  renders inside that host's `ProjectsHostProvider` (always scoped to its own
  backend), so one grid mixes this box's projects with any host's; a remote
  project row drags into a split like a local one.
- **Live sidebar rows**: a connected host's group reads the host's own
  project list, **polled every 20 s rather than streamed** (below);
  a chosen folder is a working-folder node that unfolds into its sessions.
  An offline host shows plain rows.
- **Connections, measured against `ssh -L`** (`latency_test.go`, opt-in):
  over one SSH session at 100 ms RTT the proxy and a forwarded port load a
  page's 40 parallel reads in the same time (1.00x). The cost is the
  browser's six connections per origin: through tb a remote page shares
  tb's origin with tb's own event stream, and each further long-lived stream
  there cost a third (3 streams 1.27–1.33x, 4: 1.66x). So a remote
  backend's project list is polled, not streamed, and a remote folder page
  follows its folder's own project stream: a remote page holds the same two
  streams as the remote's UI behind `ssh -L`. The tunnel transport keeps 32
  idle channels and has no response-header timeout; a loss is acted on only
  for the connection in use, and a failed request reconnects only when the
  SSH session is gone.
- **What still differs from a local page**, by design: no IM bind chips, no
  quota ring and Tingly Box's profile launch picker (the package's own model
  picker shows instead).
  While the host is not connected it shows the host state with a link to the
  host page; pages already open stay mounted through a reconnect and their
  requests fail closed meanwhile.
- **Proxy** (`internal/server/module/remotehosts`): GET, POST, PUT, PATCH and
  DELETE on `/remote-hosts/{id}/proxy/{remote path}`, where the remote path
  must be the remote's Projects API — `/api/v1/projects…` (threads at
  `/api/v1/projects/threads…`), clean (no `.`/`..`/empty segment) — and not
  `/api/v1/projects/channel-bindings…` (this box's IM). Nothing else of the
  remote tingly-box (providers, rules, tokens, config, its own remote hosts) is
  reachable. The request carries the remote token and only `Accept`,
  `Content-Type`, `Last-Event-ID` and conditional headers — never the
  browser's cookies or this box's Authorization. Bodies are streamed, capped at
  256 MiB (`413` over it); event streams are flushed per chunk.
- **A write through a dropped tunnel** fails with the error the page already
  shows for a failed write; it is not retried (it may have reached the remote).
  The page's next read or the event stream's reconnect shows the real state.

Why a scope and not a second app (an iframe or a separate bundle per host):
the same pages and components, one router, one theme and one set of strings;
the sidebar, notifications and toasts stay this box's. Why not a global
switch: requests outlive navigation, and the local sidebar and notification
engine run beside a remote page.


### D14 — One Projects API: the server dispatches by id (decided)

架构图见 [pencil.md](../pencil.md)。

The user's direction (2026-12-16): the UI sees only Projects; the server
tells from an id which machine an entity lives on, sends the request there and
returns that machine's data. Remote is not a new target in the pages.

**Identifier.** A remote host's entity is `<host>~<id>` everywhere the UI sees
it: project, thread, event, schedule and grant ids, in paths, bodies, lists
and streams. This box's ids are unchanged.
- Checked before choosing `~`: every Projects id is a UUID (`uuid.NewString`
  for projects, threads, events, schedules, bindings; gorm `size:36`); host
  ids are UUIDs by default and now must match `[A-Za-z0-9_-]{1,64}`
  (`ValidHostID`, enforced by `HostConfig.Validate`). `~` is RFC 3986
  unreserved: `encodeURIComponent` keeps it, and gin matches
  `/api/v1/projects/:id` with `dev~p1` as the id (gateway tests).
- A prefixed id never reaches this box's database: the gateway strips it
  before anything is forwarded, and this box's Projects never sees one.

**Separator (decided, user): `~`.** `<host>~<id>` stays. `:` and `@` were
weighed and not taken: both are escaped by `encodeURIComponent` and
`URLSearchParams` (`%3A`, `%40`), so ids in query strings (split panes,
`before=`) would read `dev%3Ap1`; `:` already occurs in values the API carries
(IM chat ids such as `telegram:123456`) and makes a relative link look like a
URL scheme; `@` reads as user@host. `~` is unreserved everywhere and occurs in
no id.

**Gateway placement.** `remotehosts.Handler.Gateway`, a middleware on
Projects' own route group (`internal/server/module/projects`), after user auth
and Projects' gate, before Projects' handlers. With the `remote_hosts` flag
off it does nothing. Projects itself is unchanged and knows nothing of hosts.

**Route-table control.** The gateway sits on Projects' own route group, so
only Projects' routes reach it; it then looks up the class the matched route
declares where it is registered (D16).
Each route is `rewrite` (forwarded, ids rewritten), `plain`
(forwarded, answer as is) or `local` (this box's only: IM bindings,
Chats, settings, health; `403` for a remote host). A route that declares no
class is refused for remote hosts, and codegen fails on one, so a new
Projects route cannot reach a remote host unclassified.

**Dispatch rules.**
1. A path segment `<host>~<id>` sends the request to that host, with every
   such segment replaced by the host's own id. Segments of two hosts in one
   path: `400`. Unknown host: `404`. Host not connected: `503` with its state.
2. `?host=<id>` sends a request that names no entity (below) to that host;
   with a path id of another host: `400`. The parameter is not forwarded.
3. Only Projects' own routes reach the gateway, and only those the route
   table opens to remote hosts are forwarded (not `channel-bindings`).
4. Request: query values and JSON body strings that are exactly
   `<host>~<id>` become `<id>`; free text containing `~` (a path, a message)
   is left alone; uploads (multipart) stream through untouched.
5. Answer: JSON and each `data:` frame of an event stream get every entity id
   prefixed (rule below); answers of `plainRoute`s (models, runtime,
   permission modes, directories, repo inspection, output-style presets,
   project defaults) pass through as they are.
6. Anything else — no prefix, no `?host=` — is this box's Projects, unchanged.

**Rewrite rule and contract.** Prefixed: fields named `id` or `*_id`, except
`keepIDFields` (`session_id`, `chat_id`, `source_chat_id`, `bot_uuid`,
`task_id`, `request_id`, `input_id`, `tool_use_id`, `conversation_id`);
`source_ref` when `source` is `"thread"`; and the same inside JSON carried as
a string (`payload`). `TestIDFieldsAreClassified` walks the answer schema of
every rewritten route in `projects/openapi.json` and fails on an id-named
field that is not classified in `idFields`, or that the rule treats otherwise
than its class — a field the Projects API gains cannot slip through.

**Lists.** `GET /api/v1/projects` (not `archived=true`) and `GET
/api/v1/projects/threads` are this box's answer plus, per host, the **chosen**
projects (D12) and their threads, ids prefixed, each with
`origin: {host_id, host_name, state}`. A chosen project the host does not
list now (host offline, project gone) stays as a row with zero counts, its
`origin.state` saying why. ETag/304 do not apply to the merged list.
A project created on a host through the gateway (`POST /projects?host=`: a
new project, a newly opened folder) is added to that host's chosen projects,
so it is in the list the page goes to next.

**Event stream.** `GET /api/v1/projects/events` is this box's stream with
each host's all-projects stream mixed in, server-side: one goroutine per host
with chosen projects follows the host's stream while it is online (reopening
every 2 s otherwise), drops events about unchosen projects, prefixes ids, and
writes whole frames into the same response (`frameWriter`). The browser holds
one connection for every machine, so the connection measurement in D13 no
longer costs anything; remote threads count in the waiting dot and notify
like local ones. A project's own stream (`/projects/<host>~<id>/events`) is
forwarded with ids prefixed.

**`?host=` call sites** (the only places the frontend names a machine; built
in #3228). A typed call takes `onHost(host)` (`@tingly/projects` client: the
request goes out with `?host=`); the host comes from the id of the page's
project (`hostOf`), from `MachineProvider` for calls deep in a page (the model
list), or from the URL of a create flow (`?new=1&host=`, `?add=1&host=`).
| Call | Where | Host from |
|---|---|---|
| `GET /projects/models` | `useModels('projects')` | `MachineProvider` (project / folder page) |
| `GET /projects/threads/permission-modes` | `loadPermissionModes(host)` | the page's project id or `?host=` |
| `GET /projects/runtime` | project settings | the project's id |
| `GET/PATCH/DELETE /projects/defaults` | new project, project settings, defaults dialog | `?host=` of the create flow; the project's id |
| `POST /projects/directories/inspect` | `RepoField` | its dialog's host |
| `POST /projects/directories{,/create}` | `DirectoryPicker` | its dialog's host |
| `POST /projects` | new project, new workdir | `?new=1&host=` / `?add=1&host=` (the host page's two buttons) |
Deleted projects and IM bindings stay this box's (no `?host=`).

**Folder pages.** A folder page is keyed by path, and a path names a folder on
one machine only: a host's folders are the same page with `?host=`
(`paths.folder(path, host)`), over the folders of the merged list whose id
names that host. A folder's own id (`/projects/<host>~<id>`) sends there too.

**Sidebar.** Projects and Workdirs list this box's entries of the merged list
(no `origin`); each host's group lists its chosen projects from the same list
by their `<host>~<id>`, with the same dots and folder trees, and its rows open
the ordinary pages. A split mixes local and remote panes by id.

**What stays remote-specific.** Host management (add/edit/trust, the host
page, the picker of chosen projects), the Remote sidebar group (by `origin`),
IM bindings (this box's bots; refused for remote ids), Claude Code launch
profiles (this box's), and the machine choice in the two create dialogs.

**One prefix (decided, user; built in #3235, which #3204 and #3228 are rebased on).** Every Projects endpoint the
gateway may forward lives under `/api/v1/projects`:
- `/api/v1/threads…` moves to `/api/v1/projects/threads…`: the recent-threads
  list `GET /api/v1/projects/threads`, a thread
  `/api/v1/projects/threads/{id}…`, `…/threads/permission-modes`. Threads stay
  addressed by their own id (as everywhere since projects-sessions), not
  nested under their project: nesting would make every caller (notifications,
  IM bridge, links, the MCP tools) carry the project id too.
- Chats, connection settings, `/api/v1/models` and `/api/v1/health` are the
  standalone app's and `local`; they keep their paths in that PR.
- The gateway's forwardable set is then exactly `rewrite`/`plain`
  routes, all under `/api/v1/projects`.
- **No alias inside one machine, one for crossing versions.** The frontend,
  MCP tools and IM bridge ship in the same binary, so they move together (a
  hard cut). But hosts run different versions: the server keeps
  `/api/v1/threads…` for one release, outside the spec and the route table
  (so the gateway refuses it for remote ids), so an older tb can still reach a
  newer remote. Going the other way, the gateway probes a host
  before its first thread request (`GET /api/v1/projects/threads/permission-modes`,
  remembered for a minute: a host can be upgraded behind a live tunnel); a
  `404` marks it older, and its thread paths are sent as `/api/v1/threads…`
  (`legacy.go`).

**Order of the PRs (user, 2026-12-16).** #3235 (threads under
`/api/v1/projects`, old paths kept; merged) ← #3204, **all of the Go side**:
tunnel and hosts (`internal/remotehost`), the host API, the D13 proxy route and
this gateway (route table, dispatch, rewrite, merges, version probe), behind
the `remote_hosts` flag ← #3228, **the frontend**: host management, the Remote
sidebar group and the remote projects in the Projects pages.

**Transition (done in #3228).** The D13 frontend (the `useApi` scope,
`/remote-hosts/:id/projects…`, per-backend caches) is gone: the pages use the
gateway's ids, and the proxy route is removed (#3204).

### D15 — Profiles and model tiers are Projects API: a host capability (decided)

**Problem.** The launch picker (the one menu for profile and model in the
coordinator composer, its thread defaults, the settings fields, thread and
folder sessions), the quota ring and the rail's quota card are Tingly Box's
slots in the Projects pages. They read `GET /api/v1/scenario/claude_code/profiles`,
`…/models?profile=` and `…/route?profile=&tier=&model=`. Those are not
Projects routes, so the gateway never sees them: on a remote project the
picker offered this machine's profiles, and the thread then launched on the
remote with a profile id that means something else, or nothing, there.

**Decision (user, 2026-12-23).** Every call the Projects pages make goes to
the Projects API, which is also what isolates the API Projects needs: one
surface, served the same way standalone and embedded, and forwarded by the
gateway like every other Projects route.

| Route (Projects' spec) | Tingly Box answers from |
|---|---|
| `GET /api/v1/projects/profiles` | its claude_code profiles |
| `GET /api/v1/projects/profiles/models?profile=` | the service behind `GET /scenario/claude_code/models` |
| `GET /api/v1/projects/profiles/route?profile=&tier=&model=` | the service behind `GET /scenario/claude_code/route` |

- **Projects owns the API; the host serves it.** The routes and their types
  (`LaunchProfile`, `LaunchModels`, `LaunchRoute`, …) are in
  `projects/openapi.json`, answered by an optional host capability,
  `ProfileSource` (beside `Launcher`). A host without it, the standalone
  binary, answers empty lists and no route, and a named profile is a `404`.
- **Tingly Box: thin, no copied logic.** Its Projects host
  (`internal/server/module/projects/profiles.go`) maps the scenario module's
  `ClaudeCodeModels` / `ClaudeCodeRoute` (extracted from the handlers; the
  server builds one scenario module for both) to the Projects types. The
  scenario routes stay for the rest of Tingly Box.
- **The frontend calls the Projects client.** `launchProfiles` in
  `@tingly/projects` (`client/profiles.ts`) asks the page's machine
  (`useMachine()`, sent as `?host=`); Tingly Box's picker and quota views use
  it. `projectsApiBoundary.test.tsx` fails if a Projects UI file names a
  profile/model route outside `/api/v1/projects` or imports Tingly Box's
  profile services.
- **Gateway: `plain`.** Profile ids are names on that machine, not
  entities, so the answer is not prefixed. Routes Tingly Box itself adds to
  Projects' group (only `POST /projects/download-links`, `local`) declare
  their class the same way (D16).
- **Older remotes.** A remote from before D15 answers `404`, and the picker
  shows "Models unavailable" until it is upgraded. No legacy mapping: the
  gateway forwards Projects routes only.

### D16 — Each route declares its remote class where it is registered (decided)

**Problem.** D14's classes lived in hand-written Go tables in
`remotehosts` (`projectsRoutes`, `hostProjectsRoutes`, `teamRoutes`; ~210
entries), kept in step with the APIs only by tests that read the committed
specs. Every Projects or Team route change needed a second edit in another
package (another Go module, for Projects), and `script/ci/run changed` did
not select those tests for a Projects-only change, so a missed entry passed
locally and failed later.

**Decision.** The class is declared on the route itself, as a route option:
`remoteclass.With(remoteclass.Rewrite | Plain | Local)` inside Projects,
`projects.WithRemoteClass(projects.RemoteRewrite | …)` in Tingly Box (the
host's `download-links`, Team's `/api/v2/teams`). The option is an ordinary
`func(*swagger.RouteConfig)`: it notes the route's method and group-relative
path (`GET /projects/:id`) in `projects/internal/remoteclass`'s record and
leaves the route and its OpenAPI operation untouched. `swagger` is not
changed and the specs carry nothing new.

- **One list.** The registered routes are the only list: the gateway looks
  up the matched route (`c.FullPath()` minus its group's base) when a request
  arrives. A deleted route takes its class with it. A route that declared
  nothing is refused for remote hosts (`403`), as an unlisted route was.
- **Required at codegen.** Projects' `OpenAPI` and Tingly Box's
  `GenerateOpenAPI` fail naming every operation without a class (all of
  Projects' standalone spec; `/api/v1/projects…` and `/api/v2/teams…` in the
  root spec). The runtime `/api/openapi.json` endpoint does not check.
  `TestGatewayRoutesDeclareAClass` (remotehosts) registers the real Projects
  and Team routes and checks the committed specs as well.
- **Where it lives.** Projects cannot import Tingly Box; Tingly Box reaches
  Projects only through its facade. So the vocabulary is
  `projects/internal/remoteclass`, re-exported by the facade
  (`projects/remote_class.go`), and the Team routes use the facade.
- **Process-wide record.** A class is a fact of the code, not of one server,
  so the record is package state: every server built in a process registers
  the same routes with the same classes. Two different classes for one
  method and group-relative path panic at registration. (Projects' and
  Team's groups do not share relative paths: `/projects…` vs `/teams…`.)

**Alternatives.**
- *An OpenAPI extension (`x-remote`) added to `swagger`* (this PR's first
  version). Rejected by the user: `swagger` is a standalone public package,
  and a Tingly Box gateway concept does not belong in it. The route option
  needs nothing from it beyond the existing `RouteConfig` options. Cost: the
  class is not visible in `openapi.json`.
- *Go tables next to each registration* (a map per module). Rejected: still
  a second list per module that can drift and needs its own alignment test.
- *Infer the class from the path* (an entity id means rewrite) plus an
  exception table. Rejected: `plain` vs `local` is a judgement (settings,
  IM bindings), so the exception table stays and drifts.
- *Keep the old tables as golden test data.* Rejected: it brings back the
  manual edit this removes. The migration was checked once, route for route,
  against the old tables (all 196 matched).

**Not moved.** `idFields` (which answer fields carry entity ids) and Team's
`teamObjectRoutes` stay as they are: they classify response *fields*, not
routes, and the tests that guard them already walk the spec's schemas.
Revisit if they churn.

### Decided

- **One Projects API** (D14): a remote entity is `<host>~<id>`; the server
  gateway dispatches by id, merges lists and the event stream; the UI sees
  only Projects.
- **Remote classes are declared at registration** (D16): a route option on
  each Projects/Team route; codegen fails on a missing one; `swagger` unchanged.
- **Profiles and model tiers are Projects API** (D15), served by the host
  (`ProfileSource`): one surface standalone and embedded, and a remote
  project's picker reads that host's profiles.
- **Remote projects work like local ones** (D13): the same pages, writes
  included, through a Projects-API proxy. (V1 was read-only; superseded.)
- **A separate Remote section** in Workspace, not merged into the local
  Projects list.
- **The English name is "Remote"**, the Chinese name **远程主机**.
- **The remote token is entered by hand**; there is no pairing flow.
- **SSH auth accepts agent, key file (passphrase optional) and password**, as
  the OS `ssh` client would.

### Not adopted

- **A separate remote view beside the Projects pages** (V1) — superseded by
  D13: two views of the same data drift, and the remote one lacked every
  action.
- **Merge remote projects into the local Projects list** — implies local
  coordinator and write semantics that do not exist remotely, and blurs which
  machine a thread runs on.
- **A pairing/authorize flow for the remote token** — the user fills in the
  token; pairing is remote-side work V1 does not need.
- **Copying the SSH private key into tb** — duplicates a high-value secret and
  breaks rotation; reference the agent or the user's identity file instead.

## 5. Config

`~/.tingly-box/config.json`:

```json
{
  "remote_hosts": [
    {
      "id": "dev-box",
      "name": "Dev box",
      "enabled": true,
      "ssh": {
        "ssh_config_host": "dev-box",
        "ssh_config_file": "",
        "auth": "agent",
        "known_hosts_file": ""
      },
      "remote": {
        "scheme": "http",
        "endpoint": "127.0.0.1:12580"
      },
      "projects": [
        { "id": "payments-api", "name": "payments-api", "type": "project" }
      ]
    }
  ]
}
```

`~/.tingly-box/remote_hosts.secrets.json` (mode `0600`, not in config.json):

```json
{
  "hosts": {
    "dev-box": {
      "token": "tb-user-…",
      "key_passphrase": "…",
      "password": "…"
    }
  }
}
```

With `ssh_config_host` set, `host`, `port`, `user` and `identity_file` may be
left out: they come from the alias at connect time (D11). Without it they are
required, as before. `auth` is `agent` (default), `key` (uses `identity_file`)
or `password`. Only
the secret fields the chosen method needs are used; all are optional in the
file, which is written atomically at `0600`, never returned by an API and never
logged. Defaults: `port` 22, `auth` `agent`, `scheme` `http`, `endpoint`
`127.0.0.1:12580`, `enabled` true; host keys are always strict (D7). Keepalive
is tingly-ssh's fixed 15 s interval / 10 s reply timeout, not config. There is
no per-host `read_only` switch yet: a host whose remote token should not write
needs a read-scoped token on the remote side (§9).

`projects` is the subscription list (D12): the chosen remote projects, in the
user's order, with the last name the remote reported (and a folder's path). It
is local state; choosing never writes the remote.

The UI edits the list through `POST/PATCH/DELETE /api/v1/remote-hosts` and the
chosen projects through `PUT /api/v1/remote-hosts/{id}/projects`; the token
field is write-only.

## 6. API surface (local)

| Method | Path | Purpose |
|---|---|---|
| GET | `/api/v1/remote-hosts` | hosts, status, last error, version, cached counts |
| POST | `/api/v1/remote-hosts` | add |
| PATCH | `/api/v1/remote-hosts/{id}` | edit |
| DELETE | `/api/v1/remote-hosts/{id}` | remove (closes the connection) |
| POST | `/api/v1/remote-hosts/{id}/test` | connect + health; returns fingerprint when unknown |
| POST | `/api/v1/remote-hosts/{id}/trust` | pin the fingerprint shown by `test` |
| POST | `/api/v1/remote-hosts/{id}/connect` / `disconnect` | manual lifecycle |
| PUT | `/api/v1/remote-hosts/{id}/projects` | set the chosen projects (local list; the remote is not written) |
| GET | `/api/v1/remote-hosts/events` | local SSE: status changes |
| GET | `/api/v1/remote-hosts/ssh-config` | local `~/.ssh/config` aliases, resolved for the picker |
A remote host's Projects API is not under `/remote-hosts`: it is the one
Projects API, through the gateway (D14). The D13 route
`/remote-hosts/{id}/proxy/*` is removed now that no page calls it. The gateway
copies status, `Content-Type`, `Content-Disposition`, `Content-Length`, cache
headers and body; SSE responses are streamed with explicit flushes and never
buffered or compressed. It refuses requests while the host is not `online`
(`503` with the host state), on a route not open to remote hosts (`403`) and
for a body over 256 MiB (`413`).

## 7. Security

- **What the browser can do**: only what the local token already allows. On a
  connected host it can do in that host's Projects what it can do in this
  box's (D13): read and write projects, threads, folders, library and
  settings. It cannot retrieve the remote token, read a passphrase or
  password, open a shell, or reach anything of the remote tingly-box outside
  its Projects API.
- **Where the secrets live**: `remote_hosts.secrets.json`, `0600` — the remote
  token and, when used, the SSH key passphrase or password. Never returned by an
  API, never logged; logs carry host id and state only. The SSH private key is
  never copied or written by tb; `auth: "key"` reads the user's own file.
- **Host key**: tingly-ssh verifies it (`knownhosts`, strict); unknown keys are
  shown with their fingerprint and explicitly trusted once; changed keys stop
  the host until the user acts. This comes from the D11 integration branch, not
  from v0.1.0, whose `KnownHosts` was a stub.
- **What is exposed locally**: the routes under `/api/v1/remote-hosts`, and
  through the gateway only the remote's Projects routes the route table opens
  (not its IM bindings). No generic proxy, no MCP token, no
  gateway, rules or config of the remote.
- **If the tunnel dies**: fail closed. In-flight reads and SSE streams end; the
  pages stay open with the host state shown and `Open host`; a write in flight
  fails and is not retried; nothing falls back to a direct HTTP call. A fatal auth/host-key error stops retrying and
  shows the next action (fix token/password/passphrase, re-trust key).
- **Blast radius**: a compromised local tingly-box can use the remote's
  Projects as that token's user — start threads, which run code on the remote
  machine. That is what the user asked for (D13), and it is the same power the
  token already gives anyone holding it. A remote-side token scoped to
  Projects (or read-only) is open work (§9). Use a dedicated account on the
  remote where possible and rotate the token if the local box is lost.
- **Dependency**: tingly-ssh is MPL-2.0 and consumed as a module; tb does not
  modify it in-tree.

## 8. UI

Screenshots of the implemented UI (en and zh, light; the product running in
mock mode, not mockups). Each state is reachable in the mock fixtures:
[Workspace en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-workspace-en.png) ·
[Workspace zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-workspace-zh.png) ·
[Host en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-host-en.png) ·
[Host zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-host-zh.png) ·
[Project en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-project-en.png) ·
[Project zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-project-zh.png) ·
[Thread en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-thread-en.png) ·
[Thread zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-thread-zh.png) ·
[Choose projects en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-pick-en.png) ·
[Choose projects zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-pick-zh.png) ·
[Add remote en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-add-host-en.png) ·
[Add remote zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-add-host-zh.png) ·
[First trust en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-trust-en.png) ·
[First trust zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-trust-zh.png).

**States to design for**

| State | Host header | Host page |
|---|---|---|
| `online` | green dot, chosen rows under it | chosen projects, picker |
| `connecting` / `reconnecting` | amber dot, "Reconnecting…", Retry | last data dimmed, banner "Reconnecting to dev-box…" |
| `needs_trust` | amber dot, "Host key not trusted" | add/edit dialog shows the fingerprint and Trust |
| `auth_failed` | red dot, "Authentication failed" | edit dialog; the token, password or key-passphrase field for `auth` |
| `host_key_changed` | red dot, "Host key changed" | instruction to compare fingerprints out of band |
| `projects off` | red dot, "Projects is off on that host" | how to enable it there |
| disabled / removed | grey dot / gone | no page |

The Add-remote dialog starts from the **ssh config host** picker (D11): with an
alias chosen it asks only for the alias and the remote user token, and name,
endpoint, known-hosts file and an auth override sit under **Advanced**. A host
the config does not describe uses manual fields — name, user, host, port —
with **SSH agent / Key file / Password**; a key file reveals an optional
passphrase, and every secret field is write-only. A successful **Test
connection** shows the host-key fingerprint and the remote's version and
Projects state before "Trust and connect".

**A remote project is the Projects page itself** (D13): composer, approvals,
thread actions, folder sessions, library and settings, as on this box. What a
remote page leaves out is what belongs to this box: IM binding controls and
the profile/model launch pickers (the remote uses its own defaults). While the
host is not connected, a banner with the host state and **Open host** sits
above the page (or stands alone before it first loads).
[Remote project en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-v2-project-en.png) ·
[Remote project zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-v2-project-zh.png) ·
[Remote folder en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-v2-folder-en.png) ·
[Remote folder zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-v2-folder-zh.png) ·
[New remote session en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-v2-session-en.png) ·
[New remote session zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-v2-session-zh.png) ·
Local | remote side by side: [project 1440-en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-v2-compare-project-1440-en.png) · [project 1024-zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-v2-compare-project-1024-zh.png) · [thread 1440-en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-v2-compare-thread-1440-en.png) · [thread 1024-zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-v2-compare-thread-1024-zh.png) · [folder 1440-en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-v2-compare-folder-1440-en.png) · [folder 1024-zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3204/remote-v2-compare-folder-1024-zh.png).
The earlier project and thread shots above show V1's read-only view.

## 9. Staged plan

- **Before V1** (done): the three tingly-ssh changes in D11 — strict
  known_hosts with a fingerprint hook, agent auth, password auth — are in
  tingly-ssh main via PR #10; tb pins that pseudo-version (D11).
- **V1 (this TEP; implemented in PR #3204)**: config + add/edit/remove; SSH
  agent, key file (passphrase optional) and password; strict host keys with
  explicit trust; one or more configured hosts; choose which of a host's
  projects appear (D12) and browse their project, thread list, transcript and
  pending requests; add a host from a `~/.ssh/config` alias (D11) with its jump
  host; sidebar section with a group header per host, host page, project and
  thread pages; status events and reconnect.
  One `sshclient.Client` per host; HTTP and SSE over `Client.Dial`.
- **V2 (implemented, D13)**: the remote's projects in the real Projects pages
  through a per-host backend scope — messages, approvals, stop/retry, threads,
  folder sessions, library, diffs, settings. Jump hosts (one hop) came with
  D11.
- **Open**: a remote-side token scoped to Projects or read-only; remote launch
  profiles in the folder-session pickers; remote threads in the Workspace
  home's Recent and in browser notifications.
- **V3**: remote MCP tools, per-host auto-connect and usage.

## 10. Out of scope (all versions unless re-opened)

- The local coordinator dispatching threads onto remote hosts (cross-host
  orchestration).
- Copying or syncing repositories/worktrees between machines.
- Merging remote projects into the local Projects database.
- Configuring the remote gateway, providers, models or rules from here. The
  one exception is a remote host's Team rules and Sharing Keys, managed
  through the Team gateway ([team-remote-hosts.md](./team-remote-hosts.md));
  its providers stay read-only.
- Exposing the remote tb to the LAN, or acting as a general SSH client/terminal.
- Non-tingly-box SSH targets.
- Remote IM bot bindings shown in the local Workspace.
- Upgrading or restarting the remote tb, or configuring its `sshd` / tingly-ssh.
- **tingly-ssh's resumable QUIC bridge** and a `tingly-ssh server` daemon on the
  remote: V1 keeps plain SSH; revisit if dropped connections prove painful.

## 11. Rejected options

| Option | Why not |
|---|---|
| `ssh -L` child process | External binary dependency, port allocation, weaker lifecycle control than an in-process client. |
| Bind a loopback TCP port or Unix socket | A local listener is an extra attack surface and needs port management; per-request `ssh.Dial` needs neither. |
| Remote reverse tunnel (`ssh -R`) | Requires the remote to reach back, often blocked by NAT/firewall, and inverts the trust direction. |
| Browser talks to the remote directly | Puts the remote control token in the browser and requires network reachability; skips the local trust boundary. |
| Generic `/proxy/*path` passthrough | Turns the local box into an open remote-API relay; the gateway forwards only the Projects routes its route table opens (D14), which is auditable. |
| Rewrite ids with a host prefix (before D14) | Was rejected as fragile; D14 adopts it with a schema-driven contract test so a missed field fails CI, and the prefix never reaches a database. |
| Merge remote projects into the local DB | Implies local coordinator/write semantics that do not exist remotely; blurs which machine runs a thread. |
| Silent TOFU host keys | A MITM becomes a token leak; explicit first trust costs one click. |
| A new SSH connection per request | Repeats handshakes and agent auth; one connection per host with multiplexed channels is cheaper. |
| `golang.org/x/crypto/ssh` directly | tingly-ssh already wraps it with a channel dialer, keepalive/loss callbacks, jump hosts and tests; reimplementing duplicates them. |
| tingly-ssh's resumable QUIC bridge for V1 | Needs a `tingly-ssh server` daemon and a UDP port on the remote; the bridge is internal with no embeddable API. |
| Fork or vendor tingly-ssh for the three gaps | Drift and MPL obligations; the changes are small and belong upstream. |
| A pairing/authorize flow for the remote token | The user fills the token in; pairing is remote-side work V1 does not need. |
| Copy the SSH private key into tb | Duplicates a high-value secret and breaks rotation; reference the agent or identity file. |
| A new remote-side daemon | The remote tb already serves the Projects API; a second daemon would drift. |
| Forward the remote Web UI itself | Puts remote credentials/UI in the browser and bypasses the local auth and read-only boundary. |

## 12. Open questions

None for what is implemented. The open items in §9 and V3 need their own
decision before they start.
