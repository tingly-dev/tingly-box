# Frontend

Supplements the root `CLAUDE.md`. Covers frontend-specific build/bundle conventions.

## Shared UI and icons

- Use MUI for new components; take care of the layout when adding a page.
- The theme, icons and page primitives (`PageLayout`, `PageHeader`, `Surface`, `EmptyState`, `DialogHeader`, `ConfirmDialog`, `CopyIconButton`) live in `packages/ui` (`@tingly/ui`), shared with the embedded Projects pages. Import them from `@tingly/ui` (`@tingly/ui/components/PageLayout`, `@tingly/ui/theme/fonts`, …) and change them there; `@/components/icons` is the one host path that stays as a re-export.
- General UI icons come from `@/components/icons` (Tabler icons adapted to MUI via `tablerMui()`); don't import `@mui/icons-material`. Prefer the predefined MUI-named ones (`import { Close, Add } from '@/components/icons'`, same `fontSize` / `color` API); otherwise `const Foo = tablerMui(IconFoo)` from `@tabler/icons-react`, added to `index.tsx` if worth reusing. Brand / provider logos go through `BrandIcons.tsx` / `ProviderIcon.tsx`. Details: `.design/icon-hierarchy.md`.

## Where code lives

Code is organised by business domain: each domain owns its pages, components, hooks and API wrappers in `features/<domain>/` and lists in `features/<domain>/index.ts` (`publicModules`) the files other domains may import. Outside code imports a listed file directly (`@/features/credential/QuotaRing`), never an unlisted one and never the `index.ts` itself: it is a list, not a barrel, so importing one module does not load the whole domain. `pnpm lint` checks this (`scripts/check-feature-boundaries.mjs`); making a file public means adding it to the list. `components/` holds UI shared by several domains and owned by none. Imports are relative inside one area (a domain, or one shared folder such as `components/`) and use `@/` across areas, with no `.ts`/`.tsx` extension; inside a package (`packages/*`) imports are relative, and other packages are imported by name through their `exports`. `pnpm lint` checks it (`scripts/check-import-paths.mjs`, `--fix` rewrites). Move files with `node scripts/move-modules.mjs <from>:<to> …`, which also rewrites imports and `vi.mock` paths. The rules and the domain order are in `.design/frontend-refactor.md` §5.

## Code-splitting

Every route element in `src/routes/appRoutes.tsx` (the route table `App.tsx` renders) must be `React.lazy(() => import('@/features/<domain>/<X>Page'))`, not a static import — except `Login`, the only screen reachable before auth. Even `Onboarding` is a normal post-auth route (picked at runtime by `OnboardingGate`), so it's lazy too. Adding a new page means adding a new `lazy()` entry, not a static `import`.

**Never export nav-level shared state from a page file.** If something outside `pages/**` (layout, sidebar, contexts, a widget used on another page) needs a constant/hook that happens to live in a page component's file, importing that one named export still pulls in the *whole module* — including the page component and everything it imports — because ES modules are the code-splitting unit. This silently defeats `lazy()` for that page.

- Example fixed in this codebase: `layout/useActivityItems.tsx` (nav) needed `SCENARIOS`/`useHiddenScenarios`, which used to live in `pages/scenario/AgentOverviewPage.tsx`. That single import kept the whole page (`PageLayout`/`PageHeader` chain included) in the eager bundle. Fix: moved the shared metadata into `src/features/scenario/scenarioRegistry.tsx`, a page-free module both the page and the nav import from.
- If eager/shared code (layout, nav, contexts) needs a constant or hook from a domain, keep it in a page-free module of that domain (`features/scenario/scenarioRegistry.tsx`, the MCP profile store, image profiles and thumbnails), never in a `*Page.tsx`. `pnpm lint` enforces it: `scripts/check-feature-boundaries.mjs` stops the shared layers (`components`, `hooks`, `utils`, `services`, `contexts`, `constants`, `types`, `styles`, `layout`, `shell`, `host`, `theme`, `i18n`) importing a `*Page.tsx`. The nav's lazy `ProjectsNav` and `TeamRemoteNav` are widgets, not pages.

