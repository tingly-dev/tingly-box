# Claude Code Quick Config: Design and Decisions

> Audience: tingly-box frontend/backend contributors touching Claude Code
> setup, or anyone adding a new tunable Claude Code env var.
> This document records why we replaced the raw-JSON modal with a typed
> prefs form, and the wire-shape trick that keeps the form, the API, and
> `~/.claude/settings.json` aligned.

---

## 1. Background

The old "Claude Code Configuration Guide" modal showed users:

- a raw JSON snippet for `~/.claude/settings.json`,
- a raw JSON snippet for `~/.claude.json`,
- platform-specific Node.js scripts to merge those into the user's files,
- an "Apply" button that ran the same logic server-side.

The Apply button worked, but the modal was a wall of JSON — every env var
unlabeled, the unified-vs-separate model routing implicit in which strings
appeared on which lines, and no way to tweak any of it short of editing
the generated JSON by hand. The 1M context window (a `[1m]` suffix on the
model ID) wasn't supported anywhere. New users had no idea what
`CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC` did or why it was `"1"`.

The redesign turns that modal into a typed form: every env var becomes a
labeled row with a tooltip; the same form drives both the on-disk JSON
preview and the Apply request; and the prefs object the form edits is
byte-for-byte the `env` map written to `settings.json`.

---

## 2. Goals

1. **Discoverable.** Every tunable env shows up as a labeled row with a
   one-line purpose and a hover tooltip that documents the unit, the
   Anthropic default, and tb's recommendation.
2. **Explicit 1M.** The 1M context suffix is a per-slot toggle, not a
   string the user has to remember to type.
3. **One source of truth.** The prefs the form edits, the JSON the user
   previews, and the request body sent to `/config/apply/claude` are the
   same shape. No translation layer.
4. **Reusable.** The prefs struct + ToEnv method works for any Claude Code
   surface — CLI harness, GUI one-click, GUI form — not just one endpoint.

---

## 3. The wire-shape trick

The core idea: **make the JSON tag on each Go field the literal Claude
Code env var name it controls**. Marshaling the struct then produces
exactly the `env` block written into `settings.json`, with no mapping code:

```go
// internal/agent/prefs.go
type ClaudeCodePrefs struct {
    AnthropicModel              string `json:"ANTHROPIC_MODEL,omitempty"`
    AnthropicDefaultHaikuModel  string `json:"ANTHROPIC_DEFAULT_HAIKU_MODEL,omitempty"`
    AnthropicDefaultSonnetModel string `json:"ANTHROPIC_DEFAULT_SONNET_MODEL,omitempty"`
    AnthropicDefaultOpusModel   string `json:"ANTHROPIC_DEFAULT_OPUS_MODEL,omitempty"`
    ClaudeCodeSubagentModel     string `json:"CLAUDE_CODE_SUBAGENT_MODEL,omitempty"`

    APITimeoutMs              string `json:"API_TIMEOUT_MS,omitempty"`
    ClaudeCodeMaxOutputTokens string `json:"CLAUDE_CODE_MAX_OUTPUT_TOKENS,omitempty"`
    // ... etc

    DisableTelemetry                     string `json:"DISABLE_TELEMETRY,omitempty"`
    // ...

    Extra map[string]string `json:"-"` // escape hatch
}

func (p ClaudeCodePrefs) ToEnv(baseURL, apiKey string) (map[string]string, error) {
    b, _ := json.Marshal(p)
    env := map[string]string{}
    _ = json.Unmarshal(b, &env)
    for k, v := range p.Extra { env[k] = v }
    env["ANTHROPIC_BASE_URL"]   = strings.TrimRight(baseURL, "/") + "/tingly/claude_code"
    env["ANTHROPIC_AUTH_TOKEN"] = apiKey
    return env, nil
}
```

Consequences:

