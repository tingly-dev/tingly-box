import type { ThemeOptions } from '@mui/material/styles';
import { fontSans } from './fonts';
import { iconSize } from './iconSize';
import { textRole, typeVariants } from './text';
import { chip as chipTokens } from './chip';
import { radiusPx } from './radius';
import { formComponents } from './forms';

// One type scale, 14px-based, three weights (400 / 500 / 600). See
// `.design/visual-system.md` §2.1 for which variant each kind of text uses.
// Body text is primary ink; supporting text (body2, caption) is secondary;
// disabled ink is only for disabled things.
export const baseTypography = (textPrimary: string, textSecondary: string, _textDisabled: string): ThemeOptions['typography'] => ({
  fontFamily: fontSans,
  ...typeVariants(textPrimary, textSecondary),
  button: { fontSize: '0.8125rem', fontWeight: 500, textTransform: 'none' },
});

export const baseShape: ThemeOptions['shape'] = {
  borderRadius: 8,
};

export const baseComponents: ThemeOptions['components'] = {
  // Fields, menu items, switch / check / radio: see forms.ts.
  ...formComponents,
  // Native controls (buttons, tabs, list rows, menu items) keep the arrow
  // cursor; a hand cursor is a web-link affordance. Real links (`<a>`,
  // MuiLink) and disabled/drag states set their own cursor and are unaffected.
  MuiButtonBase: {
    styleOverrides: {
      root: {
        cursor: 'default',
      },
    },
  },
  MuiChip: {
    styleOverrides: {
      // A bare MUI chip lands on the `lg` step of `chip.ts` (24 high, 12px /
      // 500 label, radius.chip); `<Tag>` / `chipSx` set the other steps.
      root: {
        ...textRole.label,
        borderRadius: radiusPx.chip,
      },
      sizeSmall: { height: chipTokens.height.lg },
      label: { paddingLeft: chipTokens.padding.lg, paddingRight: chipTokens.padding.lg },
    },
  },
  // Icon sizes come from `iconSize` (`.design/visual-system.md` §2.5): MUI's
  // `small` (20) is the action size md (18) and the unset default (24) is lg
  // (20), so an icon without an explicit size still lands on the scale.
  // `large` (35) and explicit 24+ sizes are display icons, outside the scale.
  MuiSvgIcon: {
    styleOverrides: {
      fontSizeSmall: { fontSize: iconSize.md },
      fontSizeMedium: { fontSize: iconSize.lg },
    },
  },
  // The icon inside a Button follows the scale too (large was 22).
  MuiButton: {
    styleOverrides: {
      sizeLarge: {
        '& .MuiButton-startIcon > *:nth-of-type(1), & .MuiButton-endIcon > *:nth-of-type(1)': {
          fontSize: iconSize.lg,
        },
      },
    },
  },
  MuiCssBaseline: {
    styleOverrides: {
      '@keyframes spin': {
        '0%': { transform: 'rotate(0deg)' },
        '100%': { transform: 'rotate(360deg)' },
      },
    },
  },
};
