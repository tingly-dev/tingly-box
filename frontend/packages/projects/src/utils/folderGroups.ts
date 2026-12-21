/**
 * Workdir groups (.design/workdir-groups.md): a folder can have more than one
 * group, each a folder project with its own id, name, sessions and chats. The
 * Workdir page is addressed by the folder's path plus the group's id
 * (`group`); a link with only the path means the folder's first group, the
 * same one the server picks for a path alone (oldest live group).
 */
import { folderName } from './format';

/** What a group needs to be told apart and ordered. */
export interface FolderGroup {
    id: string;
    path?: string;
    name?: string;
    created_at?: string;
    archived_at?: string | null;
}

/** The trailing slash is not part of a folder. */
export const samePath = (a: string, b: string) => a.replace(/[\\/]+$/, '') === b.replace(/[\\/]+$/, '');

/** The groups of the folder at path, in path look-up order: live ones first, then the oldest. */
export function groupsOf<T extends FolderGroup>(folders: readonly T[] | null | undefined, path: string): T[] {
    if (!folders || !path) return [];
    return folders.filter((f) => !!f.path && samePath(f.path, path)).sort((a, b) =>
        Number(!!a.archived_at) - Number(!!b.archived_at) || (a.created_at ?? '').localeCompare(b.created_at ?? ''));
}

/** The group a page shows: the one its id names, else the first group of its path. */
export function pickGroup<T extends FolderGroup>(folders: readonly T[] | null | undefined, path: string, id?: string | null): T | undefined {
    if (id) {
        const byId = folders?.find((f) => f.id === id && !!f.path && samePath(f.path, path));
        if (byId) return byId;
    }
    return groupsOf(folders, path)[0];
}

/** A group's label: its name, or the folder's when it has none. */
export function groupName(f: FolderGroup): string {
    return f.name?.trim() || folderName(f.path ?? '');
}

/** `href` (a folder page link) for one group of it. */
export function groupHref(href: string, id?: string): string {
    return id ? `${href}${href.includes('?') ? '&' : '?'}group=${encodeURIComponent(id)}` : href;
}

/** The name a new group of a folder is offered: the folder's, else "<folder> (N)", the first N free. */
export function suggestGroupName(groups: readonly FolderGroup[], path: string): string {
    const base = folderName(path);
    const taken = new Set(groups.filter((g) => !g.archived_at).map((g) => groupName(g).toLowerCase()));
    if (!taken.has(base.toLowerCase())) return base;
    for (let n = 2; ; n++) {
        const name = `${base} (${n})`;
        if (!taken.has(name.toLowerCase())) return name;
    }
}
