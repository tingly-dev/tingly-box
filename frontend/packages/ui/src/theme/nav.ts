// A sidebar's nav rows: one geometry and one selected look for every list a
// sidebar shows (Tingly Box's own, the Projects sidebar), so rows are the same
// height and weight wherever they come from.

/** Row sizing. minHeight fits two text lines (primary 14px + secondary 11px)
 *  with room above and below, so rows with and without a subtitle line up.
 *  `mx` is part of the geometry (the inset from the sidebar's edge). */
export const NAV_ROW_SX = {
    mx: 1,
    minHeight: 52,
    borderRadius: 1.25,
    py: 1,
    px: 2,
} as const;

/** The compact row of the Projects sidebar: one line, as tall as its working-folder
 *  rows (32px), so projects, folders and IM entries share one rhythm. A row with a
 *  subtitle still grows to fit it. */
export const NAV_ROW_COMPACT_SX = {
    mx: 1,
    minHeight: 32,
    borderRadius: 1,
    py: 0.5,
    pl: 2,
    pr: 1.5,
} as const;

/** The selected nav item — a sidebar row or an activity-rail button: filled
 *  with the primary colour, its text and icon on it. The one selected look
 *  for navigation; selections inside a page use the soft look (selection.ts).
 *  Brand logos (an <img> in a <div>) get a white tile so a dark mark stays
 *  visible on the fill. */
export const navRowSelectedSx = {
    backgroundColor: 'primary.main',
    color: 'primary.contrastText',
    '&:hover': { backgroundColor: 'primary.main' },
    '& .MuiListItemIcon-root': { color: 'primary.contrastText' },
    '& .MuiListItemText-primary': { color: 'primary.contrastText' },
    '& img': { filter: 'none !important' },
    '& .MuiListItemIcon-root > div': { bgcolor: 'white', borderRadius: 0.5, p: 0.25 },
} as const;

/** ListItemText slotProps for a nav row: a 14px name, an 11px subtitle. */
export const navRowTextSlotProps = (active: boolean) => ({
    primary: { noWrap: true, variant: 'body2' as const, sx: { fontWeight: 500, lineHeight: 1.3, fontSize: '0.875rem' } },
    secondary: {
        variant: 'caption' as const,
        sx: {
            fontSize: '0.6875rem',
            lineHeight: 1.2,
            color: active ? 'rgba(255,255,255,0.7)' : 'text.secondary',
        },
    },
});

// ── The grouped sidebar: the Projects sidebar's look, shared with Tingly Box's
// own grouped sidebars (Design) so a header, a row and a rule are the same
// wherever they come from. ──

/** A grouped row's left padding: room for the status dots before the icon. */
export const SIDEBAR_ROW_PAD_LEFT = '10px';

/** A grouped row's icon slot: the dots (two wide) and the 16px icon, so icons
 *  and names line up in one column whether or not a row shows dots. */
export const SIDEBAR_ICON_SLOT_SX = { minWidth: 36, flexShrink: 0, display: 'inline-flex', alignItems: 'center', gap: 0.5, '& svg': { fontSize: 16 } } as const;

/** A grouped row's button (its box carries the `mx: 1` inset). */
export const sidebarRowSx = (selected: boolean) => ({
    ...NAV_ROW_COMPACT_SX,
    mx: 0,
    pl: SIDEBAR_ROW_PAD_LEFT,
    color: 'text.secondary',
    '&:hover': { backgroundColor: 'action.hover', color: 'text.primary' },
    ...(selected && navRowSelectedSx),
});

/** The box around a grouped row: the inset from the sidebar's edge. */
export const SIDEBAR_ROW_BOX_SX = { position: 'relative', mx: 1 } as const;

/** The rule between a grouped sidebar's sections, and inside a group between kinds of rows. */
export const SIDEBAR_DIVIDER_SX = { mx: 2, my: 1 } as const;
