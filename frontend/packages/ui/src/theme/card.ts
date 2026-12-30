import { space } from './space';
import { radius } from './radius';

// Cards and containers: padding, outline, nesting and the title strip.
// Shadows are in `elevation.ts`; the table card (`tableCardSx`, `table.ts`) is
// this card with `overflow: hidden` and no padding. Design: `.design/card-tokens.md`.

/** Inner padding by role, in MUI spacing units (8px each: 2 = 16px). */
export const cardPadding = {
    /** A top-level section card (`UnifiedCard`): the page's own cards. */
    page: 3,
    /** The same card in the phone shell, where width is short. */
    pagePhone: 2,
    /** A plain card or `Surface` on a page: the Team / Agent content cards. */
    panel: space.card,
    /** A panel nested inside a card (a group in a dialog, a settings block). */
    inset: 2,
    /** A compact card or row-sized panel (a bot row, a stat tile, a thread notice). */
    row: space.cardCompact,
} as const;

/** The outline every card shares: a divider-coloured border on the card corners, the
 *  paper surface, no shadow (a card on the page is flat; shadows are for what floats). */
export const cardSx = {
    border: '1px solid',
    borderColor: 'divider',
    borderRadius: radius.card,
    backgroundColor: 'background.paper',
    boxShadow: 'none',
} as const;

/** A card nested inside a card: the same outline and corners, the parent's surface
 *  showing through (no fill of its own), `cardPadding.inset`. Nesting stays — the
 *  hierarchy is carried by the border, not by shadow or a darker fill. */
export const cardPanelSx = {
    border: 1,
    borderColor: 'divider',
    borderRadius: radius.card,
    p: cardPadding.inset,
} as const;

/** The same nested card at row size: a bot row, a thread notice. */
export const cardRowSx = {
    border: 1,
    borderColor: 'divider',
    borderRadius: radius.card,
    p: cardPadding.row,
} as const;

/** A quiet block inside a card (a hint, an excerpt, a summary): a soft fill, no border. */
export const cardInsetSx = {
    bgcolor: 'action.hover',
    borderRadius: radius.card,
    p: cardPadding.row,
} as const;

/** A clickable card (a choice card, a project card): hover is the state layer, and the
 *  border keeps its colour (`states.ts`). */
export const cardHoverSx = {
    cursor: 'pointer',
    '&:hover': { bgcolor: 'action.hover' },
} as const;

/** The title strip of a card (`UnifiedCard`). */
export const cardHeader = {
    /** Space between the title strip and the body. */
    gap: 2,
    /** Space between the title and its subtitle. */
    subtitleGap: 1,
    /** Title and the small action beside it. */
    inlineGap: 1,
} as const;

/** The title text of a card header. */
export const cardTitleSx = { fontWeight: 600, color: 'text.primary' } as const;
