import { fontSizes } from './fonts';
import { radius } from './radius';

// A table has one of two shapes (`.design/visual-system.md` §2.4 rule 8):
//
// - Inside a card, next to a title or other content: the table sits in its own
//   frame — this sx on the TableContainer. Credentials, Bots, Team keys.
// - As the card itself (a padding-0 card whose body is a header strip and the
//   table): no frame of its own; the card's border is the frame. Dashboard and
//   usage tables, log viewers.
//
// The frame is a divider-coloured border on the card corners. The card's
// surface shows through, and the last row drops its rule so it doesn't double
// the frame's bottom edge.
export const tableFrameSx = {
    border: 1,
    borderColor: 'divider',
    borderRadius: radius.card,
    '& .MuiTableBody-root .MuiTableRow-root:last-of-type > .MuiTableCell-root': { borderBottom: 0 },
} as const;

/** The card that is itself the table (rule 8, second shape): no padding, its border is
 *  the table's frame. A header bar (below) may sit above the table. */
export const tableCardSx = {
    borderRadius: radius.card,
    border: '1px solid',
    borderColor: 'divider',
    backgroundColor: 'background.paper',
    boxShadow: 'none',
    overflow: 'hidden',
    // The card is the frame: the last row drops its rule so it doesn't double the bottom edge.
    '& .MuiTableBody-root > .MuiTableRow-root:last-of-type > .MuiTableCell-root': { borderBottom: 0 },
} as const;

/** The strip above a tableCardSx's table: a title, a count, a toolbar. Same height on
 *  every table so the first row starts at the same y. */
export const tableHeaderBarSx = {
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

/** A line break inside a header bar below `sm`: put it before the bar's actions and they
 *  take a line of their own under the title; from `sm` up it is the flexible gap that
 *  pushes them to the right. One rule for every table header bar. */
export const tableHeaderBreakSx = {
    flex: { xs: '1 1 100%', sm: 1 },
    height: { xs: 0, sm: 'auto' },
} as const;

/** A toolbar row inside a table card, under the header bar: filters, search, segmented
 *  controls. Padded like the header bar, separated from the table by the divider. */
export const tableToolbarSx = {
    px: 2.5,
    py: 1.5,
    borderBottom: '1px solid',
    borderColor: 'divider',
} as const;

/** A footer row inside a table card: a note under the table. Padded like the header
 *  bar, separated from the table by the divider. */
export const tableFooterSx = {
    px: 2.5,
    py: 1.5,
    borderTop: '1px solid',
    borderColor: 'divider',
} as const;

/** A table's title, in its header bar. */
export const tableTitleSx = { fontWeight: 600, fontSize: fontSizes.base } as const;

/** Cell paddings, in MUI spacing units. They are the theme's defaults for every body
 *  cell of an MUI table (see MuiTableCell in components/factory.ts): a table sets no
 *  row padding of its own. `regular` is a medium table; `compact` is a `size="small"`
 *  table (logs, history, pickers). */
export const tableCell = {
    regular: { x: 1.5, y: 1.25 }, // 12px / 10px — a 44px row with one 20px line
    compact: { x: 1.5, y: 0.75 }, // 12px / 6px  — a 32px row
} as const;

/** The single empty-state row of a table body: a centered cell with room above and below. */
export const tableEmptySx = { py: 6, textAlign: 'center' } as const;
