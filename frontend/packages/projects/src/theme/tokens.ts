// Projects feature tokens (`.design/heatmap-quotaring-bench-tokens.md`).
// Sizes the deeper Projects pages (popover panels, settings dialog, library,
// links, floating pane, usage rows) used to write as loose literals. They sit
// on the global space / text / radius / icon tokens and only name the widths
// and caps that belong to this package; values are the ones the pages already
// had, so the look is unchanged.

/** Width steps of the popover / peek panels hanging off a button (px). */
export const panelWidth = {
  /** Conflict badge, small confirm-style popover. */
  compact: 300,
  /** Notification control. */
  notice: 320,
  /** Thread requests list. */
  requests: 440,
  /** Status / activity / subagent lists. */
  list: 480,
  /** Link peek card. */
  peek: 500,
  /** Background tasks (rows carry a command line). */
  wide: 520,
} as const;

/** Caps every panel shares so it fits a phone: never wider than the viewport, never taller than three quarters of it. */
export const panelMax = { width: '92vw', height: '75vh', preview: '72vh' } as const;

/** `sx` for a panel body of a given width step (width + viewport cap). */
export const panelSx = (step: keyof typeof panelWidth) => ({ width: panelWidth[step], maxWidth: panelMax.width }) as const;

/** Square sizes (px) of controls and tiles on Projects pages. */
export const projectsBox = {
  /** Small icon button in a section header / row toolbar (44px on coarse pointers via the phone layer). */
  actionButton: 28,
  /** File-type tile in a published-files row. */
  fileTile: 36,
  /** Numbered step badge (Learn panel). */
  stepBadge: 22,
  /** Resize grip of the floating pane. */
  resizeGrip: 18,
} as const;

/** Project settings dialog layout. */
export const settingsLayout = { navWidth: 200, axisLabelWidth: 104 } as const;

/** Floating pane pill (the minimised window) in the bottom corner. */
export const floatingPill = { height: 36, maxWidth: 280, inset: 24 } as const;

/** Usage rows: bar track and percentage column. */
export const usageRow = { barWidth: 64, shareWidth: 42 } as const;

/** Link rows: the fixed kind-name column. */
export const linkRow = { kindWidth: 84 } as const;

/** Library: longest path chip before it ellipsizes, preview text column. */
export const libraryBox = { dirMaxWidth: 280, previewTextMax: 880, fileNameMin: 180, fileNameMax: 280 } as const;
