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