**`vite.config.ts` groups only the first-visit code** (`codeSplitting.groups` with `tags: ['$initial']`: everything the entry statically reaches) into two files, `vendor` and `app`, so the first visit is a handful of requests instead of ~50 small chunks. Do not add a group without `$initial` for a library that's only ever reached through a lazy page (e.g. `recharts`, only used by `DashboardPage`/`UserUsagePage`) — a named group for it makes the bundler treat that chunk as always-needed and preload it from `index.html` on every page load, even for users who never visit that page. Let Rollup fold route-only dependencies into automatic shared chunks instead; those are only fetched when a page that needs them is actually visited.

**Each Projects page is its own chunk** (`src/routes/routeChunks.ts`, `@tingly/projects/pages/*`). The route table loads the host shell (`features/projects/ProjectsRoute.tsx`) next to the page. `routeChunks.ts` also preloads the URL's page at boot (`main.tsx`) and prefetches the Workspace pages once the current one has settled (`Layout`). Inside `@tingly/projects`, the markdown engine (one, `@ant-design/x-markdown`, for every surface) and the code highlighter are lazy (`utils/lazyView.tsx`); the thread and session pages preload them, other pages fetch them when a document first renders.

**How to verify a page (or a dependency) is actually lazy:** `pnpm build`, then check `dist/index.html`'s `<link rel="modulepreload">` list. Anything in that list downloads on every single page load, regardless of whether the code that uses it is wrapped in `lazy()` — that list is the real "what ships on first paint" answer, not the presence of `lazy()` in the source.

There is one Vite config: the Wails desktop build (`Taskfile.wails.yml`) runs `pnpm build:dev` on it too.

## Data loading

Call the control plane through `services/openapi.ts`: `controlRequest` (typed client, throws `ApiError` with `status`/`body`) in domain API modules such as `services/quotaApi.ts`, the `controlApi` envelope behind `api.*`, and `controlFetch` only for routes the spec does not declare (`.design/frontend-refactor.md` §5.5). Identical concurrent GETs are folded into one request there; a raw `fetch` is not. Keep large libraries and locale bundles out of code reachable from `Layout`/`App`, and gate new pollers on `document.visibilityState`. Measure with `scripts/measure-data-loading.mjs`; numbers, the short-lived read cache and open candidates are in `.design/frontend-data-loading.md`.

## Reuse existing hooks instead of hand-rolling

These get reinvented locally often enough that it's worth naming explicitly:

- **Copy-to-clipboard feedback** (a "copied" flag that auto-resets after ~2s): use `useCopyFeedback` from `@tingly/ui`, not a local `useState` + `setTimeout`. It also takes an optional `onCopied` callback for a toast, and a `reset()` for clearing the flag early (e.g. on dialog close).
- **Up/Down input history in a text box**: use `useInputHistory` from `@tingly/ui` (`.design/composer-input-history.md`); the Projects `Composer` already wires it (`history` / `historyKey` props).
- **Toast/snackbar notifications**: use `useNotify()` (`hooks/useNotify.ts`) — it renders globally via `NotificationProvider`, so there's no local `Snackbar`/`Alert`/open-state to wire up. Don't add a component-local `Snackbar`.

## Style literals

Colours, text sizes, font weights and corner radii come from the theme in `@tingly/ui` (palette and tokens, typography variants or `fontSizes`, `radius`) — see `.design/visual-system.md` §2. `pnpm lint` runs `scripts/check-style-literals.mjs`. Colours (hex / `rgb()` / `rgba()`), literal `borderRadius` and font weights outside 400/500/600 are **strict**: any hit outside the theme fails, there is no baseline. A colour that really is fixed (a brand colour, a chart series, a scrim over an image) goes in a named module under `src/theme/` (`brand`, `dataviz`, `routeGraph`, `overlay`, `elevation`) or in `@tingly/ui`'s theme (`tone`, `overlay`, `elevation`); the canvas packages keep theirs in their own `src/colors.ts`; mock fixtures live in `src/mocks/`. `rem`/`px` font sizes are compared with a frozen baseline (`scripts/style-literals-baseline.json`), which holds one exception; run `node scripts/check-style-literals.mjs --update` after removing some so it tightens.

## Type checking

`pnpm typecheck` must pass in both the PR check and the release frontend build. The PR check also runs `pnpm test` and `pnpm lint` from `frontend/`.

`src/client/schema.d.ts` is generated and git-ignored. Run `pnpm gen:api` first in a fresh checkout or worktree: without it every API type is missing and `pnpm typecheck` reports ~140 bogus errors (implicit `any` in the MCP pages, quota types, bot types); with it the tree is clean.
