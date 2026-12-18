import { useCallback, useEffect, useRef, useSyncExternalStore } from 'react';
import type { ActivityItem, NavItem, RailSection } from './types';

const rowMatches = (row: NavItem, pathname: string) =>
    row.type !== 'divider' && !row.path.startsWith('#') && (row.match ? row.match(pathname) : row.path === pathname);

const owns = (section: RailSection, row: NavItem) =>
    row.type !== 'divider' && (row.group ? section.groups.includes(row.group) : !!section.ungrouped);

/**
 * The section a page belongs to, from the URL alone: the one owning the
 * sidebar row that matches it, else the one claiming it. A page none of them
 * own keeps the last section (`saved`), and without one the first.
 */
export function resolveActiveSection(item: ActivityItem | undefined, pathname: string, saved?: string | null): RailSection | undefined {
    const sections = item?.sections;
    if (!item || !sections?.length) return undefined;
    const row = item.children?.find(child => rowMatches(child, pathname));
    const byRow = row && sections.find(section => owns(section, row));
    if (byRow) return byRow;
    const claimed = sections.find(section => section.claims?.(pathname));
    if (claimed) return claimed;
    return sections.find(section => section.key === saved) ?? sections[0];
}

/** The rows of one section, with no leading, trailing or doubled dividers. */
export function sectionChildren(item: ActivityItem, section: RailSection): NavItem[] {
    const out: NavItem[] = [];
    for (const row of item.children ?? []) {
        if (row.type === 'divider') {
            if (out.length && out[out.length - 1].type !== 'divider') out.push(row);
        } else if (owns(section, row)) out.push(row);
    }
    if (out[out.length - 1]?.type === 'divider') out.pop();
    return out;
}

// Which expandable rail entry (an item with sections, or a group such as
// Workspace) is open: one at a time, saved per browser.
// No saved value means the Gateway is open, so the second level is visible
// on first use.
const OPEN_KEY = 'layout.railOpen';
const DEFAULT_OPEN = 'scenario';
const subscribe = (notify: () => void) => {
    window.addEventListener('storage', notify);
    window.addEventListener(OPEN_KEY, notify);
    return () => {
        window.removeEventListener('storage', notify);
        window.removeEventListener(OPEN_KEY, notify);
    };
};
const readOpen = () => localStorage.getItem(OPEN_KEY) ?? DEFAULT_OPEN;
const writeOpen = (key: string) => {
    localStorage.setItem(OPEN_KEY, key);
    // The desktop rail and the drawer's copy follow each other.
    window.dispatchEvent(new Event(OPEN_KEY));
};

/** The expandable rail entry an item opens: its group's, else its own when it has sections. */
export function railOpenKey(item: ActivityItem | undefined): string | undefined {
    if (!item) return undefined;
    if (item.railGroup) return item.railGroup.key;
    return item.sections?.length ? item.key : undefined;
}

/**
 * The accordion state of the rail. The URL leads: moving to a page of an
 * expandable item opens it (closing any other); after that the user may
 * fold it, and the fold is kept until the next move into it.
 */
export function useRailOpen(activeActivity: string, activityItems: ActivityItem[]) {
    const open = useSyncExternalStore(subscribe, readOpen);
    const target = railOpenKey(activityItems.find(item => item.key === activeActivity));
    // Starts at the current entry: a reload keeps the saved fold, and moving
    // between two items of one group (Design → Projects) is not a move into it.
    const previous = useRef(target);
    useEffect(() => {
        if (previous.current !== target && target && readOpen() !== target) writeOpen(target);
        previous.current = target;
    }, [target]);
    const isOpen = useCallback((key: string) => open === key, [open]);
    const setOpen = useCallback((key: string, next: boolean) => {
        if (next) writeOpen(key);
        else if (readOpen() === key) writeOpen('');
    }, []);
    return { isOpen, setOpen };
}
