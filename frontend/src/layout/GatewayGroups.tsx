import { ListItem, ListItemButton, Typography } from '@mui/material';
import { useState, useSyncExternalStore } from 'react';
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

export function useGatewayGroups(current?: GatewayGroup, editing = false) {
    const raw = useSyncExternalStore(subscribe, snapshot);
    // Editing uses the same tree, but exploring a group must not change everyday folds.
    const [preview, setPreview] = useState<string[] | null>(null);
    if (!editing && preview !== null) setPreview(null);
    const expanded = (editing && preview) || readGroups(raw, current);
    const toggle = (group: GatewayGroup) => {
        const next = expanded.includes(group) ? expanded.filter(id => id !== group) : [...expanded, group];
        if (editing) return setPreview(next);
        setSyncedItem(key, JSON.stringify(next));
        // Keep the desktop panel, flyout and phone sheet in sync in this window too.
        window.dispatchEvent(new Event(key));
    };
    return { current, isOpen: (group: GatewayGroup) => expanded.includes(group), toggle };
}

export function GatewayHeading({ group, state, phone = false }: {
    group: GatewayGroup;
    state: ReturnType<typeof useGatewayGroups>;
    phone?: boolean;
}) {
    const open = state.isOpen(group);
    const Arrow = open ? ExpandMore : ChevronRight;
    return (
        <ListItem disablePadding sx={{
            // Separate expanded sections, not consecutive collapsed headings.
            ...(!phone && { 'li:has(> .MuiListItemButton-root:not([aria-expanded])) + &': { mt: 0.75 } }),
        }}>
            <ListItemButton
                component="button"
                aria-expanded={open}
                onClick={() => state.toggle(group)}
                sx={{
                    ...NAV_ROW_SX,
                    minHeight: phone ? mobile.rowMin : 44,
                    pl: 1.5, pr: 1.25, py: 0.5,
                    justifyContent: 'space-between',
                    color: !open && group === state.current ? 'primary.main' : 'text.secondary',
                }}
            >
                <Typography component="span" sx={{ fontSize: fontSizes.sm, fontWeight: 600, color: 'inherit' }}>{group}</Typography>
                <Arrow sx={{ fontSize: 16 }} />
            </ListItemButton>
        </ListItem>
    );
}
