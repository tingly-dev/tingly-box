import { Alert, Box, Card, CardContent, Grid, Typography } from '@mui/material';
import type { SxProps, Theme } from '@mui/material/styles';
import type { ElementType, ReactNode } from 'react';
import { forwardRef } from 'react';
import { radius } from '../../theme/radius';
import { elevation } from '../../theme/elevation';
import { usePhoneShell } from '../../hooks/usePhoneShell';
import { transitions } from '../../theme/motion';

const EMPTY_SX: SxProps<Theme> = {};

/**
 * Responsive column span for a card placed inside a `CardGrid` (MUI Grid v7).
 * Each value is the number of columns (out of the grid's total, default 12)
 * the card occupies at that breakpoint. Omit a breakpoint to let it default.
 * Omit `grid` entirely to keep the legacy "auto" behavior (bare card, stacked).
 */
export interface UnifiedCardGridSpan {
  xs?: number;
  sm?: number;
  md?: number;
  lg?: number;
  xl?: number;
}

export interface UnifiedCardProps {
  title?: string | ReactNode;
  titleHeadingLevel?: 1 | 2 | 3 | 4 | 5 | 6;
  /** Space between the header and body; defaults to the standard 2-unit gap. */
  titleMarginBottom?: number | string;
  subtitle?: string | ReactNode;
  children?: ReactNode;
  size?: 'small' | 'medium' | 'large' | 'full' | 'header' | 'footer';
  variant?: 'default' | 'outlined' | 'elevated';
  // Custom width, prioritized if provided
  width?: number | string;
  // Custom height, prioritized if provided
  height?: number | string;
  /**
   * Cap the card *content*'s width on wide viewports. The card itself stays
   * full-width (consistent with every other card on the page), but the body
   * stops growing past this value so text lines and form controls don't
   * stretch uncomfortably wide. Content stays left-aligned under the title.
   * Use for settings-style cards with narrow, row-based content.
   */
  contentMaxWidth?: number | string;
  // Message support
  message?: { type: 'success' | 'error'; text: string } | null;
  onClearMessage?: () => void;
  // Header actions
  leftAction?: ReactNode;
  rightAction?: ReactNode;
  /** Opt-in header layout overrides, for example stacking actions on narrow screens. */
  headerSx?: SxProps<Theme>;
  sx?: SxProps<Theme>;
  // DOM id forwarded to the root Card — useful as a scroll/anchor target
  id?: string;
  /**
   * Make this card a grid item with the given responsive column span, so it
   * can sit beside other `grid`-enabled cards in an n×m layout inside a
   * `CardGrid`. Default `auto` (omitted) renders a bare card with no grid
   * wrapping — the legacy stacked-full-width behavior.
   */
  grid?: UnifiedCardGridSpan;
}


// Preset size configuration. Width and height are content-led by default so
// cards remain predictable inside grids, stacks, and responsive layouts.
interface PresetDimensions {
  width: string;
  minHeight?: string;
}

const presetCardDimensions: Record<string, PresetDimensions> = {
  small: {
    width: '100%',
    minHeight: '160px',
  },
  medium: {
    width: '100%',
    minHeight: '240px',
  },
  large: {
    width: '100%',
    minHeight: '360px',
  },
  full: {
    width: '100%',
  },
  header: {
    width: '100%',
  },
};

// Function to calculate card dimensions
const getCardDimensions = (
  size: 'small' | 'medium' | 'large' | 'full' | 'header' | 'footer',
  customWidth?: number | string,
  customHeight?: number | string
) => {
  const preset = presetCardDimensions[size];

  // If custom width is provided, prioritize using custom width
  const width = customWidth !== undefined
    ? customWidth
    : preset.width;

  const dimensions: {
    width: number | string;
    display: string;
    flexDirection: 'column';
    height?: number | string;
    minHeight?: string;
  } = {
    width,
    display: 'flex',
    flexDirection: 'column',
  };

  if (customHeight !== undefined) {
    dimensions.height = customHeight;
  } else if (preset.minHeight) {
    dimensions.minHeight = preset.minHeight;
  }

  return dimensions;
};

const cardVariants = {
  default: {},
  outlined: {
    borderColor: 'divider',
    boxShadow: 'none',
  },
  elevated: {
    boxShadow: elevation.lifted,
    border: 'none',
  },
};

