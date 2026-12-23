# Amp as a Client

Status: guided setup only (like Cursor). Tingly Box does not configure Amp
and does not proxy any of Amp's own API. The earlier local `amp.url`
integration (TEP #3212) was removed on 2026-12-18; why is below.
Date: 2026-12-16; revised 2026-12-18

Amp is Sourcegraph's coding agent (`amp` CLI, https://ampcode.com).

## Decision

Amp's rewrite ("Neo", the default from 2026-05-27) moved the agent loop and
model inference to Amp's servers ("thread actors"). The `amp` CLI on the
user's machine runs tools only and never calls a model endpoint. **No local
interception is possible.** The only way to put Tingly Box in Amp's model path
is Amp's server-side **Model Routing → Custom URL**, which Amp's servers call.
That is exactly Cursor's constraint (`.design/cursor.md`): the gateway must be
reachable over public HTTPS.

So Amp is guided, not auto-configured:

- `/agent/amp` uses the generic `amp` scenario (`/tingly/amp`, OpenAI +
  Anthropic surfaces, the Tingly Box model token) and a guide dialog
  (`AmpConfigModal`). The dialog covers:
  - an Alert that turns into a warning when the Base URL looks local, private
    or plain HTTP (`config/publicUrl.ts`, shared with Cursor);
  - the steps in Amp's web settings;
  - Base URL / format / key, with copy buttons;
  - a note for users of the old Auto Config.
- Like Cursor, `amp` is in `DEFAULT_HIDDEN` (defaults version 6). Users can
  show it again from the Agents overview.
- There is no `agent apply amp`, no Web apply / preview / status / restore,
  and nothing writes Amp's files.

### Custom URL values

From Amp's docs (https://ampcode.com/docs/customize/model-routing):

| Field | Value |
|---|---|
| Base URL | `<public tb>/tingly/amp` |
| API format | `anthropic-messages` (Amp calls `<base>/v1/messages`), `chat-completions` (`<base>/chat/completions`) or `responses` (`<base>/responses`) |
| API key | the Tingly Box model token (sent as `Authorization: Bearer`) |
| Model mapping | `provider/model` lines, optionally `-> providerModelID`. **Refresh Models List** reads `<base>/models` (`/v1/models` for Anthropic), which lists the `amp` scenario's rules except `*` |

Amp's servers send the request, so Amp's egress IPs must be allowed if the
gateway filters by IP. Amp offers an unknown model only when it knows the
model's token limits; otherwise set them in **Model Metadata Overrides** (web
settings only). Every request carries `x-amp-thread-id`. Whether Amp sends
the bare provider id or `provider/model` in the body has not been verified
with a real account; the rule matching below accepts both.

## What stays

- Scenario `amp` (`typ.ScenarioAmp`) and the built-in wildcard rule
  `builtin:amp:*`. The rule is seeded by `DefaultRules` and, for existing
  configs, by migration, with no service until the user picks one.
- Amp model-id normalization in rule matching
  (`config.NormalizeAmpModelID`): exact `request_model`, then both sides
  without a leading `provider/` or trailing `-api-preview`, then `*`. It still
  fits Custom URL mappings written as `provider/model`.
- Unknown `/api` paths return a JSON 404, never the SPA `index.html`.

## What was removed, and why

The old integration wrote `amp.url` and copied the Amp API key into
`~/.config/amp/settings.json` and `~/.local/share/amp/secrets.json`. The CLI
then called `<amp.url>/api/provider/<p>/...`, which Tingly Box served under
the `amp` scenario, and Tingly Box proxied the rest of `/api/...` to
ampcode.com. The protocol came from third-party proxies (ampcode-connector).

To date the change, every few released `@ampcode/cli-linux-x64` /
`@sourcegraph/amp` packages were grepped for
`new URL("/api/provider/<p>", amp.url)`. The binaries were downloaded as data
and never run.

| Build (`0.0.<unix build time>`) | Local model clients |
|---|---|
| 1775019248 (2026-04) … 1780508154 (2026-06-03) | anthropic, openai, google (2026-04 also xai, fireworks) |
| 1781703197 (2026-06-17) | anthropic, google |
| 1782352550 … 1782883713 (2026-07-01) | anthropic |
| ≥ 1782885754 (2026-07-01) … 1797580839 (2026-12-18) | none |

From then on `amp.url` only carries Amp's private actor API:
- the paths are `/api/thread-actors`, `/api/thread-imports`,
  `/api/attachments`, `/api/orbs`, `/api/profiles`,
  `/api/user-actor-credentials`, and others, some over WebSocket;
- Tingly Box did not proxy these, and they fell through to the web UI as
  `index.html` with a 200;
- so a current CLI after `agent apply amp` was broken, and no `amp` rule ever
  matched.

Proxying the actor API would only make Amp work without routing a single model
call through Tingly Box. A version check (refuse apply for new builds) was
tried first, then dropped: Amp auto-updates, so the feature would serve almost
nobody. The following were removed:
- the `/api/provider/*` and passthrough routes (`amp_backend.go`);
- the `amp.url` / secrets writers;
- the Amp status, preview, apply and restore endpoints;
- `AgentTypeAmp` (`tb agent apply amp` now reports an unknown agent type);
- the Amp Auto Config UI.

### Existing users

- Tingly Box config: nothing to migrate. The `amp` scenario, its rules and
  usage records stay as they are.
- Amp's own files are left untouched. Tingly Box never edits files outside
  its data dir without the user asking. An earlier Auto Config left `amp.url`
  pointing at the gateway, which now answers 404. The guide dialog tells the
  user to delete `amp.url` from `~/.config/amp/settings.json` and the
  `apiKey@<gateway>` entry from `~/.local/share/amp/secrets.json`. The old
  apply's backups are still in each file's `backup/` directory.

## Tests

- `internal/server/api_unknown_paths_test.go`, `webui_static_test.go`: Neo's
  and the old Amp `/api` paths get a JSON 404 from the full router, not
  `index.html`. UI pages such as `/apis` still serve the index.
- `internal/config/rule_amp_test.go`: model-id normalization and the wildcard.
- `frontend/src/features/scenario/scenarioRegistry.test.ts`: Amp is hidden by
  default and for installs on defaults version < 6.
