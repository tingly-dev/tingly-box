# Image MCP: Tingly Box's image generation and editing as MCP tools

> Status: **built** (2026-12-12, TEP #3142). The live Claude Code probe (§11
> stage 4) is not done. Points marked "decided" were chosen by the user.
> Builds on `mcp.md` (sources, profiles, the MCP endpoint and token),
> `claude-profile-mcp.md` (how a Claude Code launch gets an MCP profile),
> `image-edit.md` / `image-edit-adapters.md` / `image-mask.md` (the image
> gateway this reuses).

## 1. Context

Tingly Box already serves images to HTTP clients:
`POST /tingly/{scenario}/v1/images/generations` and `/images/edits`
(`internal/protocolserver/openai_image*.go`). A request names a rule's request
model in an image-capable scenario (`imagegen` is the canonical one); the rule
and load balancer pick the provider; the client layer adapts per vendor (Codex,
xAI, Qianfan, DashScope, MiniMax…); usage is tracked; results are saved under
`<config>/image/YYYY-MM/` (`persistImages`). The Image Playground uses this path.

Agents can't use it. A Claude Code thread that needs an icon, a diagram or an
edited screenshot has no image tool, and calling the HTTP route would need a
model token and base64 in a shell. The MCP endpoint (`/api/v1/mcp/<profile>`,
MCP token) is where Tingly Box hands tools to agents, so the image capability
belongs there.

## 2. Shape

**D1. One built-in MCP source, `images`, with two tools.** It is an ordinary
MCP source like the built-in `webtools` (`mcp.md` §1): listed on MCP Tools as
"Runs inside Tingly Box", off by default, reached only through an MCP profile.
It is not a Server Tool: generating an image is an action that costs money, so
it belongs in the agent's own permission system and transcript, not in hidden
gateway injection (`claude-profile-mcp.md` §3).

| Tool | Client name (Claude Code) | Does |
|---|---|---|
| `image_generate` | `mcp__tb__images__image_generate` | text → image(s) |
| `image_edit` | `mcp__tb__images__image_edit` | image(s) [+ mask] + text → image(s) |

Two tools, not one with a `mode` argument (`mcp-tool-granularity`): their
inputs differ and a user may allow one and not the other. The names carry the
`image_` prefix (decided) so they read on their own wherever the source
namespace is cut off (permission cards, the catalog, other clients); the
doubled `images__image_…` in Claude Code is the accepted cost. No model-list
tool (§5, D5a).

**D2. In process, not the `mcp-builtin` stdio binary.** A stdio subprocess
would have to call back into Tingly Box over HTTP with a model token in its
environment and push base64 through two JSON pipes. Rejected for that reason.

The runtime has an in-process source kind (transport `inprocess`,
`Origin: builtin`, `internal/mcp/runtime/source_inprocess.go`): Go handlers
registered with `RegisterInProcessSource`, behind the ordinary `ToolSource`
interface, so the catalog, per-tool switches, profiles and the endpoint treat
it like any source. It is not a `coretool.VirtualTool`: those are
Server-visibility, and the profile endpoint only lists real sources
(`ListClientSourceToolsForMCP`). `PUT /mcp/config` accepts `inprocess` only for
the `images` source. The tools are `internal/mcp/imagetools`.

## 3. Tool schemas

**D3. The schemas mirror the OpenAI Images parameters the gateway already
accepts, trimmed to what an agent needs.**

`image_generate`:

| Arg | Type | Default | Notes |
|---|---|---|---|
| `prompt` | string, required | | |
| `model` | string | see §5 | A request model of an image rule, as in `/tingly/imagegen/v1/models` |
| `size` | string | `auto` | `WxH` or `auto`; passed through, the upstream validates |
| `quality` | `low` / `medium` / `high` / `auto` | `auto` | |
| `n` | integer 1–4 | 1 | Codex fans out to n calls (`image-edit.md`) |
| `output_format` | `gif` / `svg` | omitted | Native output, access required. Codex: GIF only. GIF excludes masks; SVG requires n=1. Omission keeps ordinary image output. |
| `frame_count` | integer 2–16 | 9 | GIF only |
| `frame_duration_ms` | integer 20–2000 | 200 | GIF only |
| `output` | string | | Absolute file path to also write the result to (decided). Its folder must exist; an existing file is replaced only if it is an image. With n > 1: `-1`, `-2`… before the extension; an extension that doesn't match the real format is corrected and the actual path returned |
| `preview` | boolean | `true` | `false` returns only the paths (decided) |

