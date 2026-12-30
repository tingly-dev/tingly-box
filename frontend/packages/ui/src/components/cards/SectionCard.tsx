import { Box, ButtonBase, Collapse, Typography } from '@mui/material';
import type { SxProps, Theme } from '@mui/material/styles';
import { forwardRef, type ElementType, type ReactNode } from 'react';
import { ExpandMore } from '../../icons';
import { cardHeader } from '../../theme/card';
import { iconSize } from '../../theme/iconSize';
import { transition } from '../../theme/motion';
import { radius } from '../../theme/radius';
import {
  sectionBodyPadding,
  sectionCardSx,
  sectionFooterSx,
  sectionHeaderBarSx,
  sectionTitleSx,
  sectionToolbarSx,
} from '../../theme/section';

export interface SectionCardProps {
  /** The header bar's title. A string gets the title style; a node is placed as is. Without a title (and count, actions, collapsible) there is no header bar. */
  title?: ReactNode;
  /** A line of secondary text at the top of the content, under the header bar. */
  description?: ReactNode;
  /** Heading element of a string title. Default `h3`. */
  titleComponent?: ElementType;
  /** A count or badge beside the title (a `<Tag>`, "12 samples"). */
  count?: ReactNode;
  /** Right side of the header bar: range / view controls, legend, tabs, a primary action. */
  actions?: ReactNode;
  /**
   * Fold control: the header bar gets a chevron at its right end and the body folds.
   * The chevron is the only toggle, so `actions` stay clickable.
   */
  collapsible?: { expanded: boolean; onToggle: () => void; label: string };
  /** A row under the header bar: filters, search, segmented controls. */
  toolbar?: ReactNode;
  /** A row under the content: a note, a total. */
  footer?: ReactNode;
  /**
   * `false` (default): the content is flush with the card's edges — a table, a list of
   * rows, a list of nested cards that bring their own gaps. `true`: the content sits in
   * the card's padding — a chart, a form, a grid of nested cards.
   * A padded card does not clip (`overflow: visible`) so chart tooltips can reach past the card edge.
   */
  padded?: boolean;
  /** Overrides on the header bar (stack the actions on narrow widths). */
  headerSx?: SxProps<Theme>;
  /** Keep the body mounted while folded (default: unmounted, so local state in it resets). */
  keepMounted?: boolean;
  /** Extra sx on the content wrapper (a `maxHeight` with `overflow: auto`, a flex column). */
  bodySx?: SxProps<Theme>;
  sx?: SxProps<Theme>;
  id?: string;
  children?: ReactNode;
}

const asArray = (sx?: SxProps<Theme>) => (Array.isArray(sx) ? sx : sx ? [sx] : []);

/**
 * The section card: header bar (56px: title, count, actions), divider, content, with an
 * optional toolbar row and footer. The table card (`tableCardSx`) is the same skeleton with
 * a table as the content. One level of header: a card nested inside a section card keeps
 * `cardPanelSx` / `cardRowSx` and does not repeat the bar. Not for KPI tiles, project /
 * gallery / template cards, dialogs, or empty-state / hero cards.
 */
export const SectionCard = forwardRef<HTMLElement, SectionCardProps>(({
  title,
  titleComponent = 'h3',
  description,
  count,
  actions,
  collapsible,
  toolbar,
  footer,
  padded = false,
  headerSx,
  bodySx,
  keepMounted = false,
  sx,
  id,
  children,
}, ref) => {
  const open = collapsible ? collapsible.expanded : true;
  const titleNode =
    typeof title === 'string' || typeof title === 'number' ? (
      <Typography component={titleComponent} variant="h6" sx={sectionTitleSx}>
        {title}
      </Typography>
    ) : (
      title
    );
  const body = (
    <>
      {toolbar && <Box sx={sectionToolbarSx}>{toolbar}</Box>}
      <Box sx={[padded ? { p: sectionBodyPadding } : {}, ...asArray(bodySx)]}>
        {description && (
          <Box sx={{ typography: 'body2', color: 'text.secondary', maxWidth: 800, mb: cardHeader.gap, ...(padded ? {} : { px: sectionBodyPadding, pt: 1.5 }) }}>
            {description}
          </Box>
        )}
        {children}
      </Box>
      {footer && <Box sx={sectionFooterSx}>{footer}</Box>}
    </>
  );

  const hasHeader = title != null || count != null || actions != null || !!collapsible;

  return (
    <Box component="section" ref={ref} id={id} sx={[sectionCardSx, { minWidth: 0 }, padded ? { overflow: 'visible' } : {}, ...asArray(sx)]}>
      {hasHeader && (
        <Box
          sx={[
            sectionHeaderBarSx,
            // A folded card is its header bar alone: no rule under it.
            !open ? { borderBottom: 0 } : {},
            ...asArray(headerSx),
          ]}
        >
          <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, minWidth: 0 }}>
            {titleNode}
            {count}
          </Box>
          <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap', ml: 'auto' }}>
            {actions}
            {collapsible && (
              <ButtonBase
                onClick={collapsible.onToggle}
                aria-expanded={collapsible.expanded}
                aria-label={collapsible.label}
                title={collapsible.label}
                sx={{ p: 0.25, borderRadius: radius.row, '&:hover svg': { color: 'text.primary' } }}
              >
                <ExpandMore
                  sx={{
                    transition: transition('transform', 'base'),
                    transform: collapsible.expanded ? 'rotate(180deg)' : 'rotate(0deg)',
                    fontSize: iconSize.md,
                    color: 'text.secondary',
                  }}
                />
              </ButtonBase>
            )}
          </Box>
        </Box>
      )}
      {collapsible ? (
        <Collapse in={open} timeout={0} unmountOnExit={!keepMounted}>
          {body}
        </Collapse>
      ) : (
        body
      )}
    </Box>
  );
});

SectionCard.displayName = 'SectionCard';

export default SectionCard;
