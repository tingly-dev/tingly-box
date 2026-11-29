import type { CSSObject } from '@mui/material/styles';

/**
 * Full-window height for the app shell and any surface meant to fill the
 * viewport. `100vh` is the base declaration on purpose: WebViews without
 * `dvh` (older WKWebView / WebKitGTK — the desktop shell's webview on some
 * machines) drop an unrecognised declaration, and a shell left at
 * `height: auto` grows with its conversation and scrolls the whole page.
 * Where `dvh` exists it wins, so the shell follows a mobile browser's
 * toolbar/keyboard instead of the larger classic viewport.
 */
export const fullViewportHeight: CSSObject = {
  height: '100vh',
  '@supports (height: 100dvh)': { height: '100dvh' },
};
