import { cleanup, fireEvent, render, renderHook, screen, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { ActivityItem, NavItemBase } from '@/layout/types';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string, o?: { defaultValue?: string }) => o?.defaultValue ?? key }),
}));
vi.mock('@/contexts/FeatureFlagsContext', () => ({
    useFeatureFlags: () => ({ skillIde: true, enableGuardrails: true, enableBench: true, enableProjects: true }),
}));
vi.mock('@/layout/useProjectsWaiting', () => ({ useProjectsWaiting: () => false }));
vi.mock('@/contexts/ProfileContext', () => ({ useProfileContext: () => ({ profiles: { claude_code: [{ id: 'p1', name: 'ds' }, { id: 'p2', name: 'sonnet' }] } }) }));
vi.mock('@/features/mcp/profileStore', () => ({ useMCPProfiles: () => [{ id: 'default', name: 'Default' }, { id: 'm2', name: 'Extra' }] }));
vi.mock('@/features/image/imageProfileStore', () => ({ useImageProfiles: () => [{ id: 'i1', name: 'Poster', refs: [] }] }));
vi.mock('@/contexts/TeamContext', () => ({ useTeamContext: () => ({ teams: [{ slug: 'a', name: 'Alpha', is_default: true }, { slug: 'b', name: 'Beta' }] }) }));
vi.mock('@/services/uiPrefs', () => ({ syncUiPrefs: vi.fn(), setSyncedItem: (k: string, v: string) => localStorage.setItem(k, v) }));

import { useActivityItems } from '@/layout/useActivityItems';
import { resolveActiveActivity } from '@/layout/activeActivity';
import MobileShell from './MobileShell';
import { hasSubPages, subPageGroups } from './mobileSubPages';

const pathsOf = (item: ActivityItem) =>
    (item.children ?? []).filter((c): c is NavItemBase => c.type !== 'divider' && !c.path.startsWith('#') && !c.hidden).map((c) => c.path);

const activities = () => renderHook(() => useActivityItems()).result.current.filter((i) => !i.sidebar && pathsOf(i).length > 1);

afterEach(() => {
    cleanup();
    localStorage.clear();
});

describe('phone sub-pages', () => {
    it('cover every page the desktop sidebar lists, for every activity', () => {
        const list = activities();
        // Gateway, Image, Dashboard and System all have several pages.
        expect(list.map((i) => i.key)).toEqual(expect.arrayContaining(['scenario', 'image', 'dashboard', 'system']));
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

    it('shows a switcher in the shell whose sheet links every page of the activity', () => {
        for (const item of activities()) {
            const paths = pathsOf(item);
            render(
                <MemoryRouter initialEntries={[paths[0]]}>
                    <Routes><Route element={<MobileShell />}><Route path="*" element={<p>page</p>} /></Route></Routes>
                </MemoryRouter>,
            );
            fireEvent.click(screen.getByRole('button', { name: 'mobile.subPages.switch' }));
            const sheet = screen.getByRole('dialog');
            for (const button of within(sheet).queryAllByRole('button', { expanded: false })) fireEvent.click(button);
            const hrefs = within(sheet).getAllByRole('link').map((a) => a.getAttribute('href'));
            expect(hrefs, item.key).toEqual(paths);
            cleanup();
        }
    });

    it('has no switcher on the Workspace, on More, or on a single-page activity', () => {
        for (const path of ['/workspace', '/more', '/credentials']) {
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

    it('moves Team into Gateway once, preserves its switch and lights the gateway for deep links', () => {
        const items = activities();
        expect(items.some(item => item.key === 'team')).toBe(false);
        const paths = pathsOf(items.find(item => item.key === 'scenario')!);
        expect(paths.filter(path => path.startsWith('/agent/team'))).toEqual(['/agent/team/keys', '/agent/team', '/agent/team/b']);
        const sheet = openSheet('/agent/team/b');
        expect(sheet.getByRole('button', { name: 'Team', expanded: true })).toBeInTheDocument();
        expect(sheet.getByRole('link', { name: /Beta/ })).toHaveAttribute('aria-current', 'page');
        expect(sheet.getAllByRole('link')[0]).toHaveAttribute('href', '/agent/team/keys');
    });

    it('removes disabled Team, restores it in place through editing and keeps its own preference', () => {
        localStorage.setItem('scenario.hiddenDefaultsVersion', '5');
        localStorage.setItem('scenario.hiddenScenarios', '["team","pi"]');
        localStorage.setItem('scenario.gatewayGroups', '["Team","API"]');
        const sheet = openSheet('/agent/openai');
        const toggle = () => sheet.getByRole('switch', { name: 'Team' });
        expect(sheet.queryByRole('switch')).toBeNull();
        expect(sheet.queryByRole('button', { name: 'Team' })).toBeNull();
        fireEvent.click(sheet.getByRole('button', { name: 'scenarioOverview.editTooltip' }));
        expect(toggle()).not.toBeChecked();
        expect(sheet.queryByRole('link', { name: /Beta/ })).toBeNull();
        fireEvent.click(toggle());
        expect(toggle()).toBeChecked();
        expect(localStorage.getItem('feature.teamEnabled')).toBe('true');
        expect(sheet.getByRole('link', { name: /Beta/ })).toBeInTheDocument();
        fireEvent.click(sheet.getByRole('button', { name: 'Team' }));
        fireEvent.click(sheet.getByRole('button', { name: 'layout.sidebar.doneEditing' }));
        expect(sheet.getByRole('button', { name: 'Team', expanded: true })).toBeInTheDocument();
        fireEvent.click(toggle());
        expect(sheet.queryByRole('switch')).toBeNull();
        expect(localStorage.getItem('feature.teamEnabled')).toBe('false');
        expect(localStorage.getItem('scenario.gatewayGroups')).toBe('["Team","API"]');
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

    it('places Image API only in Gateway and keeps drawings under Image', () => {
        const items = activities();
        const gateway = items.find(item => item.key === 'scenario')!;
        const image = items.find(item => item.key === 'image')!;
        expect(pathsOf(image)).not.toContain('/image/api');
        expect(pathsOf(gateway)).toContain('/image/api');
        expect(resolveActiveActivity(items, '/image/api', 'image')).toBe('scenario');
        expect(resolveActiveActivity(items, '/image/playground', 'scenario')).toBe('image');
        const sheet = openSheet('/image/api');
        expect(sheet.getByRole('button', { name: 'API', expanded: true })).toBeInTheDocument();
        expect(sheet.getByRole('link', { name: 'Image API' })).toHaveAttribute('aria-current', 'page');
    });

    it('keeps Image API available when the drawing workspace is off', () => {
        localStorage.setItem('scenario.hiddenScenarios', '["imagegen"]');
        const items = activities();
        expect(items.some(item => item.key === 'image')).toBe(false);
        expect(pathsOf(items.find(item => item.key === 'scenario')!)).toContain('/image/api');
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
        const paths = ['/bench', '/guardrails', '/guardrails/groups', '/guardrails/rules', '/guardrails/credentials', '/guardrails/history', '/prompt/skill'];
        for (const path of paths) {
            expect(resolveActiveActivity(items, path, 'image')).toBe('scenario');
            expect(items.flatMap(pathsOf).filter(p => p === path)).toHaveLength(1);
        }
        const sheet = openSheet('/guardrails/groups');
        expect(sheet.getAllByRole('link').map(a => a.getAttribute('href'))).toEqual(paths);
        expect(sheet.getByRole('link', { current: 'page' })).toHaveAttribute('href', '/guardrails/groups');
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
