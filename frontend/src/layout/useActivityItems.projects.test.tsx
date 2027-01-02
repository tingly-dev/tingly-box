import { renderToStaticMarkup } from 'react-dom/server';
import { kinds, setDesignProjects, type Project } from '@/services/designProjects';
import { act, renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { resolveActiveActivity } from './activeActivity';
import { useActivityItems } from './useActivityItems';
import { groupBlocks } from './GroupedNav';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (_key: string, o?: { defaultValue?: string }) => o?.defaultValue ?? _key }),
}));
let enableDesign = false;
let remote = { enableRemoteHosts: false, enableTeamRemoteHosts: false };
vi.mock('@/contexts/FeatureFlagsContext', () => ({
    useFeatureFlags: () => ({ skillIde: false, enableGuardrails: false, enableProjects: true, enableDesign, ...remote }),
}));
vi.mock('./useProjectsWaiting', () => ({ useProjectsWaiting: () => false }));
vi.mock('@/contexts/ProfileContext', () => ({ useProfileContext: () => ({ profiles: {} }) }));
vi.mock('@/features/mcp/profileStore', () => ({ useMCPProfiles: () => [] }));
vi.mock('@/features/image/imageProfileStore', () => ({ useImageProfiles: () => ['old', 'newer'].map((id, index) => ({ id, name: id, updatedAt: 10 - index, refs: [] })) }));
vi.mock('@/contexts/TeamContext', () => ({ useTeamContext: () => ({ teams: [] }) }));

describe('Team remote tree (.design/team-remote-hosts.md §4, G9)', () => {
    const teamSection = () => renderHook(() => useActivityItems()).result.current
        .find((i) => i.key === 'scenario')!.sections!.find((s) => s.key === 'team')!;
    const projectsMatch = () => {
        const item = renderHook(() => useActivityItems()).result.current.find((i) => i.key === 'projects')!;
        return (item.children!.find((c) => c.type !== 'divider') as { match: (p: string) => boolean }).match;
    };

    // The switches turn features on; the hosts are managed in one place, so
    // a host's page stays under Projects whichever switch is on.
    for (const flags of [
        { enableRemoteHosts: true, enableTeamRemoteHosts: false },
        { enableRemoteHosts: true, enableTeamRemoteHosts: true },
        { enableRemoteHosts: false, enableTeamRemoteHosts: true },
    ]) {
        it(`tree only with Team remote on, host page under Projects (${JSON.stringify(flags)})`, () => {
            remote = flags;
            expect(typeof teamSection().footer).toBe(flags.enableTeamRemoteHosts ? 'function' : 'undefined');
            expect(teamSection().claims!('/remote-hosts/h1')).toBe(false);
            expect(projectsMatch()('/remote-hosts/h1')).toBe(true);
            const items = renderHook(() => useActivityItems()).result.current;
            expect(resolveActiveActivity(items, '/remote-hosts/h1', null)).toBe('projects');
            remote = { enableRemoteHosts: false, enableTeamRemoteHosts: false };
        });
    }
});

describe('Projects rail item', () => {
    const projectsItem = () => renderHook(() => useActivityItems()).result.current.find((i) => i.key === 'projects')!;

    it('opens the Projects home, not the Projects list', () => {
        expect(projectsItem().defaultPath).toBe('/workspace');
    });

    it('stays lit on the home and on every page under it', () => {
        const child = projectsItem().children!.find((c) => c.type !== 'divider')!;
        const match = (child as { match: (p: string) => boolean }).match;
        for (const path of ['/workspace', '/projects', '/projects/p1', '/projects/folder', '/projects/im', '/bots/overview']) {
            expect(match(path), path).toBe(true);
        }
    });
});

it('lists drawings in reverse insertion order regardless of edits and keeps both assistant routes under one entry', () => {
    const image = renderHook(() => useActivityItems()).result.current.find((i) => i.key === 'design')!;
    const rows = image.children!.filter(item => item.type !== 'divider').filter(item => item.path.startsWith('/image/') && item.path !== '/image/api');
    expect(rows.slice(0, 5).map(row => row.path)).toEqual([
        '/image/playground', '/image/profile/newer', '/image/profile/old',
        '/image/idea-to-prompt', '/image/library',
    ]);
    expect(image.defaultPath).toBe('/image/playground');
    // Drawings, a rule inside the group, then the assistant and the library; with Design off nothing follows.
    expect((image.children![0] as { path: string }).path).toBe('/image/api');
    expect(image.children!.slice(1).map(item => item.type === 'divider' ? (item.sub ? 'sub' : 'divider') : item.path)).toEqual([
        'divider', '/image/playground', '/image/profile/newer', '/image/profile/old', 'sub', '/image/idea-to-prompt', '/image/library',
    ]);
    expect(rows[0].sectionActionFor).toBe('imageProfile.recent');
    expect(rows[3].match?.('/image/to-prompt')).toBe(true);
});

it('always lists experimental Bench even with every optional feature off', () => {
    const items = renderHook(() => useActivityItems()).result.current;
    const children = items.find(item => item.key === 'scenario')!.children!;
    const rows = children.filter(row => row.type !== 'divider').filter(row => row.group === 'Power-ups');
    expect(rows.slice(0, 5).map(row => row.path)).toEqual(['/bench']);
    expect(rows[0].experimental).toBe(true);
    expect(rows[0].hideId).toBeUndefined();
});

