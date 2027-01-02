import { cleanup, fireEvent, render, renderHook, screen, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { ActivityItem, NavItemBase } from '@/layout/types';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string, o?: { defaultValue?: string }) => o?.defaultValue ?? key }),
}));
vi.mock('@/contexts/FeatureFlagsContext', () => ({
    useFeatureFlags: () => ({ skillIde: true, enableGuardrails: true, enableProjects: true, enableDesign: true }),
}));
vi.mock('@/layout/useProjectsWaiting', () => ({ useProjectsWaiting: () => false }));
vi.mock('@/contexts/ProfileContext', () => ({ useProfileContext: () => ({ profiles: { claude_code: [{ id: 'p1', name: 'ds' }, { id: 'p2', name: 'sonnet' }] } }) }));
vi.mock('@/features/mcp/profileStore', () => ({ useMCPProfiles: () => [{ id: 'default', name: 'Default' }, { id: 'm2', name: 'Extra' }] }));
vi.mock('@/features/image/imageProfileStore', () => ({ useImageProfiles: () => [{ id: 'i1', name: 'Poster', refs: [] }] }));
vi.mock('@/contexts/TeamContext', () => ({ useTeamContext: () => ({ teams: [{ id: 'ta', slug: 'a', name: 'Alpha', is_default: true }, { id: 'tb', slug: 'b', name: 'Beta', enabled: false }] }) }));
vi.mock('@/services/uiPrefs', () => ({ syncUiPrefs: vi.fn(), setSyncedItem: (k: string, v: string) => localStorage.setItem(k, v) }));

import { useActivityItems } from '@/layout/useActivityItems';
import { resolveActiveActivity } from '@/layout/activeActivity';
import MobileShell from './MobileShell';
import { hasSubPages, subPageGroups } from './mobileSubPages';

const pathsOf = (item: ActivityItem) =>
    (item.children ?? []).filter((c): c is NavItemBase => c.type !== 'divider' && !c.path.startsWith('#') && !c.hidden).flatMap((c) => [c.path, ...(c.sectionTo ? [c.sectionTo] : []), ...(c.sectionExtra ? [c.sectionExtra.path] : [])]);

const activities = () => renderHook(() => useActivityItems()).result.current.filter((i) => !i.sidebar && pathsOf(i).length > 1);
const subPageActivities = ['dashboard', 'scenario', 'design', 'credential', 'system'];

afterEach(() => {
    cleanup();
    localStorage.clear();
});

describe('phone sub-pages', () => {
    it('cover every page the desktop sidebar lists, for every activity', () => {
        const list = activities();
        expect(list.map((i) => i.key)).toEqual(subPageActivities);
        for (const item of list) {
            for (const path of pathsOf(item)) {
                const pages = subPageGroups(item, path).flat();
                expect(pages.map((p) => p.path), `${item.key} lists ${path}`).toContain(path);
                expect(pages.filter((p) => p.active).map((p) => p.path), `${item.key} at ${path}`).toEqual([path]);
            }
        }
    });

    it('leaves out "add" actions and hidden agents, and has none for the Workspace', () => {
        const items = renderHook(() => useActivityItems()).result.current;
        const agent = items.find((i) => i.key === 'scenario')!;
        agent.children = [...agent.children!, { path: '/agent/ghost', label: 'Ghost', hidden: true }];
        const paths = subPageGroups(agent, '/agent/claude_code').flat().map((p) => p.path);
        expect(paths).not.toContain('#add-profile');
        expect(paths).not.toContain('/agent/ghost');
        expect(hasSubPages(subPageGroups(items.find((i) => i.key === 'projects'), '/workspace'))).toBe(false);
    });

    it.each(subPageActivities)('shows a switcher in the shell whose sheet links every page of %s', (key) => {
        const item = activities().find((activity) => activity.key === key)!;
        const paths = pathsOf(item);
        render(
            <MemoryRouter initialEntries={[paths.find((path) => path !== '/image/api')!]}>
                <Routes><Route element={<MobileShell />}><Route path="*" element={<p>page</p>} /></Route></Routes>
            </MemoryRouter>,
        );
        fireEvent.click(screen.getByRole('button', { name: 'mobile.subPages.switch' }));
        const sheet = screen.getByRole('dialog');
        for (const button of within(sheet).queryAllByRole('button', { expanded: false })) fireEvent.click(button);
        const hrefs = within(sheet).getAllByRole('link').map((a) => a.getAttribute('href'));
        expect(hrefs, item.key).toEqual(paths);
    });

    it('has no switcher on the Workspace or on More', () => {
        for (const path of ['/workspace', '/more']) {
            render(
                <MemoryRouter initialEntries={[path]}>
                    <Routes><Route element={<MobileShell />}><Route path="*" element={<p>page</p>} /></Route></Routes>
                </MemoryRouter>,
            );
            expect(screen.queryByRole('button', { name: 'mobile.subPages.switch' }), path).not.toBeInTheDocument();
            cleanup();
        }
    });
});


