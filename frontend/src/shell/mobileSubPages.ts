import type { ReactNode } from 'react';
import type { ActivityItem, NavGroup } from '@/layout/types';

export interface SubPage {
    group?: NavGroup;
    experimental?: boolean;
    hideId?: string;
    hidden?: boolean;
    path: string;
    label: string;
    subtitle?: string;
    sectionActionFor?: string;
    icon?: ReactNode;
    active: boolean;
}

/**
 * The pages the desktop sidebar lists for an activity, as groups (its
 * dividers split them). Hidden agents are left out, as on desktop outside edit
 * mode; "add" actions (`#add-profile`) are not pages. An activity whose
 * sidebar lists things rather than pages (Workspace) has none: it has its own screens.
 */
export function subPageGroups(item: ActivityItem | undefined, pathname: string, editing = false): SubPage[][] {
    if (!item || item.sidebar) return [];
    const groups: SubPage[][] = [[]];
    for (const child of item.children ?? []) {
        if (child.type === 'divider') {
            groups.push([]);
            continue;
        }
        if ((!editing && child.hidden) || (child.path.startsWith('#') && child.path !== '#enable-design')) continue;
        groups[groups.length - 1].push({
            group: child.group,
            experimental: child.experimental,
            hideId: child.hideId,
            hidden: child.hidden,
            path: child.path,
            label: child.label,
            subtitle: child.subtitle,
            sectionActionFor: child.sectionActionFor,
            icon: child.icon,
            active: child.match && !child.sectionTo ? child.match(pathname) : child.path === pathname,
        });
        // A header's own links (Design's overview and Trash) are rows here: a phone has no header buttons.
        const links = [child.sectionTo && { path: child.sectionTo, label: child.sectionToLabel ?? child.label, icon: undefined }, child.sectionExtra].filter(Boolean) as { path: string; label: string; icon?: ReactNode }[];
        for (const link of links) groups[groups.length - 1].push({ path: link.path, label: link.label, icon: link.icon, active: pathname === link.path });
    }
    return groups.filter((g) => g.length > 0);
}

/** Switching only makes sense between two or more pages. */
export const hasSubPages = (groups: SubPage[][]) => groups.reduce((n, g) => n + g.length, 0) > 1;
