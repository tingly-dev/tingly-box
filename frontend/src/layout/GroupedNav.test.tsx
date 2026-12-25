import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ProjectsHostProvider, ProjectsSidebar } from '@tingly/projects';
import { GroupedNav } from './GroupedNav';
import type { NavItem } from './types';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string, o?: { name?: string }) => (o?.name ? `${key} ${o.name}` : key), i18n: { language: 'en' } }),
}));
vi.mock('@/contexts/FeatureFlagsContext', () => ({ useFeatureFlags: () => ({ refresh: vi.fn(), loading: false }) }));

afterEach(() => {
    cleanup();
    localStorage.clear();
});

const items: NavItem[] = [
    { path: '/image/playground', label: 'New drawing', sectionActionFor: 'Image' },
    { path: '/image/profile/a', label: 'Poster', hint: 'Poster' },
    { type: 'divider', sub: true },
    { path: '/image/idea-to-prompt', label: 'Prompt assistant', match: (p) => p === '/image/idea-to-prompt' || p === '/image/to-prompt' },
    { path: '/image/library', label: 'Library' },
    { type: 'divider' },
    { path: '/design/new/blank', label: 'New design', sectionActionFor: 'Design', sectionTo: '/design', sectionSearchLabel: 'Search designs', sectionExtra: { path: '/design/trash/list', label: 'Trash', icon: null } },
    { path: '/design/p1', label: 'Pitch' },
];

function Where() {
    const l = useLocation();
    return <output data-testid="where">{l.pathname}{l.search}{l.state?.focusSearch && ' focus search'}</output>;
}

const show = (path: string) => {
    const current = items.find((i) => i.type !== 'divider' && (i.match ? i.match(path) : i.path === path));
    return render(
        <MemoryRouter initialEntries={[path]}>
            <GroupedNav items={items} current={current} onClose={() => {}} />
            <Where />
        </MemoryRouter>,
    );
};

const group = (name: string) => screen.getByRole('region', { name });
const rowNames = (name: string) => within(group(name)).queryAllByRole('link').map((a) => a.textContent);

describe('GroupedNav', () => {
    it('puts each header over its rows, with a rule between kinds of rows inside a group', () => {
        show('/image/library');
        expect(rowNames('Image')).toEqual(['Poster', 'Prompt assistant', 'Library']);
        expect(rowNames('Design')).toEqual(['Design', 'Pitch']);
        // The inner rule sits between the drawings and the assistant; Design has none.
        const rule = group('Image').querySelector('li.MuiDivider-root')!;
        expect(rule.previousElementSibling?.textContent).toBe('Poster');
        expect(rule.nextElementSibling?.textContent).toBe('Prompt assistant');
        expect(group('Design').querySelector('.MuiDivider-root')).toBeNull();
    });

    it('lights the open page, the assistant on both of its routes', () => {
        show('/image/to-prompt');
        expect(screen.getByRole('link', { current: 'page' })).toHaveTextContent('Prompt assistant');
        cleanup();
        show('/design/p1');
        expect(screen.getByRole('link', { current: 'page' })).toHaveTextContent('Pitch');
    });

    it('links the Design title to the overview', () => {
        show('/design');
        const title = within(group('Design')).getByText('Design');
        expect(title.closest('a')).toHaveAttribute('href', '/design');
        expect(title.closest('a')).toHaveAttribute('aria-current', 'page');
    });

    it.each(['/image/library', '/design?q=pitch'])('opens search from a folded header at %s', path => {
        show(path);
        fireEvent.click(within(group('Design')).getByRole('button', { name: 'layout.sidebar.fold Design' }));
        fireEvent.click(within(group('Design')).getByRole('button', { name: 'Search designs' }));
        expect(screen.getByTestId('where').textContent).toBe(path === '/design?q=pitch' ? '/design?q=pitch focus search' : '/design focus search');
    });

    it('opens Trash from a button on the Design header', () => {
        show('/design');
        fireEvent.click(within(group('Design')).getByRole('button', { name: 'Trash' }));
        expect(screen.getByTestId('where')).toHaveTextContent('/design/trash/list');
    });

    it('folds a group from its caret and remembers it per group', () => {
        show('/image/library');
        fireEvent.click(within(group('Image')).getByRole('button', { name: 'layout.sidebar.fold Image' }));
        expect(rowNames('Image')).toEqual([]);
        expect(group('Image').querySelector('.MuiDivider-root')).toBeNull();
        expect(rowNames('Design')).toEqual(['Design', 'Pitch']);
        cleanup();
        show('/image/library');
        const caret = within(group('Image')).getByRole('button', { name: 'layout.sidebar.unfold Image' });
        expect(caret).toHaveAttribute('aria-expanded', 'false');
        expect(rowNames('Image')).toEqual([]);
        fireEvent.click(caret);
        expect(rowNames('Image')).toEqual(['Poster', 'Prompt assistant', 'Library']);
    });

    it('opens the new page from the header "+"', () => {
        show('/image/library');
        fireEvent.click(within(group('Design')).getByRole('button', { name: 'New design' }));
        expect(screen.getByTestId('where')).toHaveTextContent('/design/new/blank');
    });
});

