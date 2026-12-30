import { Alert, Box, Grid } from '@mui/material';
import type { SxProps, Theme } from '@mui/material/styles';
import type { ElementType, ReactNode, Ref } from 'react';
import { forwardRef } from 'react';
import { elevation } from '../../theme/elevation';
import { cardPadding } from '../../theme/card';
import { sectionTitleSx } from '../../theme/section';
import SectionCard from './SectionCard';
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
  /** Overrides on the content wrapper (padding, flex). */
  bodySx?: SxProps<Theme>;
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
  outlined: {},
  // Keeps the card border; only the shadow is added.
  elevated: {
    boxShadow: elevation.lifted,
  },
};

export const UnifiedCard = forwardRef<HTMLDivElement, UnifiedCardProps>(({
  title,
  titleHeadingLevel = 2,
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
  bodySx = EMPTY_SX,
  sx = EMPTY_SX,
  id,
  grid,
}, ref) => {
  // Phone shell: tighter padding. The header bar wraps its actions onto their
  // own line when the title leaves no room (`sectionHeaderBarSx` flex-wrap).
  const phone = usePhoneShell();
  const asArray = (v: SxProps<Theme>) => (Array.isArray(v) ? v : [v]);
  const titleComponent = `h${titleHeadingLevel}` as ElementType;
  const titleNode = title && typeof title !== 'string' && typeof title !== 'number' ? (
    <Box role="heading" aria-level={titleHeadingLevel} sx={{ typography: 'h6', ...sectionTitleSx }}>
      {title}
    </Box>
  ) : title;
  // A UnifiedCard is a section card: header bar (title, left / right actions),
  // divider, padded content. Page-level, so its content stretches to fill it.
  const card = (
    <SectionCard
      ref={ref as Ref<HTMLElement>}
      id={id}
      title={titleNode || undefined}
      titleComponent={titleComponent}
      count={leftAction}
      actions={rightAction}
      description={typeof subtitle === 'string' || typeof subtitle === 'number' ? (
        // A plain-text subtitle stays two lines at most, as before.
        <Box sx={{ display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical', overflow: 'hidden', textOverflow: 'ellipsis', lineHeight: 1.5 }}>
          {subtitle}
        </Box>
      ) : subtitle}
      padded
      headerSx={[phone ? { px: cardPadding.pagePhone } : {}, ...asArray(headerSx)]}
      bodySx={[
        { flex: 1, display: 'flex', flexDirection: 'column', minHeight: 0, ...(phone ? { p: cardPadding.pagePhone } : {}) },
        ...asArray(bodySx),
      ]}
      sx={[
        getCardDimensions(size, width, height),
        cardVariants[variant],
        { transition: transitions({ base: ['box-shadow'], fast: ['border-color'] }) },
        ...asArray(sx),
      ]}
    >
      {message && (
        <Box sx={{ mb: 1, flexShrink: 0 }}>
          <Alert severity={message.type} onClose={onClearMessage}>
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
            ...(contentMaxWidth !== undefined && { maxWidth: contentMaxWidth }),
          }}
        >
          {children}
        </Box>
      </Box>
    </SectionCard>
  );

  // When `grid` is provided, become a responsive Grid item so the card can sit
  // beside other grid-enabled cards in an n×m layout inside a `CardGrid`.
  return grid ? <Grid size={grid}>{card}</Grid> : card;
});

UnifiedCard.displayName = 'UnifiedCard';

export default UnifiedCard;