| Property | How it works |
|---|---|
| **All fields use `omitempty`** | A reflection test (`TestClaudeCodePrefs_AllTypedFieldsUseOmitempty`) keeps this honest — without it the marshal would emit `"FOO": ""` and ToEnv would write a blank env into settings.json. |
| **Server-injected keys win** | `ANTHROPIC_BASE_URL` and `ANTHROPIC_AUTH_TOKEN` come from the server context, applied **after** `Extra` is merged. A malicious or sloppy prefs payload cannot redirect the proxy URL or swap the auth token. The base URL is the listen address (§5.6), and the model slots are overwritten from the rules (§5.5). |
| **Frontend speaks the same JSON** | The TS interface uses env names as keys (`prefs.ANTHROPIC_DEFAULT_SONNET_MODEL`). What the form edits is exactly what gets POST'd is exactly what lands in settings.json. |
| **1M suffix comes from the rule** | `[1m]` is a substring of the model ID, appended by `ClaudeCodeSlotModels` when the slot's rule has `context_1m`. The gateway handles the suffix at routing time. |

### 3.1 `defaultMode` lives under `permissions`, not top-level

`defaultMode` isn't part of the `ClaudeCodePrefs`/`env` wire-shape trick above
— it's a separate top-level `settings.json` key, threaded through
`WithDefaultMode`/`buildClaudeSettings` (`apply_config_claude.go`, and its
intentionally-duplicated copy in `ai/agent/apply_support.go`). Claude Code's
own settings-reference documents this key as **`permissions.defaultMode`**,
nested — an older, flatter layout (bare top-level `defaultMode`) is what this
codebase originally wrote and is what some installed CLI versions may still
only read. `buildClaudeSettings` therefore writes **both**: the canonical
`permissions.defaultMode` and a mirrored top-level `defaultMode`, so the
setting takes effect regardless of which layout the installed CLI expects.
`readClaudeCodeSettings` (`internal/agent/cc_settings.go`) reads `permissions.
defaultMode` first and falls back to the legacy top-level key only when the
nested one is absent — so a hand-edited or externally-written file that only
sets one of the two still round-trips correctly through the Quick Config and
Profile Overrides forms.

### 3.2 Co-Authored-By: one switch, two keys, off by default

Claude Code credits itself in commits and PRs through two keys: the legacy
top-level `includeCoAuthoredBy` (deprecated) and the newer `attribution`
object (`commit` / `pr` text; an empty string hides that credit, and newer
CLIs let it win over the legacy key). Users think of this as one choice, so
Quick Config shows one switch ("Commit attribution") whose key badge and hint
name both keys, and `WithCoAuthoredBy` → `applyCoAuthoredBy`
(`apply_config_claude.go`) writes both:

- **Off** (tb's default, unlike Claude Code's): `includeCoAuthoredBy: false`
  and `attribution.commit` / `attribution.pr` set to `""`.
- **On**: `includeCoAuthoredBy: true`; blank `attribution` entries are dropped
  so Claude Code's own credit returns, and any text the user wrote is kept.

