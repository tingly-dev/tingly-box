// Spacing scale and its semantic aliases. Design: `.design/spacing-tokens.md`.
//
// MUI's spacing unit is 8px, so a number in `sx` (`p: 2`) is a multiplier:
// `1` = 8px. The ladder below is a 4px grid (multipliers 0.5, 1, 1.5, 2, …)
// plus three half steps (2 / 6 / 10px) that only dense rows use. A literal
// that is on the ladder is fine at a call site; anything else is not (see
// `check-style-literals.mjs`, rule `space`). Page, section, card and panel
// spacing take the aliases, so they change in one place.

/** Every multiplier a spacing property may take. Value in px = multiplier × 8. */
export const SPACE_STEPS = [0, 0.25, 0.5, 0.75, 1, 1.25, 1.5, 2, 2.5, 3, 4, 5, 6, 8] as const;

export const space = {
  /** The page's content area: sides and top, then the bottom. */
  page: { px: { xs: 2, md: 3 }, pt: { xs: 2, md: 3 }, pb: 3 },
  /** Between the header block (title row, filter bar) and the page body. */
  header: 2,
  /** Cards or sections stacked on a page. */
  stack: 2,
  /** Groups inside one card or page (a Team's keys under the next Team's). */
  section: 3,
  /** Inner padding of a plain card. */
  card: { xs: 2, sm: 2.5 },
  /** Inner padding of a nested / soft card. */
  cardCompact: 1.5,
  /** Inner padding of a roomier panel (guide dialogs, settings blocks). */
  panel: { xs: 2, sm: 3 },
  /** Rows of a form, one under the next. */
  field: 2,
  /** Gap between items in a row: icon + label, chips, a button group. */
  inline: 1,
  /** Tighter than `inline`: a chip's icon, a badge beside a name. */
  inlineTight: 0.5,
  /** Looser than `inline`: toolbar groups, header actions. */
  inlineLoose: 1.5,
} as const;

/**
 * Padding of a Projects page body. Embedded in the host app, the host's own
 * content area already insets it (`space.page`); standalone it clears the menu
 * button on narrow screens and gets a wider side inset on desktop.
 */
export const projectsPageInset = (embedded = false) =>
  embedded
    ? ({ px: { xs: 2, md: 3 }, pt: { xs: 2, md: 3 }, pb: 6 } as const)
    : ({ px: { xs: 2, md: 4 }, pt: { xs: 7, md: 5 }, pb: 6 } as const);
