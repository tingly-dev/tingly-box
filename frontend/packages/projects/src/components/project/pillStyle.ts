import { fontSizes } from '@tingly/ui/theme/fonts';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { radius } from '@tingly/ui/theme/radius';

/** The pill of the row above a message box (`.design/coordinator-composer-status.md`): an issue or PR, a coordinator pill, the count and ⋯ pills. */
export const pill = {
    display: 'inline-flex', alignItems: 'center', gap: 0.5, height: 22, px: 0.75, borderRadius: radius.chip, flexShrink: 0,
    fontSize: fontSizes.sm, fontWeight: 500, whiteSpace: 'nowrap', border: 1, borderColor: 'divider', color: 'text.secondary',
    textDecoration: 'none', cursor: 'pointer', '&:hover': { borderColor: 'text.disabled', color: 'text.primary' },
    '&:focus-visible': { outline: 'none', boxShadow: (th: { palette: { primary: { main: string } } }) => `0 0 0 2px ${th.palette.primary.main}` },
    '& svg': { fontSize: iconSize.xs, mt: 0 },
} as const;

/**
 * A row of joined buttons in the pill's shape (the font size and Detailed |
 * Concise controls beside the pills): each button is a `pill` segment, the
 * outer corners rounded, the inner ones square, neighbours sharing a border.
 * Spread on the group; `button` is the buttons' class (`.MuiButton-root`,
 * `.MuiToggleButton-root`), `wrapped` when each sits in a span (a tooltip's).
 */
export function pillSegments(button: string, wrapped = false) {
    const seg = (pos: 'first' | 'last') => wrapped ? `& > span:not(:${pos}-of-type) ${button}` : `& > ${button}:not(:${pos}-of-type)`;
    return {
        display: 'inline-flex', flexShrink: 0,
        [`& ${button}`]: {
            ...pill, minWidth: 0, py: 0, lineHeight: 1, textTransform: 'none', fontVariantNumeric: 'tabular-nums', bgcolor: 'transparent',
            '&:hover': { borderColor: 'divider', color: 'text.primary', bgcolor: 'transparent' },
            '&.Mui-disabled': { borderColor: 'divider', color: 'text.disabled' },
            '&.Mui-selected, &.Mui-selected:hover': { bgcolor: 'action.selected', color: 'text.primary' },
        },
        [seg('first')]: { borderTopLeftRadius: 0, borderBottomLeftRadius: 0, ml: '-1px', borderLeft: 1, borderLeftColor: 'divider' },
        [seg('last')]: { borderTopRightRadius: 0, borderBottomRightRadius: 0 },
    } as const;
}

