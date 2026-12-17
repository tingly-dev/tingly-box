# @tingly/ui

Tingly's MUI theme, Tabler icons in MUI form, and page primitives.

```sh
pnpm add @tingly/ui @mui/material @emotion/react @emotion/styled @tabler/icons-react @fontsource-variable/inter
```

```tsx
import '@fontsource-variable/inter/wght.css'; // the theme's font stack expects Inter
import { ThemeProvider, CssBaseline } from '@mui/material';
import createAppTheme from '@tingly/ui/theme';
import { PageLayout, PageHeader, Surface } from '@tingly/ui';
import { Delete } from '@tingly/ui/icons';
```

Peer dependencies: `react`, `@mui/material`, `@tabler/icons-react`.

## Building / packing

`pnpm build` emits ESM + `.d.ts` into `dist/` (`vite.config.lib.ts`, `tsconfig.build.json`).
In the workspace, `exports` point at `src/` (no build needed); `publishConfig.exports`
swaps them for `dist/` when the tarball is packed (`pnpm pack`). The package is still
`"private": true` — remove that only when the release decisions are made.
