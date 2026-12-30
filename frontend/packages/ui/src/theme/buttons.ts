// Button geometry, one place. Colour, hover and disabled are not here: they come
// from the palette (MUI's variants) and `states.ts`. The values keep what the app
// already looked like (almost every button was `size="small"`); the theme applies
// them (components/factory.ts), so a page only picks `size` and `variant`.
// Decisions and the variant map: .design/button-tokens.md.
//
//   Button    height  font  padding-x (MUI's, kept)         icon gap
//   small       30     13   contained 10, outlined 9+1 border, text 5     8
//   medium      36     13   contained 16, outlined 15+1,       text 8     8
//   large       42     14   contained 22, outlined 21+1,       text 11    8
//
// small is the default of the app (toolbars, rows, dialogs); medium is a lone
// primary action (empty state, login); large is for hero actions. Heights are
// `min-height`, so a button that wraps still grows. The icon gap and the pull of
// the icon into the padding (-4 / -2) are MUI's own and already uniform.
import { fontSizes } from './fonts';

export const buttonSize = {
  small: { height: 30, fontSize: fontSizes.md },
  medium: { height: 36, fontSize: fontSizes.md },
  large: { height: 42, fontSize: fontSizes.base },
} as const;

/** Line box inside every button, so the height comes from `buttonSize`, not from font metrics. */
export const buttonLineHeight = '20px';

/** Minimum width of a dialog / wizard action (Back / Next, Run, Refresh), so a pair lines up. */
export const buttonMinWidth = 100;

// IconButton: the glyph comes from `iconSize`, the padding from here, so the hit
// area is glyph + 2 x padding. `size="small"` (padding 5) and the default
// (padding 8) are MUI's own and already sit on the scale; the two below are for
// icons inside a row or a line of text, passed as `sx={{ p: iconButtonPadding.compact }}`.
//
//   inline   2px + 16px glyph = 20 - beside a value (copy, remove, open)
//   compact  4px + 16px glyph = 24 - on a data row or a chip (edit, delete, close)
//   small    5px + 18px glyph = 28 - toolbar / card corner
//   medium   8px + 20px glyph = 36 - a lone icon action
export const iconButtonPadding = {
  inline: 0.25,
  compact: 0.5,
} as const;

// ToggleButton / ToggleButtonGroup: `size="small"` is the segmented control and
// is as tall as a small Button (28 + 2 border = 30); a toolbar that sits in a
// row of 36px controls (TOOLBAR_CONTROL_HEIGHT) or a 26px settings row
// (controls.ts) says so itself.
export const toggleSize = {
  small: { px: 10, fontSize: fontSizes.md },
} as const;
