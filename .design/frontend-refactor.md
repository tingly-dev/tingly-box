# Frontend refactor — inventory & phased plan (2026-11)

Scope: `frontend/src` and `frontend/packages/{ui,projects,vision,mannequin}`. Goal: clean dead code, merge duplicate implementations, move misplaced code — **behaviour and UI unchanged**. Each phase is one small, independently reviewable PR; low risk first.

This is the second pass. The first one (`.design/refactor-frontend-2026-09.md`, P0–P6, completed 2026-09-23) removed ~3,000 lines of dead code and split the oversized scenario / guardrails pages. Its "Deferred" list is still open and is folded into the phases below. Everything here was re-measured against `main` at `f5235a0f5`, not copied from the old survey.

## How the inventory was produced (reproducible)

- **Unused imports / locals**: `tsc --noEmit --noUnusedLocals` (the repo does not enable it; 90 hits at the start).
- **Unreachable files**: a TypeScript-API import graph over `tsconfig.json`'s file set (static `import` / `export … from`, dynamic `import()`, `import()` types; `@/` and `@tingly/*` resolved), iterated to a fixpoint, tests not counted as importers. Entry roots: `src/main.tsx`, `*.d.ts`, and the `@tingly/*` package entry files.
- **Unused exports**: per-symbol import usage from the same graph, then a word-grep across `src`, `packages`, `scripts` to confirm zero external references. Most hits are types or "exported but only used inside the file"; only exports with *no use at all* (not even in the defining file) are listed as dead.
- **Duplicates**: top-level function/arrow bodies hashed after whitespace/comment/name normalisation (identical bodies), plus same-name functions in different files, then read by hand.
- **Placement**: for each file under `components|hooks|utils|services|contexts|constants|types|styles`, the set of importing "areas"; and every import that points *into* `pages/` from non-page code.

Not used: knip / ts-prune (not installed, installing was out of scope). Phase 2a below proposes adding `knip` as a dev tool so this stays enforced.

## Baseline (before any change)

`pnpm gen:api` → `pnpm typecheck` clean; `pnpm lint` = oxlint warnings (all in `ImageGenPlaygroundCard.tsx`, pre-existing) + `style literals: ok`; `pnpm test` = 1577 tests pass, **16 test *files* fail to load** with `Denied ID …/@lobehub/icons-static-svg/…svg?url` (vite `fs.allow` when `node_modules` is symlinked from the main checkout — environmental, see project memory `ui-preview-env`). Two timing-sensitive `MorePage` tests failed in one of three full runs and passed in isolation and in the other two (flaky under load).

## 1. Dead code

### 1.1 Done in phase 1 (zero references anywhere, typecheck/build unchanged)

