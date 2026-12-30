// The dots and the row geometry are @tingly/ui's, shared with Tingly Box's
// grouped sidebars; the words stay here with the Projects strings.
import { SIDEBAR_ICON_SLOT_SX, SIDEBAR_ROW_PAD_LEFT } from '@tingly/ui/theme/nav';

export { StatusDots, type StatusDotsProps } from '@tingly/ui/components/StatusDots';

/** Not drawn and not part of a link's name: a row's description (aria-describedby) points at it. */
export const VISUALLY_HIDDEN = {
    position: 'absolute', width: 1, height: 1, p: 0, m: '-1px', overflow: 'hidden', clip: 'rect(0 0 0 0)', whiteSpace: 'nowrap', border: 0,
} as const;

/** The dots in words, for hover text and screen readers; empty when none show. */
export const statusWords = (t: (key: string) => string, running?: boolean, attention?: boolean) =>
    [running && t('sidebar.statusRunning'), attention && t('sidebar.statusAttention')].filter(Boolean).join(' · ');

/** The geometry every sidebar row shares, so dots, icons and names line up in
 * one column across projects and working folders: the row's left padding, then
 * a 36px slot holding the dots (two wide) and the 16px icon. */
export const ROW_PAD_LEFT = SIDEBAR_ROW_PAD_LEFT;
export const ICON_SLOT_SX = SIDEBAR_ICON_SLOT_SX;

