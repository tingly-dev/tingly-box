// Pure numeric sizing for the layout chrome. Style *objects* live in
// `./styles.ts`; this file only holds numbers so the two concerns stay split.
export const activityBarWidth = 88;
export const sidebarWidth = 200;
export const headerHeight = 60;
export const footerHeight = 60;

// --- Activity Bar Item sizing ---
// Compact rows (2026-12-20): a 20px icon over a 12px label, 48px tall; a group
// header is a shorter row (caret over its name) so the two read differently.
export const activityItemMinHeight = 48;
export const activityItemGap = 0.25;
export const activityItemRadius = 1.25;
export const activityItemPaddingX = 0.5;
export const activityItemPaddingY = 0.75;
export const activityContainerPaddingY = 1;
export const activityIconSize = 20;
export const activityGroupHeaderMinHeight = 36;

// --- Activity Bar bottom-row button sizing (language / theme / feedback / user) ---
export const activityBottomItemMinHeight = 48;
