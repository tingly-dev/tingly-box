/**
 * The z-index ladder. Design: `.design/overlay-tokens.md`.
 *
 * Every value that stacks one surface over another comes from here; a raw
 * number above `LOCAL_MAX` (or `theme.zIndex.*` arithmetic) in a component is
 * rejected by `check-style-literals` (rule `zIndex`). The MUI part of the
 * ladder is handed to `createTheme({ zIndex })` (see `index.ts`), so MUI's own
 * Dialog / Drawer / Popover / Tooltip / Snackbar use the same numbers.
 *
 * Small integers (1–10) are local stacking inside one card or panel (a badge
 * over a thumbnail, a sticky header) and stay literal.
 */
export const LOCAL_MAX = 10;

export const Z_INDEX = {
  // App shell
  /** The page's own area (below the rail). */
  main: 10,
  /** The navigation rail and its sidebars. */
  rail: 100,
  /** Coach marks that point at the rail. */
  coach: 103,

  // MUI's ladder (the numbers are MUI's defaults, now named once)
  /** Floating action button (scroll to top). */
  fab: 1050,
  appBar: 1100,
  drawer: 1200,
  /** A floating pane or pill docked over the workspace (Projects). */
  pane: 1250,
  /** The scrim a maximised pane puts over its siblings. */
  paneScrim: 1260,
  /** Dialogs, and menus / popovers (a MUI Popover is a Modal too). */
  modal: 1300,
  popover: 1300,
  /** A sheet or menu opened from inside a dialog: stays above the dialog's scrim. */
  aboveModal: 1301,
  /** A hover preview that must sit just under dialogs. */
  belowModal: 1299,
  snackbar: 1400,
  /** The notification stack, over snackbars. */
  toast: 1401,
  tooltip: 1500,
} as const;

/** The subset MUI reads (`theme.zIndex`). */
export const muiZIndex = {
  appBar: Z_INDEX.appBar,
  drawer: Z_INDEX.drawer,
  modal: Z_INDEX.modal,
  snackbar: Z_INDEX.snackbar,
  tooltip: Z_INDEX.tooltip,
} as const;
