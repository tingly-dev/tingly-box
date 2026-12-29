import PageHeader from '@tingly/ui/components/PageHeader';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter, Route, Routes, useLocation, useNavigate } from 'react-router-dom';
import Layout from './Layout';
import { ActivityBar } from './ActivityBar';
import { Sidebar } from './Sidebar';
import { resolveActiveSection, sectionChildren } from './railSections';
import type { ActivityItem, RailSection } from './types';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string, o?: { defaultValue?: string }) => o?.defaultValue ?? key }),
}));
vi.mock('@/contexts/VersionContext', () => ({ useVersion: () => ({ currentVersion: 'test' }) }));
vi.mock('@/contexts/HealthContext', () => ({ useHealth: () => ({ isHealthy: true, showDisconnectDialog: () => {} }) }));
vi.mock('@/hooks/useOneTimeTip', () => ({ useOneTimeTip: () => ({ dismissed: true, dismiss: () => {} }) }));
vi.mock('./PreferencesMenu', () => ({ PreferencesMenu: () => null }));
vi.mock('./QuotaMenu', () => ({ QuotaMenu: () => <button data-testid="quota">Quota</button> }));
vi.mock('@/services/api', () => ({ api: {} }));
vi.mock('@/contexts/ProfileContext', () => ({ useProfileContext: () => ({ refresh: () => {} }) }));
vi.mock('@/contexts/TeamContext', () => ({ useTeamContext: () => ({ refresh: () => {} }) }));
vi.mock('@/hooks/useNotify', () => ({ useNotify: () => ({ error: () => {} }) }));
vi.mock('@/contexts/VersionContext', () => ({ useVersion: () => ({ currentVersion: 'test' }) }));
vi.mock('./VersionDisplay', () => ({ VersionDisplay: () => null }));

vi.mock('./useActivityItems', () => ({ useActivityItems: () => [gateway, design] }));
vi.mock('./FloatingStatusIndicators', () => ({ FloatingStatusIndicators: () => null }));
vi.mock('@/shell/uiShell', () => ({ useUiShell: () => ({ shell: 'desktop' }) }));
vi.mock('@/services/uiPrefs', () => ({ syncUiPrefs: vi.fn() }));
vi.mock('@/contexts/FeatureFlagsContext', () => ({ useFeatureFlags: () => ({ enableProjects: false }) }));
vi.mock('@/features/scenario/scenarioRegistry', () => ({
    useHiddenScenarios: () => ({}),
    usePinnedScenarios: () => ({}),
}));
vi.mock('@/routes/routeChunks', () => ({}));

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

