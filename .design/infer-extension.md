# Infer extension: full tingly-infer integration plan

> Status: **plan, not implemented** (TEP-3393, issue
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
| Frontend engine | npm `@tingly-dev/tingly-design` (subpaths `/contract`, `/kinds`, `react/portal`) | workspace package `@tingly/infer` (`frontend/packages/infer`) |
| TB frontend host | `pages/design/*`, `features/design/{client,EnableDesign}`, routes in `appRoutes.tsx`, sidebar in `useActivityItems.tsx`, `ExperimentalFeatureGate feature="design"` | `pages/infer/*` thin wrappers, same route/sidebar/gate pattern |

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
| Frontend package | `@tingly/infer` in `frontend/packages/infer`; i18n namespace `infer`; exports `InferHostProvider`, `InferPage`, `InferModelPage`, `EnableInfer` |
| Host pages and routes | `frontend/src/pages/infer/*`; routes `/infer`, `/infer/:id` |
| UI entry | **Infer** (subtitle "Local models" / 本地模型 so the purpose is clear at a glance) |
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
auth, routing, rules, usage, scenarios       frontend/packages/infer       @tingly/infer
cli main: tinfer.MaybeRunWorker()            frontend/src/pages/infer      host wrappers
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
| `GET /catalog/{name}/plan?profile=` | full `ModelPlan`: files, runtimes (supported/required/reason/note), warnings | shown in the install confirmation |
| `GET /models` | installed models: catalog name, id, doctor state, runtime state, engine status (`ManagedStatus`: state, leases, last load ms, load error), settings, scenarios routed to it | the main list |
| `POST /models/{name}/install` `{id?, profile?, endpoint?, offline?}` | starts or joins the job → `202 {job}` | idempotent: an existing running job for that name is returned |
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
    "dir": "",              // empty → <TB config dir>/infer (open question 3)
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

- **Enable** (flag on): the first request builds the `Service` (resolve dir,
  detect host, load config, build engine if any models). No downloads happen
  until the user clicks Install.
- **Hot reload**: install, uninstall, settings and profile changes call
  `infer.Manager.Reload(ctx, configs, maxLoaded)`; idle models swap, models
  with leases drain first (infer's reload policy). `ClientPool` holds a
  `func() InferEngine` from the service, so no pool rebuild is needed.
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

## 5. Frontend

### 5.1 Package `@tingly/infer` (`frontend/packages/infer`)

```
src/
  embed.ts                 exports for the host (below)
  host/InferHost.tsx InferHostProvider: fetch, navigate, notify, scenarios, routes
  client/                  openapi-typescript types for /api/v1/infer + stream.ts
  state/                   useHealth, useCatalog, useModels, useJob (SWR-style polling + stream)
  pages/InferPage.tsx    Discover + Installed in one page
  pages/ModelPage.tsx          one model: status, settings, routes, test, uninstall
  components/ CatalogCard, RamFitBadge, InstallDialog, InstallProgress, JobToast,
              UseForDialog, TestChatPanel, ModelStatusChip, MemoryBar,
              SettingsDrawer, EmptyState, ErrorHint, EnableInfer
  i18n/{en,zh,ru}.ts       namespace `infer`
```

`package.json` mirrors `@tingly/projects` (`exports`: `.`, `./locales/*`,
`./pages/*`; scripts `typecheck`, `lint`, `test`, `gen:api`). MUI and icons
come from `@tingly/ui` per `frontend/CLAUDE.md`. Version `0.1.0`, private;
it versions with TB until the API stabilizes.

### 5.2 Host wiring in TB

- `frontend/src/pages/infer/{InferPage,ModelPage}.tsx`: wrap the
  package pages in `InferHostProvider` with TB's `api` fetch, `useNotify`,
  router and the scenario list.
- Routes `/infer`, `/infer/:id` in `appRoutes.tsx`, lazy, inside
  `ExperimentalFeatureGate feature="infer"` (add the value to the gate
  and `parseExperimentalFeature`).
- Sidebar: an entry under 智能网关 next to Credentials (`useActivityItems.tsx`),
  with a small badge while a job runs; the Credentials page shows the Local
  models provider card linking to the extension instead of a generic edit form.
- Settings → Experimental: the `infer` toggle like Design.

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
| `client.ClientPool.SetLocalInference(engine, err)` | `SetInferEngine(func() InferEngine)` so reloads/disable need no pool rebuild |
| `ai.LocalInferenceBase`, `Provider.IsLocal`, `typ.NativeInferBase` | `ai.InferBase` (`infer://local`), `Provider.IsInfer`; `typ.NativeInferBase` dropped (one constant) |
| `protocol.HTTPStatusError` | stays (generic) |
| `server.go` builds manager at startup | moves to `server_infer.go`, lazy and flag-gated |
| `cli/tingly-box/main.go` `infer.MaybeRunWorker()` | stays, as `tinfer.MaybeRunWorker()` |
| `internal/client/local_anthropic_test.go`, `servertest/local_inference_test.go` | renamed `infer_anthropic_test.go`, `infer_test.go`; the live test stays the gateway test, a second one drives `/api/v1/infer/...` end to end |
| `go.mod` replace → `./infer` symlink | stays until tingly-infer is published; then a pinned version (G6); the root `./infer` symlink is easy to confuse with `internal/infer`, so L0 may move it to `./.deps/tingly-infer` |

## 7. Phases, milestones, acceptance

| Phase | Scope | Accept when |
|---|---|---|
| **L0 rename + refactor** | `internal/localinfer` → `internal/infer`, all P1 names → infer (§2.1), Service/engine/config v2 with `local_inference` migration, `SetInferEngine`, lazy start, `ExtensionInfer`; P1 behaviour unchanged | P1 unit + live tests pass; `CGO_ENABLED=0 go build ./...`; enabling with an empty config creates nothing on disk |
| **L1 backend API** | catalog/plan/health, install jobs + stream, cancel/resume, doctor, uninstall, provider+rule sync, errors | fake-Hub tests (below) green; live: install `smollm2-135m` from a clean dir via curl, test, Use for `anthropic`, uninstall |
| **L2 frontend MVP** | package skeleton, Enable card, Discover/Install/Progress/Use for/Test/Uninstall, host routes + sidebar + gate, en/zh | vitest for components/state; ui-preview screenshots of every state in mock mode; one-click flow works on a real server |
| **L3 operate** | ModelPage status/memory/load/unload, lifecycle settings, Settings drawer (mirror/offline/profile/dir), doctor/repair, job badge | reload under load keeps in-flight requests; profile switch re-Ensures runtime |
| **L4 capabilities** | embeddings → OpenAI `/embeddings`; vision/audio blocks; speech & image through existing TB image/audio surfaces; Prefix/Identity cache wiring | per-capability live tests with catalog fixtures |
| **L5 ship** | published infer module version, CI on Go 1.27, third-party notices, desktop (Wails) build check, user docs | CI green; release build no-CGO on linux/darwin/windows |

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
- **Frontend**: vitest + msw for `useJob` stream parsing/reconnect,
  `InstallProgress`, `UseForDialog` conflict path, empty/error states;
  `routes.contract.test.tsx` and gate tests extended for `/infer`.
- **E2E (gated, `TINGLY_INFER_E2E=1`)**: clean temp dir → install
  `smollm2-135m` (or reuse a warm HF cache) → test chat → Use for scenario →
  gateway request via Anthropic and OpenAI → uninstall → dir clean.

## 9. Security

Requests never choose files: only the catalog name or an operator-written
`path` reaches infer. Install dir is fixed per TB instance; `setup.Remove`
already refuses paths outside it. Endpoint (mirror) is an admin setting, not a
request field. The extension routes require the admin user token; under
custom user auth it stays off, as Design does (single-admin assumption).

## 10. Open questions for the user

Decided: the name (§2.1). Still open, each with the recommendation this plan
assumes until the user decides:

1. **Entry placement**: under 智能网关 next to Credentials, or a top-level
   workspace entry like Design?
   *Recommend:* under 智能网关. A local model is a provider the gateway routes
   to, the user's next step is always "Use for a scenario", and the rail stays
   short; revisit if image/speech workspaces start using Infer directly.
2. **Default on or off**: off behind `_global.infer` like Design, or on?
   *Recommend:* off, enabled in place from the Infer entry or Experimental.
   It costs one click, and the engine plus worker re-exec stay out of every
   install that never uses local models.
3. **Install dir**: TB's own `<TB config dir>/infer` or the standalone
   CLI's `~/.tingly-infer`?
   *Recommend:* TB's own dir (removable with TB, no surprise writes into
   another tool's tree, one TB instance per dir). The HF cache is shared either
   way, so a model already pulled by the CLI does not download twice
   (pending G4); the Settings drawer can point at `~/.tingly-infer` for users
   who want one tree.
4. **Fallback offer after install**: only "Use for…", or also offer to become
   the fallback of the default scenario?
   *Recommend:* only "Use for…", with "Add as fallback" as one option in that
   same dialog. Nothing reroutes traffic unless the user picks it.
5. **Manual GGUF UI**: keep the P1 `path` form only in config.json, or add an
   "Add local file" UI?
   *Recommend:* config only through L2, "Add local file" (path + optional
   runtime) in L3 for users with their own GGUFs; it skips install/uninstall
   and shows as Manual.

## 11. Infer-side gaps (follow-ups, do not change infer here)

- **G1 explicit load/warm**: `Manager` loads on first request or `Preload`;
  there is no `Load(id)` for a "Load now" button or the Test panel's cold-start
  timing. Workaround: a 1-token chat.
- **G2 aggregate progress**: `setup.Event` is per file; TB sums from the plan.
  An overall bytes/ETA field or file index would remove that bookkeeping.
- **G3 disk check**: `setup.Plan` has no free-space verdict (the CLI doctor
  does); TB needs it before starting a multi-GB download.
- **G4 cache duplication**: confirm whether `<Dir>/models/<name>/` copies or
  links the HF cache blob (unverified here); if it copies, Uninstall frees
  only half and the UI must say so, or setup should link.
- **G5 catalog metadata for UI**: tags such as "tool use", "thinking",
  context length and a sort/recommendation hint per RAM tier would let TB stop
  hard-coding the recommendation rule.
- **G6 publishing**: a tagged, fetchable tingly-infer module (or private
  proxy) to drop the symlink + `replace`.
- From local-inference.md §13: exported media block types, Prefix/Identity
  helpers for gateway use.

