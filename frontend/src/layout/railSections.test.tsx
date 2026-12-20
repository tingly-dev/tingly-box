import { act, cleanup, fireEvent, render, renderHook, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter, Route, Routes, useLocation, useNavigate } from 'react-router-dom';
import { ActivityBar } from './ActivityBar';
import { Sidebar } from './Sidebar';
import { resolveActiveSection, sectionChildren, useRailOpen } from './railSections';
import type { ActivityItem, RailSection } from './types';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string, o?: { defaultValue?: string }) => o?.defaultValue ?? key }),
}));
vi.mock('../contexts/VersionContext', () => ({ useVersion: () => ({ currentVersion: 'test' }) }));
vi.mock('../contexts/HealthContext', () => ({ useHealth: () => ({ isHealthy: true, showDisconnectDialog: () => {} }) }));
vi.mock('./useSidebarCollapsed', () => ({ useSidebarCollapsed: () => ({ collapsed: false, toggle: () => {} }) }));
vi.mock('@/hooks/useOneTimeTip', () => ({ useOneTimeTip: () => ({ dismissed: true, dismiss: () => {} }) }));
vi.mock('./PreferencesMenu', () => ({ PreferencesMenu: () => null }));
vi.mock('./QuotaMenu', () => ({ QuotaMenu: () => null }));
vi.mock('@/services/api', () => ({ api: {} }));
vi.mock('@/contexts/ProfileContext', () => ({ useProfileContext: () => ({ refresh: () => {} }) }));
vi.mock('@/contexts/TeamContext', () => ({ useTeamContext: () => ({ refresh: () => {} }) }));
vi.mock('@/hooks/useNotify', () => ({ useNotify: () => ({ error: () => {} }) }));
vi.mock('@/contexts/VersionContext', () => ({ useVersion: () => ({ currentVersion: 'test' }) }));
vi.mock('@/components/VersionDisplay', () => ({ VersionDisplay: () => null }));

const sections: RailSection[] = [
    { key: 'agent', label: 'Agent', icon: null, defaultPath: '/agent', groups: ['Claude Code', 'Agents', 'API'], ungrouped: true },
    { key: 'team', label: 'Team', icon: null, defaultPath: '/agent/team', groups: ['Team'], claims: p => /^\/agent\/team(?:\/|$)/.test(p) },
    { key: 'tools', label: 'Tools', icon: null, defaultPath: '/mcp/tools', groups: ['MCP', 'Power-ups'], claims: p => /^\/(mcp|bench|guardrails|prompt\/skill)(?:\/|$)/.test(p) },
];
const gateway: ActivityItem = {
    key: 'scenario', icon: null, label: 'AI Gateway', railLabel: 'Gateway', defaultPath: '/agent', sections,
    children: [
        { path: '/agent/codex', label: 'Codex', pinned: true, pinId: 'codex' },
        { type: 'divider' },
        { group: 'Claude Code', path: '/agent/claude_code', label: 'Claude Code' },
        { type: 'divider' },
        { group: 'Team', path: '/agent/team/keys', label: 'Team Keys' },
        { group: 'Team', path: '#add-team', label: 'Add Team' },
        { type: 'divider' },
        { group: 'API', path: '/agent/openai', label: 'OpenAI' },
        { type: 'divider' },
        { group: 'MCP', path: '/mcp/tools', label: 'MCP Tools', match: p => p === '/mcp/tools' || p === '/mcp/sources' },
        { group: 'MCP', path: '/mcp/profile/default', label: 'Default server' },
        { type: 'divider' },
        { group: 'Power-ups', path: '/bench', label: 'Bench' },
    ],
};
const design: ActivityItem = { key: 'design', icon: null, label: 'Design', defaultPath: '/image/playground', children: [{ path: '/image/playground', label: 'New' }] };

beforeEach(() => { localStorage.clear(); sessionStorage.clear(); });
afterEach(cleanup);

