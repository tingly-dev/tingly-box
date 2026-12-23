import type { ActivityItem } from './types';

/**
 * The activity a path belongs to: the one whose own path it is, or whose
 * pages claim it. A path no activity claims keeps the last one the user was
 * in (`saved`), and without one it is the Agent activity.
 */
export function resolveActiveActivity(items: ActivityItem[], pathname: string, saved: string | null): string {
    // Team and MCP links belong to Gateway even while the lists are loading.
    if (/^\/(mcp|agent\/team)(?:\/|$)/.test(pathname)) return 'scenario';
    if (pathname === '/image/api') return 'scenario';
    if (pathname === '/image' || pathname.startsWith('/image/')) return 'design';
    if (pathname === '/help') return 'help';
    const isActive = (path: string) => pathname === path;
    const isChildActive = (children?: ActivityItem['children']) =>
        children?.some(item => item.type !== 'divider' && (item.match ? item.match(pathname) : isActive(item.path))) ?? false;
    for (const item of items) {
        if (item.path && isActive(item.path)) return item.key;
        if (item.children && isChildActive(item.children)) return item.key;
    }
    // A page no row lists, claimed by a rail section (a remote host's page under Team).
    const claimed = items.find(item => item.sections?.some(section => section.claims?.(pathname)));
    if (claimed) return claimed.key;
    if (saved && items.some(item => item.key === saved)) return saved;
    return 'scenario';
}
