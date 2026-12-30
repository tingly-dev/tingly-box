import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, expect, it, vi } from 'vitest';
import { ProjectsHostProvider } from '../host/ProjectsHost';
import { BookmarkList, bookmarkHref } from './BookmarkList';
import type { SavedMessage } from '../hooks/useBookmarks';

const m = vi.hoisted(() => ({ GET: vi.fn(), DELETE: vi.fn() }));
vi.mock('../client', async orig => ({ ...(await orig<typeof import('../client')>()), api: m }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }) }));
const paths = { list: '/', project: (id: string) => `/project/${id}`, folder: (path?: string, host?: string) => `/folder?host=${host}&path=${path}` };
const item: SavedMessage = {
    project_id: 'p', thread_id: 't', id: 'e', project_name: 'Payments', thread_title: 'Review', role: 'assistant',
    folder: false, main: false, path: '', excerpt: 'Check the retry budget.', created_at: '2026-12-20T10:00:00Z', files: [],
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
    render(<MemoryRouter>
        <ProjectsHostProvider host={{ paths }}><BookmarkList project="p" /></ProjectsHostProvider>
    </MemoryRouter>);
    expect(await screen.findByText(item.excerpt)).toBeVisible();
    expect(m.GET.mock.calls[0][1].params.query.project).toBe('p');
    fireEvent.click(screen.getByRole('button', { name: 'bookmarks.remove' }));
    await waitFor(() => expect(screen.queryByText(item.excerpt)).toBeNull());
    expect(m.DELETE.mock.calls[0][1].params).toEqual({ path: { id: 't', target: 'e' }, query: { project: 'p' } });
    expect(screen.getByText('bookmarks.unavailable')).toBeVisible();
});

it('filters files and messages; a sent file shows its name and is removed as a file', async () => {
    const sent: SavedMessage = { ...item, id: 'f', excerpt: 'Latency chart', files: [{ name: 'p99.md', path: 'uploads/aa-p99.md', type: 'text/markdown', size: 3 }] };
    const upload: SavedMessage = { ...item, id: 'u', role: 'user', excerpt: '', files: [{ name: 'incident.pdf', path: 'uploads/bb-incident.pdf', type: 'application/pdf', size: 9 }] };
    m.GET.mockResolvedValue({ data: { bookmarks: [item, sent, upload] }, response: new Response() });
    render(<MemoryRouter>
        <ProjectsHostProvider host={{ paths }}><BookmarkList project="p" /></ProjectsHostProvider>
    </MemoryRouter>);
    expect(await screen.findByText('p99.md')).toBeVisible();
    expect(screen.getByText('bookmarks.sentFile')).toBeVisible();
    expect(screen.getByText('incident.pdf')).toBeVisible();
    const pick = (name: string) => {
        fireEvent.mouseDown(screen.getByRole('combobox', { name: 'bookmarks.kind' }));
        fireEvent.click(screen.getByRole('option', { name }));
    };
    pick('bookmarks.kindFiles');
    await waitFor(() => expect(screen.queryByText(item.excerpt)).toBeNull());
    expect(screen.getByText('p99.md')).toBeVisible();
    expect(screen.getByText('incident.pdf')).toBeVisible();
    expect(screen.getAllByRole('button', { name: 'bookmarks.remove' })).toHaveLength(2);
    pick('bookmarks.kindMessages');
    await waitFor(() => expect(screen.queryByText('p99.md')).toBeNull());
    expect(screen.getByText(item.excerpt)).toBeVisible();
    expect(screen.getByText('incident.pdf')).toBeVisible();
});
