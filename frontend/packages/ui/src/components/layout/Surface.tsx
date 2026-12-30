import { Box } from '@mui/material';
import type { SxProps, Theme } from '@mui/material/styles';
import type { ReactNode } from 'react';
import { radius } from '../../theme/radius';
import { cardPadding, cardSx } from '../../theme/card';

export interface SurfaceProps {
  children: ReactNode;
  variant?: 'plain' | 'outlined' | 'soft';
  padding?: number | string | { xs?: number | string; sm?: number | string; md?: number | string };
  sx?: SxProps<Theme>;
}

const DEFAULT_PADDING = cardPadding.panel;

export default function Surface({
  children,
  variant = 'outlined',
  padding = DEFAULT_PADDING,
  sx,
}: SurfaceProps) {
  const variantSx: Record<NonNullable<SurfaceProps['variant']>, SxProps<Theme>> = {
    plain: {
      bgcolor: 'transparent',
      borderRadius: radius.card,
    },
    outlined: cardSx,
    soft: {
      ...cardSx,
      backgroundColor: 'action.hover',
    },
  };

  return (
    <Box
      sx={[
        {
          p: padding as number | string,
        },
        variantSx[variant],
        sx,
      ] as SxProps<Theme>}
    >
      {children}
    </Box>
  );
}
