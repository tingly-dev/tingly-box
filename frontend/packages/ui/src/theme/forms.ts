// Form controls: one set of heights, paddings and glyph sizes for every input,
// select, menu item, switch, checkbox and radio. Colours (border, focus, error)
// stay in `ThemeTokens` / `factory.ts`; type sizes in `fonts.ts`; hover and
// disabled in `states.ts`. Design and reasoning: `.design/form-tokens.md`.
//
// `formComponents` is merged into the theme by `base.ts`, so a bare `<TextField />`,
// `<Select />`, `<Switch />` … gets all of this without a per-page `sx`.

import type { ThemeOptions } from '@mui/material/styles';
import { fontSizes } from './fonts';
import { mobile, PHONE_QUERY } from './mobile';

export const form = {
  /** Outer height of a single-line field. `compact` is the default for every field
   *  in a page, dialog or toolbar (and `TOOLBAR_CONTROL_HEIGHT`); `regular` is opt-in
   *  with `size="medium"` for a form dialog's main fields; `dense` (`denseFieldSx`)
   *  is for a field inside a single-line settings row or a search box. */
  height: { dense: 32, compact: 36, regular: 40 },
  /** Line box of the text in a field. Height = line + 2 × vertical padding. */
  lineHeight: 20,
  /** Horizontal inset of the text in a field, a menu item and a helper line: they line up. */
  padX: 14,
  /** Rows of a dropdown / menu: as tall as a compact field, so an open list reads as its field. */
  menuItem: { minHeight: 36, padX: 14 },
  /** The floating (shrunk) label: 12px, the floor for text a user reads (not MUI's 0.75 × 14 = 10.5). */
  label: { shrinkFontSize: 12 },
  /** Check / radio: glyph size and the padding around it (hit area = glyph + 2 × padding). */
  choice: { glyph: 20, pad: 9, padTouch: 12 },
} as const;

// A field is `line + 2·padY` tall (the outline is drawn inside the box, it adds nothing).
const padY = (height: number) => (height - form.lineHeight) / 2;

// Control glyphs are part of the control, not icons (`iconSize`): a check / radio
// keeps MUI's own 24 (medium) and 20 (small) so the mark fills its hit area.
const glyphStyle = {
  padding: form.choice.pad,
  '& .MuiSvgIcon-root.MuiSvgIcon-fontSizeMedium': { fontSize: 24 },
  '& .MuiSvgIcon-root.MuiSvgIcon-fontSizeSmall': { fontSize: form.choice.glyph },
  // A phone browser's narrow layout: 20 + 2 × 12 = 44, the touch minimum.
  [`@media ${PHONE_QUERY}`]: { padding: form.choice.padTouch },
};

export const formComponents: ThemeOptions['components'] = {
  // Every field defaults to compact; size="medium" is the opt-in regular one.
  MuiTextField: { defaultProps: { size: 'small' } },
  MuiFormControl: { defaultProps: { size: 'small' } },
  MuiSelect: { defaultProps: { size: 'small' } },
  MuiAutocomplete: { defaultProps: { size: 'small' } },
  MuiSwitch: { defaultProps: { size: 'small' } },
  MuiCheckbox: { defaultProps: { size: 'small' }, styleOverrides: { root: glyphStyle } },
  MuiRadio: { defaultProps: { size: 'small' }, styleOverrides: { root: glyphStyle } },

  MuiOutlinedInput: {
    // Vertical padding by size. `variants` sit before a page's own `sx` in the same
    // class, so a page's `py` still wins.
    variants: (['small', 'medium'] as const).map((size) => {
      const y = padY(form.height[size === 'small' ? 'compact' : 'regular']);
      return {
        props: { size },
        style: {
          '& .MuiOutlinedInput-input': { paddingTop: y, paddingBottom: y },
          // Multiline: the textarea has no padding of its own, the root carries it.
          '&.MuiInputBase-multiline': { paddingTop: y, paddingBottom: y },
        },
      };
    }),
    styleOverrides: {
      // The notch in the border must be as wide as the 12px shrunk label.
      notchedOutline: {
        '& legend': { fontSize: `${form.label.shrinkFontSize / 14}em` },
      },
    },
  },
  MuiInputLabel: {
    styleOverrides: {
      outlined: {
        '&.MuiInputLabel-shrink': {
          transform: `translate(${form.padX}px, -9px) scale(${form.label.shrinkFontSize / 14})`,
        },
      },
    },
  },
  MuiFormHelperText: {
    styleOverrides: {
      root: {
        fontSize: fontSizes.sm,
        lineHeight: 1.4,
        marginTop: 4,
        marginLeft: form.padX,
        marginRight: form.padX,
      },
    },
  },
  MuiMenuItem: {
    styleOverrides: {
      root: {
        minHeight: form.menuItem.minHeight,
        paddingTop: 0,
        paddingBottom: 0,
        paddingLeft: form.menuItem.padX,
        paddingRight: form.menuItem.padX,
        // Phone browsers: the 44px touch row (narrowTouchStyles asks for the same).
        [`@media ${PHONE_QUERY}`]: { minHeight: mobile.tapMin },
      },
    },
  },
  MuiFormControlLabel: {
    styleOverrides: {
      root: {
        [`@media ${PHONE_QUERY}`]: { minHeight: mobile.tapMin },
      },
    },
  },
};

/** A dense field (32px) for a single-line settings row or a search box. Spread into
 *  the `sx` of a TextField / Select. */
export const denseFieldSx = {
  '& .MuiOutlinedInput-input, & .MuiSelect-select': {
    paddingTop: padY(form.height.dense),
    paddingBottom: padY(form.height.dense),
  },
} as const;
