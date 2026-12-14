import { act, cleanup, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { PROJECTS_CHANGED, ProjectsHostProvider, type ProjectsHost } from '../host/ProjectsHost';
import ProjectsPage from './ProjectsPage';

const { list } = vi.hoisted(() => ({ list: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }) }));
vi.mock('../client', async (actual) => ({
    ...(await actual<typeof import('../client')>()),
    api: { GET: list },
}));
vi.mock('../hooks/useProjectList', () => ({
    useProjectList: () => ({ projects: [], folders: [], all: [], waiting: 0, reload: vi.fn() }),
}));
afterEach(() => {
    cleanup();
    list.mockReset();
});

const threads = { working: 0, waiting: 0, failed: 0, ready: 0, idle: 0, resolved: 0 };
const project = (id: string, name: string, starred = false, paused = false) => ({
    id, name, type: 'project', goal: '', starred, paused, repos: [], threads, main_thread_id: `m-${id}`, updated_at: '2026-11-01T00:00:00Z',
});
const host: ProjectsHost = {
    paths: { list: '/projects', project: (id) => `/projects/${id}`, folder: (p) => (p ? `/projects/folder?path=${p}` : '/projects/folder') },
};
const answer = (projects: unknown[]) => list.mockImplementation(() => Promise.resolve({ data: { projects }, response: new Response() }));
const cardNames = () => screen.getAllByRole('heading').map((h) => h.textContent).filter((n) => n !== 'projects.title');

describe('ProjectsPage', () => {
    it('shows starred projects first and paused ones last, and follows a star set elsewhere', async () => {
        answer([project('a', 'Alpha', false, true), project('b', 'Beta'), project('c', 'Gamma', true)]);
        render(<MemoryRouter><ProjectsHostProvider host={host}><ProjectsPage /></ProjectsHostProvider></MemoryRouter>);
        await waitFor(() => expect(cardNames()).toEqual(['Gamma', 'Beta', 'Alpha']));

        // The sidebar stars Beta: the page fetches again and reorders.
        answer([project('a', 'Alpha', false, true), project('b', 'Beta', true), project('c', 'Gamma', true)]);
        act(() => { window.dispatchEvent(new Event(PROJECTS_CHANGED)); });
        await waitFor(() => expect(cardNames()).toEqual(['Beta', 'Gamma', 'Alpha']));
    });

    it('opens the project defaults when the sidebar gear lands with ?defaults=1', async () => {
        answer([project('a', 'Alpha')]);
        render(<MemoryRouter initialEntries={['/projects?defaults=1']}><ProjectsHostProvider host={host}><ProjectsPage /></ProjectsHostProvider></MemoryRouter>);
        await waitFor(() => expect(list).toHaveBeenCalledWith('/api/v1/projects/defaults'));
    });
});
