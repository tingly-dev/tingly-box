import { radius } from './radius';
import { sectionCardSx, sectionFooterSx, sectionHeaderBarSx, sectionTitleSx, sectionToolbarSx } from './section';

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

/** The rule that drops the last body row's line, for a section card whose content is a
 *  table (`tableCardSx` includes it). */
export const tableLastRowSx = {
    '& .MuiTableBody-root > .MuiTableRow-root:last-of-type > .MuiTableCell-root': { borderBottom: 0 },
} as const;

/** The card that is itself the table (rule 8, second shape): no padding, its border is
 *  the table's frame. A header bar (below) may sit above the table. It is the section
 *  card (`section.ts`) plus the rule that drops the last row's line. */
export const tableCardSx = {
    ...sectionCardSx,
    // The card is the frame: the last row drops its rule so it doesn't double the bottom edge.
    ...tableLastRowSx,
} as const;

/** The strip above a tableCardSx's table: a title, a count, a toolbar. Same height on
 *  every table so the first row starts at the same y. The section card's header bar. */
export const tableHeaderBarSx = sectionHeaderBarSx;

/** A toolbar row inside a table card, under the header bar. The section card's toolbar. */
export const tableToolbarSx = sectionToolbarSx;

/** A footer row inside a table card: a note under the table. The section card's footer. */
export const tableFooterSx = sectionFooterSx;

/** A table's title, in its header bar. The section card's title. */
export const tableTitleSx = sectionTitleSx;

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
