import { Box } from '@mui/material';
import type { SxProps, Theme } from '@mui/material/styles';
import type { ReactNode } from 'react';
import { radius } from '../../theme/radius';
import { space } from '../../theme/space';

export interface SurfaceProps {
  children: ReactNode;
  variant?: 'plain' | 'outlined' | 'soft';
  padding?: number | string | { xs?: number | string; sm?: number | string; md?: number | string };
  sx?: SxProps<Theme>;
}

const DEFAULT_PADDING = space.card;

export default function Surface({
  children,
  variant = 'outlined',
  padding = DEFAULT_PADDING,
  sx,
}: SurfaceProps) {
  const variantSx: Record<NonNullable<SurfaceProps['variant']>, SxProps<Theme>> = {
    plain: {
      bgcolor: 'transparent',
    },
    outlined: {
      bgcolor: 'background.paper',
      border: '1px solid',
      borderColor: 'divider',
    },
    soft: {
      bgcolor: 'action.hover',
      border: '1px solid',
      borderColor: 'divider',
    },
  };

  return (
    <Box
      sx={[
        {
          borderRadius: radius.card,
          boxShadow: 'none',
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