describe('resolveActiveSection', () => {
    it('takes the section from the URL: a row, a pinned row, a claimed page', () => {
        expect(resolveActiveSection(gateway, '/agent/claude_code')?.key).toBe('agent');
        expect(resolveActiveSection(gateway, '/agent/openai')?.key).toBe('agent');
        expect(resolveActiveSection(gateway, '/agent/codex')?.key).toBe('agent');
        expect(resolveActiveSection(gateway, '/mcp/sources')?.key).toBe('tools');
        expect(resolveActiveSection(gateway, '/mcp/profile/new')?.key).toBe('tools');
        expect(resolveActiveSection(gateway, '/agent/team/gone')?.key).toBe('team');
        expect(resolveActiveSection(gateway, '/bench')?.key).toBe('tools');
        expect(resolveActiveSection(gateway, '/guardrails/rules')?.key).toBe('tools');
    });

    it('keeps the saved section for a page no section owns, else the first', () => {
        expect(resolveActiveSection(gateway, '/agent', 'tools')?.key).toBe('tools');
        expect(resolveActiveSection(gateway, '/agent', 'gone')?.key).toBe('agent');
        expect(resolveActiveSection(design, '/image/playground')).toBeUndefined();
    });
});

describe('sectionChildren', () => {
    const paths = (key: string) => sectionChildren(gateway, sections.find(s => s.key === key)!)
        .map(row => row.type === 'divider' ? '—' : row.path);

    it('keeps one section\'s rows with only the dividers between them', () => {
        expect(paths('agent')).toEqual(['/agent/codex', '—', '/agent/claude_code', '—', '/agent/openai']);
        expect(paths('team')).toEqual(['/agent/team/keys', '#add-team']);
        // MCP first, one divider, then the tool pages.
        expect(paths('tools')).toEqual(['/mcp/tools', '/mcp/profile/default', '—', '/bench']);
    });
});

describe('useRailOpen', () => {
    it('keeps every group open until folded, each on its own, across a reload', () => {
        const { result } = renderHook(() => useRailOpen());
        expect(result.current.isOpen('scenario')).toBe(true);
        expect(result.current.isOpen('workspace')).toBe(true);
        act(() => result.current.setOpen('scenario', false));
        expect(result.current.isOpen('scenario')).toBe(false);
        expect(result.current.isOpen('workspace')).toBe(true);
        expect(localStorage.getItem('nav.group.rail.scenario')).toBe('folded');
        expect(renderHook(() => useRailOpen()).result.current.isOpen('scenario')).toBe(false);
    });
});

// The rail as Layout wires it: the URL picks the activity and the section.
function Rail() {
    const { pathname } = useLocation();
    const navigate = useNavigate();
    const active = pathname.startsWith('/image') ? 'design' : 'scenario';
    const rail = useRailOpen();
    return (
        <>
            <ActivityBar
                activityItems={[gateway, design]}
                activeActivity={active}
                activeSection={resolveActiveSection(active === 'scenario' ? gateway : undefined, pathname)?.key}
                onActivityClick={() => {}}
                onSectionClick={() => {}}
                isOpen={rail.isOpen}
                setOpen={rail.setOpen}
            />
            <output data-testid="path">{pathname}</output>
            <button onClick={() => navigate(-1)}>back</button>
        </>
    );
}
const renderRail = (path: string) => render(
    <MemoryRouter initialEntries={[path]}>
        <Routes><Route path="*" element={<Rail />} /></Routes>
    </MemoryRouter>,
);
const parent = () => screen.getByRole('button', { name: /Gateway/ });
const link = (name: string) => screen.getByRole('link', { name });