| Item | Evidence |
|---|---|
| `pages/notify/NotifyPage.tsx`, `pages/remote-agent/RemoteAgentPage.tsx`, `pages/servertool/ServerToolPage.tsx` (4-line `Navigate`) | No import; `routes/appRoutes.tsx:203,212-215,232` redirect `/notify`, `/remote-agent*`, `/tools/servertool`. `git log` shows they were still being edited by unrelated refactors (#2382, #2420, #2445) just to keep compiling — that churn is the cost of leaving them. `.design/notify-api-guide.md` already said "could be deleted". |
| `components/bot/BotChatsButton.tsx`, `components/bot/useStableBotOrder.ts` | Only importers were the deleted pages. |
| `components/ToolCard.tsx`, `ToolFilterBar.tsx`, `ClientConfigStatusChip.tsx` | No importer. |
| `pages/prompt/CommandPage.tsx` + `pages/prompt/index.ts` | Not routed (`appRoutes.tsx:64` only lazy-loads `SkillPage`); barrel unused. |
| `components/prompt/skill/{SkillDetailDialog,SkillFilterBar,SkillListDialog,SkillLocationCard}.tsx`, `components/prompt/index.ts`, `components/prompt/skill/index.ts` | `SkillPage` imports the other skill dialogs directly and renders its own columns; these four were left over from before the 3-column page. |
| `components/rule-card/index.ts`, `components/tier/index.ts` | Barrels nobody imports (callers deep-import). |
| `pages/scenario/components/TemplatePage.constants.ts` | Zero references. |
| `theme/base.ts`, `theme/types.ts` (re-export shims) | 0 importers (other `src/theme/*` shims are used, see 3.4). |
| `utils/timeAgo.ts` | Dead; `packages/projects/src/utils/format.ts` has the live `timeAgo`. |
| `packages/projects/src/components/im/ImChatCard.tsx` | No importer. |
| 48 unused import declarations in 38 files | `tsc --noUnusedLocals` TS6133/6192/6196/6198 on import specifiers only (e.g. `App.tsx` `IconButton/Paper/Stack/useVersion`, `useActivityItems.tsx` three calendar icons, `rule-card/dialogs.tsx` `Alert/Box/Typography/ConfigRecord`). |
| `styles/toggleStyles.tsx`: `toggleButtonStyle`, `switchBaseStyle`, `toggleButtonCompactStyle`, `switchSmallStyle`, `switchSuccessStyle`, `switchWarningStyle` | Only `toggleButtonGroupStyle` and `switchControlLabelStyle` are imported (`DecisionTryCard`, `AxisPrimitives`, `DashboardFilterBar`). |
| `types/bot.ts`: `AuthorizationDecision`, `CategoryLabels`, `AuthTypeLabels`, `maskSecret`, `getAuthDisplayValue`, `REMOTE_AGENT_SCENARIO`, `isRemoteAgentMounted`, `NotifyRoute`, `notifyRoutes`, `isNotifyMounted` | Zero references (all were consumed by the deleted pages). `bot-arch.md` / `notify-api-guide.md` updated. |
| `getProvidersByStyle` (`services/serviceProviders.ts`), `getImageProfile` (`pages/image/profiles/imageProfileStore.ts`), `buildPolicyScope` (`pages/guardrails/rules/policyPresentation.ts`), `useAllProjectEvents` (`packages/projects/src/hooks/useProjectEvents.ts`) | Defined, never used (not even in their own file). |

Net: 23 files deleted (2,048 lines — mostly `ToolCard`, the skill dialogs, `NotifyPage`, `RemoteAgentPage`, `BotChatsButton`) and 40 files edited (imports, `toggleStyles`, `types/bot.ts`, four dead functions).

### 1.2 Phase 1b (this stack's second PR): non-import dead locals, wrapper, artefacts

Done: ~40 unused locals removed by hand (state pairs whose value was never read — `authorizing`, `message`, `cloudPresetId`, `showTokenModal`… — unused props destructured in `TemplatePage`, the `ToggleRow` component, the orphaned `handlePasteFromClipboard`), the self-importing `TokenHistoryChart.tsx` wrapper (callers resolve `./TokenHistoryChart` to the directory index now), tracked `tsconfig.tsbuildinfo` / `package.json.md5` (+ `.gitignore` entry), the stale vendoring comment, and `noUnusedLocals: true` in `tsconfig.json` so it stays at zero. `TemplatePageProps` still declares `showCreateRuleButton` / `showImportButton`; callers may pass them, so the interface is left for a later cleanup. Unused dependencies / ESLint stack: removed in phase 6 (below). Still open from this table: the product-call items.

Original findings:

| Item | Evidence | Risk |
|---|---|---|
| ~40 unused **non-import** locals | `tsc --noUnusedLocals`: unused `useState` pairs and values in `scenario/ClaudeCodeProfilePage.tsx:81-83` (`showTokenModal`, `token`), `scenario/components/TemplatePage.tsx:71-91,229` (`showCreateRuleButton`, `showImportButton`, `newlyCreatedRuleUuids`, `isLoading`, `cloudPresetId`), `ModelSelectDialog.tsx:52-77` (`customModels`, `recentModels`, `isInitialized`), `OAuthDialog.tsx:47,50`, `BotNotifyGroup.tsx:251-252`, `ImageGenPlaygroundCard.tsx:369` (`handlePasteFromClipboard`), `AgentPage.tsx:153` (`ToggleRow`) … | Low, but each needs a look: some are hook calls (removing changes hook order/side effects) or half-finished features. Do per file, not by script. Then enable `noUnusedLocals` in `tsconfig.json` (see 2a). |
| `components/dashboard/TokenHistoryChart.tsx` is a self-importing wrapper | Line 5 `from './TokenHistoryChart'` resolves to **itself** (file shadows the `TokenHistoryChart/` directory), the `TokenHistoryChart` component has no user (`DashboardPage.tsx:6-7,279-281` uses Daily/Hourly directly) and `TokenHistoryChart/index.ts` is unreachable. | Low. Done. |
| Test-only modules | `packages/mannequin/src/landmarks.ts` (only `landmarks.test.ts`), `packages/projects/src/components/project/conversation/messageDetail.ts` (only tests), `packages/ui/src/theme/tone.ts` (its only consumer was the deleted `ToolCard`). | Needs a product call: unfinished feature vs dead. Don't delete without owner answer. |
| `BrandIcons.tsx:202` `Zai`; unused predefined icons in `packages/projects/src/components/icons/index.tsx:67-95` (`DriveFileMove`, `FolderOff`, `PostAdd`, `MemoryOff`, `HandStop`, `NewFolder`) | No reference. | Icon catalogues are intentionally a palette; low value, drop only if touching the file. |
| ~200 exports used only inside their own file (mostly `*Props` / option types, a few constants like `ActivityBar.tsx:35-36` `*_TIP_KEY`, `serviceProviders.ts` `getServiceProviders`/`subscribeToProviders`) | export graph | Cosmetic; let `knip` flag them going forward rather than hand-editing. |
| `react-transition-group` + `@types/react-transition-group` in `frontend/package.json` | No `import` anywhere in `src`/`packages` (MUI brings its own copy). | **Done (phase 6)**: both removed from `frontend/package.json`; `pnpm-lock.yaml` regenerated with `pnpm install --lockfile-only` (1,010 lines removed, MUI keeps its own transitive copy). |
| Tracked build artefacts: `frontend/tsconfig.tsbuildinfo` (35 KB), `frontend/package.json.md5` | No reader of either in repo/Taskfile/CI (`tsbuildinfo` is not in `.gitignore`). | Low. |
| Unused ESLint stack | `frontend/eslint.config.js` + `@eslint/js`, `eslint`, `eslint-plugin-react-hooks`, `eslint-plugin-react-refresh`, `typescript-eslint`, `globals`; `pnpm lint` runs `oxlint` and no workflow/Taskfile calls `eslint`. | **Done (phase 6)**: config and the six devDependencies removed with the lockfile update. `frontend/README.md` is still the stock Vite-template text that talks about ESLint (left). |
| Stale comment | `packages/projects/src/theme/index.ts:1-3` says the theme is "vendored under frontend/vendor/tingly-ui … `task ui:sync`"; neither exists any more (`@tingly/ui` is a workspace package). | None. |
| Unused i18n keys | Not measured: 3 locales × per-area files (`.design/i18n.md`). Deleted pages/dialogs leave keys behind (e.g. `notify.*`, skill list dialog strings). | Needs a key-usage tool; propose a separate phase (4). |

## 2. Duplicated implementations

Ordered by value ÷ risk. "Same" = identical after normalisation; "diverged" = intentionally or accidentally different, merge needs a behaviour decision.

| # | Duplicate | Evidence | Verdict |
|---|---|---|---|
| D1 | `useCopyFeedback` twice | `packages/ui/src/hooks/useCopyFeedback.ts` (has `onCopied`, `reset`, `resetMs`; no unmount cleanup, no `catch` on the clipboard promise) vs `packages/projects/src/hooks/useCopyFeedback.ts` (unmount cleanup, ignores clipboard errors; used by `ChatPage`, `Markdown`, `infoRail`, `LinkDetails`). `src/hooks/useCopyFeedback.ts` is a shim to the ui one (`frontend/CLAUDE.md` tells people to use it). | **Done (phase 2b)**: one hook in `@tingly/ui` (ui API + timer cleanup + swallowed rejected write + `reset` clears the timer; `copy` is now async). Projects imports it from `@tingly/ui`; the projects copy is deleted; tests added. Tiny behaviour change: no state update after unmount, no unhandled rejection, a second click restarts the 2 s window. |
| D2 | `ConfirmDialog` in Projects | `packages/projects/src/components/ConfirmDialog.tsx` is a 15-line adapter over `@tingly/ui` `ConfirmDialog` (maps `message→description`, `danger→confirmColor`, closes on confirm). | Not a duplicate of logic; keep, but see 3.5 (adapter belongs next to its callers or `@tingly/ui` should grow the `danger`/close-on-confirm props). |
| D3 | `maskToken` three ways | `utils/tokenUtils.ts:9` (first/last 12 + `********`), `utils/sharingKey.ts:2` (prefix…last 4), inline in `pages/system/AccessControl.tsx:254`; plus `maskSecret` (deleted). Same name, **different output**. | Diverged — rename by purpose (`maskApiToken`, `maskSharingKey`), pull the `AccessControl` inline one into `tokenUtils`. Do not unify output (UI would change). UX principle 3 (one word, one meaning) applies. |
| D4 | `fmtLatency` | `components/dashboard/PerformanceSummary.tsx:32` = `RequestsView.tsx:64` (identical). | **Done (2b)**: both used the same logic as `formatLatency` in `probe/runProbe.ts`; moved to `utils/formatLatency.ts` (runProbe re-exports it). |
| D5 | `useLang` ×3 | `CodexQuickConfig.tsx:237` = `DshQuickConfig.tsx:157` (identical), `ClaudeCodeQuickConfig` has a variant. | **Done (2b)**: `hooks/useAppLanguage.ts`; all three `useLang` copies replaced (the `resolveLanguage(i18n.language)` call sites that also use `i18n` for other things are left). |
| D6 | `FieldRow` | `ClaudeCodeQuickConfig.tsx:969` vs `CodexQuickConfig.tsx:298` (different props: `oneMTooltip` vs `unsetLabel`). | Diverged; old survey (`refactor-frontend-2026-09.md` §1c "QuickConfig field rows — 3-way duplication") still open. Extract a shared row with both optional props. |
| D7 | IndexedDB helpers | `pages/image/imageWorkspaceDb.ts` and `utils/playgroundSession.ts` both define `openDb`, `flush`, the best-effort/no-IDB fallback; both headers explain the same rationale. | Same pattern → one small `utils/idbStore.ts`; each keeps its schema. Medium risk (data persistence) — needs tests with fake-indexeddb or careful manual check. |
| D8 | `localStorage` read/write helpers | `packages/projects/src/utils/storage.ts` (`readLocal`/`writeLocal`), `pages/image/prompt/instructionStarters.ts:7-10` (same names), `hooks/useSearchHistory.ts:9` & `utils/sliceParamsStore.ts:10` (`readAll`), `hooks/useOneTimeTip.ts:7` (`read`), `usePlacement.ts:4`. `hooks/useLocalStorage.ts` already exists. | Replace the hand-rolled try/catch readers with `useLocalStorage` / one `safeStorage` util. Low risk each; do per file with tests. |
| D9 | `formatTokens` / `formatDuration` inside Projects | `transcript/model.ts:665` vs `utils/format.ts:4` (`formatTokens`); `transcript/Transcript.tsx:101` vs `components/workdir/BackgroundTasksPanel.tsx:91` (`formatDuration`; the latter is `export`ed but unused outside). `transcript/` is also published as `@tingly/projects/transcript` and must not import app `utils/`. | Check output equality with a table test, then move both to `transcript/format.ts` (re-exported by `utils/format.ts`). |
| D10 | `ThemeModeProvider` / `NotificationProvider` | Host: `src/contexts/ThemeContext.tsx`, `src/contexts/NotificationContext.tsx`. Standalone Projects app: `packages/projects/src/contexts/ThemeModeContext.tsx`, `hooks/useNotify.tsx`. | Partly intentional: the standalone app has no host. Both themes already come from `@tingly/ui`. Candidate: move the generic provider (mode state + `prefers-color-scheme`) into `@tingly/ui`, keep storage key + i18n coupling as parameters. Only worth it if a third consumer appears; park. |
| D11 | Snippet builders | `ImageGenQuickStartDialog.tsx:46` and `DecisionsGuideModal.tsx:49` both `buildSnippet(lang, …)` producing curl/python/js samples; `components/probe/` and the config modals have a third and fourth. | Diverged (different endpoints/params). Extract a `CodeSampleTabs` + small per-language template helpers; medium effort, no behaviour change. |
| D12 | `CardGrid` | `components/CardGrid.tsx` (exported, 100 lines) vs local `CardGrid` in `components/ConnectProviderDialog.tsx:254`. | Diverged names only; check whether `ConnectProviderDialog` can use the shared one. |
| D13 | `ModelCard` | `components/model-select/ModelCard.tsx` vs local one in `pages/ModelTestPage.tsx:34`. | Different purposes (select vs test); leave, rename the local one `ModelTestCard`. |
| D14 | `unwrap` | `services/openapi.ts:59` vs `packages/projects/src/client/index.ts:89`. | Different clients (host vs Projects); leave. |
| D15 | Deferred from 2026-09 | `ApiKeyTable` vs `OAuthTable` shells, `SystemLogViewer` vs `AILogViewer`, 4 date-format helpers in top-level components, hand-rolled confirm modals vs `ConfirmDialog` (`refactor-frontend-2026-09.md` §2.1–2.8). | Re-measure per item before scheduling; some landed in P3. |

Also: `LegacyRemoteAgentRedirect` and `LegacyRemoteCoderRedirect` in `routes/appRoutes.tsx` had identical bodies — **done (2b)**, now one `LegacyBotsRedirect`.

## 3. Misplaced code / directory ownership

### 3.1 Layering inversions (non-page code importing `pages/`)

`src/components`, `src/layout`, `src/shell` import **from `pages/`**:

- `components/ProviderConfigCard.tsx`, `components/CompactConfigCard.tsx` → `pages/scenario/context/ScenarioPageContext` (28 importers; deferred in 2026-09 "zero bundle impact, 28-importer churn").
- `components/dashboard/{DashboardFilterBar,AgentQuickNav}.tsx`, `layout/{Layout,PowerUpsMenu,useActivityItems}.tsx` → `pages/scenario/scenarioRegistry` (already page-free by design, see `frontend/CLAUDE.md` code-splitting section).
- `layout/Layout.tsx`, `shell/MobileShell.tsx` → `pages/scenario/lastAgent`.
- `layout/useActivityItems.tsx` → `pages/mcp/{profileStore,types}`, `pages/image/profiles/imageProfileStore`, `pages/image/components/{ThumbImage,imageThumbnails}`, `pages/projects/ProjectsNav`.

**Done (phase 3c)**: `src/features/{scenario,mcp,image}` now hold `scenarioRegistry`, `lastAgent`, `ScenarioPageContext`, `useFunctionPanelData`, the MCP profile store/types, and the image workspace DB, profile store/types, `ThumbImage` and thumbnails (13 files + the image playground types); import specifiers rewritten by a resolver-based script, typecheck clean, `modulepreload` set unchanged. `.oxlintrc.json` now bans `@/pages/*` from the shared layers (rule verified to fire on a probe file). Left as is: `pages/image` and `pages/mcp` still import `pages/scenario/{components,hooks}` (TemplatePage, useRuleManagement, …) — page-to-page, outside the rule; that library would need its own move (`features/scenario/` or `components/scenario/`) and is the next candidate. `layout/useActivityItems` keeps one lazy import of `pages/projects/ProjectsNav` (a widget, not state).

These were the "nav-level shared state lives in a page folder" pattern the CLAUDE.md warns about; it is currently safe (modules are page-free) but the *location* says otherwise. Proposal: a `src/features/` (or `src/domain/`) layer for cross-cutting feature state — `scenario/{registry,lastAgent,context}`, `mcp/profileStore`, `image/profiles` — that `pages/`, `layout/` and `components/` all import; `pages/` then only contains routed screens and their private parts. Mechanical move + import rewrite; guard with an oxlint/`no-restricted-imports` rule (`components|layout|shell|hooks|utils` must not import `@/pages/*`).

### 3.2 Page-owned code sitting in shared folders

Files whose **only** importer area is a single page — colocate them with it (or keep shared and say why):

- Scenario: `components/{ApiKeyModal,CreateSharingKeyButton,DuplicateDialog,dialogClose}`, `components/limits/TeamLimitsDialog`, `components/hooks/useScrollToNewRule` (a `components/hooks/` dir with one file), `hooks/{useFunctionPanelData,useModelSelectDialog,useSharingKeyActions,useTeamSharingKeys}`, `utils/{copyName,providers}`.
- Credential: `components/{ApiKeyTable,OAuthTable}`, `components/credential/sortCredentials`, `hooks/useProviderProxy`.
- Image: `utils/{playgroundSession,promptFile,sliceParamsStore}`.
- Help: `components/{ProvidersCard,ShortcutCard}`. System: `components/GlobalExperimentalFeatures`. VirtualModels: `components/VirtualModelsTable`. Prompt/skills: `components/prompt/skill/{DeleteSkillLocationDialog,skillGrouping}`. Bots: `components/remote-control/CollapsibleGuide`, `hooks/useBotToggle`. Projects page: `components/claudeCode/{ModelSelect,ProfileSelect,RouteStatusLine}`.

**Done (phase 3b)** for the loose single-page files in `components/`, `hooks/`, `utils/` (39 files, mechanical move via a resolver-based script that rewrote 69 import specifiers; `modulepreload` set in `dist/index.html` identical before/after). Domain folders (`components/{bot,notify,limits,claudeCode,…}`, `rule-card`, `RuleCard.tsx`) were deliberately **left**: they are cohesive families, and only their callers happen to be one page today. Also moved the top-level `CredentialPage`, `HelpPage`, `VirtualModelsPage`, `UserUsagePage`, `GuardrailsPage` into their own page folders (§3.6 for those five; `DashboardPage`, `HubPage`, `Login`, `ModelTestPage`, `QuotaHistoryPage`, `RetiredRecordingsPage` have no sibling folder and stay).

`components/` had 114 entries at its top level; after moving the single-use ones it should hold only genuinely shared components (cards, dialogs, badges, graph).

### 3.3 Page code used by other pages

`pages/scenario/{components,hooks,context}` is a shared library in disguise: `TemplatePage`, `ScenarioCardHeader`, `AgentAccessSection`, `AgentStatusRow`, `ScenarioPageSkeleton`, `useRuleManagement`, `useScenarioPageInternal`, `useAgentObservation` are imported by `pages/image/{ImageApiPage,IdeaToPromptPage,ImagePlaygroundPage,ImageProfilePage,…}` and `pages/mcp/MCPProfilesPage`; `pages/image/components/ImageModelPicker` imports `useTemplatePageRules`; `src/mocks/image/*` import page files. Same remedy as 3.1 (a shared `features/` or `components/scenario/` home), and mocks should import from the shared module, not a page.

### 3.4 `src/theme`, `src/styles`, `src/constants`

- `src/theme/{controls,elevation,fonts,options,status,index,palettes/light}.ts` are one-line re-exports of `@tingly/ui/theme/*` ("old paths only re-export", `CLAUDE.md`). Importers: `@/theme/fonts` 117 files, `status` 9, `elevation` 5, others 1–3. `components/{CoachMark,ConfirmDialog,ConfirmPopover,CopyIconButton,DialogHeader,EmptyState,PageHeader,PageLayout,Surface}.tsx`, `constants/zIndex.ts`, `hooks/useCopyFeedback.ts`, `utils/clipboard.ts` are the same kind of shim (3–28 importers each; `PageLayout` 28, `CopyIconButton` 18, `ConfirmDialog` 15). `components/icons` is a shim by design (202 importers, documented convention) — keep.
  **Done (phase 3a)**: codemod rewrote 241 imports in 167 files to `@tingly/ui/*`, deleted the 19 shims, moved the four primitive tests (`ConfirmDialog`, `ConfirmPopover`, `DialogHeader`, `EmptyState`) into `packages/ui`. Original proposal: codemod imports to `@tingly/ui/...` and delete the shims in one mechanical PR, *except* `@/components/icons` and `@/theme/{brand,dataviz,routeGraph}` (host-only). Keep `CLAUDE.md` ("old `src/` paths only re-export") in sync.
- `src/styles/{textStyles,toggleStyles}.tsx` are theme-adjacent style tokens living outside `theme/`; `components/dashboard/chartStyles.ts` and `components/RoutingGraphTypes.ts` likewise. Move `toggleStyles` to `@tingly/ui/theme/` (it only depends on `radius`) and `chartStyles` next to `src/theme/dataviz.ts`.
- `src/constants/{ideSources,platformGuides,profileScenarios,defaults}` mix data with JSX (`platformGuides.tsx`); fine, but `platformGuides.tsx` belongs under `components/bot/` (its only consumers).
- Colours: the strict style-literals lint already forbids new literals outside theme modules, so no colour migration is pending (checked: `pnpm lint` → `style literals: ok`).

### 3.5 Package boundaries

- Direction is clean: no file in `packages/*` imports `@/…` or the host `src`; `src` imports `@tingly/ui` (238 sites) and only the documented entry points of `@tingly/projects`.
- `packages/ui/src/index.ts` is the package entry but hosts import both the barrel and deep paths (`@tingly/ui/components/…`, `/theme/…`, `/hooks/…`) — pick one style (deep for tree-shake-friendly `sideEffects:false`, barrel for the few primitives) and document it in `packages/ui`.
- `packages/ui/src/theme/palettes/{claude,dark,ds}.ts` export constants (`claudePrimary*`, `darkBg*`, `darkInput*`, `dsSecondary*`) used only inside their own files — un-export.
- `packages/projects/src/embed.ts` re-exports `Composer`, `StatusGroups`/`StatusHeading`, `WorkspaceLayout`/`useWorkspacePane`, `timeAgo` that no host file appears to import (checked by grep of `from '@tingly/projects'` sites, not by the graph tool — re-verify before trimming); trim to what the host uses, or document them as the public API.
- Projects' own `ConfirmDialog` adapter (D2), `Sidebar`/`Layout` (host vs standalone, different by design) stay.
- `@mui/icons-material` is a devDependency used for one type (`SvgIconComponent`, `ui/src/icons/tablerMui.tsx:4`, `icons/index.tsx:178`) — fine, but make it a type-only dependency comment so nobody imports icons from it.

### 3.6 Naming / structure nits

- `src/pages` mixes `FooPage.tsx` at the top level with `foo/` directories of the same feature (`UserUsagePage.tsx` + `userUsage/`, `GuardrailsPage.tsx` + `guardrails/`, `DashboardPage`, `CredentialPage`…). Move each shell into its folder (`pages/guardrails/GuardrailsPage.tsx`); `routes/appRoutes.tsx` lazy paths change in one place.
- `components/credential/{LazyQuotaRawResponseDialog,QuotaRawResponseDialog}` both export a component named `QuotaRawResponseDialog` — rename the lazy wrapper.
- `pages/mcp/types.ts` has 9 unused exports (constants + aliases) — trim during phase 3.

## 4. Phased plan (one PR each, review-sized) and status

Stack (each PR is based on the previous one): #2644 → #2651 → #2654 → #2656 → #2658 → #2659.

| Phase | PR | Content | Status |
|---|---|---|---|
| **1** | #2644 | Unreachable files, unused imports, dead helpers (§1.1) + this document | done |
| 1b | #2651 | Unused locals, `TokenHistoryChart` wrapper, tracked artefacts, `noUnusedLocals` on (§1.2) | done; dependency/ESLint cleanup landed in phase 6 |
| 2a | #2659 (part) | The `@/pages` import ban in `.oxlintrc.json` | done; **`knip` not added** (not installed; would need `pnpm add`) |
| 2b | #2654 | Identical duplicates: D1 `useCopyFeedback`, D4 `formatLatency`, D5 `useAppLanguage`, legacy redirects | done |
| 2c | — | Diverged duplicates: D3 `maskToken` renames, D6 `FieldRow`, D8 storage helpers, D9 formatters | **not done**: re-checked, `maskToken` ×3 and `formatTokens` ×2 have *different* output (renaming is churn, unifying changes the UI), D6/D8 need per-site judgement and screenshots |
| 2d | — | D7 IndexedDB util, D11 code-sample component, D15 deferred table/log shells | not done (medium risk, needs tests/screenshots) |
| 3a | #2656 | Delete `@tingly/ui` re-export shims, move primitive tests into the package | done |
| 3b | #2658 | Colocate loose single-page files, page shells into folders (domain folders deliberately kept) | done |
| 3c | #2659 | `src/features/{scenario,mcp,image}` + lint ban | done; `pages/image|mcp` → `pages/scenario/{components,hooks}` still open |
| 3d | #2658 (part) | Page folders: Credential, Help, VirtualModels, UserUsage, Guardrails | done; `DashboardPage`, `HubPage`, `Login`, `ModelTestPage`, `QuotaHistoryPage`, `RetiredRecordingsPage` have no sibling folder, left |
| 4 | #3180 | Unused i18n keys | done: 164 retired key families removed with a usage audit; parity and t-key coverage tests guard it |
| 5 | — | Package boundaries (§3.5) | **decided against for now**: `embed.ts` exports (`WorkspaceLayout`, `Composer`, `StatusGroups`, `timeAgo`, sidebar prop types) have no host consumer today but are the documented host surface (`.design/projects-panel.md`, `projects-desk-absorption.md`, `workspace-home.md`); the `@tingly/ui` palette constants are an intentional palette API. Trimming either is an owner call, not a refactor |

## 5. Pass 3 (2026-12): domain-first layout

Goal (user, 2026-12-24): a rational architecture, a clear organisation, every module in the folder it belongs to, no duplication, accurate names and comments. Large files are fine when their contents belong together, so splitting is not a goal. The first assessment is in `.research/frontend-refactor-pass3-assessment.md`.

### 5.1 Decision: organise by business domain, no `pages/` (user, 2026-12-25)

Two layouts were compared:
- **A**, `pages/` + `features/`: shared code moves out of pages, so a domain lives in two places.
- **B**, domain-first: each domain owns its pages.

The user chose B. `src/pages/` is retired, and every page moves into its domain.

| Folder | Holds |
|---|---|
| `features/<domain>/` | Everything a business domain owns: its route entries (`*Page.tsx`), components, hooks, state and API wrappers. Subfolders are free inside a domain. |
| `features/<domain>/index.ts` | The domain's public list: `export const publicModules = [...]` names the files other domains and shared layers may import, directly by path (`@/features/<domain>/<module>`). It is not a barrel, and nothing imports it. |
| `components/` | UI that several domains share and that belongs to none: cards, code block, toggles, time range, error boundary, icons and brand logos. No business logic. |
| `layout/`, `shell/`, `routes/`, `host/` | The app frame: desktop nav, mobile shell, route table and guards, desktop host bridge. |
| `hooks/`, `utils/`, `services/`, `contexts/`, `types/`, `constants/` | Domain-agnostic infrastructure: the API client, read cache, storage and pagination hooks, auth, theme. Domain-specific entries move into their domain with it. |

Rules (user-accepted):
1. **A domain imports another only through its public modules.** These are the files listed in its `index.ts`, imported directly by path, never other internal files (user, 2026-12-25). The only exception is the route table in `src/routes/`, which lazy-imports `@/features/<domain>/<X>Page`. Test files and `src/mocks/` fixtures are exempt.
2. **Shared UI that belongs to no domain goes in `components/`.** Business logic stays in its domain, and other domains use it through its public modules.
3. **Moves land together.** The user dropped one-PR-per-domain (2026-12-25): the layout is one branch with a commit per domain, plus `scenario` stacked on top as the one large move.

Two phases (user, 2026-12-25):
1. **Layout first.** Each domain is a plain `git mv`, plus the import rewrites needed to build. Content stays as it is, so the diffs stay small and the PRs stay maintainable.
2. **Then entries.** Each domain gets its `index.ts` list of public modules, and the check enforces it (done, see §5.4).

Enforcement: `scripts/check-feature-boundaries.mjs` runs in `pnpm lint`.
- Every domain must have an `index.ts` list. Code outside a domain may import only listed modules, by static or dynamic import, and nothing may import an `index.ts`.
- Shared layers may not import a `*Page.tsx`.
- `pages/` is gone, and with it the oxlint ban on `@/pages/*`.

Mechanics:
- Imports are relative (`./`, `../`) inside one area, meaning a `features/<domain>` or one shared folder (`components/`, `hooks/`, `layout/` …), and use `@/` across areas. Specifiers carry no `.ts`/`.tsx` extension and use single quotes. `scripts/check-import-paths.mjs` checks this in `pnpm lint`, and `--fix` rewrites violations (user, 2026-12-25, after the moves left three styles mixed). A path that starts with `@/features/` therefore always crosses a domain boundary.
- The workspace packages (`packages/<name>/src`) follow the same style, with their own boundaries, checked by the same script (2026-12-25):
  - Inside a package, imports are relative and never use the package's own name.
  - Another package is imported by name, through a subpath its `package.json` `exports` lists, never by a relative path into it. A package never imports the host's `@/`.
  - The host reaches Projects internals (`@projects/…`) only from tests. `services/projectsEvents.ts` now goes through the new `@tingly/projects/shared-events` export, which keeps the eager nav off the package root.
- `scripts/move-modules.mjs` performs the moves: `git mv` plus rewriting every specifier, including `vi.mock` paths. A move that makes a file public adds it to its domain's list.
- A move changes no behaviour. Typecheck, lint, test and build pass, and the `dist/index.html` modulepreload list is unchanged.
- Names and header comments that a move shows to be wrong are fixed in the same branch. For example, `RuleLogDialog.tsx` exported `ScenarioLogDialog`, and the file now carries that name.

### 5.2 Phase 1 result: where things went

All of `pages/` and the domain code in `components/` moved with plain `git mv`, one commit per domain. Names are unchanged, including `scenario`; a rename to `agents` is open. Sizes are file counts, tests included.

| Domain | From |
|---|---|
| `logs` (13) | log viewers in `components/`, `pages/LogsPage` |
| `probe` (17) | `components/probe/`, `pages/ModelTestPage` |
| `model-select` (18) | `components/model-select/`, `ModelSelectDialog`, `AuthTypeBadge`, `contexts/ModelSelectContext` |
| `bench` (10) | `pages/bench/` |
| `routing` (87) | `RuleCard`, `UnifiedRoutingGraph`, `RoutingGraphTypes`, `GraphSettingsMenu`, `ModelRequestHeader`, `PluginFeatures`, and `rule-card/`, `nodes/`, `tier/`, `limits/`, `flags/` as subfolders |
| `provider` (28) | connect/edit/OAuth dialogs, `ImportModal`, and `provider-form-dialog/`, `oauth/`, `cloud/`, `paste-detect/` as subfolders |
| `credential` (34) | `pages/credential/`, `components/credential/`, `ProviderQuotaPanel`, `ModelListDialog` |
| `dashboard` (46+) | `components/dashboard/`, `DashboardPage`, `QuotaHistoryPage`, `userUsage/` |
| `bots` (60) | `pages/bots/`, `components/bot/`, `GuideAction`, `GuideDrawer`, and `notify/`, `entity/` as subfolders |
| `team` (9) | sharing keys, account permissions, `TeamGuideDialog`, `TeamKeyScopeAlert` |
| `skills` (12) | `pages/prompt/` (the skills pages), `RetiredRecordingsPage` (the old `/prompt/user` route) |
| `guardrails`, `help`, `system`, `virtualModels`, `remoteHosts`, `design`, `image`, `mcp` | `pages/<same name>/`, merged with any existing `features/<same name>/` |
| `projects` (16) | `pages/projects/`, `components/claudeCode/` as a subfolder |
| `hub`, `auth` | `HubPage`, `Login` |
| `scenario` (107, stacked branch) | `pages/scenario/` |
| `routes/`, `layout/` | `ProtectedRoute`; `VersionDisplay` and `FloatingStatusIndicators` |

`components/` keeps the shared UI: cards, code block, toggles, time range, error boundary, icons and brand logos, plus the generic `ConfigRow` and `AdvancedSection` rows that `scenario`, `mcp` and `routing` use.

### 5.3 Components and cleanup (2026-12-25)

The rule (checked by `scripts/check-feature-boundaries.mjs`): shared layers (`components`, `hooks`, `utils`, `services`, `contexts`, `constants`, `types`) do not depend on a domain. A shared-layer file that imports a domain is domain code, so it moves into that domain. A domain file that several domains render, and that holds no business logic, moves to `components/`. Dead code is found with `scripts/find-unused.mjs`, which reads the TypeScript checker's import graph.

What moved and what was removed:

| What | Where |
|---|---|
| Graph primitives the routing and bot graphs share (`NodeContainer`, `ArrowNode`, `NodeTag`, `NodeTooltip`, graph styles) | `components/graph/` |
| The bot graph's own nodes (`ApiEntryNode`, `ChatNode`, `ImBotNode`) | `features/bots/nodes/` |
| `ExperimentalFeatureGate` (a route guard that knows the design and projects features) | `routes/` |
| `ProviderConfigCard`, `CompactConfigCard`, `EnvironmentModeSwitcher` (they read the scenario page context and plugin row) | `features/scenario/components/` |
| Single-domain hooks and services: the provider dialogs, model lists, quota, dashboard data, credentials and onboarding APIs, IDE sources, account permissions | their domains |
| `scopeApi` (the Team/agent routing scope; seven areas use it, and it depends only on services) | `services/` |
| Unused: `AgentNode`, `AccessNode`, `EntryNode`, `CCProfileNode`, `WorkdirCard`, deprecated node aliases, unused graph styles and types, nine Projects icons, the `SearchField` re-export | deleted |

Follow-up (same day): the last shared-layer imports of a domain are gone, and the check's allowlist is empty.

| What | Where |
|---|---|
| The power-up flag list (`FeatureFlagsContext` reads it) | `constants/powerUpFlags` |
| The design project store (`AuthContext` clears it on logout, the nav lists it) | `services/designProjects` |
| `isCloudAuthType` (used by the provider catalog and the dialogs) | `utils/cloudAuth` |
| `formatNumber` and `formatNumberWithExact` from `dashboard/chartStyles` (used by quota cells and graph nodes) | `utils/formatNumber` |
| `getQuotaTrackColor` | `theme/dataviz` |

Duplicate UI (user chose to fold it in here). Each of the earlier survey's candidates was re-checked:
- **Copy buttons.** Two hand-rolled ones now use `CopyIconButton`: the agent profile setup command and the Projects chat message. The other `ContentCopy` uses are menu items or labelled buttons, or they report clipboard errors with a toast that `CopyIconButton` would drop, so they stay as they are.
- **Model pickers.** All host callers already share `ModelPickerDialog` and `ModelSelectDialog`, and only their data loading differs. The Projects composer pickers come in two families, each already sharing its styles: Button + `MenuChoiceItem` (model, effort) and Select + `composerPicker` (permission mode, auto-answer). Merging the families would change behaviour, and the user's no-new-components rule applies, so they stay.
- **Pills.** The earlier count came from `radius.pill`, which is a theme token, not a duplicate. Nothing to merge.

### 5.4 Phase 2: public modules, not barrels (2026-12-25)

The first attempt made `index.ts` a barrel that re-exported what outside code used, and switched 186 imports to `@/features/<domain>`. Two things went wrong:
- **The first-visit bundle doubled.** The nav and contexts import a few domains, and the bundler kept every module those barrels re-export: `index.js` grew from 431 KB to 910 KB and `vendor` from 708 KB to 1363 KB. A `moduleSideEffects` override in `vite.config.ts` fixed the size but made it depend on a build setting.
- **18 test files broke.** Vitest does not tree-shake, so importing a barrel evaluates the whole domain (i18n setup included), and the tests' `vi.mock` stubs no longer matched. The dev server pays the same cost on every page.

The user chose a public list instead. `index.ts` exports `publicModules`, and outside code imports those files directly. The encapsulation is the same, because an unlisted file cannot be imported from outside, but nothing is evaluated or bundled beyond what an importer uses. The existing barrels (`bots`, `dashboard`, `logs`, `model-select`, `probe`) became lists, and their imports were split into direct imports of the declaring modules. 15 domains list public modules today; 10 domains (pages only) have empty lists.

### 5.5 One data layer for the control plane (2026-12-25)

Three ways to call `/api/v1` lived side by side: the typed openapi-fetch client behind `controlApi` (an envelope, `{success, data, error}`), the untyped `fetchUIAPI` (throws, with `status` and `body` on the error), and per-module copies of the second (`teamFetch`, botApi's `botAccessCall`). Decision: one transport and two shapes on top of it, all in `services/openapi.ts`.
- **`controlRequest(call)`** is the primitive: the typed client with the auth header; it returns the data or throws `ApiError` (`status`, `body`). New code and domain API modules (`services/quotaApi.ts`, `features/remoteHosts/api.ts`, botApi's access calls) use it and cast to the app's types once, at that module.
- **`controlApi`** stays as the envelope for the `api.*` aggregate, whose callers branch on `success`. Not migrated: same client, same coalescing, and the churn would be all call sites for no behaviour change.
- **`controlFetch(path)`** is the escape hatch for routes or parameters the spec does not declare (the design session, the GUI bridge, the gateway's `?host=`, `/api/v2/teams`). Same auth, coalescing and `ApiError`.
- `fetchUIAPI` is gone. A POST that only reads passes `fetch: readOnlyFetch` (typed) or `{readOnly: true}` (`controlFetch`).
- Separate transports on purpose: the model gateway (`modelApi`, model token), Projects (`projectsApi`), auth bootstrap (`authState`), the desktop host. `rawControlCall` keeps its callback contract for routes with no declared error (config apply, OAuth refresh).

### 5.6 Mocks per domain, checked against the spec (2026-12-25)

`src/mocks/handlers.ts` held 5,021 lines: 170 routes and every fixture. It is now the ordered list only. Each domain's routes are in their own `*Handlers.ts`, next to the fixtures only that domain uses. Data that two domains share lives in `providerFixtures` / `ruleFixtures` / `quotaFixtures`, and the newcomer switch lives in `newcomer.ts`.
- **Mechanical split.** A script assigned each route to a domain by path and each fixture to its only user, or to a shared fixture file when it has several. The domains keep their order in the list, and a pairwise check found no route that a moved handler could now shadow. A line-by-line diff against the old file shows only the section headers gone.
- **Order on load is kept.** The rules are validated against the populated provider catalog before the newcomer profile empties it, as before; both profiles load with no console errors.
- **`routes.test.ts`** checks every mock route against `openapi.json`, which carries the Projects routes too. Allowances (the model-gateway image routes) need a reason and fail when unused. The first run found 12 `/api/remote-agents` mocks for an API that neither the server nor the UI has; they were removed.
- Not done: checking response bodies against the schema types. The fixtures are loosely typed, so this would mean retyping each fixture.

## 6. Notes for whoever continues

- `pnpm typecheck` is only clean after `pnpm gen:api`; `tsconfig.json` includes `packages/*/src`, but running `tsc` *inside* `packages/projects` reports unrelated `process` type errors in `*.test.ts` (missing `@types/node` there) — not part of the repo's check.
- Do the work in an isolated checkout with real per-entry `node_modules` symlinks (project memory `ui-preview-env`); the 16 "Denied ID" test files are environmental there.
- Phase 3a updated the two stale lines in `CLAUDE.md` / `frontend/CLAUDE.md`.
