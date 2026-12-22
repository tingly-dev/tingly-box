import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { afterEach, expect, it, vi } from 'vitest';
import type { ProjectSummary } from '../../client';
import { ProjectsHostProvider, type ProjectsHost } from '../../host/ProjectsHost';
import { ProjectCard } from './ProjectCard';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }),
}));

const { patch } = vi.hoisted(() => ({ patch: vi.fn() }));
vi.mock('../../client', async (actual) => ({
    ...(await actual<typeof import('../../client')>()),
    api: { PATCH: patch },
}));

afterEach(() => {
    cleanup();
    patch.mockReset();
});

function Where() {
    const l = useLocation();
    return <output data-testid="where">{l.pathname + l.search}</output>;
}

const host: ProjectsHost = {
    paths: { list: '/projects', project: (id) => `/projects/${id}`, folder: (p) => (p ? `/projects/folder?path=${p}` : '/projects/folder') },
};
const threads = { working: 0, waiting: 0, failed: 0, ready: 0, idle: 0, resolved: 0 };
const summary = (repos: unknown): ProjectSummary => ({
    id: 'p1', name: 'Docs', type: 'project', goal: '', starred: false, paused: false, repos, threads, updated_at: '2026-11-01T00:00:00Z',
} as ProjectSummary);
const show = (p: ProjectSummary) => render(
    <MemoryRouter><ProjectsHostProvider host={host}><ProjectCard p={p} /></ProjectsHostProvider><Where /></MemoryRouter>,
);

it('shows the directories a project works in', () => {
    show(summary([{ path: '/home/me/app', base_branch: 'main', kind: 'git' }, { path: '/home/me/docs', base_branch: '', kind: 'directory' }]));
    expect(screen.getByText('app · docs')).toBeTruthy();
});

it('renders a project whose repos come back null, instead of crashing the page', () => {
    // A project with no repositories used to be sent as `"repos": null`.
    show(summary(null));
    expect(screen.getByText('Docs')).toBeTruthy();
});

it('stars the project and opens its settings from the corner, without opening the card', async () => {
    patch.mockResolvedValue({ data: {}, response: new Response() });
    show(summary([]));
    fireEvent.click(screen.getByRole('button', { name: 'common.star' }));
    await waitFor(() => expect(patch).toHaveBeenCalledWith('/api/v1/projects/{id}', { params: { path: { id: 'p1' } }, body: { starred: true } }));
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/$/);
    fireEvent.click(screen.getByRole('button', { name: 'projectSettings.title' }));
    expect(screen.getByTestId('where')).toHaveTextContent('/projects/p1?settings=basic');
});

it('shows a set star as pressed, labelled to unstar', () => {
    show({ ...summary([]), starred: true });
    expect(screen.getByRole('button', { name: 'common.unstar' })).toHaveAttribute('aria-pressed', 'true');
});
