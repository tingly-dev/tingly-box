import { Box, Typography } from '@mui/material';
import type { SxProps, Theme } from '@mui/material/styles';
import type { ReactNode } from 'react';
import { pageHeader } from '../../theme/page';

export interface PageHeaderProps {
  title: ReactNode;
  subtitle?: ReactNode;
  icon?: ReactNode;
  actions?: ReactNode;
  /** Quiet status text on the title's own line (wraps under it when narrow). */
  meta?: ReactNode;
  sx?: SxProps<Theme>;
}

export default function PageHeader({ title, subtitle, icon, actions, meta, sx }: PageHeaderProps) {
  return (
    <Box
      sx={{
        display: 'flex',
        alignItems: { xs: 'stretch', sm: 'center' },
        justifyContent: 'space-between',
        flexDirection: { xs: 'column', sm: 'row' },
        gap: pageHeader.gap,
        pb: pageHeader.pb,
        borderBottom: '1px solid',
        borderColor: 'divider',
        ...sx,
      }}
    >
      <Box sx={{ minWidth: 0 }}>
        <Box sx={{ display: 'flex', alignItems: 'center', columnGap: pageHeader.titleGap, rowGap: pageHeader.titleRowGap, flexWrap: 'wrap' }}>
          {icon && (
            <Box
              aria-hidden="true"
              sx={{
                display: 'flex',
                alignItems: 'center',
                color: 'text.primary',
                flexShrink: 0,
              }}
            >
              {icon}
            </Box>
          )}
          <Typography component="h1" variant="h3" sx={{ color: 'text.primary' }}>
            {title}
          </Typography>
          {meta && <Box sx={{ minWidth: 0, ml: { sm: 1 } }}>{meta}</Box>}
        </Box>
        {subtitle && (
          <Typography
            variant="body2"
            sx={{
              mt: pageHeader.subtitleMt,
              color: 'text.secondary',
              maxWidth: pageHeader.subtitleMaxWidth,
            }}
          >
            {subtitle}
          </Typography>
        )}
      </Box>
      {actions && (
        <Box
          sx={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: { xs: 'flex-start', sm: 'flex-end' },
            gap: pageHeader.actionsGap,
            flexWrap: 'wrap',
          }}
        >
          {actions}
        </Box>
      )}
    </Box>
  );
}