it('keeps desktop Team Keys and Add Team without inventing a default team when empty', () => {
    const gateway = renderHook(() => useActivityItems()).result.current.find(item => item.key === 'scenario')!;
    const rows = gateway.children!.filter(row => row.type !== 'divider').filter(row => row.group === 'Team');
    expect(rows.slice(0, 5).map(row => row.path)).toEqual(['/agent/team/keys', '#add-team']);
    expect(rows.every(row => !row.hideId && !row.hidden)).toBe(true);
});

it.each(['true','false'])('unifies creation and deep links under Design with SDK=%s', enabled => {
    enableDesign = enabled === 'true';
    try {
        const items = renderHook(() => useActivityItems()).result.current;
        expect(items.filter(i => ['image', 'design'].includes(i.key)).map(i => i.key)).toEqual(['design']);
        const rows = items.find(i => i.key === 'design')!.children!.filter(i => i.type !== 'divider');
        expect(rows.some(row => row.path.startsWith('#enable'))).toBe(false);
        const actions = rows.filter(i => i.sectionActionFor).map(i => i.path);
        expect(actions).toEqual(enabled === 'true' ? ['/image/playground', '/design/new/blank'] : ['/image/playground']);
        for (const path of ['/image', '/image/profile/not-loaded', '/image/library', '/image/to-prompt']) {
            expect(resolveActiveActivity(items, path, 'projects')).toBe('design');
        }
        expect(resolveActiveActivity(items, '/image/api', 'design')).toBe('design');
        expect(resolveActiveActivity(items, '/image/api', 'scenario')).toBe('scenario');
        expect(resolveActiveActivity(items, '/image/api', null)).toBe('scenario');
        expect(rows.filter(row => row.path.startsWith('/design')).map(row => row.path)).toEqual(
            enabled === 'true' ? ['/design/new/blank'] : []);
        // Image ends with the assistant and the library; Design (no recent designs, so no inner rule) with All designs; Trash is a header button.
        const blocks = groupBlocks(items.find(i => i.key === 'design')!.children!);
        const shape = blocks.map(b => b.kind === 'group'
            ? [b.header.path, ...b.items.map(i => i.type === 'divider' ? 'sub' : i.path)]
            : b.item.type === 'divider' ? 'divider' : b.item.path);
        expect(shape[0]).toBe('/image/api');
        expect(shape[1]).toBe('divider');
        expect(shape[2]).toEqual(['/image/playground', '/image/profile/newer', '/image/profile/old', 'sub', '/image/idea-to-prompt', '/image/library']);
        // Off (the user turned it off in System → Experimental): no Design rows at all.
        expect(shape.slice(3)).toEqual(enabled === 'true' ? ['divider', ['/design/new/blank']] : []);
    } finally { enableDesign = false; }
});

it('uses a distinct sidebar icon for each project kind', () => {
    enableDesign = true;
    setDesignProjects(kinds.map(kind => ({ name: kind, title: kind, kind, updatedAt: null, count: 0, preview: { kind } }) as unknown as Project));
    try {
        const { result, unmount } = renderHook(() => useActivityItems());
        const children = result.current.find(i => i.key === 'design')!.children!;
        const rows = children.filter(i => i.type !== 'divider');
        // The overview and Trash are header links, not rows.
        const design = groupBlocks(children).find(b => b.kind === 'group' && b.header.path === '/design/new/blank');
        expect(design?.kind === 'group' && design.items.map(i => i.type === 'divider' ? 'sub' : i.path).slice(-2)).toEqual(['/design/docs', '/design/motion']);
        const icons = kinds.map(kind => renderToStaticMarkup(rows.find(row => row.path === `/design/${kind}`)!.icon));
        unmount();
        expect(new Set(icons).size).toBe(kinds.length);
        expect(icons[kinds.indexOf('dashboard')]).toContain('tabler-icon-chart-bar');
        expect(icons[kinds.indexOf('design')]).toContain('canvas-easel');
        expect(icons[kinds.indexOf('docs')]).toContain('tabler-icon-file-text');
    } finally { enableDesign = false; setDesignProjects([]); }
});

it('lists every design, folds past eight behind a Show all row and remembers the choice', () => {
    enableDesign = true;
    window.localStorage.removeItem('nav.designs.expanded');
    setDesignProjects(Array.from({ length: 12 }, (_, i) => ({ name: `p${i}`, title: `P${i}`, kind: 'design', updatedAt: `2026-12-${String(10 + i)}T00:00:00Z`, count: 0, preview: { kind: 'design' } }) as unknown as Project));
    try {
        const paths = (pathname: string) => {
            const { result } = renderHook(() => useActivityItems('', pathname));
            return { result, rows: () => result.current.find(i => i.key === 'design')!.children!.flatMap(i => i.type === 'divider' ? [] : [i]).filter(i => i.path.startsWith('/design/p') || i.path === '#designs-toggle') };
        };
        const folded = paths('/design');
        expect(folded.rows()).toHaveLength(9);
        expect(folded.rows().at(-1)!.path).toBe('#designs-toggle');
        // An open design past the fold stays listed.
        expect(paths('/design/p0').rows().some(row => row.path === '/design/p0')).toBe(true);
        act(() => folded.rows().at(-1)!.onActivate!());
        expect(folded.rows()).toHaveLength(13);
        expect(window.localStorage.getItem('nav.designs.expanded')).toBe('true');
        expect(paths('/design').rows()).toHaveLength(13);
    } finally { enableDesign = false; window.localStorage.removeItem('nav.designs.expanded'); }
});
