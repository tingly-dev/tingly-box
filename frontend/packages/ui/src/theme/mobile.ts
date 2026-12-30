import { fontSizes } from './fonts';
import { navFocusSx } from './nav';

import { media } from './responsive';

// Sizing for the phone shell (`.design/mobile-ui.md`). Numbers here, not in
// components, so the phone's touch targets and bars stay one decision.

export const mobile = {
  /** Smallest touch target, px. */
  tapMin: 44,
  /** Primary and docked actions (approve, send), px. */
  tapPrimary: 48,
  /** The bottom tab bar, px, above the safe area. */
  bottomNavHeight: 58,
  /** A one- or two-line list row, px. */
  rowMin: 56,
  /** Top corners of a bottom sheet, as a MUI `borderRadius` multiplier (24px). */
  sheetRadius: 3,
} as const;

/** The bottom tab bar's look, here instead of in the component so the bar's geometry,
 *  label and states are one decision (not per-component): label is the `micro` size, the
 *  selected tab is the primary colour (MUI's default) with a semibold label, and keyboard
 *  focus is the shared nav state layer (`navFocusSx`). */
export const tabBarActionSx = {
  minWidth: 0,
  minHeight: mobile.bottomNavHeight,
  ...navFocusSx,
  '& .MuiBottomNavigationAction-label': {
    fontSize: fontSizes.micro,
    '&.Mui-selected': { fontSize: fontSizes.micro, fontWeight: 600 },
  },
} as const;

/** The home-indicator inset, for anything docked to the bottom edge. */
export const safeAreaBottom = 'env(safe-area-inset-bottom, 0px)';

/** Below MUI's `sm` and a touch pointer: a phone, not a narrow desktop window. */
export const PHONE_QUERY = `${media.down('sm')} and (pointer: coarse)`;
