import { fontSizes } from './fonts';
import { radius } from './radius';

// The section card: a card whose body is a header bar (title, count, actions), a
// divider, and the content. The table card (`table.ts`) is this card with a table as
// its content. Design: `.design/section-card.md`.

/** The section card's outline: the card outline (`cardSx`) with `overflow: hidden`, so
 *  flush content (a table, a list of rows) is clipped to the corners. No padding of its
 *  own — the header bar, toolbar, footer and a padded body carry it. */
export const sectionCardSx = {
    borderRadius: radius.card,
    border: '1px solid',
    borderColor: 'divider',
    backgroundColor: 'background.paper',
    boxShadow: 'none',
    overflow: 'hidden',
} as const;

/** The strip on top of a section card: a title, a count, actions or tabs on the right.
 *  Same height on every section card so the first row starts at the same y. */
export const sectionHeaderBarSx = {
    minHeight: 56,
    px: 2.5,
    py: 1.5,
    display: 'flex',
    alignItems: 'center',
    justifyContent: 'space-between',
    flexWrap: 'wrap',
    gap: 1.5,
    borderBottom: '1px solid',
    borderColor: 'divider',
} as const;

/** A toolbar row under the header bar: filters, search, segmented controls. */
export const sectionToolbarSx = {
    px: 2.5,
    py: 1.5,
    borderBottom: '1px solid',
    borderColor: 'divider',
} as const;

/** A footer row under the content: a note, a total. */
export const sectionFooterSx = {
    px: 2.5,
    py: 1.5,
    borderTop: '1px solid',
    borderColor: 'divider',
} as const;

/** A section card's title, in its header bar. */
export const sectionTitleSx = { fontWeight: 600, fontSize: fontSizes.base } as const;

/** The padding of a padded body, in MUI spacing units: the header bar's `px`, so the
 *  title and the content share a left edge. */
export const sectionBodyPadding = 2.5;
