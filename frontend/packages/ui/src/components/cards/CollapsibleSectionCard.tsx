import { Box, ButtonBase, Card, Collapse, Tooltip } from '@mui/material';
import type { SxProps, Theme } from '@mui/material/styles';
import { useCallback, useEffect, useRef, type ReactNode } from 'react';
import { ExpandMore } from '../../icons';
import { usePhoneShell } from '../../hooks/usePhoneShell';
import { iconSize } from '../../theme/iconSize';
import { radius } from '../../theme/radius';
import { transition } from '../../theme/motion';

// Room kept at the card's right edge for the fold chevron, in both states, so
// a row's own actions never run underneath it and the first row sits in the
// same place whether the card is folded or open. The phone shell has no width
// to spare: it just clears the chevron.
const CHEVRON_GUTTER = 6;
const PHONE_CHEVRON_GUTTER = 4;

/** The right padding (MUI spacing) a row inside the card keeps for the chevron. */
export const useChevronGutter = (): number => (usePhoneShell() ? PHONE_CHEVRON_GUTTER : CHEVRON_GUTTER);

export interface CollapsibleSectionCardProps {
  expanded: boolean;
  onToggle: () => void;
  /** What the fold control does ("Expand" / "Collapse"), for its tooltip and name. */
  label: string;
  /**
   * How the folded line is named: `aria-label` (the line shows something else
   * than what pressing it does) or `title` (the line's own text is its name,
   * the hover title says what pressing it does).
   */
  foldedNameAs?: 'aria-label' | 'title';
  /** The one line shown while folded; the whole line is the button that opens the card. */
  foldedContent: ReactNode;
  /** Open only: rendered above the body, with the chevron floating over its right edge. */
  openHeader?: ReactNode;
  /** Folded only: rendered under the folded line, outside its button, so its own controls stay clickable. */
  foldedFooter?: ReactNode;
  /** The open body. */
  children?: ReactNode;
  sx?: SxProps<Theme>;
}

/**
 * A card that is one line when folded and opens into its body: the Agent
 * page's connection card, the Team page's key card. The fold control is the
 * same as the rule card's header — a chevron that turns over while open, grey
 * until hovered. Folded and open use two different buttons, so keyboard focus
 * is handed to the new one on toggle.
 */
export const CollapsibleSectionCard = ({
  expanded,
  onToggle,
  label,
  foldedNameAs = 'aria-label',
  foldedContent,
  openHeader,
  foldedFooter,
  children,
  sx,
}: CollapsibleSectionCardProps) => {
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
  const handleToggle = () => {
    refocus.current = true;
    onToggle();
  };

  const chevron = (
    <ExpandMore
      sx={{
        transition: transition('transform', 'base'),
        transform: expanded ? 'rotate(180deg)' : 'rotate(0deg)',
        fontSize: iconSize.md,
        color: 'text.secondary',
        flexShrink: 0,
      }}
    />
  );

  return (
    <Card
      sx={[
        {
          position: 'relative',
          borderRadius: radius.card,
          border: '1px solid',
          borderColor: 'divider',
          boxShadow: 'none',
          backgroundColor: 'background.paper',
          '& .section-card-toggle:hover svg': { color: 'text.primary' },
        },
        ...(Array.isArray(sx) ? sx : sx ? [sx] : []),
      ]}
    >
      {expanded ? (
        <>
          {openHeader}
          <Tooltip title={label}>
            <ButtonBase
              ref={toggleRef}
              className="section-card-toggle"
              onClick={handleToggle}
              aria-expanded
              aria-label={label}
              sx={{ position: 'absolute', top: 12, right: 22, zIndex: 1, p: 0.25, borderRadius: radius.row }}
            >
              {chevron}
            </ButtonBase>
          </Tooltip>
        </>
      ) : (
        // The open card's first row, unchanged — only the actions on its right
        // are left out — so folding and unfolding never moves it. The whole
        // line is the button.
        <ButtonBase
          ref={toggleRef}
          component="div"
          className="section-card-toggle"
          onClick={handleToggle}
          aria-expanded={false}
          {...(foldedNameAs === 'title' ? { title: label } : { 'aria-label': label })}
          sx={{ display: 'block', width: '100%', textAlign: 'left', '&:hover': { backgroundColor: 'action.hover' } }}
        >
          {foldedContent}
          <Box sx={{ position: 'absolute', top: 12, right: 22, p: 0.25, display: 'flex' }}>{chevron}</Box>
        </ButtonBase>
      )}
      {!expanded && foldedFooter}
      <Collapse in={expanded} timeout={0} unmountOnExit>
        {children}
      </Collapse>
    </Card>
  );
};

export default CollapsibleSectionCard;
