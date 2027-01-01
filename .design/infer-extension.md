# Infer extension: full tingly-infer integration plan

> Status: **MVP re-scoped 2026-12-25 (§0)**; L0 and L1 implemented on the
> local branch, L2 = the §0 MVP, awaiting the user's OK (TEP-3393, issue
> [#3393](https://github.com/tingly-dev/tingly-box/issues/3393); local branch
> `tp/file-tep-issue-for-infer-integra-dfc37d`, no PR).
> Companion to [local-inference.md](./local-inference.md), which stays the
> contract for the request path (protocol mapping, streaming, tools, errors,
> cache identity). This document plans everything around it: how a user finds,
> installs, runs, routes and removes a local model, packaged as an
> independently switchable extension with its own frontend package, the way
> Tingly-Design is.
> Counterpart: tingly-infer main `df239fd` (2026-12-25), which adds the public
> `setup` package (its `.design/setup.md`, `setup/example_test.go`).
>
> Re-checked against TB main `e07f09866` (2026-12-25, after the domain-first
> frontend refactor, `.design/frontend-refactor.md` §5): the frontend is a
> host domain `features/infer` plus the package `@tingly/infer` (§5); backend
> placement (`internal/infer`, `internal/server/module/infer`,
> `/api/v1/infer/...`), `ClientPool`, `ai.Provider`, `usecase.NewRuleUseCase`,
> `module/apierr` and the extension-flag registry are unchanged upstream.

## 0. MVP (decided by the user, 2026-12-25)

> 整体来说我觉得还是简单的，infer 接入后，开关打开，就会多一个全局的
> provider，独立并行于 api oauth，就像 vmodel 那样，在 model select 里，置顶为
> 一类，名称固定为 tingly-infer-llama tingly-infer-mlx。然后内部展开正常模型卡
> 片，只是多一个扩展，就是要先 setup，其他的都是后端实现，普通用户无感。

This supersedes the page-based UX of §1 and §5 for the MVP. Mockups: the
`infer-extension` tingly-design project, boards ⑤–⑧ (`UiModelSelect`,
`UiCardStates`, `UiRuleSelected`, `UiSwitch`).

### 0.1 What the user sees

1. **Switch** (Power-ups / System → Experimental, already in L1): off by
   default. Off: no Infer category, no engine; the builtin providers are
   disabled, so a rule that points at a local model behaves as with any
   disabled provider (its other tiers serve; with none the gateway answers
   400 "no service available"). Turning it back on restores them.
2. **Model Select**: with the switch on, a group **Infer** is pinned first in
   the provider sidebar, above OAuth / API Key / Virtual, with fixed providers
   `tingly-infer-llama` and, only on macOS arm64, `tingly-infer-mlx`. Elsewhere
   mlx is **not shown** (not greyed out: a disabled row invites a click that
   can never work), and on a Mac it lists infer's MLX catalog models (§0.7). The group badge reads "Infer".
