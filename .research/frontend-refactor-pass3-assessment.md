# Frontend refactor, third pass: first assessment (2026-12-24)

A quick survey of `origin/main` at `d6368dadd`. It is not an audit. It is a basis for discussion before any code changes. Goals, in the user's words: rationalise the architecture, improve how the code is organised, put modules where they belong, remove duplication, and correct inaccurate descriptions.

It builds on `.design/frontend-refactor.md`, the second pass from 2026-11 (phases 1–3 done, 2c/2d/4/5 open or decided against), and on `.design/refactor-frontend-2026-09.md`, the first pass. A third pass should update that document's inventory and status table. It should not start a parallel plan.

## Size

| Area | Non-test files | Lines | Test files |
|---|---|---|---|
| `src` | 729 | 121.6k | 194 |
| `packages/projects/src` | 255 | 44.3k | 155 |
| `packages/ui/src` | 60 | 4.8k | 16 |
| `packages/vision/src` | 9 | 1.7k | 8 |
| `packages/mannequin/src` | 17 | 2.5k | 2 |

In `src`, `components/` (241 files) is almost as big as `pages/` (259). `features/` has 33 files.

## Findings

### Already settled (don't reopen)
- The `@tingly/ui` shims are gone; pages may not import `@/pages/*` (oxlint); `noUnusedLocals` is on.
- 164 retired i18n key families were removed (#3180). Locale parity and t-key coverage tests exist.
- Model picking is one menu: `src/components/claudeCode/ModelProfileSelect.tsx`, plugged in through `sessionSlots`. Pills are one row: `projects/.../ComposerStrip.tsx` + `pillStyle.ts`. The settings left nav is done.
- `@projects/*` and `@catalog/*` aliases; `projectsApiBoundary.test.tsx`.
- Colours, radii and font sizes come from the theme (strict lint).
- The first-visit bundle is grouped into `vendor` + `app`; each Projects page is its own chunk.

### 1. Architecture and module placement
- **`src/components/` is a catch-all.** About 70 loose top-level files plus 18 domain folders: provider forms, routing graph, logs, OAuth, sharing keys, rule cards, bot, notify, credential. Half of it is domain code ("features"), not shared components. The `features/` folder exists (#2671) but holds only shared state. Proposal: `components/` = cross-domain UI only; domain UI goes to `features/<domain>/` (provider, routing, logs, credential, bot…).
- **Page-to-page library:** `pages/scenario/{components,hooks}` (`TemplatePage`, `useRuleManagement`, …) is still imported by `pages/image`, `pages/mcp` and `src/mocks/image` (7 files). This is §3.3 of the old plan, still open.
- **Top-level page files without a folder:** `DashboardPage`, `HubPage`, `Login`, `LogsPage`, `ModelTestPage`, `QuotaHistoryPage`, `RetiredRecordingsPage`.
- **Leftover shim:** `src/components/SearchField.tsx` re-exports `@tingly/ui`.
- **Long relative imports:** 52 hits of `../../../`, 34 of them in `pages/image`, all pointing at `features/image/*` → use `@/features/...`. Small.

### 2. Duplication
- **Model selection still has two families beside the unified menu:**
  - Projects: `ModelPicker.tsx` (126 lines), used by `Composer`, `ConversationPane` and `ThreadSettingsPickers`, plus `EffortPicker`, `PermissionModeSelect` and `AutoAnswerSelect`. These are four near-identical menu pickers.
  - Host: the card dialog `ModelSelectDialog` (306) inside `ModelPickerDialog`, reached through four different glue layers: `useModelSelectDialog` (386), `ImageModelPicker` (226), `bench/TargetPicker`, `ModelListDialog`.
- **Copy:** about 35 files use a raw `ContentCopy` icon instead of `CopyIconButton`/`useCopyFeedback`. Examples: `ApiKeyTable`, `OAuthTable`, `ProviderExportButton`, `PairingCodePanel`.
- **Pills/chips:** 53 files have `radius.pill`/`999`. Six use `pillStyle`; the rest hand-roll it.
- **Dialogs:** projects' `RenameDialog`/`TextEditDialog` overlap with ui's `CustomValueDialog`. There are local empty-state helpers beside `EmptyState`.
- **Still open from the old plan:**
  - D6 `FieldRow` in the QuickConfigs.
  - D7 IndexedDB helpers.
  - D8 localStorage readers.
  - D9 `formatTokens`/`formatDuration` in projects.
  - D11 snippet builders (three or four of them).
  - D15 `ApiKeyTable` vs `OAuthTable`, and `SystemLogViewer` vs `AILogViewer`.

### 3. Data fetching and state
- **Layers:**
  - `controlApi`/`getControlApiClient`: typed openapi-fetch, 29 files.
  - `fetchUIAPI`: `Promise<any>`, 9 files.
  - `rawControlCall`.
  - Raw `fetch` in `modelApi.ts`, `botApi.ts`, `AuthContext.tsx:132` (root-relative, skips `getApiBaseUrl`), `useAppliedPrefs`, `useDebouncedPreview`.
  - Projects has its own openapi-fetch client and schema.
- **Four error contracts:** `{success,error}`, thrown `Error` with status/body, `ApiError`, and per-site handling.
- **State:** the host uses 14 contexts plus `useEffect`/`useState` and `setInterval` polling (17 files, not all gated on visibility). Projects uses `useSyncExternalStore` stores plus SSE. There is no react-query. Two patterns can coexist by package; what matters is one client and one error contract per side.

### 4. Very large files (beyond about 900 lines)
- **Mock fixtures:**
  - `mocks/handlers.ts`: 5,021 lines, 170 routes.
  - `mocks/projectsHandlers.ts`: 1,543 lines.
- **Projects:**
  - `ProjectSettingsDialog.tsx`: 1,934.
  - `transcript/Transcript.tsx`: 1,559.
  - `ThreadPanel.tsx`: 1,122.
  - `ProjectPage.tsx`: 1,033.
  - `Composer.tsx`: 917.
- **Host:**
  - `ImageSliceDialog.tsx`: 1,433.
  - `ClaudeCodeQuickConfig.tsx`: 1,372.
  - `ImageGenPlaygroundCard.tsx`: 1,329.
  - `SketchCanvasDialog.tsx`: 963.
  - `PolicyEditorDialog.tsx`: 904.

### 5. The `@tingly/projects` boundary
- **Direction is clean:** projects never imports `@/`. The host injects through `ProjectsHostProvider` (fetch, paths, events, notify, session slots, `im`). The host imports only package exports, apart from tests.
- **Leaks:**
  - `embed.ts` exports styling internals (`composerPickerMenuProps`, `composerPickerLabelSx`, `TailText`, `ControlTooltip`, `Fact`/`RailCard`) so the host can build `ModelProfileSelect`. Either move these to `@tingly/ui` as real primitives or keep the picker inside projects behind a slot.
  - The host fetch is set twice: module-level `setApiFetch` and `ProjectsHost.fetch`.
  - `ImBot`/`ImChat` types in projects overlap with `botApi`/`imbotApi` types.
  - There are two generated schemas, so profile types are duplicated.
- **Decided against in pass 2 (phase 5):** trimming `embed.ts`. That is an owner call.

### 6. Dead code and inaccurate descriptions
- **Unused exports:** a word-count heuristic finds about 80 exports with no reference besides their definition. They are mostly `@tingly/ui` and projects icon re-exports and `BrandIcons` entries, plus `components/nodes/*` (`PriorityTierNode`, `ProviderNode`, `ConnectionLine`, …), `services/api.ts` `api` and `getServiceProviderOptions`.
- **Files with no importer:** `components/nodes/CCProfileNode.tsx`, `packages/projects/.../workdir/WorkdirCard.tsx`.
- **Tooling gap:** there is no `knip` (pass 2 deferred it). A proper import-graph tool would make this reproducible.
- **Inaccurate descriptions:**
  - `frontend/README.md` is still the stock Vite template and talks about ESLint, which was removed.
  - The `.design/frontend-refactor.md` status table is stale: phase 4 (i18n) landed as #3180.
  - Per-file header comments were not audited. Correcting stale comments and naming is best done while moving each file, not as one pass.

### 7. Tests, mocks, bundle
- **Test traps** (memory `frontend-test-traps`): "Denied ID" with symlinked `node_modules`, two copies of `@tingly/ui`, host load. File moves increase exposure: run each move PR with a fresh `pnpm install --frozen-lockfile`.
- **Flaky tests:** `LazyTree.test.tsx` and `Library.test.tsx` were reported flaky but were not reproduced in this pass. `Library.test.tsx` has 23 `waitFor`/timer uses. Needs a repeat run (`--repeat`/`-cpu`-style loop) before fixing.
- **Mock drift:** no test checks that `mocks/handlers.ts` routes or response shapes match `openapi.json`. The mocks are typed loosely. A contract test (each mock route exists in `paths`, and bodies satisfy schema types) would stop drift. Splitting `handlers.ts` per domain makes it reviewable.
- **Bundle:** the measurement scripts exist (`measure-data-loading`, `measure-first-visit`). Any move must keep `dist/index.html` modulepreload unchanged. Pass 2 used that as its no-regression check.

## Proposed workstreams

Ranked by value and risk.

1. **Directory architecture**
   - Goal: settle `components/` versus `features/` versus `pages/`, then move domain code and the scenario page library.
   - Rules: write an ADR section in `.design/frontend-refactor.md`, then make the moves mechanically (resolver codemod) with no UI change. Check typecheck, tests, lint and an identical modulepreload. Each domain is one PR of about 300–1,000 lines of renames.
2. **Dead code and inaccurate descriptions**
   - Add `knip`, or a graph script under `frontend/scripts`. Remove what has zero references.
   - Rewrite `frontend/README.md`, refresh the stale status rows, and fix header comments in moved files.
   - Small and low risk.
3. **API layer convergence**
   - Retire `fetchUIAPI`'s `any` (9 files) and raw `fetch` (5 sites) in favour of `controlApi`. Make one error shape per side. Gate pollers on visibility. Make the host fetch set once for projects.
   - One PR per service. Medium value, low to medium risk. Existing service tests apply.
4. **Duplicate UI convergence** (reuse what exists, no new components)
   - Copy buttons to `CopyIconButton`. Pills to `pillStyle`.
   - Projects `ModelPicker`/`EffortPicker`/`PermissionModeSelect`/`AutoAnswerSelect` onto one menu-picker base, probably the `MenuChoiceItem` pattern the unified picker uses.
   - Host model-dialog glue to one hook.
   - Old D6/D7/D8/D9/D11/D15.
   - Some of these are visible: screenshots are required per PR, and pixel differences need the user's approval.
5. **Large file splits**
   - `ProjectSettingsDialog`, `Transcript`, `ThreadPanel`, `ProjectPage`, `ClaudeCodeQuickConfig`, the image dialogs.
   - Pure extraction: sub-components and hooks in sibling files, no behaviour change, tests first where coverage is thin.
   - Mind the transcript memo trap (memory `frontend-perf-measure`).
6. **Mocks and tests**
   - Split `mocks/handlers.ts` per domain.
   - Add a mock-versus-`openapi.json` route test.
   - Reproduce and fix the `LazyTree`/`Library` flakes.

## Questions for the user
- Is the target layout `features/<domain>` for domain UI, or keep the domain folders in `components/`? Pass 2 deliberately left them.
- `embed.ts` styling exports: promote them to `@tingly/ui` primitives, or keep the host picker inside projects behind a slot?
- Data layer: converge on `controlApi` only, or is introducing a query library (react-query) in scope? It would be a bigger change.
- Duplicate UI convergence changes pixels in places: allowed with screenshots, or strictly no visible change?
- Order and parallelism: one thread doing stacked PRs (recommended, because moves conflict with feature work), or split?
