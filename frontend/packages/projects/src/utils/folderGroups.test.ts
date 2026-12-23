import { describe, expect, it } from 'vitest';
import { groupHref, groupName, groupsOf, pickGroup, suggestGroupName } from './folderGroups';

const g = (id: string, path: string, name?: string, created_at = '2026-01-01T00:00:00Z', archived_at?: string) => ({ id, path, name, created_at, archived_at });

describe('workdir groups', () => {
    const a = g('a', '/w/app', 'app', '2026-01-01T00:00:00Z');
    const b = g('b', '/w/app/', 'app (2)', '2026-02-01T00:00:00Z');
    const old = g('old', '/w/app', 'gone', '2025-01-01T00:00:00Z', '2026-03-01T00:00:00Z');
    const other = g('o', '/w/other', 'other');

    it('orders a folder\'s groups live first, then oldest, as the server does', () => {
        expect(groupsOf([b, old, other, a], '/w/app').map((x) => x.id)).toEqual(['a', 'b', 'old']);
    });

    it('picks the group the id names, else the first group of the path', () => {
        expect(pickGroup([a, b], '/w/app', 'b')?.id).toBe('b');
        expect(pickGroup([a, other], '/w/app', 'o')).toBeUndefined();
        expect(pickGroup([a, b], '/w/app', '')?.id).toBe('a');
        expect(pickGroup([a, b], '/w/app', 'missing')).toBeUndefined();
        expect(pickGroup([a, b], '/w/none', null)).toBeUndefined();
    });

    it('suggests the folder name, then "<folder> (N)" past live names', () => {
        expect(suggestGroupName([], '/w/app')).toBe('app');
        expect(suggestGroupName([a], '/w/app')).toBe('app (2)');
        expect(suggestGroupName([a, b], '/w/app')).toBe('app (3)');
        expect(suggestGroupName([{ ...a, archived_at: 'x' }], '/w/app')).toBe('app');
    });

    it('labels and links a group', () => {
        expect(groupName(g('x', '/w/app'))).toBe('app');
        expect(groupName(b)).toBe('app (2)');
        expect(groupHref('/f?path=%2Fw', 'h~b')).toBe('/f?path=%2Fw&group=h~b');
        expect(groupHref('/f', 'b')).toBe('/f?group=b');
        expect(groupHref('/f?path=x')).toBe('/f?path=x');
    });
});