3. **Model cards**: the unchanged Model Select card (same size and style as
   every other provider's). An installed model has no extra text and selects
   on click. Any other card uses the card's existing description line for one
   short state: "Not installed", "Installing 40%", "Paused" or
   "Install failed". Clicking it opens a small second dialog instead of
   selecting:
   - *not installed* → "Install {model}?": what installing means and the
     size, a warning when RAM is `insufficient` (an info note when `tight`),
     **Cancel** / **Install**;
   - *installing* → progress bar, bytes, percent, speed, **Pause** / **Hide**;
   - *paused* → **Resume** (continues the download);
   - *failed* → the reason and hint in an alert + **Retry**.
   When the install ends while that dialog is open, the model is selected and
   the dialog closes. Hide (or closing Model Select) keeps installs running; a
   small corner panel shows progress with Pause, and one toast says when a
   model is ready (the first card design put all of this on the card and was
   rejected as too busy and unstable in size).
4. **Routing**: selecting a ready card writes the rule service exactly as for
   any provider (`provider = tingly-infer-llama`, `model = <catalog name>`).
   There is no "Use for…" screen: tiers already give local-first or
   cloud-fallback (T0 local, T1 cloud, or the reverse).

### 0.2 Backend changes for the MVP

| Piece | Change |
|---|---|
| Provider | new `ai.AuthTypeInfer = "infer"` (reserved: `POST /providers` refuses it); two builtin records with fixed UUIDs `infer-llama` (`APIBase infer://llama`) and `infer-mlx` (`infer://mlx`, only when `infer.EngineAvailable`: darwin/arm64 with MLX catalog models), names `tingly-infer-llama` / `tingly-infer-mlx`, `Source builtin`, so not editable or deletable. `server.syncInferProviders` runs at boot and from a new `config.RegisterScenarioFlagHook` when `_global.infer` changes: on creates or enables them, off sets `Enabled=false`, so Model Select (which lists enabled providers) drops the group and existing rules keep their provider id. Replaces L1's single lazily created `Infer` (`infer://local`) provider; the Credentials page and Claude Code's "provider connected" check skip `infer` like `vmodel`. |
| Model list | `config.ResolveProviderModels` answers an Infer provider first with `infer.EngineModels(engine)`: the catalog's chat models (`cpu`/`gpu`/`vision` hardware) for llama, the `mlx` hardware entries for mlx (§0.7); source `infer`, never cached or fetched upstream. |
| Card state | `GET /api/v1/infer/catalog` unchanged: it already carries `installed`, `job`, `ram` per model; the card looks its model up by name. Model Select reads it when an Infer provider's models show and after each install ends. |
| Install | unchanged L1 jobs: `POST /infer/models/{id}/install`, `GET /infer/jobs/{id}/events` (SSE, `?after=`), `GET /infer/jobs` (pick up running jobs after a reload), `GET /infer/jobs/{id}`, `DELETE /infer/jobs/{id}` (pause). A finished install already adds the model to `infer.models`, so it serves at once. |
| Request path | `Provider.IsInfer()` dispatch stays (`Provider.InferEngine()` names the engine); the model comes from the rule. A model that is not configured answers 503 "this local model is not installed" with the hint to install it from Model Select (`infer.ErrNotInstalled`, code `not_installed`). |

**L1 endpoints not used by the MVP UI** stay in code (tested, behind the same
switch) but no screen calls them: `GET /infer/health`, `GET /infer/models`,
`GET /infer/catalog/{id}/plan`, `POST /infer/models/{id}/doctor`,
`PUT /infer/models/{id}/routes` (superseded by plain rules; `inferRoutes`
becomes dead code once the builtin providers land and is removed then),
`DELETE /infer/models/{id}` (uninstall; see open question 2),
`GET/PUT /infer/settings` (dir, mirror, offline, profile stay config.json
fields).

### 0.3 Frontend for the MVP (features layout, no package)

The `@tingly/infer` package was for a page set of its own. The MVP extends
Model Select, which is host code, so the package is **dropped** (it can come
back with the L3 pages). Changes, reusing what exists:

| File | Change |
|---|---|
| `features/model-select/ModelCard.tsx` | unchanged |
| `features/model-select/InferModelCard.tsx` | a plain `ModelCard`; the state goes in its existing `description` line; a click on a model that is not installed opens `InferInstallDialog` instead of selecting |
| `features/model-select/InferInstallDialog.tsx` | the second dialog (`DialogHeader`, `maxWidth="xs"`): confirm with size and RAM note, then progress with Pause / Hide, Resume, Retry with the error; selects the model when its install succeeds |
| `features/model-select/ModelSelectDialog.tsx` | fetches the first tab's models when the dialog opens on it (it used to spin until a tab was clicked; Infer is now first) |
| `features/model-select/ModelsPanel.tsx` | for `auth_type === 'infer'`: `InferModelCard` in the model grid, custom models as `InferCustomModelCard` (§0.6); no recent/new/starred sections or Edit Provider |
| `features/model-select/useProviderGroups.ts`, `AuthTypeBadge.tsx` | `infer` first, labelled "Infer" (also in the dashboard's provider filter) |
| `features/infer/inferApi.ts` | typed `controlRequest` calls: catalog, install, jobs, job, pause; raw `fetch` for the event stream |
| `features/infer/stream.ts`, `jobStore.ts` | one app-wide store, one SSE stream per running job, resume with `?after=`; a dropped stream is not retried from a hidden tab (`whenVisible`), like the app's other periodic reads (`useAutoRefresh`) |
| `features/infer/useInferCatalog.ts` | the catalog by model name, reloaded when an install ends and after a stale return to the tab (`usePageVisibility`); an older response never replaces a newer one |
| `features/infer/InferJobsPanel.tsx` | corner progress panel (Pause / Resume / Retry) and the "installed" toast, lazy in `Layout` while the switch is on |
| `features/powerUps/registry.tsx` | the Infer row opens `/agent` (where models are picked) and no longer closes a page when turned off |

Strings are in the host locales (`infer.*` in `src/i18n/locales/*/app.ts`).
Mocks: `mocks/inferHandlers.ts` (catalog, install, jobs, events, pause, with
one installed, one paused and one failed model) and the builtin
`tingly-infer-llama` in the provider fixtures.

Style follows upstream's tokens, no Infer-specific values: the cards are the
shared `ModelCard` / `CustomModelCard` (their description line is one
`modelCardDescriptionSx` in `model-select/cardStyles.ts`), the dialog uses
`DialogHeader` and `layers.dialog.widths.confirm`, and the corner panel uses
`cardSx` + `elevation.floating`, `layers.toast.inset` and `Z_INDEX.snackbar`
(`.design/card-tokens.md`, `overlay-tokens.md`, `spacing-tokens.md`,
`text-roles.md`). `InferJobsPanel` was moved onto those after upstream's
tokenisation pass (2026-12-30).

### 0.4 Later or out of scope

Moved to L3+ (not in the MVP): the standalone `/infer` page and its nav entry,
the model detail page, the settings drawer (dir, mirror + test, offline,
profile, max loaded), Doctor/Repair, Load/Unload, the Test panel, the
"Use for…" dialog, the install-confirm dialog, the host card, catalog filters
beyond chat models, and manual GGUF files (`path` entries stay config-only).
§1 and §5 below describe that fuller UX and are kept as the L3 reference.

### 0.5 Settled with the user's "lgtm" (2026-12-25)

The user approved §0 ("界面尽量扩展和复用现有的，可控的变更": extend and reuse
the existing UI, keep the change contained). The two open questions took the
recommended, smaller answers: `tingly-infer-mlx` appears only once the catalog
has MLX models; removing a model's files waits for L3 (the endpoint exists).

Loading (asked by the user, kept as is): `max_loaded` stays `0` (no count
limit). Models load on their first request and share one instance; an idle
model unloads after its `keep_alive` (5m, set at install) or earlier when a
load hits memory pressure (least recently released idle model first); a busy
model is never unloaded. When nothing can be unloaded tingly-infer answers
`ErrBusy`, TB returns 429, and failover moves to the rule's next service or
tier.

### 0.6 Custom models (asked by the user, 2026-12-25)

The Infer providers keep Model Select's **Custom Model** card. A typed name is
looked up on this machine only, never downloaded (only catalog models have
pinned digests; the pinned llama.cpp runtime is the one download), in order:

1. a catalog name → shown as that catalog card (install dialog);
2. a model already registered (`infer.models[].id`);
3. a path: an absolute `.gguf` file or folder (`~/` allowed), or a bare name
   under `<infer dir>/models` (`<name>.gguf` or `<name>/`);
4. `org/repo[:selector]` in a Hugging Face cache (`HF_HUB_CACHE`, `HF_HOME/hub`,
   XDG, `~/.cache`): the snapshot `refs/main` names, else the newest. A folder
   must hold one model GGUF (projectors become `mmproj`, later shards of a
   split are skipped); with several, `:<file or quant>` picks one
   (case-insensitive substring, exact file name wins).

`GET /api/v1/infer/locate?model=&engine=` answers `LocateResult` (found,
source, path, error, hint); mlx answers not supported. The card
(`InferCustomModelCard`, a `CustomModelCard` with the new optional
`description`) shows "Not found" and a click explains what to enter instead of
selecting; a found model selects like any other. On the first request
`Service.Chat` adopts it: ensures the llama.cpp runtime, then saves
`{id, path, mmproj, source, keep_alive: 5m}` in `infer.models` (applied with the
pinned runtime verified offline) and serves it. A name that matches nothing
answers 503 `model_not_found` with the hint, so failover moves on. The Add
Custom Model dialog shows the accepted forms for Infer providers.

### 0.7 MLX (tingly-infer #184, 2026-12-25)

MLX was validated on the user's Mac with tingly-infer `v0.2.0`.

**Dependency (since 2026-12-29): `github.com/tingly-dev/tingly-infer v0.3.0`**
(`0174588`), root and `gui/wails3`, its own commit so a later tag is one
`go get`. v0.3.0 removed GoInfer/aikit and is on Go 1.26, so TB's root module,
`go.work` and `gui/wails3` are `go 1.26.0` too. API changes TB followed: the
`CPUOptions` rename (`GPULayers`/`GPUDevice`/`GPUSplit`/`GPUSplitMode` →
`OffloadLayers`/`Devices`/`Split`/`SplitMode`; TB's own config keys
`gpu_layers`, `gpu_device`, `gpu_split`, `gpu_split_mode` are unchanged), and
`Config.Validate` refuses the removed backends (`cpu`, `cuda`, `metal`, ...):
only empty/`auto`/`llama` (llama.cpp) and `mlx` load now; CPU is llama with
`gpu_layers: 0`. Not used yet: exported `infer.ResponseFormat`, `NativeMain`
(Apple TTS), `plan.Fit`, and the per-install Metal runtime switch on Mac
(`setup.Host{}` auto-detects the GPU; old Mac installs move from
`darwin-arm64-cpu` to `darwin-arm64-metal` offline on the next install).
The new per-plan fit verdict (`setup.ModelPlan.Fit`) is not shown on the cards
(MVP frozen); they keep the catalog RAM verdict.

- **Provider**: `tingly-infer-mlx` (`infer://mlx`) exists only on macOS
  arm64 (`EngineAvailable`); elsewhere it is not created or stays disabled.
- **Catalog models**: `EngineModels("mlx")` lists the `hardware: mlx` entries
  (`mlx-qwen2.5-0.5b`, `mlx-qwen3-0.6b`, `mlx-smollm2-135m`). Their cards and
  install dialog are the llama ones; install is the same job
  (`setup.Plan`/`Ensure`, mlx-c runtime included), and `Result.ModelConfig`
  gives the ready MLX config (`Path` = model folder, `Backend: mlx`,
  `Library` = mlx-c).
- **Custom models**: on `tingly-infer-mlx` the Custom Model card takes an
  absolute MLX folder, a folder under `<infer dir>/models`, or an MLX
  `org/repo` in the Hugging Face cache; the folder must hold `config.json`,
  `tokenizer.json` and `model*.safetensors` (no `:selector`). Requests carry
  the provider engine (`infer.WithEngine`, set by the Infer client), so the
  same name on llama is a GGUF lookup. Adopting saves `{backend: mlx, path,
  source}` and ensures the mlx-c runtime.
- **Limits**: TB never sets llama-only options for MLX, and `Apply` checks
  each MLX entry (`checkMLX`): not macOS arm64, `parallel > 1`, `sessions`,
  `prefix_slots`, batching, `mmproj` or `isolation` mark that model with an
  error instead of failing the whole engine. Concurrency is replicas, which
  TB does not expose yet.

**Mac validation (the user's; TB side).** On a Mac with Apple silicon:

1. Check out branch `tp/file-tep-issue-for-infer-integra-dfc37d` and build:
   `task build` (binary in `./build/`).
2. Start with a scratch config: `./build/tingly-box --config-dir /tmp/tb-mlx
   start --no-daemon --port 12580`, open the printed UI URL.
3. Turn Infer on (Power-ups, or `PUT /api/v1/scenario/_global/flag/infer`
   with body `{"value":true}` and the `user_token` as Bearer). Expect two providers in Model Select's Infer
   group: `tingly-infer-llama` and `tingly-infer-mlx`.
4. In a scenario (for example Anthropic) click **New Model** →
   `tingly-infer-mlx` → `mlx-smollm2-135m` (smallest) → **Install**. The
   first install also fetches and builds the mlx-c runtime (watch progress in
   the dialog / corner panel). On success the rule
   `mlx-smollm2-135m → tingly-infer-mlx` is created.
5. Chat through it:
   `curl -s http://127.0.0.1:12580/tingly/anthropic/v1/messages -H
   "Authorization: Bearer <model_token from /tmp/tb-mlx/config.json>" -H
   'content-type: application/json' -H 'anthropic-version: 2023-06-01' -d
   '{"model":"mlx-smollm2-135m","max_tokens":32,"messages":[{"role":"user","content":"Say hi"}]}'`
   → a text reply; streaming (`"stream":true`) should also work.
6. Custom model: with an MLX repo already in `~/.cache/huggingface/hub`
   (e.g. `huggingface-cli download mlx-community/Qwen3-0.6B-4bit`), add it on
   `tingly-infer-mlx` via **Custom Model**; the card shows no "Not found",
   selecting it creates the rule and the first chat loads it.
7. Report: the install log line for the runtime, the time of the first and a
   warm reply, and anything under `GET /api/v1/infer/health` → `models[].error`.

## 1. Goal

A user with no model files and no native libraries opens **Infer**,
sees what fits this machine, clicks Install, watches progress, clicks
"Use for Claude Code" (or any scenario), and the gateway serves that scenario
from the in-process model. Every step is reversible from the same page:
pause, retry, unload, stop routing, uninstall.

Non-goals: datacenter serving, multi-host model placement, fine-tuning, a
model hub browser beyond infer's pinned catalog (manual GGUF paths stay an
advanced option), and any change to tingly-infer from this TEP (gaps in §11).

## 2. The template: how Design is plugged in

| Concern | Design today | Infer (this plan) |
|---|---|---|
| Engine | External Go module `tingly-design/go` (`sdk.Handler`, `sdk.Options`) | External Go module `tingly-infer` (`infer.Manager`, `setup`, `catalog`) |
| TB backend adapter | `internal/server/module/design` (auth cookie, render, agent) + `server_design.go` (`mountDesign`, lazy `sync.OnceValues` open) | `internal/infer` (service) + `internal/server/module/infer` (HTTP adapter) |
| Switch | `_global.design` scenario flag (`constant.ExtensionDesign`, `KnownExtensionBoolFlags`); routes 403 when off; long streams rechecked every second | `_global.infer` (`constant.ExtensionInfer`), same gating and stream recheck |
| Side effects before enable | none (home untouched until enabled) | none: no dirs, no catalog host probe writes, no engine |
| Capabilities | `health.backendCapabilities` drives the UI | `GET /health` → `capabilities` drives the UI |
| Frontend engine | npm `@tingly-dev/tingly-design` (subpaths `/contract`, `/kinds`, `react/portal`) | workspace package `@tingly/infer` (`frontend/packages/infer`), shaped like `@tingly/projects` |
| TB frontend host | domain `features/design/` (`DesignPage`, `EnableDesign`, `client`; public list in `index.ts`), lazy routes in `routes/appRoutes.tsx`, `routes/ExperimentalFeatureGate`, nav in `layout/useActivityItems.tsx`, project store in `services/designProjects` | domain `features/infer/` (route pages + host wiring + public list), same route/gate/nav pattern; the projects pairing (`features/projects/ProjectsRoute.tsx` + `@tingly/projects`) is the model for host shell + package |

Two differences are deliberate:

1. **The frontend package lives in TB's workspace**, not in the engine repo.
   tingly-infer is a Go library with no UI and the user ruled that gateway
   features belong in TB, not in infer; the package shape follows
   `@tingly/projects` (an `embed.ts` entry, a host provider for fetch, routing
   and notifications, its own i18n namespace), so it can move out later without
   touching the host.
2. **No separate session cookie.** Design needs one because its editor loads
   assets and EventSource URLs that cannot carry headers. Infer uses
   TB's normal `Authorization: Bearer` user token on every call and streams
   progress with `fetch` + `ReadableStream`, as `@tingly/projects` already does
   (`packages/projects/src/client/stream.ts`).

## 2.1 Naming: everything is `infer`

Decided by the user (2026-12-25): the extension is called **infer**, after
TB's habit of naming a feature by its engine, and every piece lives under an
`infer` namespace.

| Piece | Name |
|---|---|
| Service package | `internal/infer` (package `infer`) |
| HTTP adapter | `internal/server/module/infer` (imported as `infermodule`) + `internal/server/server_infer.go` |
| Routes | `/api/v1/infer/...` (`/api/v1/infer/models`, `/api/v1/infer/catalog`, `/api/v1/infer/jobs/{id}/events`, …); swagger tag `infer` |
| Global switch | `_global.infer` (`constant.ExtensionInfer = "infer"`, added to `KnownExtensionBoolFlags`); `ExperimentalFeature` value `'infer'` |
| Config section | `infer` in config.json (`Config.Infer`); P1's `local_inference` is read once and rewritten as `infer` |
| Provider | name **Infer**, `api_base` `infer://local`, constant `ai.InferBase`, predicate `Provider.IsInfer()` (P1 `LocalInferenceBase` / `IsLocal` / `typ.NativeInferBase` renamed) |
| Request client | `internal/client/infer_anthropic.go` (`InferEngine`, `inferAnthropicClient`, `ClientPool.SetInferEngine`) |
| Frontend package | `@tingly/infer` in `frontend/packages/infer` (follows `@tingly/<name>`: `ui`, `projects`, `vision`, `mannequin`); i18n namespace `infer`; exports `InferHostProvider` and the pages under `./pages/*` |
| Host domain | `frontend/src/features/infer/` (`InferPage.tsx`, `InferModelPage.tsx`, `InferRoute.tsx`, `inferHost.ts`, `EnableInfer.tsx`, `index.ts` public list); routes `/infer`, `/infer/:id` |
| Power-up flag | `POWER_UP_FLAGS` + `POWER_UPS` row (`constants/powerUpFlags.ts`, `features/powerUps/registry.tsx`), `AuthBootFlags` field |
| Mocks | `frontend/src/mocks/inferHandlers.ts`, listed in `mocks/handlers.ts`, checked by `routes.test.ts` against `openapi.json` |
| UI entry | **Infer** under 智能网关 (subtitle "Local models" / 本地模型 so the purpose is clear at a glance) |
| Tests | `internal/infer/*_test.go`, `internal/server/module/infer/*_test.go`, live `internal/servertest/infer_test.go` |

**Import clash.** The upstream library's package is also `infer`
(`github.com/tingly-dev/tingly-infer`). Inside `internal/infer`, and anywhere
both appear, the upstream import is aliased `tinfer`
(`tinfer "github.com/tingly-dev/tingly-infer"`); TB code outside the package
imports TB's `internal/infer` unaliased, and the adapter module as
`infermodule`. `cli/tingly-box/main.go` uses `tinfer.MaybeRunWorker()`.

## 3. Module boundary

```
TB core (unchanged in shape)                 Extension (new, switchable)
──────────────────────────                   ─────────────────────────────────────
ai.Provider.IsInfer / infer://local          internal/infer                Service: catalog, host,
client.ClientPool infer dispatch  ◀─engine── │                              install jobs, engine lifecycle,
client/infer_anthropic.go (request path)     │                              config, provider/rule sync
protocol.HTTPStatusError                     internal/server/module/infer  routes under /api/v1/infer/...
auth, routing, rules, usage, scenarios       frontend/src/features/infer   host domain: route pages, host wiring
cli main: tinfer.MaybeRunWorker()            frontend/packages/infer       @tingly/infer: the UI itself
config.json `infer` section
```

What stays in TB core and why:

- **Request path** (`client/infer_anthropic.go`, `ClientPool` dispatch,
  `HTTPStatusError`). Requests must keep flowing through auth, rules, usage
  and protocol conversion like any provider; the extension only supplies the
  engine. When the extension is off, the pool returns a typed 503
  "Infer is turned off" instead of a nil engine.
- **Worker entry** (`tinfer.MaybeRunWorker()` first in `main`). Isolation
  workers re-exec the TB binary; this must run before anything else whether or
  not the extension is enabled.
- **Config section** `infer` (persisted by `internal/config`); its
  schema and validation belong to `internal/infer`.

The extension never imports server internals; the module adapter injects
what the service needs through small interfaces (§4.6).

## 4. Backend

### 4.1 Packages after the refactor

| Path | Role |
|---|---|
| `internal/infer/config.go` | `Config` v2 (§4.4), validation, migration from P1 `path` entries |
| `internal/infer/service.go` | `Service`: owns the catalog, detected host, job registry, engine; `Start/Stop`; every mutating method serialized by one mutex |
| `internal/infer/installer.go` | `Installer` interface over `setup` (`Plan`, `Ensure`, `Doctor`, `Remove`) so tests swap a fake; the real one is a 20-line pass-through |
| `internal/infer/jobs.go` | install jobs: one per catalog name, cancel, event ring buffer, terminal state |
| `internal/infer/engine.go` | `Engine` holder: lazily builds `tinfer.Manager`, `Reload` on change, `Status`, `Unload`, `Close`; implements `client.InferEngine` |
| `internal/infer/routes.go` | provider + rule sync ("Use for…") through injected `ProviderStore` / `RuleStore` |
| `internal/infer/errors.go` | error codes + hints (§4.7) |
| `internal/server/module/infer/` | gin handlers + swagger routes; flag gate; stream helper |
| `internal/server/server_infer.go` | builds the service lazily on first enabled request (like `openDesign`), hands its engine to `ClientPool.SetInferEngine`, closes on shutdown |

### 4.2 HTTP API (`/api/v1/infer`, user auth, 403 when the flag is off)

| Method & path | Purpose | Notes |
|---|---|---|
| `GET /health` | host (`GOOS/GOARCH/profile`, total/available RAM, RAM known), install dir and free disk, engine state, `capabilities` (chat, embeddings, vision, speech, image; which runtimes are supported on this host) | cheap, polled by the page header |
| `GET /catalog?hardware=` | every catalog entry with title, license, hardware, total bytes, `ram` (`RAMFit` verdict ok/tight/insufficient/unknown), `recommended` (best `ok` per hardware class), `installed` state | built from `setup.Plan` per entry (no network, no disk writes) + `Doctor` for installed ones |
| `GET /catalog/{id}/plan` (id = catalog name) | full `ModelPlan`: files, runtimes (supported/required/reason/note), warnings | shown in the install confirmation |
| `GET /models` | installed models: catalog name, id, doctor state, runtime state, engine status (`ManagedStatus`: state, leases, last load ms, load error), settings, scenarios routed to it | the main list |
| `POST /models/{id}/install` (id = catalog name) `{id?}`; profile, mirror and offline come from Settings | starts or joins the job → `202 {job}` | idempotent: an existing running job for that name is returned |
| `GET /jobs/{id}` | job snapshot | |
| `GET /jobs/{id}/events?after=` | `text/event-stream`: `progress` events, then one `done` | replays the ring buffer from `after` so a reload or second tab resumes |
| `DELETE /jobs/{id}` | cancel (= pause) | partial downloads are kept; Install again resumes via Range |
| `POST /models/{id}/doctor` | offline re-verify; optional `{repair:true}` re-runs `Ensure` | |
| `POST /models/{id}/load` · `POST /models/{id}/unload` | warm or free memory | load: see gap G1 |
| `PATCH /models/{id}` | lifecycle settings: `preload`, `keep_alive`, `context`, `parallel`, `isolation`, policy limits | applied with `Manager.Reload` |
| `POST /models/{id}/test` `{prompt}` | streams a short reply through the same `localAnthropicClient` the gateway uses | the page's Test panel |
| `PUT /models/{id}/routes` `{scenarios: [...]}` | "Use for…": create/update the local provider and one rule per scenario; empty list removes them | §4.5 |
| `DELETE /models/{id}?keep_files=` | stop routing, unload, `setup.Remove`, drop config entry | refuses with `in_use` while a job runs or leases > 0 unless `force` |
| `GET/PUT /settings` | install dir, HF endpoint/mirror, offline, profile (cpu/metal/amd/cuda), `max_loaded`, download concurrency | profile change marks models "needs runtime" and offers re-Ensure |

All routes are declared through `swagger.RouteGroup` so `task codegen`
emits types; the stream endpoint is documented but called with raw `fetch`.

### 4.3 Install jobs and progress

- `Service.Install` resolves the plan, creates a job (`id`, `name`, `state`
  queued/running/succeeded/failed/canceled, `bytes_done/total`,
  `files[]`, `runtimes[]`, `error`), and runs `setup.Ensure` on a goroutine
  with a context the job owns. Concurrency: one job per catalog name
  (singleflight); up to 2 jobs at once overall (bandwidth/UX), more queue.
  `setup` already file-locks runtimes and archives across processes, so two
  TB instances on one machine are safe.
- `setup.Event` → job event `{seq, stage, action, file, done, total,
  from_cache, message}`. The job aggregates overall bytes from the plan's
  file sizes (infer gives per-file `Done/Total`), throttles to ~10 events/s
  per subscriber, and keeps the last 256 events for replay.
- On success: `res.ModelConfig(id)` → TB lifecycle defaults (keep-alive 5 m,
  preload off, context from catalog default) → append to config → engine
  `Reload` → provider model list refreshes. The `done` event carries the new
  model so the UI can offer "Use for…" and "Test" immediately.
- Cancel cancels the context; `Ensure` keeps resumable partials. Server
  shutdown cancels all jobs the same way; jobs are not persisted — the next
  Install resumes from disk, which is what the user sees anyway.

### 4.4 Configuration (config.json `infer`, v2)

```json
{
  "infer": {
    "dir": "",              // empty → <TB config dir>/infer (§10.4)
    "endpoint": "",         // HF mirror; empty → HF_ENDPOINT
    "offline": false,
    "profile": "",          // empty → detected
    "max_loaded": 1,
    "models": [
      { "id": "qwen2.5-0.5b", "catalog": "qwen2.5-0.5b", "keep_alive": "5m", "context": 4096 },
      { "id": "my-gguf", "path": "/abs/model.gguf", "library": "/abs/lib" }   // advanced, P1 form
    ]
  }
}
```

- A `catalog` entry stores only the short name and overrides; paths are
  derived at start with `setup.Plan` + `setup.Ensure(Offline: true)`, which
  verifies digests and touches no network. A missing/broken file marks that
  model `needs_repair` in `/models` and leaves the others serving — startup
  never blocks on a download.
- A `path` entry (P1 form) keeps working unchanged and shows as "Manual" in
  the UI without install/uninstall actions.
- Writes go through `config.Save` under the service mutex; the engine is
  reloaded only after the write succeeds.

### 4.5 Provider and rules

- One provider, **Infer** (`api_base: infer://local`, `api_style:
  anthropic`, `source: builtin`), created on the first successful install and
  deleted with the last model. Its model list is the engine's `IDs()`.
- "Use for…" writes rules through `usecase.NewRuleUseCase` (the path the
  routing UI uses): scenario → model alias = local model id, provider = Local
  models. It never replaces an existing rule silently: if a scenario already
  routes elsewhere, the dialog shows the current target and asks. The UI also
  offers "Add as fallback" when the existing rule supports multiple services.
- Uninstall removes only rules this extension created (tagged with the
  provider id); user-edited rules pointing at a removed model are left and
  flagged by the existing rule health checks.

### 4.6 Lifecycle, hot reload, enable/disable

- **Flag plumbing**: `constant.ExtensionInfer` + `KnownExtensionBoolFlags`
  entry (`internal/constant/flag.go`), an `AuthBootFlags` field and
  `bootFlags()` (`internal/server/server_webui_api.go`), then `task codegen`;
  `TestAuthBootFlagsCoverEveryExtensionFlag` enforces it (`.design/power-ups.md`).
- **Enable** (flag on): the first request builds the `Service` (resolve dir,
  detect host, load config, build engine if any models). No downloads happen
  until the user clicks Install.
- **Hot reload**: install, uninstall, settings and profile changes call
  `infer.Manager.Reload(ctx, configs, maxLoaded)`; idle models swap, models
  with leases drain first (infer's reload policy). `ClientPool` holds a
  the `Service` itself (`SetInferEngine(svc)`): one long-lived object that
  swaps models inside, so no pool rebuild is needed.
- **Disable** (flag off): unload all models and close the manager; files,
  config and provider stay; local requests get 503 with a "turn Infer
  on" hint; the UI shows the in-place enable card (like `EnableDesign`).
- **Shutdown**: cancel jobs, `Manager.Close()`.
- Injected dependencies (`module/infer` → service):
  `ConfigStore` (load/save section), `ProviderStore`, `RuleStore`,
  `Flag func() bool`, `Logger`. No gin types in `internal/infer`.

### 4.7 Errors (code → HTTP → hint shown by the UI)

| Code | From | HTTP | Hint |
|---|---|---|---|
| `offline` | `setup.ErrOffline` | 409 | "Not in cache and downloads are off. Turn off offline or set a mirror." |
| `network` | dial/TLS/HTTP errors from Ensure | 502 | "Could not reach Hugging Face. Set a mirror (e.g. hf-mirror.com) in Settings." |
| `digest_mismatch` / `size_mismatch` | `setup.Err*` | 409 | "A file on disk doesn't match the pinned model. Move it away and retry." — never overwritten automatically |
| `unsupported_platform` | `RuntimePlan.Supported=false`, required | 422 | shows `Reason`/`Note` |
| `insufficient_ram` | `RAMFit` | warning only (install allowed after confirm) | "Needs ~N GiB, you have M." |
| `disk_full` | free disk < remaining bytes (gap G3) | 507 | free-space figure |
| `in_use` | job running / leases > 0 | 409 | "Stop or wait for running requests" |
| `busy` / `overloaded` | `infer.ErrBusy` on the request path | 429/503 | already mapped in P1 |

Error bodies follow TB's `apierr` shape with `code`, `message`, `hint`.

## 5. Frontend (L3 reference; the MVP is §0.3)

Upstream moved to a domain-first layout (`.design/frontend-refactor.md` §5,
2026-12-25): `src/pages/` is gone, every domain owns `features/<domain>/`
with a public-module list in `index.ts`, shared layers never import a domain,
and workspace packages import each other only by name through `exports`.
Infer follows the projects pairing: **a host domain `features/infer` plus the
package `@tingly/infer`**. The package holds the UI and its client; the
domain holds only what touches the host (routes, auth'd transport, nav,
flags, other domains).

### 5.1 Host domain `features/infer/`

| File | Role |
|---|---|
| `index.ts` | `export const publicModules = ['EnableInfer', 'InferNav', 'InferProviderCard'] as const;` — the files nav, power-ups and Credentials may import (`scripts/check-feature-boundaries.mjs`) |
| `InferRoute.tsx` | host shell: `<InferHostProvider host={inferHost}>`; loaded next to each page like `features/projects/ProjectsRoute.tsx` |
| `inferHost.ts` | the host object: `request` (wraps `controlFetch` from `services/openapi.ts`, so auth, coalescing and `ApiError` are TB's), `stream` (raw `fetch` with the same auth for `text/event-stream`), `navigate`, `notify` (`useNotify`), `scenarios` (from `features/scenario/scenarioRegistry`), `language` |
| `InferPage.tsx`, `InferModelPage.tsx` | route entries (`*Page.tsx`), each `<InferRoute><Page /></InferRoute>` with the package page lazily imported |
| `EnableInfer.tsx` | in-place enable card (like `features/design/EnableDesign`), public so the nav and deep links can show it |
| `InferNav.tsx` | the nav row (job badge while an install runs); a widget, not a page, so `layout/` may import it eagerly without pulling a page chunk |
| `InferProviderCard.tsx` | what `features/credential` renders for the Infer provider instead of the generic edit form (links to `/infer`) |

Route table: `routes/appRoutes.tsx` adds `lazy(() => import('@/features/infer/InferPage'))`
and `InferModelPage` under `routes/ExperimentalFeatureGate feature="infer"`
(add `'infer'` to its feature union and parser). Nav: `layout/useActivityItems.tsx`
/ `layout/GatewayGroups.tsx` (智能网关 group, next to Credentials; §10.2). Flag:
`constants/powerUpFlags.ts` `POWER_UP_FLAGS` + `features/powerUps/registry.tsx`
row + en/zh/ru strings, per `.design/power-ups.md` "Adding a power-up flag"
(the registry test fails until the Go flag and boot field exist). Mocks:
`src/mocks/inferHandlers.ts` for every `/api/v1/infer/...` route, so mock mode
and `ui-preview` screenshots work; `routes.test.ts` checks them against
`openapi.json`.

### 5.2 Package `@tingly/infer` (`frontend/packages/infer`)

```
src/
  embed.ts                 InferHostProvider, InferHost type (the package root)
  host/InferHost.tsx       context the host fills: request, stream, navigate, notify, scenarios
  client/                  types for /api/v1/infer/* (gen:api from TB's openapi.json) + stream.ts
  state/                   useHealth, useCatalog, useModels, useJob (poll + shared stream, reconnect with after=)
  pages/InferPage.tsx      Discover + Installed in one page
  pages/InferModelPage.tsx one model: status, settings, routes, test, uninstall
  components/              CatalogCard, RamFitBadge, InstallDialog, InstallProgress, JobToast,
                           UseForDialog, TestChatPanel, ModelStatusChip, MemoryBar,
                           SettingsDrawer, ErrorHint
  i18n/{en,zh,ru}.ts       namespace `infer`
```

- `package.json` mirrors `@tingly/projects`: `exports` `.` (`embed.ts`),
  `./locales/{en,zh,ru}`, `./pages/*`; scripts `typecheck`, `lint`, `test`,
  `gen:api` (`openapi-typescript ../../../openapi.json`, kept to the infer
  paths). Private, `0.1.0`, versions with TB.
- Package rules (checked by `scripts/check-import-paths.mjs`): relative imports
  inside, never its own name, never the host's `@/`; `@tingly/ui` by name for
  MUI theme, icons (`tablerMui`), `PageLayout`, `PageHeader`, `EmptyState`,
  `ConfirmDialog`, `useCopyFeedback`. Colours and sizes from the theme
  (`scripts/check-style-literals.mjs`).
- Each page is its own chunk (`./pages/*`, like `routes/routeChunks.ts` does
  for projects); nothing from the package is reachable from `Layout`/`App`
  except through `InferNav`, which stays tiny. Pollers stop when
  `document.visibilityState` is hidden.

### 5.3 Flow and states

1. **Off**: page shows `EnableInfer` (title, one line, Enable). No
   modal, deep links land here.
2. **Empty (enabled, nothing installed)**: host card (CPU/GPU profile, RAM,
   free disk) and a "Recommended for this computer" row: the best `ok` chat
   model (e.g. `qwen3-4b` on 16 GB, `qwen2.5-0.5b` on small hosts) with one
   primary **Install** button; the full catalog below, filterable by
   Chat / Embedding / Vision / Speech / Image, each card with size, license
   and a `RamFitBadge` (insufficient cards are dimmed, still installable after
   a confirm).
3. **Install**: `InstallDialog` shows files, total size, runtime (and why it is
   skipped/unsupported), RAM verdict, install dir; one click to start. Progress
   renders inline in the card (bytes, speed, ETA, current file, runtime step)
   and as a `JobToast` that survives navigation; actions Pause (cancel) /
   Resume (install again) / Retry; errors render `ErrorHint` with the action
   button for that code (open Settings → mirror, turn off offline, …).
4. **Done**: the card turns into "Installed" with **Use for…** (scenario
   multi-select with current targets shown, `UseForDialog`) and **Test**
   (`TestChatPanel`: one prompt, streamed reply, tokens/s and load time).
5. **Installed list / ModelPage**: status chip (unloaded / loading / ready /
   busy / failed with `load_error`), memory and leases, Load/Unload, routes
   (scenarios), lifecycle settings (keep-alive, context, preload, isolation)
   with sensible presets, Doctor/Repair, Uninstall (confirm lists the rules
   that will be removed and the bytes freed).
6. **Settings drawer**: install dir (read-only path + "open folder" on
   desktop), HF mirror with a test button, offline toggle, profile, max loaded
   models, download concurrency.

State: server is the source of truth; `useModels`/`useHealth` poll every 5 s
while the page is visible and refetch on job `done`; one stream per running
job, shared across components; reconnect with `after=<last seq>`.

### 5.4 UX checks (per `.design/ux-principles.md`)

One primary action per state; every destructive action names what it removes;
no blocking modal for progress; offline and mirror failures always come with
the fix; nothing auto-routes traffic to a local model without the user saying
"Use for…".

## 6. Mapping the P1 code

| P1 (commit `9ba996551`) | Becomes |
|---|---|
| `internal/localinfer/` (`localinfer.go`: `Config`, `ModelConfig`, `New`) | moves to `internal/infer/`; split into `config.go` (v2 + P1 `path` form), `engine.go` (manager holder with `Reload`); `New` replaced by `Service`; upstream import aliased `tinfer` |
| `config.Config.LocalInference` (`local_inference`) | `config.Config.Infer` (`infer`); old key read once and migrated |
| `internal/client/local_anthropic.go` (`LocalEngine`, `localAnthropicClient`, `localOpenAIClient`, `localStreamDecoder`, `localUpstreamError`) | renamed `infer_anthropic.go` (`InferEngine`, `inferAnthropicClient`, …); same request path, plus the "extension off" 503 and later Prefix/Identity wiring from local-inference.md §5 |
| `client.ClientPool.SetLocalInference(engine, err)` | `SetInferEngine(InferEngine)`, given the long-lived `*infer.Service`, so reloads/disable need no pool rebuild (done in L0) |
| `ai.LocalInferenceBase`, `Provider.IsLocal`, `typ.NativeInferBase` | `ai.InferBase` (`infer://local`), `Provider.IsInfer`; `typ.NativeInferBase` dropped (one constant) |
| `protocol.HTTPStatusError` | stays (generic) |
| `server.go` builds manager at startup | moves to `server_infer.go`, lazy and flag-gated |
| `cli/tingly-box/main.go` `infer.MaybeRunWorker()` | stays, as `tinfer.MaybeRunWorker()` |
| `internal/client/local_anthropic_test.go`, `servertest/local_inference_test.go` | renamed `infer_anthropic_test.go`, `infer_test.go`; the live test stays the gateway test, a second one drives `/api/v1/infer/...` end to end |
| `go.mod` replace → `./infer` symlink | replaced by the published module: root and `gui/wails3` require `github.com/tingly-dev/tingly-infer v0.1.0` (`df239fd`, the same tree as the snapshot the branch was built against); no `replace`, symlink or `/infer` ignore entry |

### 6.1 L0 status (2026-12-25, local branch)

Done: `internal/infer` (`Config` v2 with `catalog` or `path` per model,
`Validate`, option layering over what setup resolved; `Service` with
`Apply`/`Start`/`States`/`Chat`/`IDs`/`Close`, models reloaded in place,
`SetupResolver` resolving catalog models with `setup.Plan` +
`setup.Ensure(Offline)`, a failing model reported and left out);
`client/infer_anthropic.go` (`InferEngine`, `inferAnthropicClient`, …);
`ClientPool.SetInferEngine`; `ai.InferBase` / `Provider.IsInfer`
(`typ.NativeInferBase` removed); config `infer` with `local_inference` moved
on load and dropped on save (`retiredConfigKeys`); `server_infer.go`;
`tinfer` alias in `main`; `gui/wails3/go.mod` gets the same local `replace`.
Still as P1: the service starts when `infer.models` is non-empty (the
`_global.infer` gate arrives with the API in L1, since adding the flag also
needs the frontend power-up row).

### 6.3 L2 status: the §0 MVP (2026-12-25, local branch)

Done as §0.2/§0.3 describe. Checked on a real server with a fresh config and
the pinned-revision HF cache: switch on → `tingly-infer-llama` (`infer`,
builtin) appears first in Model Select with 12 catalog chat models; the
`qwen2.5-0.5b` card reads "Not installed" → click → "Install qwen2.5-0.5b?"
→ Install (progress in the dialog and the corner panel) → on success the
dialog closed and the rule `qwen2.5-0.5b → tingly-infer-llama/qwen2.5-0.5b`
was created on `anthropic`; `POST /tingly/anthropic/v1/messages` answered
`1 2 3`. Switch off disables the
provider (rule answers 400 "no service available"), on re-enables it (200),
and both survive a restart. Fixed on the way: Model Select opened on its
first provider without fetching its models when nothing was selected or used
before (now fetched), which a fresh install with Infer on hits first.

### 6.2 L1 status (2026-12-25, local branch)

Done, and checked end to end on a real server with Qwen2.5-0.5B (install from
a local HF cache, llama.cpp `b13368` downloaded, served through the gateway):

- Switch: `constant.ExtensionInfer`, `AuthBootFlags.Infer`, power-up row
  (`POWER_UP_FLAGS`, `POWER_UPS`, en/zh/ru `enableInfer`; its page `/infer`
  arrives in L2). Off: every `/api/v1/infer/...` route is 403 and Infer
  requests get 503 with the hint; on again: the engine reopens on first use.
  With the switch off at boot, configured models are not opened (logged).
- `internal/infer`: `Installer` over setup (`SetupInstaller`), catalog view
  with RAM fit and a recommendation (largest `ok` chat model, else the catalog
  default), `Plan`, install jobs (one per catalog name, joined while running,
  two at a time, progress throttled to 10/s, 256-event replay, cancel =
  pause), `Models` with engine status and scenarios, `SetRoutes`, `Uninstall`
  (routes, config, files unless `keep_files`, provider with the last model),
  `Doctor`, `Settings`; errors as `APIError{code, message, hint}` (§4.7).
  API types carry an `Infer` prefix where the bare name would collide in the
  OpenAPI schema (`InferModel`, `InferSettings`, `InferJob`, …).
- `module/infer`: the §4.2 routes except load/unload/test/PATCH (L3), the
  event stream (`id:` = seq, `?after=`), status mapping.
- Route sync (`server_infer.go` `inferRoutes`): the Infer provider is found by
  `infer://local` or created (`source: builtin`); "Use for…" writes one rule
  per scenario for request model = model id (or `request_model`), refuses a
  rule that routes elsewhere unless `fallback` (then the model joins behind
  it, next tier), and removing touches only the Infer provider's entries
  (a rule left empty is deleted).
- Not yet: free-disk check (G3), job persistence across restarts, the
  frontend (L2).

## 7. Phases, milestones, acceptance

| Phase | Scope | Accept when |
|---|---|---|
| **L0 rename + refactor** | `internal/localinfer` → `internal/infer`, all P1 names → infer (§2.1), Service/engine/config v2 with `local_inference` migration, `SetInferEngine`, lazy start, `ExtensionInfer`; P1 behaviour unchanged | P1 unit + live tests pass; `CGO_ENABLED=0 go build ./...`; enabling with an empty config creates nothing on disk |
| **L1 backend API** | catalog/plan/health, install jobs + stream, cancel/resume, doctor, uninstall, provider+rule sync, errors | fake-Hub tests (below) green; live: install `smollm2-135m` from a clean dir via curl, test, Use for `anthropic`, uninstall |
| **L2 MVP (§0)** | builtin `tingly-infer-llama` / `tingly-infer-mlx` providers, Infer model list, catalog `engine`, `not_installed` 503; Model Select Infer group + `InferModelCard` + corner progress panel, mocks, en/zh/ru | vitest for card states, job store and stream; ui-preview of every card state in mock mode; real server: switch on, install `qwen2.5-0.5b` from Model Select, select it for `anthropic`, one chat request |
| **L3 operate** | the §5 pages: `/infer` page, ModelPage status/memory/load/unload, lifecycle settings, Settings drawer (mirror/offline/profile/dir), doctor/repair, Test, uninstall UI | reload under load keeps in-flight requests; profile switch re-Ensures runtime |
| **L4 capabilities** | embeddings → OpenAI `/embeddings`; vision/audio blocks; speech & image through existing TB image/audio surfaces; Prefix/Identity cache wiring | per-capability live tests with catalog fixtures |
| **L5 ship** | published infer module version, CI on Go 1.26, third-party notices, desktop (Wails) build check, user docs | CI green; release build no-CGO on linux/darwin/windows |

## 8. Test plan

- **Backend unit** (`internal/infer`): fake `Installer` for job state
  machine (queued→running→succeeded/failed/canceled, singleflight, cancel,
  replay `after`), config v2 + migration, error mapping table; real `setup`
  against infer's in-memory Hub (`hubtest` is internal to infer, so TB uses an
  `httptest` server serving the same HF URL layout + a test catalog via
  `setup.PlanFromCatalog`) for download, resume after cancel, offline hit/miss,
  digest mismatch never overwrites.
- **Module** (`module/infer`): flag off → 403 on every route and
  running streams closed within 1 s; auth required; swagger routes registered.
- **Routes sync**: rule creation, conflict response, uninstall removes only
  tagged rules.
- **Frontend**: package vitest for `useJob` stream parsing/reconnect,
  `InstallProgress`, `UseForDialog` conflict path, empty/error states; host:
  `routes.contract.test.tsx` and `ExperimentalFeatureGate` tests for `/infer`,
  `features/powerUps/registry.test.ts` (flag), `mocks/routes.test.ts`
  (`inferHandlers` vs `openapi.json`), `pnpm lint` boundary and import-path
  checks.
- **E2E (gated, `TINGLY_INFER_E2E=1`)**: clean temp dir → install
  `smollm2-135m` (or reuse a warm HF cache) → test chat → Use for scenario →
  gateway request via Anthropic and OpenAI → uninstall → dir clean.

## 9. Security

Requests never choose files: only the catalog name or an operator-written
`path` reaches infer. Install dir is fixed per TB instance; `setup.Remove`
already refuses paths outside it. Endpoint (mirror) is an admin setting, not a
request field. The extension routes require the admin user token; under
custom user auth it stays off, as Design does (single-admin assumption).

## 10. Decisions

All decided by the user (2026-12-25: the name, then "按文档默认" for the rest):

1. **Name**: infer everywhere (§2.1).
2. **Entry placement**: under 智能网关 next to Credentials. A local model is a
   provider the gateway routes to and the next step is always "Use for a
   scenario"; revisit if image/speech workspaces start using Infer directly.
3. **Default**: off behind `_global.infer`, enabled in place from the Infer
   entry or Experimental. The engine and worker re-exec stay out of installs
   that never use local models.
4. **Install dir**: TB's own `<TB config dir>/infer` (removable with TB, no
   writes into another tool's tree). The HF cache is shared, so a model already
   pulled by the CLI does not download twice (pending G4).
5. **After install**: only "Use for…", with "Add as fallback" as one option in
   that dialog. Nothing reroutes traffic unless the user picks it.
6. **Manual GGUF**: config-only (`path` entries, shown as Manual) through L2;
   an "Add local file" page (path + optional runtime) in L3. Manual entries
   skip install/uninstall.

## 11. Infer-side gaps (follow-ups, do not change infer here)

- **G7 MLX catalog**: closed by tingly-infer #184, released in `v0.2.0`:
  `hardware: mlx` entries, `infer.BackendMLX`, setup for MLX (§0.7).

- **G1 explicit load/warm**: `Manager` loads on first request or `Preload`;
  there is no `Load(id)` for a "Load now" button or the Test panel's cold-start
  timing. Workaround: a 1-token chat.
- **G2 aggregate progress**: `setup.Event` is per file; TB sums from the plan.
  An overall bytes/ETA field or file index would remove that bookkeeping.
- **G3 disk check**: `setup.Plan` has no free-space verdict (the CLI doctor
  does); TB needs it before starting a multi-GB download.
- **G4 cache duplication** (checked 2026-12-25): on the same filesystem
  `<Dir>/models/<name>/model.gguf` is a hard link to the HF cache blob (same
  inode), so the weights take disk once and Uninstall frees nothing until the
  cache entry goes too. Across filesystems it is presumably a copy (not
  checked). The UI should say "kept in the Hugging Face cache".
- **G5 catalog metadata for UI**: tags such as "tool use", "thinking",
  context length and a sort/recommendation hint per RAM tier would let TB stop
  hard-coding the recommendation rule.
- **G6 publishing**: done (2026-12-25): `v0.1.0` is public and pinned; the
  symlink + `replace` are gone.
- From local-inference.md §13: exported media block types, Prefix/Identity
  helpers for gateway use.

