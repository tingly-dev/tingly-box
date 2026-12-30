import { Chip, type ChipProps } from '@mui/material';
import type { SxProps, Theme } from '@mui/material/styles';
import { chipSx, type ChipLook, type ChipSize, type ChipTone } from '../../theme/chip';

export interface TagProps extends Omit<ChipProps, 'color' | 'variant' | 'size' | 'sx'> {
  /** Meaning: neutral (default) / primary / success / warning / error / info. */
  tone?: ChipTone;
  /** `sm` 18 beside a row name, `md` 20 (default), `lg` 24 for content chips. */
  size?: ChipSize;
  /** `soft` tint (default), `outline`, or `solid` status fill. */
  look?: ChipLook;
  sx?: SxProps<Theme>;
  /** Render as another element (`span` inside a button, a router link). */
  component?: React.ElementType;
}

/**
 * The shared chip / badge / tag (`.design/chip-tokens.md`): status labels,
 * counts, permission and filter chips, type tags. Height, padding, radius,
 * text role, tone colours, icon size and hover/disabled all come from
 * `theme/chip.ts`; pass `onClick` to make it interactive.
 */
export default function Tag({ tone = 'neutral', size = 'md', look = 'soft', sx, onClick, ...rest }: TagProps) {
  return (
    <Chip
      size="small"
      {...rest}
      onClick={onClick}
      sx={[
        (theme) => chipSx(theme, { tone, size, look, interactive: Boolean(onClick || rest.clickable || (rest as { href?: string }).href) }),
        ...(Array.isArray(sx) ? sx : [sx]),
      ]}
    />
  );
}