describe('GroupedNav and the Projects sidebar', () => {
    // The same group drawn by both: one header and one row from each.
    const projectsGroup = () => render(
        <MemoryRouter initialEntries={['/r/sel']}>
            <ProjectsHostProvider host={{ paths: { list: '/p', project: (id: string) => `/p/${id}`, folder: () => '/f' } }}>
                <ProjectsSidebar showProjects={false} showIm={false} sections={[{
                    key: 's', title: '', rows: [],
                    groups: [{ key: 'g', title: 'G', action: { label: 'Add', onClick: () => {} }, rows: [
                        { key: 'sel', label: 'Sel', to: '/r/sel', selected: true },
                        { key: 'other', label: 'Other', to: '/r/other' },
                    ] }],
                }]} />
            </ProjectsHostProvider>
        </MemoryRouter>,
    );
    const hostItems: NavItem[] = [{ path: '/r/new', label: 'Add', sectionActionFor: 'G' }, { path: '/r/sel', label: 'Sel' }, { path: '/r/other', label: 'Other' }];
    const hostGroup = () => render(
        <MemoryRouter initialEntries={['/r/sel']}>
            <GroupedNav items={hostItems} current={hostItems[1]} onClose={() => {}} />
        </MemoryRouter>,
    );
    const STYLE = ['min-height', 'padding-left', 'padding-right', 'padding-top', 'padding-bottom', 'margin-left', 'margin-right', 'border-radius', 'color', 'background-color', 'font-size', 'font-weight'];
    const look = (el: Element) => Object.fromEntries(STYLE.map((p) => [p, getComputedStyle(el).getPropertyValue(p)]));
    const measure = (selectedName?: string) => {
        const header = document.querySelector('.sidebar-group-header')!;
        const row = (name: string) => screen.getByRole('link', { name });
        return {
            header: look(header),
            caret: look(header.querySelector('button[aria-expanded]')!),
            title: look(header.querySelector('.MuiTypography-root')!),
            row: look(row('Other')),
            rowBox: look(row('Other').parentElement!),
            icon: look(row('Other').querySelector('.MuiListItemIcon-root')!),
            text: look(row('Other').querySelector('.MuiListItemText-primary')!),
            selected: selectedName ? look(row(selectedName)) : undefined,
        };
    };

    it('draws the header, caret, rows, selected row, icon slot and name the same', () => {
        projectsGroup();
        const projects = measure('Sel');
        cleanup();
        hostGroup();
        const host = measure('Sel');
        expect(host).toEqual(projects);
        expect(projects.row['min-height']).toBe('32px');
        expect(projects.row['padding-left']).toBe('10px');
    });
});
