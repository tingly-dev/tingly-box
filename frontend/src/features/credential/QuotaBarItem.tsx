import React from 'react';
import { Box, Stack, Tooltip, Typography, tooltipClasses } from '@mui/material';
import type { QuotaWindow } from '@/types/quota';
import { formatQuotaRemaining, formatQuotaUsage, isCountable, quotaRemainingPercent } from '@/types/quota';
import { useTheme } from '@mui/material/styles';
import { formatNumber } from '@/utils/formatNumber';
import { getQuotaTrackColor } from '@/theme/dataviz';
import { getStatusColor, quotaTone } from '@tingly/ui/theme/status';
import { radius } from '@tingly/ui/theme/radius';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { transition } from '@tingly/ui/theme/motion';

interface QuotaBarItemProps {
  window: QuotaWindow;
  /**
   * Whether to show detailed info (used/limit, reset time)
   * If false, only shows label, bar, and percent
   * @default false
   */
  showDetails?: boolean;
  /**
   * Override the percentage text (e.g., "1/3" for resource items)
   * When set, the percent text is replaced by this value.
   */
  percentLabel?: string;
  /**
   * Force a specific bar color. When set, bypasses the default percent-based color logic.
   */
  barColor?: string;
  /**
   * Custom tooltip content. When set, replaces the default tooltip entirely.
   * Used for resource-type items (e.g., reset credits) that need per-item detail in hover.
   * The default tooltip shows usage stats and reset time.
   */
  tooltipContent?: React.ReactNode;
}

/**
 * Compact inline display of a single quota window.
 * Shows: Label + Bar + Percent, with details in tooltip.
 */
export function QuotaBarItem({ window, showDetails = false, percentLabel, barColor: forcedBarColor, tooltipContent: customTooltip }: QuotaBarItemProps) {
  const theme = useTheme();
  const getColor = (percent: number) => getStatusColor(theme, quotaTone(percent));

  // A window with no usage figure gets no bar and no percentage. It still has
  // something to say — a balance, this month's spend, an add-on whose usage
  // upstream withholds — so the figure it does have takes the bar's place
  // rather than a green one filled to 0%.
  const countable = isCountable(window);
  const remainingPercent = quotaRemainingPercent(window);
  const barColor = forcedBarColor ?? getColor(remainingPercent);

  // Format reset time
  const formatResetTime = () => {
    if (!window.resets_at) return null;

    const resetDate = new Date(window.resets_at);
    const now = new Date();
    const diffMs = resetDate.getTime() - now.getTime();
    const diffMins = Math.floor(diffMs / 60000);
    const diffHours = Math.floor(diffMs / 3600000);
    const diffDays = Math.floor(diffMs / 86400000);

    if (diffMs < 0) return 'Expired';
    if (diffMins < 60) return `in ${diffMins} min`;
    if (diffHours < 24) return `in ${diffHours}h`;
    if (diffDays < 7) return `in ${diffDays} days`;
    return resetDate.toLocaleDateString();
  };

  const resetTime = formatResetTime();
  const detailedInfo = formatQuotaRemaining(window, formatNumber);
  const usedInfo = countable ? formatQuotaUsage(window, { formatNumber }) : undefined;

  const tooltipContent = (
    <Box
      sx={{
        backgroundColor: 'background.paper',
        border: '1px solid',
        borderColor: 'divider',
        borderRadius: radius.row,
        p: 1.5,
                        maxWidth: 250,
      }}
    >
      <Typography variant="caption" sx={{ fontWeight: 600, display: 'block', mb: 0.5 }}>
        {window.label}
      </Typography>
      <Typography variant="body2" sx={{ display: 'block', mb: 0.5 }}>
        {detailedInfo}
      </Typography>
      {usedInfo && (
        <Typography variant="caption" sx={{ color: "text.secondary", display: 'block' }}>
          Used: {usedInfo}
        </Typography>
      )}
      {resetTime && (
        <Typography variant="caption" sx={{
          color: "text.secondary"
        }}>
          Resets: {resetTime}
        </Typography>
      )}
      {window.description && (
        <Typography
          variant="caption"
          sx={{
            color: "text.secondary",
            display: 'block',
            mt: 0.5
          }}>
          {window.description}
        </Typography>
      )}
    </Box>
  );

  return (
    <Tooltip
      title={customTooltip ?? tooltipContent}
      arrow
      disableInteractive
      slotProps={{
        tooltip: {
          sx: {
            backgroundColor: 'transparent',
            boxShadow: 'none',
            padding: 0,
            [`& .${tooltipClasses.arrow}`]: {
              color: 'divider',
            },
          },
        },
      }}
    >
      <Stack
        direction="row"
        spacing={0.5}
        sx={{
          alignItems: "center",
          flexShrink: 0
        }}>
        {/* Label */}
        <Typography
          variant="body2"
          sx={{
            color: "text.secondary",
            fontSize: fontSizes.sm,
            whiteSpace: 'nowrap'
          }}>
          {window.label}:
        </Typography>

        {/* Bar — only for windows with a proportion to draw */}
        {countable && <Box
          sx={{
            position: 'relative',
            width: 40,
            height: 8,
            cursor: 'pointer',
          }}
        >
          {/* Background */}
          <Box
            sx={{
              height: '100%',
              bgcolor: getQuotaTrackColor(theme),
              borderRadius: radius.row,
              position: 'relative',
              overflow: 'hidden',
            }}
          >
            {/* Fill bar */}
            <Box
              sx={{
                height: '100%',
                width: `${remainingPercent}%`,
                bgcolor: barColor,
                borderRadius: radius.row,
                transition: transition('width', 'slow'),
              }}
            />
          </Box>
        </Box>}

        {/* Percent, or the figure itself when there is no proportion */}
        <Typography
          variant="body2"
          sx={{
            color: percentLabel || !countable ? 'text.secondary' : barColor,
            fontSize: fontSizes.sm,
            whiteSpace: 'nowrap',
          }}
        >
          {percentLabel ?? (countable ? `${remainingPercent.toFixed(0)}% left` : detailedInfo)}
        </Typography>

        {/* Optional details inline */}
        {showDetails && (
          <Typography variant="caption" sx={{
            color: "text.secondary"
          }}>
            {detailedInfo}
          </Typography>
        )}
      </Stack>
    </Tooltip>
  );
}
