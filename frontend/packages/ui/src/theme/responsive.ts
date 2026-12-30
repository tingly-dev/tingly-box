// Responsive tokens (`.design/responsive-tokens.md`): the viewport breakpoints,
// the container-query tiers, and the helpers that spell both as a query. Page
// layout follows the viewport (`media`); a component that sits in a card or a
// split pane follows its own box (`container`). Nothing outside the theme
// writes a width threshold as a number.

/**
 * Viewport breakpoints, px. The first five are MUI's defaults, which is what
 * `theme.breakpoints` and the `{ xs, sm, md, lg }` sx keys use; `wide` is the
 * one step of our own (a dashboard row that takes a side panel).
 */
export const breakpoint = {
  xs: 0,
  /** Below it: a phone-width window — structure changes (`useNarrow`), dialogs go full screen. */
  sm: 600,
  /** Below it: the nav is a drawer (`Layout`). */
  md: 900,
  /** Below it: side panes stack or become drawers (`PaneLayout`, `SplitView`). */
  lg: 1200,
  xl: 1536,
  /** Room for a 400px side column next to a chart (Dashboard summary). */
  wide: 1280,
} as const;

export type BreakpointKey = keyof typeof breakpoint;

// MUI ends a `down()` range 0.05px short of the breakpoint so fractional
// widths (zoom, high-DPI) fall on exactly one side.
const EDGE = 0.05;

/**
 * Viewport media queries. `useMediaQuery(media.down('md'))` equals
 * `theme.breakpoints.down('md')`; use these where no theme is in reach
 * (module constants) or when the bound is not a theme key (`wide`).
 */
export const media = {
  /** Narrower than the breakpoint. */
  down: (key: BreakpointKey) => `(max-width: ${breakpoint[key] - EDGE}px)`,
  /** The breakpoint and wider. */
  up: (key: BreakpointKey) => `(min-width: ${breakpoint[key]}px)`,
  /** From one breakpoint up to (not including) the next. */
  between: (from: BreakpointKey, to: BreakpointKey) =>
    `(min-width: ${breakpoint[from]}px) and (max-width: ${breakpoint[to] - EDGE}px)`,
} as const;

/** `sx` key for a viewport query: `{ [atMedia(media.up('wide'))]: { … } }`. */
export const atMedia = (query: string) => `@media ${query}`;

/**
 * Container-query tiers, px of the container's content box. They are lower
 * than the viewport ones on purpose: a container sits beside the nav rail and
 * inside page padding, so a tier is "the width at which this component's own
 * layout changes", not a window size.
 */
export const containerTier = {
  /** A table's last column pair folds into the name cell. */
  xs: 380,
  /** A table or row drops to its stacked, phone-like form. */
  sm: 500,
  /** A table drops its secondary columns; a two-column form goes to one. */
  md: 760,
  /** A list/detail split stacks (the container's own `md` viewport step). */
  lg: breakpoint.md,
  /** A split's detail pane gets room for the full layout. */
  xl: 1350,
} as const;

export type ContainerTierKey = keyof typeof containerTier;

/**
 * `@container` sx keys. `max`/`min` take raw px for the few thresholds that
 * are measured from a toolbar's controls (Dashboard filter bar); everything
 * else names a tier with `below` / `atLeast`.
 */
export const container = {
  /** Narrower than the tier. */
  below: (tier: ContainerTierKey) => `@container (max-width: ${containerTier[tier] - EDGE}px)`,
  /** The tier and wider. */
  atLeast: (tier: ContainerTierKey) => `@container (min-width: ${containerTier[tier]}px)`,
  /** At most `px` (a measured threshold). */
  max: (px: number) => `@container (max-width: ${px}px)`,
  /** At least `px` (a measured threshold). */
  min: (px: number) => `@container (min-width: ${px}px)`,
} as const;

/** Spread onto the box whose width the `@container` keys below it measure. */
export const containerRoot = { containerType: 'inline-size' } as const;

/**
 * Grid columns. A track is `minmax(0, 1fr)` so a long cell shrinks instead of
 * stretching the grid. Fixed counts for forms and stat rows, auto-fill for
 * card walls, where the count follows the room.
 */
export const grid = {
  /** `n` equal columns. */
  cols: (n: number) => `repeat(${n}, minmax(0, 1fr))`,
  /** As many `minPx` columns as fit; never wider than the box on a narrow one. */
  fill: (minPx: number) => `repeat(auto-fill, minmax(min(100%, ${minPx}px), 1fr))`,
} as const;

/** Minimum column width of an auto-fill wall, px, by what it holds. */
export const gridMin = {
  /** A small tile: a platform, an asset thumbnail. */
  tile: 140,
  /** A gallery or library thumbnail. */
  thumb: 168,
  /** A status or summary card. */
  card: 220,
  /** A credential card (name, key, actions on one row). */
  wideCard: 460,
} as const;
