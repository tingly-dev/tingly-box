// Hover and disabled for interactive elements inside a page. One rule each, so a
// button reads the same on every page (decisions: .design/layout-tokens.md §7).
//
//  - hover is a Material state layer (`action.hover`) and, for a bare icon, ink one
//    step darker (`text.primary`). Never a border, an outline or the primary colour:
//    the primary colour means "selected" / "where am I".
//  - disabled is `text.disabled` / `action.disabled` (MUI's own for buttons). Never
//    `opacity`, which also fades borders and fills and stacks on nested elements.
//  - keyboard focus shows only on :focus-visible (MUI's default, or `navFocusSx` for
//    navigation) and is not styled here.

/** A page's own icon button (toolbar, card corner, dialog header): quiet grey, dark
 *  on hover. For small icons on a data row use `iconActionSx` (selection.ts). */
export const quietIconSx = {
    color: 'text.secondary',
    '&:hover': { color: 'text.primary' },
} as const;

/** A quiet text button (e.g. "Add image"): grey ink, dark on hover; the background
 *  layer is MUI's own. */
export const quietTextButtonSx = {
    color: 'text.secondary',
    '&:hover': { color: 'text.primary' },
} as const;

// A clickable card or tile with its own border (a choice card, a picker tile) hovers
// with `'&:hover': { bgcolor: 'action.hover' }` and nothing else: the border keeps its
// colour, so the only borders that turn primary are the selected ones.

/** A disabled control: text and icons go to `text.disabled`, nothing is faded.
 *  Spread into the sx of a control MUI doesn't already grey out. */
export const disabledInkSx = {
    '&.Mui-disabled, &[aria-disabled="true"]': { color: 'text.disabled', cursor: 'default' },
} as const;

/** The "menu is open" look of a toolbar/rail button whose popover is showing
 *  (Quota, Mock profile): primary ink on `action.selected`. It is a named exception:
 *  not navigation-selected (that is solid primary) and not hover. */
export const menuOpenSx = {
    color: 'primary.main',
    bgcolor: 'action.selected',
} as const;

/** The hover of a control whose ink is a status colour (the rail's offline button):
 *  the layer tints, the ink steps to the darker shade of the same status, so the
 *  status never turns neutral under the pointer. */
export const statusHoverSx = (color: 'error' | 'warning') => ({
    color: `${color}.main`,
    '&:hover': { bgcolor: 'action.hover', color: `${color}.dark` },
}) as const;
