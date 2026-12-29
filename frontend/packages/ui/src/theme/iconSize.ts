// Icon sizes in px, as `sx={{ fontSize: iconSize.sm }}`. Four steps, so the
// same kind of icon is the same size on every page (the content area used
// 13 / 14 / 15 / 16 / 18 / 20 / 22 before). Neutral names on purpose: the rail
// and layout tokens use the same scale for navigation icons.
//
//   xs 14 - data annotations: reveal / copy / clock beside a value, a caret
//   sm 16 - actions inside a row or a table: limits, move, delete
//   md 18 - the fold chevron of a card (same as the rule card's header)
//   lg 20 - a title's own icon, an empty state's icon, navigation icons
//   24+   display icons (empty states, hero marks) stay literal, outside this scale
export const iconSize = {
  xs: 14,
  sm: 16,
  md: 18,
  lg: 20,
} as const;
