// A sidebar of titled groups (Design: Image, Design), drawn like the Projects
// sidebar: the same header line, row, icon slot and rule, from @tingly/ui.
import { useState } from 'react';
import { Box, Divider, IconButton, List, ListItemButton, ListItemIcon, ListItemText, Tooltip } from '@mui/material';
import { Link as RouterLink, useLocation, useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Search } from '@tingly/ui/icons';
import { SidebarGroupHeader } from '@tingly/ui/components/SidebarGroupHeader';
import { StatusDots } from '@tingly/ui/components/StatusDots';
import { navRowTextSlotProps, SIDEBAR_DIVIDER_SX, SIDEBAR_ICON_SLOT_SX, SIDEBAR_ROW_BOX_SX, sidebarRowSx } from '@tingly/ui/theme/nav';
import { EnableDesign } from '@/features/design/EnableDesign';
import type { NavItem, NavItemBase } from './types';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { quietIconSx } from '@tingly/ui/theme/states';

/** One block of the list: a group under its header, or a line outside any group. */
type Block =
    | { kind: 'group'; header: NavItemBase; items: NavItem[] }
    | { kind: 'item'; item: NavItem };

/**
 * Splits the rows at their headers: a row with `sectionActionFor` opens a
 * group, which runs to the next plain divider. Dividers marked `sub` stay
 * inside it, between kinds of rows.
 */
export function groupBlocks(items: NavItem[]): Block[] {
    const blocks: Block[] = [];
    let group: Extract<Block, { kind: 'group' }> | null = null;
    for (const item of items) {
        if (item.type !== 'divider' && item.sectionActionFor) {
            group = { kind: 'group', header: item, items: [] };
            blocks.push(group);
        } else if (group && (item.type !== 'divider' || item.sub)) {
            group.items.push(item);
        } else {
            group = null;
            blocks.push({ kind: 'item', item });
        }
    }
    return blocks;
}

const FOLD_PREFIX = 'nav.group.';

const readFold = (key: string) => {
    try {
        return window.localStorage.getItem(FOLD_PREFIX + key) === 'folded';
    } catch {
        return false;
    }
};

const writeFold = (key: string, folded: boolean) => {
    try {
        window.localStorage.setItem(FOLD_PREFIX + key, folded ? 'folded' : 'open');
    } catch {
        // The fold still works for this visit.
    }
};

function Row({ item, active, onClose }: { item: NavItemBase; active: boolean; onClose: () => void }) {
    const row = (
        <Box component="li" sx={SIDEBAR_ROW_BOX_SX}>
            <ListItemButton {...(item.onActivate
                ? { onClick: item.onActivate }
                : { component: RouterLink, to: item.path, onClick: onClose, 'aria-current': active ? 'page' as const : undefined })} sx={sidebarRowSx(active)}>
                <ListItemIcon sx={{ ...SIDEBAR_ICON_SLOT_SX, color: 'inherit' }}>
                    {/* An empty dot slot, as on a Projects row, so icons line up. */}
                    <StatusDots />
                    {item.icon}
                </ListItemIcon>
                <ListItemText primary={item.label} slotProps={navRowTextSlotProps(active)} sx={{ minWidth: 0, my: 0 }} />
            </ListItemButton>
        </Box>
    );
    return item.hint ? (
        <Tooltip title={item.hint} arrow placement="right" enterDelay={800} enterNextDelay={800} slotProps={{ tooltip: { sx: { maxWidth: 280 } } }}>
            {row}
        </Tooltip>
    ) : row;
}

function Group({ header, items, current, onClose }: { header: NavItemBase; items: NavItem[]; current?: NavItem; onClose: () => void }) {
    const { t } = useTranslation();
    const navigate = useNavigate();
    const { pathname, search } = useLocation();
    const { sectionTo, sectionSearchLabel } = header;
    const title = header.sectionActionFor!;
    // Remembered per browser, like a Projects group; open until folded.
    const [folded, setFolded] = useState(() => readFold(header.path));
    const toggle = () => {
        writeFold(header.path, !folded);
        setFolded(!folded);
    };
    return (
        <Box component="section" aria-label={title}>
            <SidebarGroupHeader
                title={title}
                {...(header.sectionTo ? { to: header.sectionTo, linkComponent: RouterLink, selected: pathname === header.sectionTo, hint: header.sectionToLabel, onNavigate: onClose } : {})}
                end={sectionTo && sectionSearchLabel && (
                    <Tooltip title={sectionSearchLabel}>
                        <IconButton size="small" aria-label={sectionSearchLabel}
                            sx={quietIconSx}
                            onClick={() => {
                                const here = pathname === sectionTo;
                                navigate({ pathname: sectionTo, search: here ? search : '' }, { replace: here, state: { focusSearch: true } });
                                onClose();
                            }}>
                            <Search sx={{ fontSize: iconSize.md }} />
                        </IconButton>
                    </Tooltip>
                )}
                extra={header.sectionExtra && { label: header.sectionExtra.label, icon: header.sectionExtra.icon, onClick: () => { navigate(header.sectionExtra!.path); onClose(); } }}
                action={{ label: header.label, onClick: () => { navigate(header.path); onClose(); } }}
                fold={{ folded, toggle, label: t(folded ? 'layout.sidebar.unfold' : 'layout.sidebar.fold', { name: title }) }}
            />
            {!folded && (
                <List disablePadding>
                    {items.map((item, i) => item.type === 'divider'
                        ? <Divider key={`sub-${i}`} component="li" sx={SIDEBAR_DIVIDER_SX} />
                        : <Row key={item.path} item={item} active={current === item} onClose={onClose} />)}
                </List>
            )}
        </Box>
    );
}

/** The grouped body of a sidebar whose rows have section headers. */
export function GroupedNav({ items, current, onClose }: { items: NavItem[]; current?: NavItem; onClose: () => void }) {
    return (
        <Box component="nav" sx={{ py: 1 }}>
            {groupBlocks(items).map((block, i) => {
                if (block.kind === 'group') {
                    return <Group key={block.header.path} header={block.header} items={block.items} current={current} onClose={onClose} />;
                }
                const { item } = block;
                if (item.type === 'divider') return <Divider key={`divider-${i}`} sx={SIDEBAR_DIVIDER_SX} />;
                if (item.path === '#enable-design') return <EnableDesign key={item.path} />;
                return <List key={item.path} disablePadding><Row item={item} active={current === item} onClose={onClose} /></List>;
            })}
        </Box>
    );
}

/** Whether a sidebar's rows are grouped under headers. */
export const hasGroupHeaders = (items: NavItem[]) => items.some(item => item.type !== 'divider' && !!item.sectionActionFor);
