// Local path helpers for the directory picker. Paths come from the server, so
// the separator and the drive-letter rules follow the server's platform, not
// the browser's: a Unix directory name may contain a backslash.

export const separatorOf = (path: string) => (path.includes('\\') && !path.includes('/') ? '\\' : '/');

export const joinPath = (base: string, name: string) => {
    const trimmed = base.replace(/[\\/]+$/, '');
    return trimmed ? trimmed + separatorOf(base) + name : separatorOf(base) + name;
};

/** The part of path below root: '' for root itself, null when path is not there. */
export function pathBelow(path: string, root: string): string | null {
    const base = root.replace(/[\\/]+$/, '');
    if (!base) return null;
    if (path === base) return '';
    const prefix = base + separatorOf(base);
    const caseInsensitive = /^[a-zA-Z]:/.test(base);
    const matches = caseInsensitive ? path.toLowerCase().startsWith(prefix.toLowerCase()) : path.startsWith(prefix);
    return matches ? path.slice(prefix.length) : null;
}

/** The parent of a path, or null at a root the browser cannot go above. */
export function parentPath(path: string): string | null {
    const trimmed = path.replace(/[\\/]+$/, '');
    if (!trimmed) return null;
    const cut = Math.max(trimmed.lastIndexOf('/'), trimmed.lastIndexOf('\\'));
    if (cut < 0) return null;
    if (cut === 0) return separatorOf(path);
    const parent = trimmed.slice(0, cut);
    return /^[a-zA-Z]:$/.test(parent) ? parent + '\\' : parent;
}
