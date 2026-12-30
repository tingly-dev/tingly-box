// Icon sizes in px, as `sx={{ fontSize: iconSize.sm }}`. Seven steps, so the
// same kind of icon is the same size on every page (the content area used
// 13 / 14 / 15 / 16 / 18 / 20 / 22 before, the display icons 24 / 26 / 28 /
// 30 / 32 / 36 / 42 / 44 / 48 / 60 / 64). Neutral names on purpose: the rail
// and layout tokens use the same scale for navigation icons.
//
//   xs 14 - data annotations: reveal / copy / clock beside a value, a caret
//   sm 16 - actions inside a row or a table: limits, move, delete
//   md 18 - the fold chevron of a card (same as the rule card's header)
//   lg 20 - a title's own icon, navigation icons
//
// Display icons (24 and up) are not part of the rows above: they stand alone.
//
//   xl      24 - an alert / banner / status icon, the icon in an empty-state tile
//   display 32 - a dialog's status icon, a hero mark, a small empty-state icon
//   hero    48 - the large icon of an empty panel, a success mark
//
// Anything else is a one-off decoration; there is none today (the guard has no
// list of exceptions, see `.design/visual-system.md` §2.5).
export const iconSize = {
  xs: 14,
  sm: 16,
  md: 18,
  lg: 20,
  xl: 24,
  display: 32,
  hero: 48,
} as const;
