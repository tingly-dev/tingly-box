import type { ElementType, ReactNode } from 'react';
import { Box, IconButton, Tooltip, Typography } from '@mui/material';
import { Add, ChevronRight, ExpandMore, Settings } from '../../icons';
import { fontSizes } from '../../theme/fonts';
import { iconSize } from '../../theme/iconSize';

/** The header's buttons (gear, "+"): quiet until hovered. */
const HEADER_BUTTON_SX = { color: 'text.secondary', '&:hover': { color: 'primary.main' } } as const;

export interface SidebarGroupHeaderProps {
    title: string;
    /** Hover text on the title link. */
    hint?: string;
    /** Where the title links to, rendered with `linkComponent` (a router link). */
    to?: string;
    linkComponent?: ElementType;
    /** The page open is this header's. */
    selected?: boolean;
    /** Status before the title. */
    start?: ReactNode;
    /** Count or extra controls before the header actions. */
    end?: ReactNode;
    /** A "+" at the end of the line. */
    action?: { label: string; onClick: () => void };
    /** A quiet icon button before the "+" (e.g. a Trash view). */
    extra?: { label: string; icon: ReactNode; onClick: () => void };
    /** A gear before the "+". */
    settings?: { label: string; onClick: () => void };
    /** A caret before the title or after all actions that folds the rows below. */
    fold?: { atEnd?: boolean; folded: boolean; toggle: () => void; label: string };
    onNavigate?: () => void;
}

/**
 * A grouped sidebar's header line: the Projects sidebar's section and group
 * headers, and Tingly Box's own grouped sidebars (Design), so a header looks
 * the same in each.
 */
export function SidebarGroupHeader({ title, hint, to, linkComponent, selected, start, end, action, extra, settings, fold, onNavigate }: SidebarGroupHeaderProps) {
    const caret = fold && (
        <IconButton
            size="small"
            aria-label={fold.label}
            aria-expanded={!fold.folded}
            onClick={fold.toggle}
            sx={{ p: fold.atEnd ? 0.5 : 0, mr: fold.atEnd ? 0 : 0.5, color: 'text.disabled', '&:hover': { color: 'text.primary' } }}
        >
            {fold.folded ? <ChevronRight sx={{ fontSize: iconSize.xs }} /> : <ExpandMore sx={{ fontSize: iconSize.xs }} />}
        </IconButton>
    );
    const titleNode = (
        <Typography noWrap sx={{ flex: 1, fontSize: fontSizes.sm, fontWeight: 600, color: selected ? 'text.primary' : 'text.secondary' }}>
            {title}
        </Typography>
    );
    return (
        <Box className="sidebar-group-header" sx={{ display: 'flex', alignItems: 'center', pl: fold ? 1.5 : 3, pr: 1.5, minHeight: 32 }}>
            {!fold?.atEnd && caret}
            {start != null && <Box sx={{ display: 'flex', alignItems: 'center', mr: 1 }}>{start}</Box>}
            {to && linkComponent ? (
                <Box
                    component={linkComponent}
                    to={to}
                    onClick={onNavigate}
                    title={hint}
                    aria-current={selected ? 'page' : undefined}
                    sx={{ flex: 1, minWidth: 0, display: 'flex', textDecoration: 'none', '&:hover .MuiTypography-root': { color: 'text.primary' } }}
                >
                    {titleNode}
                </Box>
            ) : titleNode}
            {end != null && <Box className="group-end" sx={{ ml: 1, flexShrink: 0, display: 'flex', alignItems: 'center', gap: 0.75 }}>{end}</Box>}
            {extra && (
                <Tooltip title={extra.label}>
                    <IconButton size="small" aria-label={extra.label} onClick={extra.onClick} sx={HEADER_BUTTON_SX}>
                        {extra.icon}
                    </IconButton>
                </Tooltip>
            )}
            {settings && (
                <Tooltip title={settings.label}>
                    <IconButton size="small" aria-label={settings.label} onClick={settings.onClick} sx={HEADER_BUTTON_SX}>
                        <Settings sx={{ fontSize: iconSize.md }} />
                    </IconButton>
                </Tooltip>
            )}
            {action && (
                <Tooltip title={action.label}>
                    <IconButton size="small" aria-label={action.label} onClick={action.onClick} sx={HEADER_BUTTON_SX}>
                        <Add sx={{ fontSize: iconSize.md }} />
                    </IconButton>
                </Tooltip>
            )}
            {fold?.atEnd && caret}
        </Box>
    );
}