export const UnifiedCard = forwardRef<HTMLDivElement, UnifiedCardProps>(({
  title,
  titleHeadingLevel = 2,
  titleMarginBottom = 2,
  subtitle,
  children,
  size = 'medium',
  variant = 'default',
  width,
  height,
  contentMaxWidth,
  message,
  onClearMessage,
  leftAction,
  rightAction,
  headerSx = EMPTY_SX,
  sx = EMPTY_SX,
  id,
  grid,
}, ref) => {
  // Phone shell: tighter padding, and the header's actions wrap onto their own
  // line under the title instead of squeezing it to one character per line.
  const phone = usePhoneShell();
  const card = (
    <Card
      ref={ref}
      id={id}
      sx={{
        ...getCardDimensions(size, width, height),
        ...cardVariants[variant],
        borderRadius: radius.card,
        border: '1px solid',
        borderColor: 'divider',
        backgroundColor: 'background.paper',
        boxShadow: variant === 'elevated' ? undefined : 'none',
        transition: transitions({ base: ['box-shadow'], fast: ['border-color'] }),
        '@keyframes pulse': {
          '0%': { opacity: 1 },
          '50%': { opacity: 0.5 },
          '100%': { opacity: 1 },
        },
        ...sx,
      }}
    >
      <CardContent
        sx={{
          display: 'flex',
          flexDirection: 'column',
          p: phone ? 2 : 3,
          height: '100%',
        }}
      >
        {title && (
          <Box sx={{ mb: titleMarginBottom, flexShrink: 0 }}>
            <Box sx={[
              { display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', mb: subtitle ? 1 : 0 },
              // Phone-wide screens that aren't in the phone shell wrap too (below `sm`).
              { flexWrap: phone ? 'wrap' : { xs: 'wrap', sm: 'nowrap' }, rowGap: 1 },
              ...(Array.isArray(headerSx) ? headerSx : [headerSx]),
            ]}>
              <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flex: 1 }}>
                {typeof title === 'string' || typeof title === 'number' ? (
                  <Typography
                    component={`h${titleHeadingLevel}` as ElementType}
                    variant="h4"
                    sx={{ fontWeight: 600, color: 'text.primary' }}
                  >
                    {title}
                  </Typography>
                ) : (
                  <Box
                    role="heading"
                    aria-level={titleHeadingLevel}
                    sx={{
                      typography: 'h4',
                      fontWeight: 600,
                      color: 'text.primary',
                    }}
                  >
                    {title}
                  </Box>
                )}
                {leftAction}
              </Box>
              <Box sx={{ display: 'flex', gap: 1, alignItems: 'center', flexWrap: 'wrap', flexBasis: phone ? '100%' : { xs: '100%', sm: 'auto' } }}>
                {rightAction}
              </Box>
            </Box>
            {subtitle && (typeof subtitle === 'string' || typeof subtitle === 'number' ? (
              <Typography
                variant="body2"
                sx={{
                  color: 'text.secondary',
                  maxWidth: '800px',
                  display: '-webkit-box',
                  WebkitLineClamp: 2,
                  WebkitBoxOrient: 'vertical',
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  lineHeight: 1.5,
                }}
              >
                {subtitle}
              </Typography>
            ) : (
              // A ReactNode subtitle (e.g. a path with a copy button) renders
              // as a div, not the <p> above — a <p> cannot contain block-level
              // children like a Stack without an invalid-HTML nesting warning.
              <Box
                sx={{
                  typography: 'body2',
                  color: 'text.secondary',
                  maxWidth: '800px',
                  lineHeight: 1.5,
                }}
              >
                {subtitle}
              </Box>
            ))}
          </Box>
        )}
        {message && (
          <Box sx={{ mb: 1, flexShrink: 0 }}>
            <Alert
              severity={message.type}
              onClose={onClearMessage}
            >
              {message.text}
            </Alert>
          </Box>
        )}
        <Box sx={{ flex: 1, display: 'flex', flexDirection: 'column', minHeight: 0 }}>
          <Box
            sx={{
              flex: 1,
              minHeight: 0,
              position: 'relative',
              ...(contentMaxWidth !== undefined && {
                maxWidth: contentMaxWidth,
              }),
            }}
          >
            {children}
          </Box>
        </Box>
      </CardContent>
    </Card>
  );

  // When `grid` is provided, become a responsive Grid item so the card can sit
  // beside other grid-enabled cards in an n×m layout. Omit `grid` for the
  // legacy "auto" stacked-full-width behavior.
  return grid ? <Grid size={grid}>{card}</Grid> : card;
});

UnifiedCard.displayName = 'UnifiedCard';

export default UnifiedCard;