`image_edit`: the same, plus

| Arg | Type | Notes |
|---|---|---|
| `images` | array of string, 1–5, required | Each an **absolute local path** or a **data URL / bare base64**. No relative paths, no http(s) URLs (SSRF; same rule as the JSON edit route) |
| `mask` | string | Same forms. OpenAI semantics: transparent = edit; the vendor adapters already flip it where needed (`image-edit-adapters.md` §3.1) |

- Paths make chaining cheap: the agent passes back the path `image_generate`
  returned, or a file in its workspace, without base64 in the transcript.
- **Paths are explicit (decided):** absolute only, used as given. tb runs in
  its own directory, not the agent's, so a relative path would resolve against
  the wrong folder; it is refused, and so is a path that doesn't exist, each
  with an error naming the path. No folder allow list: the agent already reads
  these files itself.
- A path must be a regular file whose sniffed type is PNG, JPEG or WebP, at
  most 20 MiB. Non-images are refused, so a token holder can't use the tool to
  read arbitrary files out.
- `output` is checked before the upstream call (absolute, folder exists, not a
  folder, not an existing non-image), so a bad path costs nothing. Replacing
  an existing **image** is allowed: editing `icon.png` in place is the common
  case, and Tingly Box's own copy stays in its image folder. Anything else is
  never replaced, and a result in an unrecognised format is not written: the
  written path always ends in `.png` / `.jpg` / `.webp` / `.gif` / `.svg`, so the tool can't put
  image bytes over a config file or a key, even in a permission mode that
  doesn't ask.
- Left out of v1: `background`, `style`, `reasoning_effort`,
  `response_format`. Add one when an agent needs it; the core already takes
  them.
- Annotations: `readOnlyHint: false`, `openWorldHint: true` (it calls a paid
  external service), so Claude Code asks by default.

## 4. Output

**D4. Files are the result; the model gets a small preview.** Each call
returns:

1. Unless `preview: false`, one MCP `image` block per decodable result, a **preview**
   downscaled to at most 1024 px on the long edge (JPEG, or PNG when it has
   alpha), so the model can look at what it made (about 1.4k tokens each).
2. One `text` block: for each image, the absolute path of the full-size file
   (the `output` file when given, otherwise Tingly Box's saved copy), its
   pixel size and type, the copy's path when it differs, any problem, and any
   `revised_prompt`.
3. `structuredContent`: `{model, images: [{path, saved_copy, width, height,
   mime_type, url, revised_prompt, problem}]}`.

Full-size images are saved by the route's existing `persistImages` (same
folder, same sidecar, plus `Source: mcp`). The paths come back through an
`imagestore.SavedSink` on the request context: only an in-process caller can
attach one, so HTTP clients never see local paths. A provider that returns only
a URL gets the URL reported (it may expire) and no file. The preview is a
box-filter downscale with the standard library (no new dependency); GIF previews show only the first frame. SVG and WebP get no preview. The saved file retains every frame or the original SVG bytes. These new outputs do not expand the edit input allowlist.

Options weighed:

| | Full-size base64 inline | URL | **Path + preview (chosen)** |
|---|---|---|---|
| Size | 2–4 MB base64 per 1024² PNG; Claude Code warns above `MAX_MCP_OUTPUT_TOKENS` (25k); the API caps an image at 5 MB | small | small; preview bounded |
| Model can see it | yes | no | yes (preview) |
| Agent can use the file | only by decoding | needs fetching, and an auth story | yes, directly |
| Stays valid | in the transcript forever | upstream URLs expire in 24 h (Qianfan, DashScope); a tb URL needs a new authenticated route | as long as the file |