// The rail as Layout wires it: the URL picks the activity and the section.
function Rail() {
    const { pathname } = useLocation();
    const navigate = useNavigate();
    const active = pathname.startsWith('/image') ? 'design' : 'scenario';
    return (
        <>
            <ActivityBar
                activityItems={[gateway, design]}
                activeActivity={active}
                activeSection={resolveActiveSection(active === 'scenario' ? gateway : undefined, pathname)?.key}
                onActivityClick={() => {}}
                onSectionClick={() => {}}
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
const group = (name: RegExp) => screen.getByRole('group', { name });
const link = (name: string) => screen.getByRole('link', { name });

describe('ActivityBar sections', () => {
    it('lists the sections as rail rows of the Gateway group, marking the URL\'s section as current', () => {
        renderRail('/mcp/tools');
        const gw = group(/AI Gateway/);
        expect(within(gw).getAllByRole('link').map(a => a.textContent)).toEqual(['Agent', 'Team', 'Tools']);
        expect(link('Tools')).toHaveAttribute('aria-current', 'page');
        expect(link('Agent')).not.toHaveAttribute('aria-current');
        expect(link('Agent')).toHaveAttribute('href', '/agent');
        expect(link('Team')).toHaveAttribute('href', '/agent/team');
    });

    it('has no group header and nothing to fold', () => {
        renderRail('/agent/claude_code');
        expect(screen.queryAllByRole('button', { expanded: true })).toHaveLength(0);
        expect(screen.queryAllByRole('button', { expanded: false })).toHaveLength(0);
        expect(screen.queryByText('Gateway')).toBeNull();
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

    it('moves with Up, Down, Home and End across every row', () => {
        renderRail('/agent/claude_code');
        link('Agent').focus();
        fireEvent.keyDown(link('Agent'), { key: 'ArrowDown' });
        expect(link('Team')).toHaveFocus();
        fireEvent.keyDown(link('Team'), { key: 'ArrowUp' });
        expect(link('Agent')).toHaveFocus();
        fireEvent.keyDown(link('Agent'), { key: 'End' });
        expect(screen.getByRole('link', { name: /Help|layout.helpShort/ })).toHaveFocus();
        fireEvent.keyDown(screen.getByRole('link', { name: /Help|layout.helpShort/ }), { key: 'Home' });
        expect(link('Agent')).toHaveFocus();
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
        return <ActivityBar activityItems={items} activeActivity={activityOf(pathname)} onActivityClick={() => {}} />;
    }
    const renderGroup = (path: string) => render(
        <MemoryRouter initialEntries={[path]}>
            <Routes><Route path="*" element={<GroupRail />} /></Routes>
        </MemoryRouter>,
    );
    const hr = (el: Element | null) => expect(el).toHaveProperty('tagName', 'HR');

    it('lists Design and Projects in the Workspace group, each a page of its own', () => {
        renderGroup('/workspace');
        expect(within(group(/^Workspace$/)).getAllByRole('link').map(a => a.textContent)).toEqual(['Design', 'Projects']);
        expect(screen.getByRole('link', { name: /Projects/ })).toHaveAttribute('aria-current', 'page');
        expect(screen.getAllByLabelText('A thread waits on you')).toHaveLength(1);
    });

    it('sets each group off with one divider between blocks, none doubled', () => {
        renderGroup('/agent');
        // The Gateway opens the list here, so no rule above it.
        expect(group(/AI Gateway/).previousElementSibling).toBeNull();
        hr(group(/^Workspace$/).previousElementSibling);
        hr(group(/^Workspace$/).nextElementSibling);
        const rules = Array.from(document.querySelectorAll('hr'));
        rules.forEach(rule => expect(rule.nextElementSibling?.tagName).not.toBe('HR'));
    });

    it('sets Credentials off with a rule above it', () => {
        renderGroup('/credentials');
        const credentials = screen.getByRole('link', { name: /Credentials/ });
        expect(credentials.previousElementSibling).toHaveProperty('tagName', 'HR');
    });

    it('puts Quota right under Credentials, with the rule after Quota', () => {
        renderGroup('/credentials');
        const credentials = screen.getByRole('link', { name: /Credentials/ });
        expect(credentials.nextElementSibling).toBe(screen.getByTestId('quota'));
        expect(screen.getByTestId('quota').nextElementSibling?.tagName).toBe('HR');
        expect(screen.getByTestId('quota').compareDocumentPosition(screen.getByRole('link', { name: /Help|layout.helpShort/ })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    });
});

describe('Layout navigation', () => {
    const page = <MemoryRouter initialEntries={['/agent/codex']}><Layout><PageHeader title="Page title" /><input /></Layout></MemoryRouter>;
    const expand = () => fireEvent.click(screen.getByLabelText('layout.sidebar.expand'));
    const collapse = () => fireEvent.click(screen.getByLabelText('layout.sidebar.collapse'));

    it('hides both navigation columns and restores them without remounting the page', async () => {
        render(page);
        const input = screen.getByRole('textbox');
        collapse();
        const rail = within(screen.getByRole('navigation'));
        expect(rail.getByRole('button', { name: 'layout.sidebar.expand' })).toBeTruthy();
        // The width travels to 48px first; the columns unmount once it has arrived.
        await waitFor(() => expect(rail.getAllByRole('button')).toHaveLength(1));
        expect(rail.queryByRole('link')).toBeNull();
        expect(screen.queryByText('Codex')).toBeNull();
        expect(localStorage.getItem('layout.sidebarCollapsed')).toBe('true');
        expand();
        expect(within(screen.getByRole('navigation')).getByText('Codex')).toBeTruthy();
        expect(screen.getByRole('textbox')).toBe(input);
        expect(localStorage.getItem('layout.sidebarCollapsed')).toBe('false');
    });

    it('opens the full drawer on small screens without changing the desktop preference', async () => {
        localStorage.setItem('layout.sidebarCollapsed', 'true');
        vi.stubGlobal('matchMedia', (query: string) => ({
            matches: query.includes('max-width:899'), addEventListener: vi.fn(), removeEventListener: vi.fn(),
        }));
        try {
            render(page);
            const titleRow = screen.getByRole('heading', { name: 'Page title' }).parentElement!;
            expect(within(titleRow).queryByLabelText('layout.sidebar.expand')).toBeNull();
            expand();
            expect(await screen.findByText('Codex')).toBeTruthy();
            collapse();
            expect(localStorage.getItem('layout.sidebarCollapsed')).toBe('true');
        } finally {
            vi.unstubAllGlobals();
        }
    });
});
