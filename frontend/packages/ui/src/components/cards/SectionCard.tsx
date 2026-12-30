import { Box, ButtonBase, Collapse, Tooltip, Typography } from '@mui/material';
import type { SxProps, Theme } from '@mui/material/styles';
import { forwardRef, useCallback, useEffect, useRef, type ElementType, type KeyboardEvent, type ReactNode } from 'react';
import { usePhoneShell } from '../../hooks/usePhoneShell';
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

export interface SectionCardCollapsible {
  expanded: boolean;
  onToggle: () => void;
  /** What the fold control does ("Expand" / "Collapse"), for its tooltip and name. */
  label: string;
  /**
   * How the folded line is named: `aria-label` (the line shows something else than what
   * pressing it does) or `title` (the line's own text is its name, the hover title says
   * what pressing it does).
   */
  foldedNameAs?: 'aria-label' | 'title';
  /** The one line shown while folded (no header bar). It is the open card's first row, unchanged. */
  foldedContent?: ReactNode;
  /** Folded only: under the folded line, outside its button, so its own controls stay clickable. */
  foldedFooter?: ReactNode;
}

// Room kept at the card's right edge for the floating chevron, in both states, so a row's own
// actions never run underneath it and the first row sits in the same place folded or open. The
// phone shell has no width to spare: it just clears the chevron.
const CHEVRON_GUTTER = 6;
const PHONE_CHEVRON_GUTTER = 4;

/** The right padding (MUI spacing) a row inside a collapsible card keeps for the floating chevron. */
export const useChevronGutter = (): number => (usePhoneShell() ? PHONE_CHEVRON_GUTTER : CHEVRON_GUTTER);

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
   * The header bar's own content, in place of title / count: a custom row (a `ConfigRow`) that
   * fills the bar's left side. With `actions`, they sit to its right.
   */
  header?: ReactNode;
  /**
   * Fold control: the body folds, and the card gets a chevron that turns over while open —
   * at the header bar's right end, or (no header bar) floating at the card's top-right corner,
   * over the first row. The chevron is the only toggle while open, so `actions` stay clickable.
   * Folded, a card with `foldedContent` is that one line (the whole line is the button, the
   * chevron over its right edge) and a card with a header bar but no `foldedContent` is its
   * header bar (the whole bar is the button).
   */
  collapsible?: SectionCardCollapsible;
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
  header,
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
  const expanded = collapsible ? collapsible.expanded : true;
  const folded = !expanded;
  const titleNode =
    typeof title === 'string' || typeof title === 'number' ? (
      <Typography component={titleComponent} variant="h6" sx={sectionTitleSx}>
        {title}
      </Typography>
    ) : (
      title
    );
  const hasHeader = header != null || title != null || count != null || actions != null;
  const foldedLine = collapsible && folded && collapsible.foldedContent != null;
  // Folded with a header bar, no line of its own and no actions of its own to keep clickable: the bar is the button.
  // So title / count / header must not hold their own controls on such a card (they would toggle it too).
  const barIsButton = !!collapsible && folded && !foldedLine && hasHeader && actions == null;

  // The fold button changes with the state (the folded line or bar / the chevron), so keyboard
  // focus is handed to the new one on toggle.
  const toggleEl = useRef<HTMLElement | null>(null);
  const toggleRef = useCallback((el: HTMLElement | null) => {
    toggleEl.current = el;
  }, []);
  const refocus = useRef(false);
  useEffect(() => {
    if (refocus.current) {
      refocus.current = false;
      toggleEl.current?.focus();
    }
  }, [expanded]);
  const toggle = () => {
    refocus.current = true;
    collapsible?.onToggle();
  };
  const nameProps = collapsible
    ? collapsible.foldedNameAs === 'title'
      ? { title: collapsible.label }
      : { 'aria-label': collapsible.label }
    : {};

  const chevron = collapsible ? (
    <ExpandMore
      sx={{
        transition: transition('transform', 'base'),
        transform: expanded ? 'rotate(180deg)' : 'rotate(0deg)',
        fontSize: iconSize.md,
        color: 'text.secondary',
        flexShrink: 0,
      }}
    />
  ) : null;
  const chevronButton = collapsible ? (
    <Tooltip title={collapsible.label}>
      <ButtonBase
        ref={toggleRef}
        className="section-card-toggle"
        onClick={toggle}
        aria-expanded={expanded}
        aria-label={collapsible.label}
        sx={{ p: 0.25, borderRadius: radius.row }}
      >
        {chevron}
      </ButtonBase>
    </Tooltip>
  ) : null;
  // No header bar: the chevron floats over the card's top-right corner.
  const floatingChevron = collapsible && !hasHeader && !foldedLine;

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

  const onBarKey = (e: KeyboardEvent<HTMLElement>) => {
    if (e.target === e.currentTarget && (e.key === 'Enter' || e.key === ' ')) {
      e.preventDefault();
      toggle();
    }
  };

  return (
    <Box
      component="section"
      ref={ref}
      id={id}
      sx={[
        sectionCardSx,
        { minWidth: 0 },
        collapsible ? { position: 'relative', '& .section-card-toggle:hover svg': { color: 'text.primary' } } : {},
        padded ? { overflow: 'visible' } : {},
        ...asArray(sx),
      ]}
    >
      {foldedLine && collapsible ? (
        // The open card's first row, unchanged — only the actions on its right are left out — so
        // folding and unfolding never moves it. The whole line is the button.
        <ButtonBase
          ref={toggleRef}
          component="div"
          className="section-card-toggle"
          onClick={toggle}
          aria-expanded={false}
          {...nameProps}
          sx={{ display: 'block', width: '100%', textAlign: 'left', '&:hover': { backgroundColor: 'action.hover' } }}
        >
          {collapsible.foldedContent}
          <Box sx={{ position: 'absolute', top: 12, right: 22, p: 0.25, display: 'flex' }}>{chevron}</Box>
        </ButtonBase>
      ) : (
        hasHeader && (
          <Box
            ref={barIsButton ? toggleRef : undefined}
            {...(barIsButton
              ? {
                  role: 'button',
                  tabIndex: 0,
                  className: 'section-card-toggle',
                  'aria-expanded': false,
                  onClick: toggle,
                  onKeyDown: onBarKey,
                  ...nameProps,
                }
              : {})}
            sx={[
              sectionHeaderBarSx,
              // A folded card is its header bar alone: no rule under it.
              folded ? { borderBottom: 0 } : {},
              barIsButton ? { cursor: 'pointer', '&:hover': { backgroundColor: 'action.hover' } } : {},
              ...asArray(headerSx),
            ]}
          >
            {header != null ? (
              <Box sx={{ flex: 1, minWidth: 0 }}>{header}</Box>
            ) : (
              <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, minWidth: 0 }}>
                {titleNode}
                {count}
              </Box>
            )}
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap', ml: 'auto' }}>
              {actions}
              {collapsible && (barIsButton ? chevron : chevronButton)}
            </Box>
          </Box>
        )
      )}
      {foldedLine && collapsible?.foldedFooter}
      {floatingChevron && (
        <Box sx={{ position: 'absolute', top: 12, right: 22, zIndex: 1 }}>{chevronButton}</Box>
      )}
      {collapsible ? (
        <Collapse in={expanded} timeout={0} unmountOnExit={!keepMounted}>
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