Rejected: full-size inline (size limits and transcript bloat every turn); URL
(no file route exists, and agents on the same machine don't need one).

Known gap: when Claude Code is routed through tb to an OpenAI Chat upstream,
image blocks inside a `tool_result` are dropped
(`convertToolResultContent` keeps text only). The text with the paths still
arrives; the model just doesn't see the preview. Fixing that conversion is
separate work.

## 5. Provider and model selection

**D5. Reuse the image routes' rule resolution; add no new routing.** The `model`
argument is a rule's request model in the `imagegen` scenario, resolved
exactly as `/tingly/imagegen/v1/images/*` does: rule → load balancer → service
→ vendor adapter → usage tracking. Users manage which providers back image
tools with the rules they already have.

**D5a. The model list comes from the error, not from a tool or the
description (decided).** At first the agent doesn't know which model to pass.

- `model` omitted, one active `imagegen` rule: use it, with no error. This is
  the common setup. A rule whose request model is a pattern (`img-*`) is never
  picked this way; the error asks for a name that matches it.
- `model` omitted with several rules, or `model` unknown: an `isError` result
  that lists the current models, one per line with the provider behind each
  (also in `structuredContent`). The list is read at call time, so it is never
  stale. The check runs before any upstream call, so the retry costs a few
  hundred tokens and no money.
- Both tools list the same models. **Which vendor can edit is not recorded
  here (decided, SSOT):** the call goes through as usual, and a vendor with no
  edit surface (Kimi Code, MiniMax) fails with the adapter's own error, passed
  back unchanged.
- The descriptions are **fixed text** that state the rule: "`model` is
  optional. Omit it to use the default image model. If it is missing or not
  valid, the error lists the models you can use; call again with one of them."

Rejected: a list tool (one more tool, and a call the agent has to know to
make); model names in the description (the endpoint builds its tool list once,
and Claude Code freezes the list after the first request, so names go stale
when rules change; they also cost tokens every turn in sessions that never
make an image, and the description would vary with each user's config); an
`enum` in the schema (the same staleness). No stored default model in v1:
with several rules the error asks the agent to choose; add a default on the
source when users find that round trip annoying.

Implementation: the tools build the OpenAI Images JSON body and the server
(`internal/server/image_mcp.go`) dispatches it to
`/tingly/imagegen/v1/images/{generations,edits}` in process
(`engine.ServeHTTP` into a recorder, with the model token; nothing leaves the
process). The call runs exactly the route an HTTP client gets — rule, load
balancer, adapters, tracking, saving — by construction. Rejected: extracting an
image core from the two handlers, because rule resolution, service selection
and usage tracking are bound to `*gin.Context` and the refactor would touch
every gateway route for no behaviour gain. `imagetools` sees the server only
through a `Backend` interface, so `internal/mcp/runtime` imports neither.
The model list for D5a is read from the active `imagegen` rules and their
providers' names.

## 6. Auth

**D6. The MCP token, no new token.** The tools sit behind the existing MCP
endpoint and `MCPAuthMiddleware` (MCP token, or the user token as today). The
call runs as the owner against the owner's providers: the in-process dispatch
carries the model token, which never leaves the process and is never shown to
the agent. Team keys can't reach it, because the MCP endpoint doesn't accept
them; per-team image access is out of scope.

## 7. Enablement and wiring

**D7. The existing MCP path, with no image-specific switch.**

1. MCP Tools → "Images" (built-in) → switch on. Off by default, like `webtools`,
   because every call costs money.
2. The tools appear in "All tools" (`default`) automatically. A custom profile
   gets them through Add tools (custom profiles never widen on their own).
3. Claude Code profile → Plugins → MCP selects that MCP profile; launches get
   `--mcp-config` (`claude-profile-mcp.md` §4.4). Projects threads follow their
   profile (§4.5). Other clients use the profile page's copy command.

`RegisterBuiltinTools` registers the `images` source alongside `webtools`,
keeping the user's switches and policies on restart. Apply Config needs no
change. The Claude Code main (no-profile) scenario still has no
`mcp_profile`; that is the existing open item in `claude-profile-mcp.md` §5.

The card reads "Runs inside Tingly Box" (`Origin: builtin`). **No image rule
is reported by the tool, not by the page (decided):** the call fails with an
error saying the tool cannot work, that retrying or other arguments won't help,
and that the user has to add an image rule (Image page, `imagegen` scenario).
The agent is the one that hits it, and it relays the fix to the user. Rejected:
a hint on the MCP Tools card (one more UI state for something the first call
already explains).

## 8. Limits, cost and storage

- `n` ≤ 4 per call and ≤ 5 input images (Codex's limit; vendors with lower
  limits report their own error, as on the HTTP route).
- Each input file ≤ 20 MiB; whole decoded request ≤ 32 MiB (the multipart
  edit cap).
- Per-call timeout: 300 s for this source, not the runtime's shared MCP request
  timeout (30 s by default), because image calls routinely take 30–120 s.
- **The client's own limit is kept open with progress notifications.** Claude
  Code (probed on 2.1.337) gives an MCP tool call 60 s and restarts that clock
  on each `notifications/progress` for the call; before this, every image
  call over a minute failed with "The operation timed out." while tb was still
  waiting on the upstream. The MCP endpoint (`internal/mcp/local`) now sends a
  progress notification every 20 s while any tool call runs, when the request
  carries a `progressToken` (Claude Code always sends one). Rejected: setting
  `MCP_TOOL_TIMEOUT` through Apply Config. It changes the limit for every MCP
  server the user has, and only helps launches that went through Apply.
- Files: `<config>/image/YYYY-MM/`, the same folder as the Playground and
  the HTTP routes, so they show up wherever tb lists outputs. No cleanup policy
  is added here.
- Cost: usage is tracked per rule/provider/model like any image request; the
  operation is `image_generation` / `image_edit`. No per-call budget in v1.

## 9. Errors

**D8. Every failure is a tool result with `isError: true` and a readable
message, never a protocol error,** so the agent can read it and adapt.

| Case | Message carries |
|---|---|
| Missing or invalid argument (`prompt`, `n`, size, quality, form of an image) | which argument and the allowed values |
| `output` relative, its folder missing, or a folder | the path and the reason |
| Path relative, not found, not a file, not an image, too large | the path and the reason |
| No image rule at all | that the tool cannot work, retrying won't help, and the user must add an image rule |
| Unknown model / several rules and no `model` | the current models with their providers (D5a) |
| Vendor can't do it (Kimi edit, xAI mask, MiniMax edit…) | the adapter's existing message |
| Upstream error (content policy, quota, auth) | model, HTTP status and the route's error message |
| Timeout (300 s) | the limit; nothing is saved |
| Generated but not saved | the previews are still returned, and the text says the files weren't saved and why |

## 10. Open questions

None at the moment; D5a, the tool names, explicit paths and the optional
preview are decided.

## 11. Staged plan

| Stage | Change | State |
|---|---|---|
| 1 | `persistImages` reports saved paths through a context sink; `Source: mcp` in the sidecar. HTTP routes unchanged. | built |
| 2 | In-process source kind; `images` source with `image_generate` / `image_edit`; seeded off by `RegisterBuiltinTools`; own 300 s timeout; previews; `output`; errors. Tests: `internal/mcp/imagetools` (schemas, model resolution, argument table, output, preview), `source_inprocess_test.go`, and `TestImageMCPEndToEnd` (MCP client on `/api/v1/mcp/default` → gateway route → fake OpenAI-compatible upstream). | built |
| 3 | No image rule: an explicit "cannot work, ask the user" tool error instead of an MCP Tools hint. | built |
| 4 | Probe with a real Claude Code (`projects-live-harness`): permission prompt, preview visible, path usable, long call not timed out. | not done |

Public API additions: none over HTTP (no new routes, no swagger change). The
persisted MCP config gains one built-in source entry, `images` (transport
`inprocess`), which shows up in `GET /api/v1/mcp/config`, `/mcp/catalog` and
`/mcp/routing` like `webtools`.

Out of scope for v1: a URL for remote clients (tb and the agent on different
machines get a path on tb's machine), streaming partial images or MCP progress
notifications, variations, per-team access, cost budgets, an image library
integration.