describe('ActivityBar sections', () => {
    it('lists the sections under the Gateway, marking the URL\'s section as current', () => {
        renderRail('/mcp/tools');
        expect(parent()).toHaveAttribute('aria-expanded', 'true');
        expect(link('Tools')).toHaveAttribute('aria-current', 'page');
        expect(link('Agent')).not.toHaveAttribute('aria-current');
        expect(link('Agent')).toHaveAttribute('href', '/agent');
        expect(link('Team')).toHaveAttribute('href', '/agent/team');
    });

    it('opens a section\'s page on click and follows back/forward', () => {
        renderRail('/agent/claude_code');
        expect(link('Agent')).toHaveAttribute('aria-current', 'page');
        fireEvent.click(link('Tools'));
        expect(screen.getByTestId('path')).toHaveTextContent('/mcp/tools');
        expect(link('Tools')).toHaveAttribute('aria-current', 'page');
        fireEvent.click(screen.getByText('back'));
        expect(screen.getByTestId('path')).toHaveTextContent('/agent/claude_code');
        expect(link('Agent')).toHaveAttribute('aria-current', 'page');
    });

    it('folds in place without navigating, and stays folded on its own pages', async () => {
        renderRail('/agent/claude_code');
        fireEvent.click(parent());
        expect(parent()).toHaveAttribute('aria-expanded', 'false');
        await waitFor(() => expect(screen.queryByRole('link', { name: 'Tools' })).toBeNull());
        expect(screen.getByTestId('path')).toHaveTextContent('/agent/claude_code');
        fireEvent.click(screen.getByRole('link', { name: /Design/ }));
        fireEvent.click(screen.getByText('back'));
        expect(parent()).toHaveAttribute('aria-expanded', 'false');
    });

    it('moves with the arrow keys and folds with Left and Escape', () => {
        renderRail('/agent/claude_code');
        parent().focus();
        fireEvent.keyDown(parent(), { key: 'ArrowRight' });
        expect(link('Agent')).toHaveFocus();
        fireEvent.keyDown(link('Agent'), { key: 'ArrowDown' });
        expect(link('Team')).toHaveFocus();
        fireEvent.keyDown(link('Team'), { key: 'ArrowLeft' });
        expect(parent()).toHaveFocus();
        fireEvent.keyDown(parent(), { key: 'ArrowLeft' });
        expect(parent()).toHaveAttribute('aria-expanded', 'false');
        fireEvent.keyDown(parent(), { key: 'ArrowRight' });
        expect(parent()).toHaveAttribute('aria-expanded', 'true');
        fireEvent.keyDown(parent(), { key: 'ArrowDown' });
        fireEvent.keyDown(link('Agent'), { key: 'Escape' });
        expect(parent()).toHaveFocus();
        expect(parent()).toHaveAttribute('aria-expanded', 'false');
        fireEvent.keyDown(parent(), { key: 'End' });
        expect(screen.getByRole('link', { name: /Help|layout.helpShort/ })).toHaveFocus();
    });
});

describe('a section\'s sidebar', () => {
    it('lists the Agent groups flat: pins, Claude Code, agents and API split by dividers, no fold headings', () => {
        const agent = sections[0];
        render(
            <MemoryRouter initialEntries={['/agent/claude_code']}>
                <Sidebar sidebarItems={sectionChildren(gateway, agent)} activeActivityLabel="Agent" onClose={() => {}} groupHeadings={false} />
            </MemoryRouter>,
        );
        expect(screen.queryAllByRole('button', { expanded: true })).toHaveLength(0);
        expect(screen.queryAllByRole('button', { expanded: false })).toHaveLength(0);
        expect(screen.getAllByRole('link').map(a => a.textContent)).toEqual(['Codex', 'Claude Code', 'OpenAI']);
        expect(screen.getAllByRole('separator')).toHaveLength(2);
    });
});

