# Frontend

Use this alongside the root `CLAUDE.md`. See [README.md](README.md) for setup,
the package map and verification commands.

## Imports and ownership

- Keep pages, components, hooks and API wrappers in `src/features/<domain>/`.
  List cross-domain modules in that domain's `index.ts` under `publicModules`.
  Import the listed file directly, e.g. `@/features/credential/QuotaRing`.
  The index only declares the boundary.
- In the host, use relative imports within an area and `@/` across areas.
  Omit `.ts` and `.tsx`. Put host UI shared across domains in `src/components/`.
- Within a workspace package, use relative paths. Across packages, use the
  target's declared exports, e.g. `@tingly/ui/components/PageLayout`.
- `pnpm lint` checks feature boundaries and import paths.
  `node scripts/check-import-paths.mjs --fix` rewrites imports.
  `node scripts/move-modules.mjs <from>:<to>` also updates `vi.mock` paths.

## Shared UI

- Build new components with MUI. Edit shared primitives, theme and icons in
  `packages/ui/src/`. Both the host and Projects consume `@tingly/ui`.
- Host code imports icons from `@/components/icons`, which re-exports
  `@tingly/ui/icons`. Prefer existing names like `Close` and `Add`. Adapt new
  Tabler icons with `tablerMui(IconFoo)` in `packages/ui/src/icons/index.tsx`.
  Avoid `@mui/icons-material`. Use `BrandIcons.tsx` and `ProviderIcon.tsx` for
  logos. See [icon hierarchy](../.design/icon-hierarchy.md).
- Use `CopyIconButton` for a standalone button or `useCopyFeedback` for custom
  feedback. Its `copy(text, onCopied?, onFailed?)` sets `copied` or `failed`
  for two seconds by default. Call `reset()` when the source changes.
  For writes without feedback, use `@tingly/ui/utils/clipboard`.
- Use `useInputHistory` from `@tingly/ui` for arrow-key history. The Projects
  composer accepts `history` and `historyKey`.
- In the host, send toasts through `@/hooks/useNotify`. The global
  `NotificationProvider` renders them.

## Code splitting

- In `src/routes/appRoutes.tsx`, lazy-load post-auth pages including onboarding.
  Keep `Login` eager. Shared code such as navigation must import constants and
  hooks from page-free modules like `src/features/scenario/scenarioRegistry.tsx`.
  A static import from a page can pull its dependencies into the initial bundle.
- `src/routes/routeChunks.ts` defines loaders for the dashboard, Projects shell
  and individual Projects pages. Reuse them for routing, startup preloading
  and prefetching. Projects loads markdown and highlighting through
  `packages/transcript/src/lazyView.tsx` (re-exported by Projects' `utils/lazyView.tsx`).
- Keep `tags: ['$initial']` on the `vendor` and `app` groups in `vite.config.ts`.
  Let the bundler split route-only dependencies automatically. After `pnpm build`,
  inspect the module preloads in `dist/index.html` for unexpected eager downloads.
  The Wails desktop build also uses this config via `pnpm build:dev`.

## Data loading

Use `src/services/openapi.ts` for control-plane calls. Domain API modules use
`controlRequest`, which throws `ApiError` with `status` and `body`. The `api.*`
facade uses `controlApi`. Reserve `controlFetch` for routes missing from the spec.
This layer deduplicates concurrent identical GETs. See
[refactor notes](../.design/frontend-refactor.md) §5.5.

Use `useAutoRefresh` for visible-tab polling (default 5 seconds). Return the
request promise so ticks skip pending work. Use `usePageVisibility` for a
one-off refresh after a stale interval.
See [data loading](../.design/frontend-data-loading.md) and
`scripts/measure-data-loading.mjs` for measurement.

## Style literals

Use palette tokens, typography variants or `fontSizes`, and `radius`.
`scripts/check-style-literals.mjs` rejects literal colours and border radii
outside designated modules, and font weights outside 400, 500 and 600.
Keep host colours in `src/theme/` (`brand`, `dataviz`, `routeGraph`), shared
tokens in `packages/ui/src/theme/` (including `overlay` and `elevation`),
canvas colours in each package's `src/colors.ts` and fixtures in `src/mocks/`.
After removing legacy font sizes, run
`node scripts/check-style-literals.mjs --update` to tighten the baseline.
See [visual system](../.design/visual-system.md) §2.

## Type checking

Regenerate the ignored `src/client/schema.d.ts` with `pnpm gen:api` in a fresh
checkout and after changes to `../openapi.json`. PR checks run `pnpm typecheck`,
`pnpm test` and `pnpm lint`. The release frontend build also requires type checking.
