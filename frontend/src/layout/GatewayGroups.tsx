import { ListItem, ListItemButton, Typography } from '@mui/material';
import { useState, useSyncExternalStore } from 'react';
import { ChevronRight, ExpandMore } from '@/components/icons';
import { setSyncedItem } from '@/services/uiPrefs';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { mobile } from '@tingly/ui/theme/mobile';
import { NAV_ROW_SX } from '@tingly/ui/theme/nav';
import { useTranslation } from 'react-i18next';
import type { NavGroup } from './types';

const key = 'scenario.gatewayGroups';
const dashboardKey = 'dashboard.teamUsageOpen';
const subscribe = (notify: () => void) => {
    window.addEventListener('storage', notify);
    window.addEventListener(key, notify);
    window.addEventListener(dashboardKey, notify);
    return () => {
        window.removeEventListener('storage', notify);
        window.removeEventListener(key, notify);
        window.removeEventListener(dashboardKey, notify);
    };
};
const dashboardOpen = () => localStorage.getItem(dashboardKey) !== 'false';
const snapshot = () => localStorage.getItem(key);

// Absence follows the current page. After the first toggle the entire set,
// including an explicitly empty set, belongs to the user, not the router.
function readGroups(raw: string | null, current?: NavGroup): string[] {
    if (raw !== null) {
        try {
            const value: unknown = JSON.parse(raw);
            if (Array.isArray(value) && value.every(id => typeof id === 'string')) return value;
        } catch { /* Ignore malformed preferences. */ }
    }
    return current ? [current] : [];
}

export function useGatewayGroups(current?: NavGroup, editing = false) {
    const teamOpen = useSyncExternalStore(subscribe, dashboardOpen);
    const raw = useSyncExternalStore(subscribe, snapshot);
    // Editing uses the same tree, but exploring a group must not change everyday folds.
    const [preview, setPreview] = useState<string[] | null>(null);
    if (!editing && preview !== null) setPreview(null);
    const expanded = (editing && preview) || readGroups(raw, current === 'teamUsage' ? undefined : current);
    const toggle = (group: NavGroup) => {
        if (group === 'teamUsage') {
            setSyncedItem(dashboardKey, String(!teamOpen));
            window.dispatchEvent(new Event(dashboardKey));
            return;
        }
        const next = expanded.includes(group) ? expanded.filter(id => id !== group) : [...expanded, group];
        if (editing) return setPreview(next);
        setSyncedItem(key, JSON.stringify(next));
        // Keep the desktop panel, flyout and phone sheet in sync in this window too.
        window.dispatchEvent(new Event(key));
    };
    return { current, isOpen: (group: NavGroup) => group === 'teamUsage' ? teamOpen : expanded.includes(group), toggle };
}

export function GatewayHeading({ group, state, phone = false }: {
    group: NavGroup;
    state: ReturnType<typeof useGatewayGroups>;
    phone?: boolean;
}) {
    const { t } = useTranslation();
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
                <Typography component="span" sx={{ fontSize: fontSizes.sm, fontWeight: 600, color: 'inherit' }}>{group === 'teamUsage' ? t('layout.userUsage', { defaultValue: 'Team usage' }) : group}</Typography>
                <Arrow sx={{ fontSize: 16 }} />
            </ListItemButton>
        </ListItem>
    );
}