describe('Gateway navigation', () => {
    const openSheet = (path: string) => {
        render(
            <MemoryRouter initialEntries={[path]}>
                <Routes><Route element={<MobileShell />}><Route path="*" element={<p>page</p>} /></Route></Routes>
            </MemoryRouter>,
        );
        fireEvent.click(screen.getByRole('button', { name: 'mobile.subPages.switch' }));
        return within(screen.getByRole('dialog'));
    };

    it('groups usage and quota above teams and remembers each fold separately', () => {
        const sheet = openSheet('/dashboard/quota-history');
        const heading = sheet.getByRole('button', { name: 'Overview', expanded: true });
        expect(sheet.getAllByRole('link').map(link => link.getAttribute('href'))).toEqual([
            '/dashboard/today', '/dashboard/quota-history', '/dashboard/logs', '/dashboard/users', '/dashboard/users/ta', '/dashboard/users/tb',
        ]);
        expect(sheet.getByRole('link', { current: 'page' })).toHaveTextContent('Quota history');
        fireEvent.click(heading);
        expect(sheet.queryByRole('link', { name: 'Usage' })).toBeNull();
        expect(sheet.queryByText('Quota history')).toBeNull();
        cleanup();
        const reopened = openSheet('/dashboard/users');
        expect(reopened.getByRole('button', { name: 'Overview', expanded: false })).toBeInTheDocument();
        expect(reopened.getByRole('link', { current: 'page' })).toHaveTextContent('All teams');
    });

    it('lists Logs only under Dashboard on desktop and phone', () => {
        const items = activities();
        expect(resolveActiveActivity(items, '/dashboard/logs', null)).toBe('dashboard');
        expect(items.flatMap(pathsOf).filter(path => path.endsWith('/logs'))).toEqual(['/dashboard/logs']);
        const system = items.find(item => item.key === 'system')!;
        expect(subPageGroups(system, '/system').flat().some(page => page.path.endsWith('/logs'))).toBe(false);
        const sheet = openSheet('/dashboard/logs');
        expect(sheet.getByRole('link', { current: 'page' })).toHaveAttribute('href', '/dashboard/logs');
    });

    it('keeps the team range, order and fold independent of Gateway', () => {
        localStorage.setItem('scenario.gatewayGroups', '[]');
        const sheet = openSheet('/dashboard/users/tb?range=7d');
        const heading = sheet.getByRole('button', { name: 'Team usage', expanded: true });
        expect(sheet.getByRole('link', { current: 'page' })).toHaveTextContent('Beta');
        expect(sheet.getByRole('link', { name: 'All teams' })).toHaveAttribute('href', '/dashboard/users?range=7d');
        expect(sheet.getByRole('link', { name: 'Alpha' })).toHaveAttribute('href', '/dashboard/users/ta?range=7d');
        fireEvent.click(heading);
        expect(sheet.queryByText('Beta')).toBeNull();
        cleanup();
        expect(openSheet('/dashboard/users').getByRole('button', { name: 'Team usage', expanded: false })).toBeInTheDocument();
        expect(localStorage.getItem('scenario.gatewayGroups')).toBe('[]');
    });

    it('keeps disabled teams reachable in Gateway with Team Keys first', () => {
        const items = activities();
        expect(items.some(item => item.key === 'team')).toBe(false);
        const paths = pathsOf(items.find(item => item.key === 'scenario')!);
        expect(paths.filter(path => path.startsWith('/agent/team'))).toEqual(['/agent/team/keys', '/agent/team', '/agent/team/b']);
        const sheet = openSheet('/agent/team/b');
        expect(sheet.getByRole('button', { name: 'Team', expanded: true })).toBeInTheDocument();
        expect(sheet.getByRole('link', { name: /Beta/ })).toHaveAttribute('aria-current', 'page');
        expect(sheet.getAllByRole('link')[0]).toHaveAttribute('href', '/agent/team/keys');
    });

    it('ignores the old global switch and hidden list, including in edit mode', () => {
        localStorage.setItem('feature.teamEnabled', 'false');
        localStorage.setItem('scenario.hiddenDefaultsVersion', '6');
        localStorage.setItem('scenario.hiddenScenarios', '["team","pi"]');
        localStorage.setItem('scenario.gatewayGroups', '["Team","API"]');
        const sheet = openSheet('/agent/team/keys');
        expect(sheet.getByRole('link', { current: 'page' })).toHaveAttribute('href', '/agent/team/keys');
        expect(sheet.queryByRole('switch')).toBeNull();
        fireEvent.click(sheet.getByRole('button', { name: 'scenarioOverview.editTooltip' }));
        expect(sheet.queryByRole('switch')).toBeNull();
        fireEvent.click(sheet.getByRole('button', { name: 'Team', expanded: true }));
        fireEvent.click(sheet.getByRole('button', { name: 'layout.sidebar.doneEditing' }));
        fireEvent.click(sheet.getByRole('button', { name: 'Team', expanded: true }));
        expect(localStorage.getItem('scenario.gatewayGroups')).toBe('["API"]');
        expect(localStorage.getItem('feature.teamEnabled')).toBe('false');
        cleanup();
        expect(openSheet('/agent/team/b').getByRole('button', { name: 'Team', expanded: false })).toBeInTheDocument();
    });

    it('edits hidden entries inside their group without changing normal folds', () => {
        localStorage.setItem('scenario.gatewayGroups', '[]');
        const sheet = openSheet('/agent/openai');
        fireEvent.click(sheet.getByRole('button', { name: 'scenarioOverview.editTooltip' }));
        fireEvent.click(sheet.getByRole('button', { name: 'Agents' }));
        fireEvent.click(sheet.getByRole('button', { name: /scenarioOverview.showInSidebar.*Cursor/ }));
        fireEvent.click(sheet.getByRole('button', { name: 'layout.sidebar.doneEditing' }));
        expect(sheet.getByRole('button', { name: 'Agents', expanded: false })).toBeInTheDocument();
        fireEvent.click(sheet.getByRole('button', { name: 'Agents' }));
        expect(sheet.getByRole('link', { name: 'Cursor' })).toBeInTheDocument();
    });

    it('lists Image API in Gateway and at the top of Design, both to the same page', () => {
        const items = activities();
        const gateway = items.find(item => item.key === 'scenario')!;
        const image = items.find(item => item.key === 'design')!;
        expect(pathsOf(image)[0]).toBe('/image/api');
        expect(pathsOf(gateway)).toContain('/image/api');
        expect(resolveActiveActivity(items, '/image/api', 'image')).toBe('scenario');
        expect(resolveActiveActivity(items, '/image/playground', 'scenario')).toBe('design');
        const sheet = openSheet('/image/api');
        expect(sheet.getByRole('button', { name: 'API', expanded: true })).toBeInTheDocument();
        expect(sheet.getByRole('link', { name: 'Image API' })).toHaveAttribute('aria-current', 'page');
        expect(subPageGroups(image, '/image/api')[0].map(p => [p.path, p.label, p.active])).toEqual([['/image/api', 'Image API', true]]);
        expect(subPageGroups(image, '/image/playground')[0][0].active).toBe(false);
    });

    it('keeps the prompt assistant and the asset library in the Image group, lit on their routes', () => {
        const design = activities().find(item => item.key === 'design')!;
        // The phone sheet splits at the same rules: drawings, then the assistant and the library, then Design.
        const [apiGroup, drawings, tools, designGroup, ...rest] = subPageGroups(design, '/image/to-prompt');
        expect(apiGroup.map(p => p.path)).toEqual(['/image/api']);
        expect(drawings.map(p => p.path)).toEqual(['/image/playground', '/image/profile/i1']);
        expect(tools.map(p => p.path)).toEqual(['/image/idea-to-prompt', '/image/library']);
        expect(designGroup.map(p => p.path)).toEqual(['/design/new/blank', '/design', '/design/trash/list']);
        expect(rest).toEqual([]);
        expect(tools.filter(p => p.active).map(p => p.path)).toEqual(['/image/idea-to-prompt']);
        expect(subPageGroups(design, '/image/library')[2].filter(p => p.active).map(p => p.path)).toEqual(['/image/library']);
        expect(openSheet('/image/to-prompt').getByRole('link', { current: 'page' })).toHaveAttribute('href', '/image/idea-to-prompt');
    });

    it('ignores an old hidden drawing workspace without resetting Image API preferences', () => {
        localStorage.setItem('scenario.hiddenScenarios', '["imagegen","image-api"]');
        const items = activities();
        expect(items.find(item => item.key === 'design')?.defaultPath).toBe('/image/playground');
        expect(pathsOf(items.find(item => item.key === 'scenario')!)).not.toContain('/image/api');
        expect(pathsOf(items.find(item => item.key === 'design')!)[0]).toBe('/image/api');
        expect(openSheet('/image/library').getByRole('link', { current: 'page' })).toHaveAttribute('href', '/image/library');
    });

    it('shows the full Bench stage label in the phone sheet and in-place editor', () => {
        const sheet = openSheet('/bench');
        const bench = () => sheet.getByRole('link', { current: 'page' });
        expect(bench()).toHaveTextContent('Experimental');
        fireEvent.click(sheet.getByRole('button', { name: 'scenarioOverview.editTooltip' }));
        expect(bench()).toHaveTextContent('Experimental');
        expect(bench()).toHaveAttribute('href', '/bench');
    });

    it('owns MCP links even before the profile list loads', () => {
        const items = activities();
        for (const path of ['/mcp/tools', '/mcp/sources', '/mcp/profile/new', '/mcp/profile/unknown', '/mcp/server-tools']) {
            expect(resolveActiveActivity(items, path, 'powerups'), path).toBe('scenario');
        }
    });

    it('owns each enabled Power-ups link exactly once and remembers its fold independently', () => {
        const items = renderHook(() => useActivityItems()).result.current;
        expect(items.some(item => item.key === 'powerups')).toBe(false);
        const paths = ['/bench', '/guardrails', '/prompt/skill'];
        for (const path of paths) {
            expect(resolveActiveActivity(items, path, 'image')).toBe('scenario');
            expect(items.flatMap(pathsOf).filter(p => p === path)).toHaveLength(1);
        }
        const sheet = openSheet('/guardrails');
        expect(sheet.getAllByRole('link').map(a => a.getAttribute('href'))).toEqual(paths);
        expect(sheet.getByRole('link', { current: 'page' })).toHaveAttribute('href', '/guardrails');
        fireEvent.click(sheet.getByRole('button', { name: 'MCP' }));
        cleanup();
        const restored = openSheet('/agent/openai');
        expect(restored.getAllByRole('button', { expanded: true }).map(b => b.textContent)).toEqual(['MCP', 'Power-ups']);
    });

    it('defaults to the current group, restores multiple groups and remembers all closed across remounts', () => {
        let sheet = openSheet('/mcp/tools');
        const toggle = (name: string) => fireEvent.click(sheet.getByRole('button', { name }));
        const expanded = () => sheet.queryAllByRole('button', { expanded: true }).map(b => b.textContent);
        expect(sheet.getAllByRole('button').filter(b => b.hasAttribute('aria-expanded')).map(b => b.textContent)).toEqual(['Claude Code', 'Agents', 'Team', 'API', 'MCP', 'Power-ups']);
        expect(expanded()).toEqual(['MCP']);
        toggle('API');
        cleanup();
        sheet = openSheet('/agent/codex');
        expect(expanded()).toEqual(['API', 'MCP']);
        toggle('MCP');
        toggle('API');
        cleanup();
        sheet = openSheet('/agent/claude_code');
        expect(expanded()).toEqual([]);
    });

    it('keeps pinned items above closed groups without duplicates and respects hidden pins', () => {
        localStorage.setItem('scenario.pinnedScenarios', '["codex","pi"]');
        localStorage.setItem('scenario.hiddenScenarios', '["pi"]');
        const sheet = openSheet('/mcp/tools');
        expect(sheet.getAllByRole('link')[0]).toHaveAttribute('href', '/agent/codex');
        fireEvent.click(sheet.getByRole('button', { name: 'Agents' }));
        const links = sheet.getAllByRole('link').map(a => a.getAttribute('href'));
        expect(links.filter(path => path === '/agent/codex')).toHaveLength(1);
        expect(links).not.toContain('/agent/pi');
    });
});

it('switches drawings and design projects in the same phone sheet', () => {
    const design = activities().find(i => i.key === 'design')!;
    for (const path of ['/design/new/blank', '/design', '/design/trash/list', '/image/profile/i1']) {
        const pages = subPageGroups(design, path).flat();
        expect(pages.filter(row => row.active).map(row => row.path)).toEqual([path]);
        expect(pages.map(row => row.path)).toEqual(expect.arrayContaining(['/image/playground', '/design', '/design/trash/list']));
    }
});