describe('the Workspace group', () => {
    const workspace = { key: 'workspace', label: 'Workspace' };
    const grouped: ActivityItem = { ...design, railGroup: workspace };
    const projects: ActivityItem = { key: 'projects', icon: null, label: 'Projects', defaultPath: '/workspace', railGroup: workspace, attention: 'A thread waits on you', children: [{ path: '/workspace', label: 'Projects' }] };
    const credential: ActivityItem = { key: 'credential', icon: null, label: 'Credentials', defaultPath: '/credentials', railDivider: true, children: [{ path: '/credentials', label: 'Credentials' }] };
    const items = [gateway, grouped, projects, credential];
    const activityOf = (path: string) => path.startsWith('/image') ? 'design' : path.startsWith('/workspace') ? 'projects' : path.startsWith('/credentials') ? 'credential' : 'scenario';

    function GroupRail() {
        const { pathname } = useLocation();
        const rail = useRailOpen();
        return <ActivityBar activityItems={items} activeActivity={activityOf(pathname)} onActivityClick={() => {}} isOpen={rail.isOpen} setOpen={rail.setOpen} />;
    }
    const renderGroup = (path: string) => render(
        <MemoryRouter initialEntries={[path]}>
            <Routes><Route path="*" element={<GroupRail />} /></Routes>
        </MemoryRouter>,
    );
    const header = () => screen.getByRole('button', { name: /Workspace/ });

    it('lists Design and Projects under the Workspace header, open beside the Gateway', () => {
        renderGroup('/workspace');
        expect(header()).toHaveAttribute('aria-expanded', 'true');
        expect(parent()).toHaveAttribute('aria-expanded', 'true');
        expect(screen.getByRole('link', { name: /Projects/ })).toHaveAttribute('aria-current', 'page');
    });

    it('folds on its own and does not carry the Projects dot on its header', async () => {
        renderGroup('/agent');
        expect(screen.getAllByLabelText('A thread waits on you')).toHaveLength(1);
        fireEvent.click(header());
        expect(header()).toHaveAttribute('aria-expanded', 'false');
        expect(parent()).toHaveAttribute('aria-expanded', 'true');
        await waitFor(() => expect(screen.queryByRole('link', { name: /Design/ })).toBeNull());
        expect(screen.queryAllByLabelText('A thread waits on you')).toHaveLength(0);
        expect(localStorage.getItem('nav.group.rail.workspace')).toBe('folded');
    });

    it('draws the header as a rail item with the fold caret at its edge, and the members as text-only rows', async () => {
        renderGroup('/agent');
        expect(header()).toHaveTextContent('Workspace');
        expect(header().querySelector('.rail-caret')?.tagName.toLowerCase()).toBe('svg');
        expect(header()).not.toHaveAttribute('href');
        const members = within(screen.getByRole('group', { name: 'Workspace' })).getAllByRole('link');
        expect(members.map(a => a.textContent)).toEqual(['Design', 'Projects']);
        members.forEach(a => expect(a.querySelector('.MuiListItemIcon-root')).toBeNull());
        const openCaret = header().querySelector('.rail-caret')?.innerHTML;
        fireEvent.click(header());
        await waitFor(() => expect(header().querySelector('.rail-caret')?.innerHTML).not.toBe(openCaret));
    });

    it('sets each group off with a divider above and below', () => {
        renderGroup('/agent');
        expect(header().parentElement?.previousElementSibling).toHaveProperty('tagName', 'HR');
        expect(header().parentElement?.nextElementSibling).toHaveProperty('tagName', 'HR');
    });

    it('steps into and out of the group with the arrow keys', () => {
        renderGroup('/image/playground');
        header().focus();
        fireEvent.keyDown(header(), { key: 'ArrowRight' });
        expect(screen.getByRole('link', { name: /Design/ })).toHaveFocus();
        fireEvent.keyDown(screen.getByRole('link', { name: /Design/ }), { key: 'Escape' });
        expect(header()).toHaveFocus();
        expect(header()).toHaveAttribute('aria-expanded', 'false');
    });

    it('sets Credentials off with a rule above it', () => {
        renderGroup('/credentials');
        const credentials = screen.getByRole('link', { name: /Credentials/ });
        expect(credentials.previousElementSibling).toHaveProperty('tagName', 'HR');
    });
});
