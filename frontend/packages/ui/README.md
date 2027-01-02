# @tingly/ui

Shared React and MUI primitives for Tingly Box and Projects. The host owns translations, storage keys, API calls and feature defaults.

```tsx
import { CardGrid, UnifiedCard, useTableSort } from '@tingly/ui';
import { IconToggleGroup } from '@tingly/ui/components/IconToggleGroup';
import { ViewList } from '@tingly/ui/icons';
import { radius } from '@tingly/ui/theme/radius';
```

## Component locations

| Directory under `src/components` | Responsibility |
| --- | --- |
| `layout` | Page structure, surfaces and configuration rows |
| `cards` | Card grids, cards and collapsible sections |
| `inputs` | Fields, choices, toggles and action buttons |
| `dialogs` | Dialogs, confirmation popovers and dialog headers |
| `feedback` | Status indicators, labels, notifications and guidance |
| `navigation` | Sidebar navigation |

Keep tests beside their component. Use relative imports within the package. Export shared components and their prop types from `src/index.ts`. Map each public `./components/Name` to its source file in `package.json` so consumers can keep the same import when a file moves.

Run `pnpm test packages/ui`, `pnpm typecheck` and `pnpm lint` from `frontend/`.

## Packing

`pnpm build` emits ESM + `.d.ts` into `dist/` (`vite.config.lib.ts`, `tsconfig.build.json`). In the workspace, `exports` point at `src/`; `publishConfig.exports` (derived by `scripts/sync-publish-exports.mjs`, checked on `prepack`) points the packed tarball at `dist/`. Consumers import the theme font themselves (`@fontsource-variable/inter/wght.css`) and need `@emotion/react` and `@emotion/styled` next to the peers. The package is still `"private": true`; remove that only once the release decisions are made.
