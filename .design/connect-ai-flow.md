# Connect AI Flow

Unified two-step flow for adding any AI credential — API key, OAuth sign-in, or
self-hosted inference server — replacing the old separate "Add OAuth" + "Add API Key"
buttons with a single entry point.

## Entry point

Button label: **Connect AI** (previously "Connect Provider").  
Lives in the Credential → Model Key page header.

![Credentials page](images/connect-ai-credentials.png)

---

## Step 1 — Picker ("Connect AI" dialog)

A scrollable picker grouped into four sections.  
Title, description, and search bar are **locked** (don't scroll with the card list).  
Scrollbar is always visible on the card area.

![Picker](images/connect-ai-picker.png)

**Section order:** Custom → OAuth sign-in → Self-hosted → API key providers

| Section | Grid | Badge | Notes |
|---|---|---|---|
| Custom | responsive 1/2/3-column in dialog | Key | "Custom endpoint" (free-form URL), "Import" |
| OAuth sign-in | responsive 1/2/3-column in dialog | OAuth (green) | Choosing a card opens OAuth direct mode |
| Self-hosted | responsive 1/2/3-column in dialog | Self-hosted (amber) | Ollama, LM Studio, LocalAI, Jan, vLLM, SGLang |
| API key providers | responsive 1/2/3-column in dialog | Key / region | Provider templates pre-fill protocol slots |

**Custom** — the custom card opens the same protocol-slot form as presets, but with empty URLs.
Users can enable OpenAI, Anthropic, or both protocol slots in the form; dual-endpoint
configuration is no longer a separate picker card or mode. See [dual-provider.md](dual-provider.md).

**Routing on card click:**
- **Custom / Key provider / Self-hosted** → opens the form dialog (pre-filled when a template was chosen)
- **Import** → opens the import modal; on success, stays open showing a
  result list (see "Import" below) instead of closing
- **OAuth** → opens OAuthDialog in direct mode (skips the provider grid, shows provider + proxy config, then starts auth)
  - Pressing Connect & Authorize with **no proxy set** first asks "Does this sign-in need a proxy?" (TEP-2334): an inline proxy field (quick proxy offered when configured), *Use proxy & continue* or *Continue without proxy*. A proxy already filled (typed, auto-detected, quick) skips the question; Esc returns to the config screen. Retry after a failure does not ask again.

### Flow at a glance

```
                       ┌──────────────────────────────┐
                       │   "Connect AI"  (picker)     │
                       │  search ▸ filter all cards   │
                       └──────────────┬───────────────┘
                                      │ onSelect(ConnectSelection)
        ┌───────────────┬─────────────┼─────────────┬───────────────┬─────────────┐
        │ kind:'custom' │ kind:'import'│ kind:'key' │ kind:'local'  │ kind:'oauth'│
        ▼               ▼              ▼             ▼               ▼
  ┌───────────┐  ┌─────────────┐ ┌──────────┐ ┌────────────┐ ┌──────────────┐
  │ Blank     │  │ ImportModal │ │ preset   │ │ self-hosted│ │ OAuthDialog  │
  │ protocol  │  │ clipboard / │ │ pre-fill │ │ pre-fill   │ │ direct mode  │
  │ slots     │  │ file import │ │ from     │ │ localhost  │ │ provider +   │
  │           │  │             │ │ template │ │ :port +    │ │ proxy config │
  │           │  │             │ │          │ │ key conv.  │ │ ▸ sign in    │
  └─────┬─────┘  └──────┬──────┘ └────┬─────┘ └─────┬──────┘ └──────┬───────┘
        │                │             │             │               │
        └────────────────┘             └─────────────┘               │
                 │                            ▼                      ▼
                 │              ┌─────────────────────┐    ┌──────────────────┐
                 │              │  ProviderFormDialog  │    │  token stored on │
                 │              │  (← Back re-opens    │    │  callback; new   │
                 │              │   the picker)        │    │  provider record │
                 │              └──────────┬───────────┘    └──────────────────┘
                 │                         │ submit
                 │                         ▼
                 │              ┌─────────────────────┐
                 │              │  api.addProvider     │  one record; optional
                 │              │                     │  api_base_openai + api_base_anthropic
                 │              └─────────────────────┘
                 ▼
      ┌────────────────────────┐
      │  api.importProvider     │  persists immediately — always mints a
      │  (POST /provider-import)│  fresh UUID per provider, no confirm step
      └──────────┬──────────────┘
                 ▼
      ┌────────────────────────┐
      │  ImportModal result list │  every created provider, each with an
      │  (replaces close+toast) │  inline Edit → useProviderEditDialog
      └────────────────────────┘
```

Every surface renders this picker → route sequence through the same pair:
`useProviderDialog` (owns all flow state and routes every `ConnectSelection`
kind — form, OAuth, paste & detect, import) plus `ConnectAIDialogs` (renders
the complete downstream dialog stack in one component). Surfaces never wire
individual kinds themselves, so no entry point can drift to a subset:

- `CredentialPage.tsx` — full credential management (plus a page-local
  OAuthDialog used only for reauthorizing an existing provider)
- `TemplatePage.tsx` — rule pages' in-place "Connect AI" toolbar action
- `UseClaudeCodePage` / `UseCodexPage` / `UseOpenCodePage` / `UseVSCodePage` —
  scenario "Use …" pages
- `Onboarding.tsx` — renders `ProviderListContent` inline as page content and
  passes `inline` to `ConnectAIDialogs` (no picker dialog, no "← Back to
  picker" in the form). The old separate "Paste & detect" tab is gone; paste
  is a picker card here like everywhere else.

### Import — no confirm step, edit-after instead

Import intentionally does **not** route through `ProviderFormDialog` before
persisting — see `.sdlc/docs/provider-import-confirm-flow-20260819.spec.md`
for why a parse-then-confirm step was considered and dropped: every imported
provider always gets a freshly minted UUID (no reuse-on-conflict branch), so
there's no ambiguous default left to gate behind a preview. Instead,
`ImportModal` stays open after a successful import and shows the created
providers as a list; each row's Edit button opens the same
`useProviderEditDialog` flow `CredentialPage` uses for any other provider —
reusing the existing edit path instead of inventing a pre-create draft state.

---

## Step 2 — API key form

Layout top → bottom:

1. **Protocols** — independent OpenAI / Anthropic URL slots; at least one enabled URL is required
2. **API Key** — password field with show/hide toggle
3. **No API Key Required** — checkbox tied to the key field; self-hosted templates may keep the key optional but editable
4. **Proxy URL** — optional; can use the global quick proxy
5. **Advanced accordion** — collapsed by default in add mode, auto-expanded in edit mode; contains provider name and custom User-Agent

When opened from the picker, the form shows a **← Back** button (bottom-left) that
closes the form and re-opens the picker. "Test Connection" and the submit button stay
grouped on the bottom-right.

![Form — add mode](images/connect-ai-form-add.png)

![Form — Advanced expanded](images/connect-ai-form-advanced.png)

The dialog is capped at `88vh`. The content area scrolls independently; action buttons are always pinned at the bottom.

### Self-hosted provider pre-fill

Self-hosted cards pre-fill the form based on ecosystem conventions:

| Provider | Default URL | Pre-filled API Key | Notes |
|---|---|---|---|
| Ollama | `http://localhost:11434/v1` | `ollama` | Server ignores auth by default; clients pass this as placeholder |
| LM Studio | `http://localhost:1234/v1` | `lm-studio` | LiteLLM / aider convention |
| LocalAI | `http://localhost:8080/v1` | _(empty)_ | No convention; marked Optional |
| Jan | `http://localhost:1337/v1` | _(empty)_ | No convention; marked Optional |
| vLLM | `http://localhost:8000/v1` | `EMPTY` | Official docs placeholder |
| SGLang | `http://localhost:30000/v1` | `EMPTY` | Official docs placeholder |

All six ship with auth **disabled** by default. Pre-filled keys are client-side
conventions only — the server accepts them (or nothing) when auth is off. Users
running a server with real auth configured can overwrite the field.

The `optionalEditable` prop on `ApiKeyField` keeps the field editable even when
`noKeyRequired` is true (LocalAI / Jan), so users who do configure auth can still
enter their key without unchecking a separate toggle.

---

## Design decisions

| Decision | Rationale |
|---|---|
| "Connect AI" not "Connect Provider" | Friendlier; covers OAuth, API key, and self-hosted under one verb |
| Self-hosted as separate section, not mixed into API key providers | Different auth model (optional/placeholder key, URL is the main config); amber accent distinguishes it visually |
| Static list, no auto-detection | Auto-probing localhost ports adds latency and complexity; users know what they're running |
| Pre-fill default API key per provider | Reduces friction: users with default setup click through without typing; users with real auth just overwrite |
| ← Back button when opened from picker | Users can reconsider provider choice without dismissing the whole flow |
| Back + [Test | Submit] layout via `ml:auto` | Avoids `justifyContent: space-between` + empty placeholder span |
| Header locked in picker | Description + search don't scroll away when the list is long |
| Responsive 1/2/3-column picker grid | Uses one column on mobile, two on small screens, and three on large dialogs to reduce scrolling without adding another mode |
| "No API Key Required" tied to key field | Checkbox placement matches the key field it modifies; self-hosted optional-key cases still leave the token editable |
| Advanced accordion | Proxy, user-agent, name are rarely needed; hiding them shortens the common add-key path |
| Base URL required validation | Blocks submit and shows an inline field error; clears on first keystroke |
| Empty `!` fix in test panel | Splitting an empty `details` string produced a dangling warning icon with no text |
| OAuth direct mode | Picker already chose the provider; OAuthDialog skips its own grid via `autoStartProviderId`, shows provider/proxy configuration, and supports retrying a failed authorization initialization; a missing proxy is asked once before starting, because forgetting it means a provider timeout and a repeated flow |

---

## Key files

| File | Role |
|---|---|
| `frontend/src/features/provider/ConnectProviderDialog.tsx` | Step 1 — unified picker and provider grouping/search |
| `frontend/src/features/provider/ProviderFormDialog.tsx` | Step 2 — API key / custom / protocol-slot form; `onBack` prop for picker navigation |
| `frontend/src/features/provider/OAuthDialog.tsx` | Step 2 — OAuth flow; `autoStartProviderId` for direct mode |
| `frontend/src/pages/CredentialPage.tsx` | Credential-management surface; standard add flow uses `useProviderDialog`, edit flow uses `useProviderEditDialog` |
| `frontend/src/features/provider/useProviderDialog.tsx` | Single source of truth for the add flow: picker state + routing for every `ConnectSelection` kind, form submit, OAuth / paste / import dialog state |
| `frontend/src/features/provider/ConnectAIDialogs.tsx` | Renders the full downstream dialog stack (picker, form, OAuth, paste & detect, import) from the hook's return; `inline` variant for onboarding |
| `frontend/src/features/provider/ImportModal.tsx` | Paste/upload import UI; after a successful import, switches into a result-list view (no separate confirm dialog) |
| `frontend/src/features/provider/useProviderEditDialog.tsx` | Provider-edit dialog + submit logic; reused both by `CredentialPage` row-edit and `ImportModal`'s per-row Edit |
| `frontend/src/features/provider/provider-form-dialog/ApiKeyField.tsx` | Key field; optional editable token state for self-hosted providers |
| `frontend/src/features/provider/provider-form-dialog/ProtocolSlot.tsx` | OpenAI / Anthropic URL slot UI |
| `frontend/src/features/provider/provider-form-dialog/ProxyUrlField.tsx` | Proxy URL and global quick-proxy selector |
| `frontend/src/features/provider/provider-form-dialog/KeyNameField.tsx` | Advanced provider-name field |
| `frontend/src/features/provider/provider-form-dialog/VerificationResultPanel.tsx` | Test result panel; filters empty detail rows |
| `frontend/src/features/provider/provider-form-dialog/probe.ts` | Lightweight probe adapter for "Test Connection" |
| `internal/catalog/providers.json` | Provider templates; self-hosted entries use `region: "self-hosted"` |