`readCoAuthoredBy` (`cc_settings.go`) reads it back the way Claude Code does:
`attribution.commit` first (missing key = default credit = on), then
`includeCoAuthoredBy`, else unset. The user's file wins on write too
(`coAuthoredByToWrite`): an apply without `coAuthoredBy` (one-click apply, the
1M toggle's re-apply) or with the value the file already has leaves both keys
byte-for-byte as written, custom attribution text included. Only a real flip
of the switch, or a file that says nothing (then tb's default, off), writes
them. The manual tab's JSON uses `coAuthoredBySettings`, the
frontend twin of the same rule.

---

## 4. UI structure

![Quick Config form](images/claude-code-quick-config.png)

The modal is two tabs and a sticky action bar:

- **Quick config** (default) — the form. Three sections: **Model routing**
  (5 slots, each with a 1M toggle), **Performance & limits**, **Privacy &
  behavior** (Android-style switches).
- **Manual config** — the legacy JSON + platform scripts view, kept for
  users who want to copy/paste into machines without network access to
  the tb server. Renders from the same prefs as the Quick tab.
- **Dialog footer** — Preview button (left), Cancel + two Apply buttons
  (right). Apply always uses the current Quick form's prefs regardless of
  which tab is active.

### 4.1 Three-column rows

Each row is a single line:

```
| Label + (i)            | ENV_NAME_BADGE         | input / switch (right) |
```

`(i)` is a hover tooltip carrying purpose + tooltip + Anthropic default.
The env name renders as a low-contrast monospace badge so developers can
correlate the form to Claude Code docs without enlarging it visually.

### 4.2 1M suffix toggle

Every model row has a `1M ⚪` switch on the trailing right. The model
string in state is what carries the `[1m]` suffix; the input shows the
stripped base, the switch tracks the suffix presence:

```ts
const has1M = (v?: string) => !!v && v.endsWith('[1m]');
const with1M = (v?: string, on: boolean) =>
    (v || '').replace(/\[1m\]$/, '') + (on ? '[1m]' : '');
```

Whether the routed target model actually supports a 1M context is a
gateway concern, not a UI concern — so we show the switch on every slot
and let the network layer reject the call if the target can't do it.

### 4.3 Post-Apply notification

![Apply success notification](images/claude-code-apply-success.png)

The Apply button writes the response into a state slot the modal renders
as an MUI Alert:

- **Success** (green) — title + `Created:` list + `Updated:` list +
  `Backup saved to:` list. All paths in monospace so the user can copy
  them to inspect or roll back.
- **Failure** (red) — title + raw backend error. Common case during first
  setup is `No services configured in Claude Code rule`, which surfaces
  directly so the user knows to wire up a provider.
- **Dismissable** via X icon; **auto-clears** when the user edits any
  field (so old success doesn't shadow a pending change).

### 4.4 Preview dialog

![Env preview](images/claude-code-env-preview.png)

A "Preview generated env" button opens a secondary dialog showing
`JSON.stringify({env: prefsToEnv(...)}, null, 2)`. This is the literal
content that will land under the `env` key in `settings.json` — including
the 1M suffix on the model string, the server-injected base URL, and the
real auth token. Reused by the Manual tab. The preview's base URL is the
address the browser uses (what a client on another machine would need for the
Manual tab); Apply itself writes the server's listen address (§5.6), so the
two differ when the UI is reached through a forwarded port or a proxy.

### 4.5 Applied-state persistence

`~/.claude/settings.json` is also the durable state for the main Quick Config
form. `GET /config/claude` reads only the typed preference keys plus
`defaultMode` and whether a status line is configured; it never returns the
server-injected token or base URL. Reopening the modal restores applied tuning
values, while the five model slots are always regenerated from the active
routing rules. This keeps max-output, timeout, privacy, and
network adjustments durable without allowing stale strings in the local file
to mask a renamed rule `request_model` or a change in slot routing.
The auto-compact window is restored too, except that a tb default
(`200000` / `1000000`) follows the rules' current 1M flag (§5.6).

`CLAUDE_CODE_MAX_OUTPUT_TOKENS` stays in the first expanded Model routing group.
It is adjusted often enough that hiding it with the advanced limits creates
unnecessary repeated expansion work.

---

## 5. Rule ↔ model slot mapping

The form has 5 model slots; the backend has 6 well-known built-in rules.
The mapping between them is a **UUID convention** baked into both sides,
not runtime discovery.

### 5.1 The well-known UUIDs

`internal/config/init.go` seeds these rules on first boot.
`migration.go` keeps them as exported constants (`RuleUUIDCC*`):

| Rule UUID | Initial `request_model` | Maps to env slot |
|---|---|---|
| `builtin:claude_code:cc` | `cc` | `ANTHROPIC_MODEL`, and every slot without a rule of its own |
| `builtin:claude_code:haiku` | `haiku` | `ANTHROPIC_DEFAULT_HAIKU_MODEL` |
| `builtin:claude_code:sonnet` | `sonnet` | `ANTHROPIC_DEFAULT_SONNET_MODEL` |
| `builtin:claude_code:opus` | `opus` | `ANTHROPIC_DEFAULT_OPUS_MODEL` |
| `builtin:claude_code:subagent` | `subagent` | `CLAUDE_CODE_SUBAGENT_MODEL` |
| `builtin:claude_code:fable` | `fable` | `ANTHROPIC_DEFAULT_FABLE_MODEL` |

`builtin:claude_code:default` is gone: separate mode was folded into per-slot
rules (`claude-code-slots.md`). Request models used to be `tingly/cc`,
`tingly/cc-sonnet`, …; they now match profiles' short names (`cc`, `sonnet`, …).
Both spellings, and `default`, are the slot's **fixed names** (§5.4). The `fable` tier was added later. A migration
(`backfillFableRuleOnce`, once per config) seeds `builtin:claude_code:fable` for
existing configs, copying the opus rule's services, flags, load-balancing tactic
and active state (only when the opus rule exists, and never over a rule that
already answers to that name). With no active fable rule — a profile created
earlier, or the rule switched off — `GenerateCCEnv`, the default env (`agent.ClaudeCodeDefaultEnv`) and the
quick config point the fable alias at the default tier instead of the
unroutable bare tier name. Claude Code also treats
`ANTHROPIC_DEFAULT_FABLE_MODEL` as the model ID it recognizes as Fable for
automatic model fallback.

Users can edit each rule's `request_model` from the rules table on the
page. The Quick Config seeds its form values from whatever is currently
in those rules, not from a hardcoded list — so the form always reflects
the actual route topology.

### 5.2 Rule loading (page side)

`useSlotRouting` hands the page the default rule `builtin:claude_code:cc`
plus the rules of the slots that have one of their own (see
`claude-code-slots.md`); the modal receives that slot list alongside the
rules and does not re-filter anything.

### 5.3 UUID lookup (backend side)

`agent.ClaudeCodeSlotModels` uses the UUIDs as keys; the modal gets the
slots it shows from `POST /config/claude/preview` and does not resolve them
itself. It does not depend on array order or canonical names:

- a slot with an active `builtin:claude_code:<slot>` rule of its own
  requests that rule's `request_model`;
- every other slot requests the `builtin:claude_code:cc` rule's.

If the default rule is missing or switched off, the slot falls back to `cc`,
which as a fixed name still reaches the default rule (§5.4). Form remains usable.

### 5.4 The closing loop: `request_model` is the routing key

The same string that lives on the rule **is also the value Claude Code
sends in API requests**:

```
backend rule:                          frontend env:
  builtin:claude_code:haiku                     ANTHROPIC_DEFAULT_HAIKU_MODEL=haiku
    request_model = "haiku"  →
    services      = [haiku-3-5]
                                       Claude Code sends:
                                         { model: "haiku", ... }

                                       tb receives, looks up by
                                       (scenario, request_model) →
                                       finds builtin:claude_code:haiku →
                                       routes to its services
```

The env string is the rule's primary key for routing. That's why the
form's "model slot" input is, semantically, the routing key — not a
display label. Renaming a rule is how the user changes the model id Claude
Code sends (and shows).

A rename must not cut off what was written before it, so the rules are
locked by UUID wherever tb looks one up (2026-12-17):

- **Fixed names route by UUID.** `ccFixedRequestNames` (`internal/config/rule.go`)
  maps each slot's seeded short name, its old `tingly/cc*` name, and `default`
  (→ `cc`) to the slot. `MatchRuleByModelAndScenario` tries the current name
  first (exact, then without `[1m]`), then a fixed name resolves to the slot's
  rule by `BuiltinRuleUUID` (legacy UUID as fallback) in the same scenario,
  main or profile — whatever that rule is called now. A settings file written
  before the rename, a running `claude`, or the env's `cc` fallback for a
  switched-off rule keep reaching the same rule.
- **Fixed names are reserved.** In a Claude Code scenario a rule may not be
  renamed, or created, onto another slot's fixed name (`UpdateRule`/`AddRule`
  refuse it with "reserved for the Claude Code … rule"); otherwise a stale tier
  would silently reach another rule (opus → a sonnet rule renamed to `opus`).
  A slot may always take its own fixed names back. Configs that already hold
  such a rule (older configs, or a duplicate `cc` rule a pre-fix provider apply
  created) are not rewritten: startup logs a warning and the exact current name
  still wins.
- **Apply finds the rule by UUID.** Provider apply (`agent apply claude-code`,
  the TUI) updates `builtin:claude_code:cc` whatever its name, and
  `AgentUseCase.RoutingRule`/`ResolveRouting` report it under its current name.
- **A rename re-applies.** Saving a renamed slot rule on the Claude Code page
  re-applies the main settings (only when they were applied), like the 1M
  toggle, so `~/.claude/settings.json` names the rule as it is called now.
  Profile settings files are rebuilt on every launch and need nothing.

Only an arbitrary earlier name (renamed `glm` → `kimi`) is not remembered: a
`claude` still running with `glm` fails until restarted.

### 5.5 Model slots are the rules' (superseded the env/rule decoupling)

Until 2026-12 a Quick Config slot was free text: typing a model only changed
the env, not the rule, so advanced users could point Claude Code at a model tb
does not route. That decoupling no longer holds and the slot inputs are
read-only, showing what the rule gives:

- reopening the dialog already regenerated every slot from the rules (§4.5), so
  a typed model lasted one apply and was then lost;
- `/config/claude/status` compares the file with the rule-derived slots, so a
  typed model left the page "outdated" for good;
- the CLI, Projects threads and profiles all take slots from the rules
  (`agent-config-ssot.md`), and the page that applied could hold stale rules
  (a rename in another tab, a 1M re-apply that dropped the split slots).

So `POST /config/apply/claude` now overwrites the six slots with
`ClaudeCodeSlotModels` (`agent.ApplyMainClaudeCodeRouting`) whatever the body
says. A model the rules do not route is set by renaming the rule.

### 5.6 What an apply writes (rules checked by the config apply harness)

`internal/server/configapply_harness_test.go` drives these through the real
router into an isolated HOME (`script/ci/checks/harness-config-apply.sh`,
`verify-config-apply.yml` on PRs touching apply code):

| Part | Rule |
|---|---|
| Base URL (`ANTHROPIC_BASE_URL`, `TINGLY_API_URL`; Codex / OpenCode / dsh / WorkBuddy / profile files, Projects env and MCP configs too) | `Config.LocalBaseURL()` in the server, `AppManager.RuntimeBaseURL()` in a CLI process (the running server's port and host files), both `config.LocalBaseURLFor`: the server's own listen host and port, never the request's Host / Origin / X-Forwarded-*. An empty or wildcard host (`0.0.0.0`, `::`) becomes `localhost`; any other host is used as given. Apply writes files on the server's machine, so the listen address is what reaches it from there; a browser on a forwarded port or a proxy sees another address. There is no per-apply override. |
| Manual configs (the Manual tab, copy-paste snippets and scripts, the Codex / OpenCode / dsh previews) | the address the page reached tb at (`getApiBaseUrl`, i.e. the browser's origin; the desktop app's gateway port), sent as `baseUrl` to the preview endpoints and checked by `manualBaseURL` (http(s) URL with a host); empty falls back to the listen address. A manual config is used wherever the user pastes it, usually another machine, so the listen address (`localhost`) would be wrong there. Apply never reads `baseUrl`. SSH tunnels and proxies that only expose the UI have no clean answer and are left to the user. |
| Model slots | the rules (§5.5), `ANTHROPIC_MODEL` left out when it equals the sonnet slot. |
| 1M | a slot whose rule has `context_1m` gets `[1m]`; the auto-compact window follows the flag while it holds tb's default for the other state (`200000` ↔ `1000000`, or nothing with 1M on); any other window is the user's and is kept. The same policy (`followContext1MWindow`) applies to Projects launches and profiles (a profile's window follows its own rules, not the main file's), and `/config/claude/status` compares the window. |
| env | merged, not replaced: the typed preference keys and the connection keys (`ClaudeCodeManagedEnvKeys`) are rewritten (an empty preference removes the key), every other key in the user's env stays (#3036). The CLI's `agent apply claude-code` is the same apply (`agent.ApplyMainClaudeCodeSettings`), re-run on what the file holds; a file tb has not applied yet gets tb's defaults for what it does not set. |
| Other settings | only the keys apply owns change (`defaultMode`, `permissions.defaultMode`, `showThinkingSummaries`, Co-Authored-By, statusLine when asked); `model`, hooks, plugins, permission lists stay. |
| Re-apply from the page | one-click Apply and a rule's 1M toggle send `{reapply: true}`: the backend re-applies what the file holds (preferences, mode, thinking summaries, status line) with the rules' slots and window, the same apply as the CLI's. The 1M toggle re-applies only after the rule is saved. |
| Dialog | its preferences and env come from `POST /config/claude/preview` (what the file holds, `defaults` for reset, or the edited values), through the rules; the Manual tab's env points at the page's address. The page keeps no copy of the slot or window rules. |

### 5.7 Profile settings are inherited, overridable derived artifacts

The profile system at `/agent/claude_code/profile/:profileId` uses the
scenario string `claude_code:<profileId>` and its **own** set of rules
(short names, `cc`/`haiku`, the same ones the main scenario uses). The profile page
shows a dedicated **Profile Overrides** card between its identity/Quick Start
card and Model Rules. It renders only selected or persisted differences, not
the main Auto Config form. The env is resolved by `ResolveCCProfileSettings`
and materialized by `BuildCCProfileSettings`.

This placement makes the page answer three questions in order: which profile
and how to launch it; what runtime values this profile changes; how its models
are routed. `Add` promotes max output tokens and permission mode, and a
compact grouped search exposes the remaining overridable runtime fields without
showing inherited values as editable noise. The card-scoped save action is
labeled **Save**, while generated files remain a rebuildable runtime artifact.

The card is kept compact: each override is one line reading "label · env key
· inherited X → override Y · remove", with the field purpose on hover over the
label. The concrete inherited value also appears next to each option in the
Add picker. A subtitle appears only when the card is empty ("fully inherits").
Edits are staged: changed rows get a left accent and the header swaps to
**Discard** / **Save**, so a mistaken edit is undone without touching the
server; success is a toast, not an inline alert. **Restore inheritance**
(clear every saved override) is a labeled header button shown only when saved
overrides exist and nothing is pending.

The five model env keys (`ANTHROPIC_MODEL`, the Haiku/Sonnet/Opus slots, and
`CLAUDE_CODE_SUBAGENT_MODEL`) are deliberately excluded from Profile Overrides.
They are derived artifacts owned by the profile's **Model Rules** below the
card. Allowing both surfaces to write them creates two sources of truth and can
make a rule edit appear ineffective. The backend therefore ignores legacy
stored model-slot overrides and rejects new desired values that conflict with
the rule-derived base. Runtime preferences such as token limits, timeouts,
auto-compaction, behavior switches, proxy settings, and `defaultMode` remain
valid per-profile overrides.

The profile identity card shows a **Settings File** row immediately below Quick
Start. Its path is derived on every profile-config response by the same backend
path helper used for materialization; it is never stored in profile metadata or
reconstructed in the frontend. The row exposes the concrete path, copy action,
and file-exists status, while warning that manual edits will be overwritten.

There is deliberately no second profile manifest under the Claude
directory. The sources of truth are:

- global config for profile ID, name, mode, rules, routing flags, and the
  profile's minimal Claude Code override delta;
- `~/.claude/settings.json` for the user's current local Claude settings.

Everything under `~/.tingly-box/claude/` is a deterministic runtime
artifact that can be rebuilt from those sources. Code must only derive a
path from config; it must never scan or parse directory names to reconstruct
profile metadata.

The materialized layout keeps the stable ID and human name visible without
symlinks or another `profiles/` nesting layer:

```text
~/.tingly-box/claude/
├── default/
│   ├── settings.json
│   └── statusline.sh
├── p1--work/
│   ├── settings.json
│   └── statusline.sh
└── p2--deepseek/
    ├── settings.json
    └── statusline.sh
```

`default/` is a synthetic local profile. It maps the current
`~/.claude/settings.json` into a Tingly-specific launch artifact; it is not a
link to, and never modifies, the user's original file. A named profile uses
`<profileID>--<profileName>/`. Legacy names that are not filesystem-safe fall
back to the stable ID-only directory until renamed.

On every materialization, `settings.json` is rebuilt in this order:

1. inherit the current local settings (or canonical defaults if the file does
   not exist);
2. apply rule-derived profile model slots and 1M behavior;
3. apply the profile's persisted runtime value/removal delta (never model slots);
4. inject the current server-owned URL/token and safe loopback `NO_PROXY`;
5. install the profile-local `statusline.sh` command.

The profile API accepts a complete desired typed configuration, compares it to
the inherited base, and stores only changed values plus explicit removals. This
keeps unchanged fields live-linked to later main-config changes while still
allowing a profile to disable an inherited env. The reset endpoint deletes only
this delta. A previously generated artifact must never become an accidental
second source of truth.

Profile CRUD follows the same derived-artifact rule:

- **Create/run:** materialize the current config into its computed directory.
- **Rename:** materialize the new directory first; only after success remove
  the old generated files. A case-only rename is guarded with `os.SameFile`
  for case-insensitive filesystems.
- **Delete:** remove only the known generated files (`settings.json` and
  `statusline.sh`), then remove the directory if empty. User-added files are
  preserved; cleanup never uses recursive deletion.
- **Migration:** after a successful build, remove the old flat
  `<profileID>.json`, `statusline-<profileID>.sh`, and an owned legacy name
  symlink. No new links are created, so the layout works consistently across
  macOS, Linux, and Windows.

Artifact directories themselves must be real directories, not symlinks. Both
write and cleanup paths reject a symlink at the computed profile directory so
profile operations cannot escape `~/.tingly-box/claude/`.

**When the file is rebuilt (decided 2026-12-17):** at launch is enough —
`tingly-box profile`, Projects threads and @cc all materialize before
`claude` starts, so a new session always gets the current rules. Profile
create, duplicate, rename/mode change and override save also rebuild it. Editing
a profile's rules (rename, provider, 1M, slot split) does **not**: the file on
disk stays as it was until the next launch, and that is the intended behaviour.

**TODO (future discussion, not planned):** rebuild an existing profile file
when one of its rules is saved. It would only matter to a `claude` started
directly with `--settings <file>` (bypassing tb) or to a running session, and
whether Claude Code re-reads the env of a changed `--settings` file is
unverified (probe it first, `cc-probe-recipe`). A related nit: a profile rename
removes the old directory, so a session still running from it loses its status
line until restarted.

---

## 6. i18n strategy

Field labels, purposes, tooltips, section headers, and modal copy are
**dense developer-facing text that will keep churning** as we tune the
wording. Putting them in the shared `i18n/locales/*.ts` would turn that
file into a junk drawer.

Instead, each component file defines paired `*_ZH` / `*_EN` maps keyed by
env name (for field text) or section name (for headers), picked at render
time via `i18n.language === 'zh' ? 'zh' : 'en'`. TypeScript's
`Record<PrefsKey, FieldText>` constraint guarantees that adding a new env
without translating it is a compile error, not a runtime fallback.

The existing `claudeCode.*` keys in `i18n/locales/*.ts` are reserved for
strings that are also used outside this modal (page titles, status-line
explanations, etc.).

---

## 7. Adding a new tunable env — recipe

1. **Backend** — add a field to `ClaudeCodePrefs` (`internal/agent/prefs.go`)
   with a JSON tag set to the exact env var name, plus `,omitempty`. If
   it's a numeric env, the field is still `string` (so empty = "don't
   write this env").

2. **Frontend structure** — add an entry to `FIELD_STRUCT` in
   `frontend/src/features/scenario/components/ClaudeCodeQuickConfig.tsx` with the env name,
   group (`model` / `limits` / `switches`), kind (`model` / `int` / `bool`),
   and optional `unit`.

3. **Frontend text** — add a row to both `FIELDS_TEXT_ZH` and
   `FIELDS_TEXT_EN` keyed by the env name, with `label`, `purpose`,
   `tooltip`, optional `placeholder`. TypeScript will flag a missing
   translation as a compile error.

4. (Optional) **Default value** — if tb has an opinion, add it to
   `DefaultClaudeCodePrefs` (`prefs.go`); the dialog gets it from the
   preview endpoint.

No swagger / OpenAPI regen step is required for the env itself — the
field flows through the existing `Preferences` body. The only thing that
changes shape across versions is the prefs struct, which is internal to
tb.

---

## 8. What got dropped

The original API supported two request shapes:

```json
// Legacy
{"mode": "unified", "installStatusLine": false}

// New
{"preferences": {...}, "installStatusLine": false}
```

Since tb's frontend and backend ship together, the dual code path was
carrying its own weight for nobody. The handler now requires
`preferences` and returns 400 if it's missing. `BuildClaudeCodeEnv` (the
old mode-based env factory) has been deleted; the CLI harness uses
`DefaultClaudeCodePrefs(true).ToEnv(...)` for the same canonical
defaults.

---

## 9. Test coverage

| File | Covers |
|---|---|
| `internal/agent/prefs_test.go` | ToEnv edge cases (empty / full / extra / server-key override / 1m passthrough); JSON shape uses env names; round-trip preserves every field; reflection check that every field has `omitempty`; `DefaultClaudeCodePrefs` exact values. |
| `internal/server/module/configapply/handler_test.go` | Request body wire shape; missing preferences → 400; malformed JSON → 400; populated preferences reaches the rule-lookup stage. |

A real-stack interactive verification (Playwright + Chrome-for-Testing
hitting a live `tingly-box start --port 12580` backend through the vite
dev proxy on `:9245`) confirms: form renders with rule-derived defaults,
tab switching works, 1M toggle appends `[1m]` to the model string in the
preview JSON, Apply surfaces success and failure alerts with file lists
and backup paths.

---

## 10. Config backup restore

Quick Apply backs up each config file it changes to `<dir>/backup/<name>.bak-<timestamp><ext>`
(see `internal/agent/apply_config.go`). Those backups can be listed,
restored individually and deleted from the Claude Code config modal:

- `GET /api/v1/config/backups/:configType` — list backups, newest first,
  with size and `isRestorable` (JSON parses). Config types:
  `claude_settings` (`~/.claude/settings.json`), `claude_onboarding`
  (`~/.claude.json`), `opencode` (`~/.config/opencode/opencode.json`).
- `POST /api/v1/config/restore/:configType` with `{"backupPath": "..."}` —
  restore that specific backup. The current config is backed up first
  (pre-restore safety backup), the backup must be valid JSON, and the
  path must be a backup of that config file (`internal/agent/restore_config.go`).
  `POST /api/v1/config/restore/opencode` keeps the legacy "restore latest"
  behavior when the body carries no `backupPath`.
- `DELETE /api/v1/config/backups/:configType?backupPath=...` — delete one
  backup of that config file.

The modal's "View & Restore Backups" button opens
`frontend/src/features/scenario/components/BackupRestoreDialog.tsx`, which
shows the backups of both Claude Code files, asks for confirmation before a
restore or delete, and refreshes the modal's applied state after a restore.
Routing rules are not part of a backup: re-apply to resync them.

