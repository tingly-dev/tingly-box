// Centralized style objects for the layout chrome. Numeric sizing lives in
// `./constants.ts`; this file holds the sx objects / factory functions that
// were previously inlined across Layout.tsx, Sidebar.tsx, ActivityBar.tsx and
// constants.ts. Grouped by surface.

import {
    activityBottomItemMinHeight,
    activityContainerPaddingY,
    navIconSize,
    activityItemGap,
    activityItemMinHeight,
    activityItemPaddingX,
    activityItemPaddingY,
    activityItemRadius,
    collapsedNavSize,
    footerHeight,
    headerHeight,
} from './constants';
import type { SxProps } from '@mui/material';
import { alpha, type Theme } from '@mui/material/styles';
import { navFocusSx, navHoverSx } from '@tingly/ui/theme/nav';
import { radius } from '@tingly/ui/theme/radius';
import { transition } from '@tingly/ui/theme/motion';
import { space } from '@tingly/ui/theme/space';

// ---------------------------------------------------------------------------
// Layout — main content area
// ---------------------------------------------------------------------------

export const contentSx = {
    flex: 1,
    ...space.page,
    overflowY: 'auto',
    scrollBehavior: 'smooth',
    // Theme-aware: a light-grey track read as a bright stripe in dark mode.
    '&::-webkit-scrollbar': { width: 8 },
    '&::-webkit-scrollbar-track': { backgroundColor: 'transparent' },
    '&::-webkit-scrollbar-thumb': {
        backgroundColor: 'divider',
        borderRadius: radius.pill,
        '&:hover': { backgroundColor: 'text.disabled' },
    },
} as const;

const compactNavigationSx = {
    display: 'flex',
    flexShrink: 0,
    boxSizing: 'border-box',
    bgcolor: 'background.paper',
} as const;

export const collapsedRailSx = {
    ...compactNavigationSx,
    width: collapsedNavSize,
    justifyContent: 'center',
    alignItems: 'flex-start',
    pt: 0.25,
    borderRight: '1px solid',
    borderRightColor: 'divider',
} as const;

export const navigationBarSx = {
    ...compactNavigationSx,
    height: collapsedNavSize,
    alignItems: 'center',
    px: 0.25,
    borderBottom: '1px solid',
    borderBottomColor: 'divider',
} as const;

export const menuButtonSx = {
    width: 44,
    height: 44,
    '&:hover': { bgcolor: 'action.hover' },
} as const;

// ---------------------------------------------------------------------------
// ActivityBar — primary icon rail
// ---------------------------------------------------------------------------

/** A primary activity entry in the ActivityBar (icon + label stacked). */
export const activityItemSx = (extra?: Record<string, unknown>) => ({
    minHeight: activityItemMinHeight,
    mx: 0.5,
    px: activityItemPaddingX,
    py: activityItemPaddingY,
    flexDirection: 'column' as const,
    alignItems: 'center',
    justifyContent: 'center',
    gap: activityItemGap,
    position: 'relative' as const,
    color: 'text.secondary',
    borderRadius: activityItemRadius,
    cursor: 'pointer',
    // One icon size for every rail entry, whatever size the item passed.
    '& .MuiListItemIcon-root .MuiSvgIcon-root': { fontSize: navIconSize },
    ...extra,
});
/** Hover and keyboard focus on a rail entry: the one navigation look (nav.ts). */
export const railInteractionSx = { ...navHoverSx, ...navFocusSx } as const;

/** Shared sizing for the ActivityBar's icon-only bottom buttons
 *  (feedback / language / theme / user / collapse toggle). Every bottom
 *  button is the same height; only the active/hover tint differs, which the
 *  caller passes via `extra`. */
export const activityBottomItemSx = (extra?: Record<string, unknown>) => ({
    minHeight: activityBottomItemMinHeight,
    mx: 0.5,
    px: activityItemPaddingX,
    py: 0.75,
    flexDirection: 'column' as const,
    alignItems: 'center',
    justifyContent: 'center',
    gap: 0.25,
    position: 'relative' as const,
    color: 'text.secondary',
    borderRadius: activityItemRadius,
    cursor: 'pointer',
    ...extra,
});

