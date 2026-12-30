import { alpha, type Theme } from '@mui/material/styles';
import { content } from './content';
import { iconSize } from './iconSize';
import { radius } from './radius';
import { toneColors, type Tone } from './tone';
import { getStatusColor, type StatusTone } from './status';
import { textRole } from './text';

// Chips, badges and tags: one family. Design: `.design/chip-tokens.md`.
//
// Three heights. `sm` and `md` are `content.chipHeight` (18 / 20): `sm` beside
// a row's name, `md` beside a section title and on interactive chips (Team keys
// permissions); both use the 11px `badge` text role. `lg` is 24, the height
// MUI's own small chip had: a chip that carries real content (a model name, a
// filter, a removable value) in the 12px `label` role.
//
// Tone is the colour of the *meaning* (neutral / primary / success / warning /
// error / info) and comes from `toneColors` (a tint of the palette colour with
// legible ink, the same recipe as the soft selected look). Look is how loud it
// is: `soft` (tint, the default), `outline` (border, no fill: "off" state or a
// quiet label) and `solid` (status fill with white text: log levels, probe
// results — only for fixed status tones).

export type ChipSize = 'sm' | 'md' | 'lg';
export type ChipLook = 'soft' | 'outline' | 'solid';
export type ChipTone = Tone;

export const chip = {
  height: { sm: content.chipHeight.sm, md: content.chipHeight.md, lg: 24 },
  /** Horizontal padding of the label, px. */
  padding: { sm: 6, md: 6, lg: 8 },
  radius: radius.chip,
  text: { sm: textRole.badge, md: textRole.badge, lg: textRole.label },
  iconSize: iconSize.xs,
} as const;

export interface ChipStyleOptions {
  tone?: ChipTone;
  size?: ChipSize;
  look?: ChipLook;
  /** Adds the hover layer (a chip with `onClick`). */
  interactive?: boolean;
}

/** sx of a chip. Spread into a MUI `Chip`'s `sx`, or use `<Tag>`. */
export const chipSx = (theme: Theme, opts: ChipStyleOptions = {}) => {
  const { tone = 'neutral', size = 'md', look = 'soft', interactive = false } = opts;
  const dark = theme.palette.mode === 'dark';
  const c = toneColors(theme, tone);
  const neutral = tone === 'neutral';

  let bg: string;
  let ink: string;
  let line: string;
  let bgHover: string;
  if (look === 'solid') {
    bg = neutral ? theme.palette.text.secondary : tone === 'primary' ? theme.palette.primary.main : getStatusColor(theme, tone);
    ink = neutral ? theme.palette.getContrastText(bg) : theme.palette.common.white;
    line = 'transparent';
    bgHover = bg;
  } else if (look === 'outline') {
    bg = 'transparent';
    ink = c.ink;
    line = neutral ? theme.palette.divider : alpha(c.ink, 0.4);
    bgHover = neutral ? theme.palette.action.hover : alpha(theme.palette[tone].main, dark ? 0.2 : 0.1);
  } else {
    bg = c.bg;
    ink = c.ink;
    line = 'transparent';
    bgHover = neutral ? theme.palette.action.selected : alpha(theme.palette[tone].main, dark ? 0.28 : 0.16);
  }

  return {
    height: chip.height[size],
    borderRadius: chip.radius,
    ...chip.text[size],
    backgroundColor: bg,
    color: ink,
    border: `1px solid ${line}`,
    '& .MuiChip-label': { px: `${chip.padding[size]}px`, ...chip.text[size] },
    '& .MuiChip-icon, & .MuiChip-deleteIcon': {
      fontSize: chip.iconSize,
      color: 'inherit',
      ml: `${chip.padding[size] - 1}px`,
      mr: '-2px',
    },
    '& .MuiChip-deleteIcon': { ml: '-2px', mr: `${chip.padding[size] - 1}px` },
    ...(interactive && {
      '&.MuiChip-clickable:hover, &.MuiChip-clickable.Mui-focusVisible': { backgroundColor: bgHover },
    }),
    // Disabled is a colour, not a fade.
    '&.Mui-disabled': {
      opacity: 1,
      color: theme.palette.text.disabled,
      backgroundColor: look === 'solid' ? theme.palette.action.disabledBackground : bg === 'transparent' ? 'transparent' : theme.palette.action.hover,
      borderColor: look === 'outline' ? theme.palette.action.disabledBackground : 'transparent',
      '& .MuiChip-icon': { color: 'inherit' },
    },
  } as const;
};

/** The chip tone of a status tone (`status.ts`): critical reads as error, muted as neutral. */
export const chipTone = (tone: StatusTone): ChipTone => (tone === 'critical' ? 'error' : tone === 'muted' ? 'neutral' : tone);
