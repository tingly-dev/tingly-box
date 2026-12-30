import { ListItem, ListItemButton, Typography } from '@mui/material';
import { useState, useSyncExternalStore } from 'react';
import { ChevronRight, ExpandMore } from '@/components/icons';
import { setSyncedItem } from '@/services/uiPrefs';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { mobile } from '@tingly/ui/theme/mobile';
import { NAV_ROW_HEIGHT, NAV_ROW_SX } from '@tingly/ui/theme/nav';
import { useTranslation } from 'react-i18next';
import type { NavGroup } from './types';
import { iconSize } from '@tingly/ui/theme/iconSize';

const key = 'scenario.gatewayGroups';
const dashboardKeys = {
    dashboardOverview: 'dashboard.overviewOpen',
    teamUsage: 'dashboard.teamUsageOpen',
} as const;
const events = ['storage', key, ...Object.values(dashboardKeys)];
const subscribe = (notify: () => void) => {
    for (const event of events) window.addEventListener(event, notify);
    return () => {
        for (const event of events) window.removeEventListener(event, notify);
    };
};
const snapshot = () => localStorage.getItem(key);
const overviewOpen = () => localStorage.getItem(dashboardKeys.dashboardOverview) !== 'false';
const teamsOpen = () => localStorage.getItem(dashboardKeys.teamUsage) !== 'false';
const isDashboardGroup = (group: NavGroup): group is keyof typeof dashboardKeys => Object.hasOwn(dashboardKeys, group);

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
    const dashboard = {
        dashboardOverview: useSyncExternalStore(subscribe, overviewOpen),
        teamUsage: useSyncExternalStore(subscribe, teamsOpen),
    };
    const raw = useSyncExternalStore(subscribe, snapshot);
    // Editing uses the same tree, but exploring a group must not change everyday folds.
    const [preview, setPreview] = useState<string[] | null>(null);
    if (!editing && preview !== null) setPreview(null);
    const expanded = (editing && preview) || readGroups(raw, current && isDashboardGroup(current) ? undefined : current);
    const toggle = (group: NavGroup) => {
        if (isDashboardGroup(group)) {
            const dashboardKey = dashboardKeys[group];
            setSyncedItem(dashboardKey, String(!dashboard[group]));
            window.dispatchEvent(new Event(dashboardKey));
            return;
        }
        const next = expanded.includes(group) ? expanded.filter(id => id !== group) : [...expanded, group];
        if (editing) return setPreview(next);
        setSyncedItem(key, JSON.stringify(next));
        // Keep the desktop panel, flyout and phone sheet in sync in this window too.
        window.dispatchEvent(new Event(key));
    };
    return { current, isOpen: (group: NavGroup) => isDashboardGroup(group) ? dashboard[group] : expanded.includes(group), toggle };
}

export function GatewayHeading({ group, state, phone = false }: {
    group: NavGroup;
    state: ReturnType<typeof useGatewayGroups>;
    phone?: boolean;
}) {
    const { t } = useTranslation();
    const label = group === 'dashboardOverview' ? t('layout.dashboardOverview', { defaultValue: 'Overview' })
        : group === 'teamUsage' ? t('layout.userUsage', { defaultValue: 'Team usage' }) : group;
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
                    minHeight: phone ? mobile.rowMin : NAV_ROW_HEIGHT.regular,
                    pl: 1.5, pr: 1.25, py: 0.5,
                    justifyContent: 'space-between',
                    color: !open && group === state.current ? 'primary.main' : 'text.secondary',
                }}
            >
                <Typography component="span" sx={{ fontSize: fontSizes.sm, fontWeight: 600, color: 'inherit' }}>{label}</Typography>
                <Arrow sx={{ fontSize: iconSize.sm }} />
            </ListItemButton>
        </ListItem>
    );
}
