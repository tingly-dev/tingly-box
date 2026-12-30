import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { lastAgentPath } from '@/features/scenario/lastAgent';
import { navigationMemory } from './appRoutes';

function visit(pathname: string, search = '') {
    navigationMemory.save({ pathname, search });
}

beforeEach(() => {
    history.replaceState({ idx: 3 }, '', '/');
});

afterEach(() => {
    vi.restoreAllMocks();
    localStorage.clear();
    history.replaceState(null, '', '/');
});

describe('startup location', () => {
    it.each(['/dashboard/logs', '/credentials/tools', '/dashboard/7d', '/projects/p1', '/agent/codex', '/design/book'])(
        'restores %s without adding history or losing browser state', path => {
            const length = history.length;
            visit(path);
            navigationMemory.restore();
            expect(location.pathname).toBe(path);
            expect(history.length).toBe(length);
            expect(history.state).toEqual({ idx: 3 });
        });

    it('retains project context and drops one-shot actions and credentials', () => {
        visit('/projects/p1', '?thread=t1&token=secret&new=1');
        expect(localStorage.getItem('layout.lastPage')).toBe('/projects/p1?thread=t1');
        navigationMemory.restore();
        expect(location.pathname + location.search).toBe('/projects/p1?thread=t1');
    });

    it('keeps the folder and session without replaying creation', () => {
        visit('/projects/folder', '?path=%2Frepo&group=g&session=s&new=1');
        navigationMemory.restore();
        expect(location.pathname + location.search).toBe('/projects/folder?path=%2Frepo&group=g&session=s');
    });

    it('skips temporary pages, redirects, and unmatched paths', () => {
        visit('/system');
        for (const path of ['/hub', '/login/token', '/design-render', '/design/new/blank', '/mcp/profile/new',
            '/more', '/dashboard', '/projects/folder', '/projects/im', '/unknown']) visit(path);
        navigationMemory.restore();
        expect(location.pathname).toBe('/system');
    });

    it.each(['/login/xyz?next=/hub', '/dashboard/logs', '/?next=1', '/#anchor'])(
        'leaves explicit links untouched at %s', link => {
            visit('/system');
            history.replaceState(null, '', link);
            navigationMemory.restore();
            expect(location.pathname + location.search + location.hash).toBe(link);
        });

    it('keeps Gateway history when switching menus', () => {
        visit('/agent/codex');
        visit('/system');
        expect(lastAgentPath()).toBe('/agent/codex');
        visit('/agent/openai');
        navigationMemory.restore();
        expect(location.pathname).toBe('/agent/openai');
    });

    it.each(['', '//example.org', '/login/token', '/unknown', '/hub', '/design/new/blank'])(
        'falls back to Quick Start for an absent or invalid record %s', saved => {
            if (saved) localStorage.setItem('layout.lastPage', saved);
            navigationMemory.restore();
            expect(location.pathname).toBe('/agent/claude_code');
        });

    it('respects hidden agents', () => {
        visit('/agent/cursor');
        navigationMemory.restore();
        expect(location.pathname).toBe('/agent/claude_code');
    });

    it('allows normal routing when storage is blocked', () => {
        vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('blocked'); });
        navigationMemory.restore();
        expect(location.pathname).toBe('/');
    });
});
