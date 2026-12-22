import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, expect, it, vi } from 'vitest';
import { ProjectsHostProvider } from '../host/ProjectsHost';
import BookmarksPage, { bookmarkHref } from './BookmarksPage';
import type { SavedMessage } from '../hooks/useBookmarks';

const m = vi.hoisted(() => ({ GET: vi.fn(), DELETE: vi.fn() }));
vi.mock('../client', async orig => ({ ...(await orig<typeof import('../client')>()), api: m }));
vi.mock('../hooks/useProjectList', () => ({ useProjectList: () => ({ all: [] }) }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }) }));
const paths = { list: '/', project: (id: string) => `/project/${id}`, folder: (path?: string, host?: string) => `/folder?host=${host}&path=${path}` };
const item: SavedMessage = {
    project_id: 'p', thread_id: 't', id: 'e', project_name: 'Payments', thread_title: 'Review', role: 'assistant',
    folder: false, main: false, path: '', excerpt: 'Check the retry budget.', created_at: '2026-12-20T10:00:00Z',
};
afterEach(() => { cleanup(); vi.resetAllMocks(); });

it('links to exactly the coordinator, child or remote Workdir group without putting text in URLs', () => {
    expect(bookmarkHref(paths, { ...item, main: true })).toBe('/project/p?bookmark=e');
    expect(bookmarkHref(paths, { ...item, side: 'question', text: 'private' })).toBe('/project/p?thread=t&bookmark=e');
    const link = bookmarkHref(paths, { ...item, folder: true, project_id: 'dev~p', path: '/api', thread_id: 'dev~t', id: 'dev~e' });
    expect(decodeURIComponent(link)).toBe('/folder?host=dev&path=/api&group=dev~p&session=dev~t&bookmark=dev~e');
});

it('scopes reads and removals to a project and clears excerpts after access is revoked', async () => {
    m.GET.mockResolvedValueOnce({ data: { bookmarks: [item] }, response: new Response() })
        .mockResolvedValue({ error: {}, response: new Response(null, { status: 403 }) });
    m.DELETE.mockResolvedValue({ data: { ok: true }, response: new Response() });
    render(<MemoryRouter initialEntries={['/bookmarks?project=p']}>
        <ProjectsHostProvider host={{ paths }}><BookmarksPage /></ProjectsHostProvider>
    </MemoryRouter>);
    expect(await screen.findByText(item.excerpt)).toBeVisible();
    expect(m.GET.mock.calls[0][1].params.query.project).toBe('p');
    fireEvent.click(screen.getByRole('button', { name: 'bookmarks.remove' }));
    await waitFor(() => expect(screen.queryByText(item.excerpt)).toBeNull());
    expect(m.DELETE.mock.calls[0][1].params).toEqual({ path: { id: 't', target: 'e' }, query: { project: 'p' } });
    expect(screen.getByText('bookmarks.unavailable')).toBeVisible();
});
