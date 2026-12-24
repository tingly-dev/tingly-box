# Credentials section: AI keys, System, Tools

> Status: **decided**. The inventory behind it, with file references, is in
> `.research/credentials-inventory.md`.

## Context

The Credentials rail item used to list only connected AI providers (OAuth and
API keys). Two other kinds of secret had no shared home:

1. **System credentials that Tingly Box issues.** These are the user, model and
   MCP tokens (Access control), team sharing keys (Team → Keys), remote-host
   secrets (the remote host dialog), and the JWT and sharing-key signing
   secrets (config.json only).
2. **Tool credentials, configured feature by feature.** These are web-tool keys
   (Web Tool dialog), MCP source headers, env and OAuth client secrets (MCP
   tools), IM bot tokens and app secrets (each bot page), and the GitHub login
   that Projects uses (`gh auth token`, not stored).

Many existing read APIs return these values in plaintext. The action-log feed
existed, but nothing wrote to it.

Out of scope:
- Per-process secrets that the user never handles: the internal API token, the
  instance token, the download-link HMAC key, and the per-thread MCP capability
  URL.
- Quota and image generation, which have no keys of their own.
- IM pairing and invite codes, which are short-lived and meant to be shared.

## Decisions

### D1. Three sub-pages under Credentials

| Sidebar | Route | Content |
|---|---|---|
| AI keys | `/credentials` | Connected AI providers (the existing page, renamed) |
| System | `/credentials/system` | Access tokens · Sharing keys · Remote hosts · Signing secrets |
| Tools | `/credentials/tools` | Web search · MCP servers · IM bots · Projects (GitHub) |

Naming the first item "AI keys" also resolves `ux-review.md` C6: the rail item
and its first child were both called "Credentials". VModel stays as the last
sidebar row when the power-up is on. Access control keeps its own page.

### D2. One family of components

System and Tools are built from the AI keys page's pieces:
- `PageHeader` plus one `Surface`
- `SectionTitle` with a count (lifted from the AI keys page into
  `components/credential`)
- `tableFrameSx` tables with fixed column widths and `py: 1.25` rows
- the bordered action group (text buttons | `⋮`) and the row overflow `Menu`
- `ConfirmPopover`
- the AI keys token modal (lifted into `SecretValueModal`)
- Access control's `ConfirmDialog` and its one-time value alert (lifted into
  `TokenResetSuccessAlert`)
- `EmptyState`

A group appears only when it has rows.

Columns: **Status · Name · Used by · Value · Last used · Actions.** The Name
tooltip shows where the secret is stored.

Where AI keys has no matching pattern, an existing piece is used:

| Need | Use |
|---|---|
| Status of a secret that can't be switched off | `StatusDot` with neutral text: Set / Not set / Invalid (a failed test, an auth-failed host, a disabled sharing key) |
| Used by, Last used | Plain secondary text; "—" where use isn't tracked (only sharing keys track it) |
| Rotate | Text button → `ConfirmDialog` → the one-time value alert |
| Test | Text button that calls the feature's existing test (Web Tool test, MCP source check, remote host test) |
| Reveal and Copy | The eye icon or the `⋮` items, each behind a `ConfirmPopover` |
| Jump to the feature | "Open in …" in `⋮` |
| A secret that is never shown | No eye icon; secondary text ("Token, password set", "Signed in with gh", "Hidden, never shown") |

### D3. Security model

- **Lists carry no values.** `GET /api/v1/credentials?kind=system|tools`
  returns metadata and a hint (a known prefix or the first three characters,
  then the last four) with `Cache-Control: no-store`. A `${VAR}` reference is
  shown as written and cannot be revealed.
- **Reveal:** `POST /api/v1/credentials/reveal {id}` returns one value. Copy
  goes through the same call, so a copy is a reveal too. The UI confirms
  before either. Signing secrets, remote-host secrets, the Weixin QR session
  and the gh login are never revealed.
- **Rotate:** `POST /api/v1/credentials/rotate {id}` covers the user, model and
  MCP tokens and the sharing keys. It returns the new value once. A rotated
  user token becomes this browser's login. The UI confirms first.
- **Audit:** every reveal and rotation, refused ones included, goes to the
  `action` log source (`GET /api/v1/actions/history`). The entry records the
  credential id, the client IP and the user agent, never the value.
- **Auth:** the routes are on the same `UserAuthMiddleware` group as Access
  control. Only the user token passes; the model token, the MCP token and
  sharing keys get 401.
- **Which MCP entries are secrets:** headers and env entries with a name
  segment such as token, secret, key, password, authorization, cookie,
  credential or PAT, or a run-together name ending in password, token or
  secret (PGPASSWORD). Other entries (AUTH_MODE, Keep-Alive) are
  configuration and aren't listed.
- **Revoked sharing keys** are listed as Invalid, but they can't be revealed
  or rotated: a new string would not bring them back.
- **Which bot fields are secrets:** the platform form's `Secret` fields, which
  includes Feishu, Lark and DingTalk app ids.
- **Signing secrets are listed but not rotatable here.** Their verifiers read
  them once at start, so rotating them needs a restart path first.
- **Existing read APIs are unchanged** and some still return plaintext (see
  the research doc). Closing them is a separate change.

### D4. Tool credentials are edited here with the feature's own form

Edit opens the form the feature already uses, which writes to the same store,
so each credential has one source of truth:
- web tool keys: `WebToolSettingsForm` in its dialog
- remote hosts: `RemoteHostDialog`
- MCP sources: `MCPSourceDrawer`
- bots: `BotConfigDialog`

Each form mounts only while it is open. The full feature config stays on its
home page, reachable from "Open in …".

Rejected:
- Index only, with edits on the home page: the user has to leave the page to
  change a key.
- A central credential store that features reference by id: it needs a
  migration of config.json, imbot settings and MCP sources. Revisit together
  with encryption at rest.

### D5. Empty states

- **System** is never empty in practice: the access tokens always exist.
- **Tools** with no rows shows one `EmptyState`, with "Set up web search"
  (opens the Web Tool form) and "Connect a bot".
- A web-tool key that the selected source needs but that has no value is
  listed as **Not set**. Its Edit button reads **Set** and Test is disabled.
  Keys for sources that aren't selected aren't listed.

## Open questions

- Should system tokens get a last-used and last-rotated stamp (one config
  write per day), or keep "—"?
- How should signing secrets be rotated (needs the JWT and API-token managers
  to reload)?
- Should the existing read APIs be masked behind the same reveal endpoint? Done for Sharing Keys ([team.md](./team.md) §14); the others are still open.
