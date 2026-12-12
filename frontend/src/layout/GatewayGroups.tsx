import { ListItem, ListItemButton, ListItemIcon, Typography } from '@mui/material';
import { useSyncExternalStore } from 'react';
import { ChevronRight, ExpandMore } from '@/components/icons';
import { setSyncedItem } from '@/services/uiPrefs';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { mobile } from '@tingly/ui/theme/mobile';
import { NAV_ROW_SX } from '@tingly/ui/theme/nav';
import type { GatewayGroup } from './types';

const key = 'scenario.gatewayGroups';
const subscribe = (notify: () => void) => {
    window.addEventListener('storage', notify);
    window.addEventListener(key, notify);
    return () => {
        window.removeEventListener('storage', notify);
        window.removeEventListener(key, notify);
    };
};
const snapshot = () => localStorage.getItem(key);

// Absence follows the current page. After the first toggle the entire set,
// including an explicitly empty set, belongs to the user, not the router.
function readGroups(raw: string | null, current?: GatewayGroup): string[] {
    if (raw !== null) {
        try {
            const value: unknown = JSON.parse(raw);
            if (Array.isArray(value) && value.every(id => typeof id === 'string')) return value;
        } catch { /* Ignore malformed preferences. */ }
    }
    return current ? [current] : [];
}

export function useGatewayGroups(current?: GatewayGroup) {
    const raw = useSyncExternalStore(subscribe, snapshot);
    const expanded = readGroups(raw, current);
    const toggle = (group: GatewayGroup) => {
        const next = expanded.includes(group) ? expanded.filter(id => id !== group) : [...expanded, group];
        setSyncedItem(key, JSON.stringify(next));
        // Keep the desktop panel, flyout and phone sheet in sync in this window too.
        window.dispatchEvent(new Event(key));
    };
    return { current, expanded, toggle };
}

export function GatewayHeading({ group, state, phone = false }: {
    group: GatewayGroup;
    state: ReturnType<typeof useGatewayGroups>;
    phone?: boolean;
}) {
    const open = state.expanded.includes(group);
    const Arrow = open ? ExpandMore : ChevronRight;
    return (
        <ListItem disablePadding>
            <ListItemButton
                component="button"
                aria-expanded={open}
                onClick={() => state.toggle(group)}
                sx={{ ...NAV_ROW_SX, ...(phone && { minHeight: mobile.rowMin }), color: !open && group === state.current ? 'primary.main' : 'text.secondary' }}
            >
                <ListItemIcon sx={{ minWidth: 24, color: 'inherit' }}><Arrow sx={{ fontSize: 20 }} /></ListItemIcon>
                <Typography component="span" sx={{ fontSize: fontSizes.base, fontWeight: 600, color: 'inherit' }}>{group}</Typography>
            </ListItemButton>
        </ListItem>
    );
}
