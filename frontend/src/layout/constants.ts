// Pure numeric sizing for the layout chrome. Style *objects* live in
// `./styles.ts`; this file only holds numbers so the two concerns stay split.
import { SIDEBAR_WIDTH_STANDARD } from '@tingly/ui/theme/nav';
import { radius } from '@tingly/ui/theme/radius';
import { iconSize } from '@tingly/ui/theme/iconSize';

export const activityBarWidth = 88;
export const collapsedNavSize = 48;
export const sidebarWidth = SIDEBAR_WIDTH_STANDARD;
export const headerHeight = 60;
export const footerHeight = 60;
export const navIconSize = iconSize.lg; // Primary rail and standard sidebar rows.

// --- Activity Bar Item sizing ---
// Compact rows (2026-12-20): a 20px icon over a 12px label, 48px tall.
export const activityItemMinHeight = 48;
export const activityItemGap = 0.25;
export const activityItemRadius = radius.row; // the one corner of every nav item
export const activityItemPaddingX = 0.5;
export const activityItemPaddingY = 0.75;
export const activityContainerPaddingY = 1;

// --- Activity Bar bottom-row button sizing (language / theme / feedback / user) ---
export const activityBottomItemMinHeight = 48;
