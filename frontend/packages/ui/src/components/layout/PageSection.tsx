import { Box, Typography } from '@mui/material';
import type { SxProps, Theme } from '@mui/material/styles';
import type { ReactNode } from 'react';
import { pageSection } from '../../theme/page';
import { space } from '../../theme/space';

export interface PageSectionProps {
  title: ReactNode;
  /** Quiet text after the title: a count, a short hint. */
  hint?: ReactNode;
  /** Right slot of the heading row (buttons stay on the row; they do not wrap under the title). */
  actions?: ReactNode;
  children?: ReactNode;
  /** Heading level of the title; the page title is h1. */
  headingLevel?: 2 | 3;
  sx?: SxProps<Theme>;
}

/** A titled group on a page: heading row (section-title role) over its body. */
export default function PageSection({ title, hint, actions, children, headingLevel = 2, sx }: PageSectionProps) {
  return (
    <Box component="section" sx={sx}>
      <Box sx={{ display: 'flex', alignItems: 'center', gap: space.stack, mb: pageSection.headGap }}>
        <Box sx={{ display: 'flex', alignItems: 'baseline', gap: pageSection.titleGap, flex: 1, minWidth: 0 }}>
          <Typography component={`h${headingLevel}`} variant="h4">{title}</Typography>
          {hint && <Typography variant="caption" sx={{ color: 'text.secondary' }}>{hint}</Typography>}
        </Box>
        {actions && <Box sx={{ display: 'flex', alignItems: 'center', gap: space.inline, flexShrink: 0 }}>{actions}</Box>}
      </Box>
      {children}
    </Box>
  );
}