/** Wrapper Box for a bottom-of-rail button cluster (feedback / language / theme / collapse). */
export const activityBottomClusterSx: SxProps<Theme> = {
    py: 0.5,
    display: 'flex',
    flexDirection: 'column',
    alignItems: 'center',
    justifyContent: 'center',
    flexShrink: 0,
};

/** Scrollable activity list. The native scrollbar is hidden on purpose: on
 *  platforms with non-overlay scrollbars it eats ~15px of the 88px rail, which
 *  shifts the centered icons left and misaligns them with the fixed bottom
 *  cluster. Overflow is hinted instead by scroll shadows (Lea Verou's
 *  `background-attachment: local` trick) that only appear at an edge when
 *  there is more content beyond it. */
export const activityIconsScrollSx: SxProps<Theme> = (theme) => {
    const paper = theme.palette.background.paper;
    const shadow = alpha(theme.palette.common.black, theme.palette.mode === 'dark' ? 0.5 : 0.12);
    return {
        flex: 1,
        minHeight: 0,
        py: activityContainerPaddingY,
        overflowY: 'auto',
        overflowX: 'hidden',
        scrollbarWidth: 'none',
        '&::-webkit-scrollbar': { display: 'none' },
        background: `
            linear-gradient(${paper} 30%, transparent) center top,
            linear-gradient(transparent, ${paper} 70%) center bottom,
            radial-gradient(farthest-side at 50% 0, ${shadow}, transparent) center top,
            radial-gradient(farthest-side at 50% 100%, ${shadow}, transparent) center bottom
        `,
        backgroundRepeat: 'no-repeat',
        backgroundSize: '100% 24px, 100% 24px, 100% 10px, 100% 10px',
        backgroundAttachment: 'local, local, scroll, scroll',
    };
};

export const activityRailSx: SxProps<Theme> = {
    position: 'relative',
    height: '100%',
    display: 'flex',
    flexDirection: 'column',
    bgcolor: 'background.paper',
    '&::after': {
        content: '""',
        position: 'absolute',
        top: 0,
        right: 0,
        bottom: footerHeight,
        borderRight: '1px solid',
        borderColor: 'divider',
        pointerEvents: 'none',
    },
};

/** The logo / brand cell at the top of the ActivityBar (fixed at headerHeight). */
export const activityLogoCellSx: SxProps<Theme> = {
    height: headerHeight,
    display: 'flex',
    alignItems: 'center',
    justifyContent: 'center',
    borderBottom: '1px solid',
    borderColor: 'divider',
};

export const activityLogoButtonSx: SxProps<Theme> = {
    width: 36,
    height: 36,
    display: 'flex',
    alignItems: 'center',
    justifyContent: 'center',
    textDecoration: 'none',
    cursor: 'pointer',
    transition: transition('opacity', 'base'),
    '&:hover': { opacity: 0.82 },
};

// ---------------------------------------------------------------------------
// Sidebar — secondary nav list
// ---------------------------------------------------------------------------

// Nav rows (sizing, selected look, text) live in @tingly/ui so the Projects
// sidebar draws the same rows.
export { NAV_ROW_HEIGHT, NAV_ROW_SX, navFocusSx, navHoverSx, navRowSelectedSx, navRowTextSlotProps } from '@tingly/ui/theme/nav';

export const sidebarContainerSx: SxProps<Theme> = {
    height: '100%',
    display: 'flex',
    flexDirection: 'column',
    bgcolor: 'background.paper',
    borderRight: '1px solid',
    borderColor: 'divider',
    overflow: 'hidden',
};

export const sidebarHeaderSx: SxProps<Theme> = {
    height: headerHeight,
    px: 2,
    display: 'flex',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: 1,
    borderBottom: '1px solid',
    borderColor: 'divider',
};

export const sidebarListScrollSx: SxProps<Theme> = {
    flex: 1,
    py: 1,
    overflowY: 'auto',
    '&::-webkit-scrollbar': { width: 6 },
    '&::-webkit-scrollbar-track': { backgroundColor: 'transparent' },
    '&::-webkit-scrollbar-thumb': {
        backgroundColor: 'divider',
        borderRadius: radius.pill,
        '&:hover': { backgroundColor: 'text.disabled' },
    },
};
