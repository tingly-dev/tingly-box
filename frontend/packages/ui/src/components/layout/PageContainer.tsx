import { Box } from '@mui/material';
import type { SxProps, Theme } from '@mui/material/styles';
import type { ReactNode } from 'react';
import { pageWidth, type PageWidth } from '../../theme/page';
import { projectsPageInset } from '../../theme/space';

export interface PageContainerProps {
  children: ReactNode;
  /** Max content width (`pageWidth`); centred when the area is wider. */
  width?: PageWidth;
  /**
   * Who insets the page. `host` (default): the host's content area already
   * pads it, so only the width is capped. `embedded` / `standalone`: a Projects
   * page, which pads itself (standalone also clears the floating menu button).
   */
  inset?: 'host' | 'embedded' | 'standalone';
  sx?: SxProps<Theme>;
}

/** The frame of a page whose width is capped: width, centring and, for Projects, the inset. */
export default function PageContainer({ children, width = 'default', inset = 'host', sx }: PageContainerProps) {
  return (
    <Box
      sx={[
        { maxWidth: pageWidth[width], mx: 'auto' },
        inset !== 'host' && projectsPageInset(inset === 'embedded'),
        ...(Array.isArray(sx) ? sx : [sx]),
      ]}
    >
      {children}
    </Box>
  );
}
