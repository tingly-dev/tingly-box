import { Box } from '@mui/material';
import type { SxProps, Theme } from '@mui/material/styles';
import type { ReactNode } from 'react';
import { pageToolbarSx } from '../../theme/page';

export interface PageToolbarProps {
  children: ReactNode;
  sx?: SxProps<Theme>;
}

/** The filter row above a list: search, filters, secondary actions, on one row. */
export default function PageToolbar({ children, sx }: PageToolbarProps) {
  return <Box role="toolbar" sx={[pageToolbarSx, ...(Array.isArray(sx) ? sx : [sx])]}>{children}</Box>;
}
