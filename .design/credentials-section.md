# Credentials section: AI keys, System, Tools

> Status: **proposed**, waiting on the user's choice. Decided items are marked
> **[decided]**; everything else is a proposal. Inventory (with file
> references) is in `.research/credentials-inventory.md`.

## Context

The Credentials rail item lists only connected AI providers (OAuth + API
keys). Two other kinds of secret have no shared home:

1. **System credentials** that Tingly Box issues: the user, model and MCP
   tokens (Access control), team sharing keys (Team → Keys), remote-host
   secrets (remote host dialog), and the JWT and sharing-key signing secrets
   (config.json only).
2. **Tool credentials** configured feature by feature: web-tool keys (Web Tool
   dialog), MCP source headers/env/OAuth client secrets (MCP tools), IM bot
   tokens and app secrets (each bot page), and the GitHub login Projects uses
   (`gh auth token`, not stored).

Today most of these go to the browser in plaintext: the user, model and MCP
tokens, sharing keys (`token_id` *is* the key), IM bot `auth`, MCP
headers/env, and provider OAuth tokens. Only web-tool keys, remote-host
secrets and the Projects connection key come back masked. No caller writes to
the action-log feed, so there is no audit trail of who saw a secret.

Out of scope: per-process secrets the user never handles (internal API
token, instance token, download-link HMAC key, per-thread MCP capability
URL). Quota and image generation have no keys of their own; they use
provider keys.

## Decisions

### D1. Three sub-pages under Credentials **[decided]**

| Sidebar | Route | Content |
|---|---|---|
| AI keys | `/credentials` (unchanged) | Connected AI providers, today's page |
| System | `/credentials/system` | Access tokens · Sharing keys · Remote hosts · Signing secrets |
| Tools | `/credentials/tools` | Web search · MCP servers · IM bots · Projects (GitHub) |

Renaming the first item to "AI keys" also fixes `ux-review.md` C6 (the rail
item and its first child were both called "Credentials"). VModel stays as the
last sidebar row when the power-up is on.

### D2. One family of components **[decided by the user: "组件风格基本和现在的 ai key 一致"]**

System and Tools reuse the AI keys page as-is: `PageLayout` + `PageHeader` +
one `Surface`, a `SectionTitle` with a count chip per group, `tableFrameSx`
tables with fixed column widths, `py: 1.25` rows, the bordered action group
(text buttons | `⋮`), the shared overflow `Menu`, `ConfirmPopover`, the
API-key token modal for a revealed value, Access control's `ConfirmDialog`
and its one-time "new value" alert for rotation, and `EmptyState`. A group
only appears when it has rows, as on AI keys.

Columns: **Status · Name · Used by · Value · Last used · Actions.** The Name
tooltip shows where the secret is stored (for example `config.json ·
model_token`), as the AI keys tooltip shows the UUID.

Where AI keys has no matching pattern, we use existing pieces instead of new
ones:

| Need | AI keys has | Use |
|---|---|---|
| Status of a secret that can't be switched off | Enable `Switch` | `StatusDot` + neutral text: Set / Not set / Invalid (last test failed) |
| "Used by" | — (implied by the provider) | Plain secondary text column |
| Last used / rotated | — | Plain secondary text; "—" where not tracked |
| Rotate (system tokens) | — | Text button in the action group → Access control's `ConfirmDialog` → its one-time value alert |
| Test (tools, remote hosts) | Quota refresh | Text button in the action group, calling the feature's existing test endpoint |
| Reveal confirmation | Reveal with no confirmation | `ConfirmPopover` (the Delete confirm) on the eye icon |
| Jump to the feature | — | "Open in <page>" item in the overflow menu |
| Secret that can't be shown (signing secrets, SSH password, Weixin session, gh login) | — | No eye icon; secondary text ("Password set", "Signed in as …") |

### D3. Security model **[proposed]**

- **List APIs never return secret values.** A new read-only
  `GET /api/v1/credentials?kind=system|tools` returns metadata only: id,
  group, name, storage, used-by, status, a server-side hint (prefix + last 4),
  last used/rotated, and a home link.
- **Reveal** is `POST /api/v1/credentials/:id/reveal`. The UI asks for
  confirmation first; the server returns the value once and writes an audit
  entry (credential id, time, client IP, user agent) through the obs action
  source (`ScopedLogger.LogAction`), so `GET /actions/history` shows it. Copy
  uses the same call, so copying counts as a reveal. Signing secrets have no
  reveal.
- **Rotate** is `POST /api/v1/credentials/:id/rotate`. It wraps the existing
  reset endpoints (user, model, MCP, sharing-key regenerate), requires
  confirmation, and is audited. For the JWT and signing secrets it is new; the
  confirm dialog says what rotation invalidates.
- **Auth:** the same `UserAuthMiddleware` group as Access control; no new
  scope.
- **Closing the existing leaks:** once the new page exists, Access control,
  Team keys, the bot pages and the MCP source editor switch to masked reads
  plus reveal, so no page receives a secret in a list response. AI keys'
  "View token" moves to the same reveal endpoint. Encryption at rest
  (`encrypt_providers` is unused) stays a separate decision.

### D4. Where a tool credential is edited **[open: options below]**

- **A. Index only.** Credentials lists, reveals and tests keys; Edit jumps to
  the home page. Smallest change, but the user leaves the page to change a
  key, and the page can drift from what the home page shows.
- **B. Edit in place with the home page's own dialog (recommended).** Edit
  opens the dialog the feature already uses (`WebToolSettingsForm` in its
  dialog, `RemoteHostDialog`, the MCP source editor, the bot settings form),
  which writes to the same store. There is one store and one form per
  feature, and no new edit component. The full feature config stays on its
  home page, reachable through "Open in …".
- **C. Central credential store.** Secrets move to a `credentials` table and
  features refer to them by id. This would give a true single source of truth
  and room for encryption, but it means a migration of config.json, imbot
  settings and MCP sources, and every feature changes. Rejected for now: too
  large for the gain. Revisit together with encryption at rest.

### D5. Empty states **[proposed]**

- **System** is never empty: the three access tokens always exist.
- **Tools** with no rows shows one `EmptyState` with "Set up web search"
  (primary) and "Connect a bot" (secondary). An empty group is hidden, not
  shown as an empty table.
- A key whose field exists but is unset (for example Keenable) shows as
  **Not set**, with **Set** in place of Edit and Test disabled.

## Open questions

1. D4: A or B (C is deferred)?
2. Should Access control keep its token cards or become a link to
   Credentials → System? Proposal: keep the page for the security notes,
   swap its cards for a link, and leave one place to rotate.
3. Last used: only sharing keys track use today (`api_tokens.last_used_at`); provider keys have usage records. Should we
   add a last-used stamp for system tokens (one config write per day), or
   show "—"?
4. Should IM pairing/invite codes be listed? Proposal: no; they are
   short-lived and meant to be shared.
