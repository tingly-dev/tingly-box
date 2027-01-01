import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { Library } from './Library';
import { MAX_UPLOAD_BYTES } from '../../../utils/uploadLimit';

const m = vi.hoisted(() => ({ fetch: vi.fn(), del: vi.fn(), get: vi.fn(), notify: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }) }));
vi.mock('../../../hooks/useNotify', () => ({ useNotify: () => m.notify }));
vi.mock('../../../client', () => ({
    apiFetch: m.fetch,
    api: { DELETE: m.del, GET: m.get },
    unwrap: (p: Promise<unknown>) => p,
}));

const e = (path: string, kind: 'dir' | 'file', size = 0) => ({ name: path.split('/').pop(), path, kind, size, updated_at: '2026-10-22T00:00:00Z', origin: path.startsWith('outputs') ? 'output' : path.startsWith('.tmp') ? 'scratch' : 'upload' });
const tree: Record<string, unknown[]> = {
    '': [e('.tmp', 'dir'), e('outputs', 'dir'), e('notes.md', 'file', 2048)],
    '.tmp': [{ name: 'Fix the thing', path: '.tmp/t1', kind: 'dir', size: 0, updated_at: '2026-10-22T00:00:00Z', origin: 'scratch' }],
    '.tmp/t1': [e('.tmp/t1/scratch.md', 'file', 3)],
    outputs: [e('outputs/run', 'dir'), e('outputs/a.txt', 'file', 10)],
    'outputs/run': [e('outputs/run/report.md', 'file', 5)],
};
const json = (body: unknown) => new Response(JSON.stringify(body));
const requestedPaths = () => m.fetch.mock.calls.map((c) => new URL(String(c[0]), 'http://x').searchParams.get('path') ?? '').filter((_, i) => String(m.fetch.mock.calls[i][0]).includes('/library/tree'));

beforeEach(() => {
    m.fetch.mockImplementation((url: string) => {
        const u = new URL(url, 'http://x');
        if (u.pathname.endsWith('/library/tree')) {
            const path = u.searchParams.get('path') ?? '';
            return Promise.resolve(path in tree ? json({ dir: '/lib', path, entries: tree[path] }) : new Response('{"error":"folder not found"}', { status: 404 }));
        }
        return Promise.resolve(new Response('data'));
    });
});
afterEach(() => { cleanup(); localStorage.clear(); vi.resetAllMocks(); });

it('shows the library as a tree that opens folders on demand and remembers them per project', async () => {
    const view = render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    expect(requestedPaths()).toEqual(['']);
    expect(screen.queryByText('a.txt')).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('treeitem', { name: 'outputs' }));
    await screen.findByText('a.txt');
    fireEvent.click(screen.getByRole('treeitem', { name: 'run' }));
    await screen.findByText('report.md');
    expect(requestedPaths()).toEqual(['', 'outputs', 'outputs/run']);
    expect(JSON.parse(localStorage.getItem('tingly-project.library.expanded.p1')!)).toEqual(['outputs', 'outputs/run']);

    // Another visit opens the same folders; another project starts closed.
    view.unmount();
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('report.md');
    cleanup();
    render(<Library projectId="p2" refreshKey={0} />);
    await screen.findByText('notes.md');
    expect(screen.queryByText('a.txt')).not.toBeInTheDocument();
});

it('keeps downloading and deleting a file, and offers a folder refresh, the zip download and delete', async () => {
    const click = vi.fn();
    const URLspy = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:x');
    const anchor = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(click);
    m.del.mockResolvedValue({});
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    const folder = within(screen.getByRole('treeitem', { name: 'outputs' }));
    expect(folder.getAllByRole('button').map((b) => b.getAttribute('aria-label'))).toEqual(['library.refreshFolder', 'library.downloadZip', 'library.deleteFolder']);
    // The scratch root holds every thread's TMPDIR: it is never offered for deletion.
    expect(within(screen.getByRole('treeitem', { name: '.tmp' })).getAllByRole('button').map((b) => b.getAttribute('aria-label'))).toEqual(['library.refreshFolder', 'library.downloadZip']);

    fireEvent.click(within(screen.getByRole('treeitem', { name: 'notes.md' })).getByRole('button', { name: 'library.download' }));
    await waitFor(() => expect(click).toHaveBeenCalled());
    expect(String(m.fetch.mock.calls.at(-1)![0])).toContain('/library/file?path=notes.md');

    fireEvent.click(within(screen.getByRole('treeitem', { name: 'notes.md' })).getByRole('button', { name: 'common.delete' }));
    await waitFor(() => expect(m.del).toHaveBeenCalledWith('/api/v1/projects/{id}/library/file', { params: { path: { id: 'p1' }, query: { path: 'notes.md' } } }));
    // The tree is reloaded after a delete.
    await waitFor(() => expect(requestedPaths().length).toBeGreaterThan(1));
    URLspy.mockRestore();
    anchor.mockRestore();
});

it('says the library is empty, and shows the folder path with a copy button', async () => {
    m.fetch.mockResolvedValue(json({ dir: '/lib/p', path: '', entries: [] }));
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('library.empty');
    expect(screen.getByText('/lib/p')).toBeInTheDocument();
});

it('downloads a folder as a zip named after it', async () => {
    const click = vi.fn();
    let download = '';
    const URLspy = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:x');
    const anchor = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) { download = this.download; click(); });
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    fireEvent.click(screen.getByRole('treeitem', { name: 'outputs' }));
    await screen.findByText('run');

    fireEvent.click(within(screen.getByRole('treeitem', { name: 'run' })).getByRole('button', { name: 'library.downloadZip' }));
    await waitFor(() => expect(click).toHaveBeenCalled());
    expect(String(m.fetch.mock.calls.at(-1)![0])).toBe('/api/v1/projects/p1/library/archive?path=outputs%2Frun');
    expect(download).toBe('run.zip');
    expect(m.notify).not.toHaveBeenCalled();
    URLspy.mockRestore();
    anchor.mockRestore();
});

it("shows the server's message as a toast when the folder is over the limit, and downloads nothing", async () => {
    const click = vi.fn();
    const anchor = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(click);
    const msg = 'this folder has more than 200 files (a zip download is limited to 200 files and 40 MB)';
    m.fetch.mockImplementation((url: string) => {
        const u = new URL(url, 'http://x');
        if (u.pathname.endsWith('/library/archive')) return Promise.resolve(new Response(JSON.stringify({ error: msg }), { status: 413 }));
        return Promise.resolve(json({ dir: '/lib', path: '', entries: tree[u.searchParams.get('path') ?? ''] ?? [] }));
    });
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    fireEvent.click(within(screen.getByRole('treeitem', { name: 'outputs' })).getByRole('button', { name: 'library.downloadZip' }));
    await waitFor(() => expect(m.notify).toHaveBeenCalledWith(msg, 'error'));
    expect(click).not.toHaveBeenCalled();
    anchor.mockRestore();
});

it('lists the threads scratch under .tmp, labelled as scratch', async () => {
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('.tmp');
    // The .tmp folder row itself says what it is.
    expect(screen.getByText('library.scratch')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('treeitem', { name: '.tmp' }));
    // The server already names the folder after the thread; it opens like any other.
    await screen.findByText('Fix the thing');
    fireEvent.click(screen.getByRole('treeitem', { name: 'Fix the thing' }));
    await screen.findByText('scratch.md');
    expect(requestedPaths()).toEqual(['', '.tmp', '.tmp/t1']);
});

const rowNames = () => screen.getAllByRole('treeitem').map((r) => r.getAttribute('aria-label'));
const treeCalls = () => m.fetch.mock.calls.filter((c) => String(c[0]).includes('/library/tree'));

it('orders files in the browser, asks for no sort parameter, and remembers the choice', async () => {
    const file = (name: string, at: string) => ({ name, path: name, kind: 'file' as const, size: 1, updated_at: at, origin: 'upload' });
    m.fetch.mockImplementation((url: string) => {
        const u = new URL(url, 'http://x');
        if (u.pathname.endsWith('/library/tree')) return Promise.resolve(json({
            dir: '/lib', path: '', entries: [
                file('b.txt', '2026-01-01T00:00:03Z'),
                file('a.txt', '2026-01-01T00:00:01Z'),
                file('c.txt', '2026-01-01T00:00:02Z'),
            ],
        }));
        return Promise.resolve(new Response('data'));
    });
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('a.txt');
    expect(rowNames()).toEqual(['b.txt', 'c.txt', 'a.txt']);
    const before = treeCalls().length;

    fireEvent.mouseDown(screen.getByRole('combobox'));
    fireEvent.click(await screen.findByRole('option', { name: 'library.sortNameAsc' }));
    await waitFor(() => expect(rowNames()).toEqual(['a.txt', 'b.txt', 'c.txt']));
    // Sorting is local: nothing is fetched again.
    expect(treeCalls().length).toBe(before);
    expect(localStorage.getItem('tingly-project.library.sort')).toBe('name-asc');
    // The tree endpoint is asked for its level only, never with sort/order.
    expect(treeCalls().every((c) => {
        const u = new URL(String(c[0]), 'http://x');
        return !u.searchParams.has('sort') && !u.searchParams.has('order');
    })).toBe(true);
});

it('shows an upload without its stored id and downloads it under the readable name', async () => {
    const click = vi.fn();
    let download = '';
    const URLspy = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:x');
    const anchor = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) { download = this.download; click(); });
    // The server lists the stored basename; the browser derives the readable name.
    const entry = { name: '0123456789ab-report final.md', path: 'uploads/0123456789ab-report final.md', kind: 'file' as const, size: 12, updated_at: '2026-10-22T00:00:00Z', origin: 'upload' };
    m.fetch.mockImplementation((url: string) => {
        const u = new URL(url, 'http://x');
        if (u.pathname.endsWith('/library/tree')) return Promise.resolve(json({ dir: '/lib', path: '', entries: [entry] }));
        return Promise.resolve(new Response('data'));
    });
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('report final.md');
    expect(screen.queryByText('0123456789ab-report final.md')).not.toBeInTheDocument();
    fireEvent.click(within(screen.getByRole('treeitem', { name: 'report final.md' })).getByRole('button', { name: 'library.download' }));
    await waitFor(() => expect(click).toHaveBeenCalled());
    expect(download).toBe('report final.md');
    URLspy.mockRestore();
    anchor.mockRestore();
});

it('filters by name (case-insensitive, CJK) and shows a no-results state', async () => {
    m.fetch.mockImplementation((url: string) => {
        const u = new URL(url, 'http://x');
        if (u.pathname.endsWith('/library/tree')) return Promise.resolve(json({
            dir: '/lib', path: '', entries: [e('Report.txt', 'file'), e('季度报告.md', 'file'), e('notes.md', 'file'), e('outputs', 'dir')],
        }));
        return Promise.resolve(new Response('data'));
    });
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    const search = screen.getByPlaceholderText('library.search');
    // Search the loaded folders (browser-side); whole-tree (server) is the default.
    fireEvent.click(screen.getByRole('button', { name: 'library.searchThisFolder' }));

    fireEvent.change(search, { target: { value: 'REPORT' } });
    await waitFor(() => expect(rowNames()).toEqual(['Report.txt']));
    fireEvent.change(search, { target: { value: '报告' } });
    await waitFor(() => expect(rowNames()).toEqual(['季度报告.md']));
    fireEvent.change(search, { target: { value: 'nothing-matches' } });
    await screen.findByText('library.noResults');
    fireEvent.change(search, { target: { value: '' } });
    await screen.findByText('notes.md');
});

it('keeps expanded folders while filtering and reveals their matches', async () => {
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    fireEvent.click(screen.getByRole('treeitem', { name: 'outputs' }));
    await screen.findByText('a.txt');
    // Keep filtering what is on screen rather than asking the server.
    fireEvent.click(screen.getByRole('button', { name: 'library.searchThisFolder' }));

    fireEvent.change(screen.getByPlaceholderText('library.search'), { target: { value: 'a.txt' } });
    await waitFor(() => expect(rowNames()).toEqual(['outputs', 'a.txt']));

    fireEvent.change(screen.getByPlaceholderText('library.search'), { target: { value: '' } });
    await screen.findByText('notes.md');
    // The folder is still open, so its files come back with it.
    expect(screen.getByText('a.txt')).toBeInTheDocument();
});

// Whole-tree is the default: the box asks the server, so a file in a folder
// nobody expanded is found. Clicking the hit opens the folders and shows it.
it('searches the whole tree on the server and reveals a hit in an unexpanded folder', async () => {
    m.fetch.mockImplementation((url: string) => {
        const u = new URL(url, 'http://x');
        if (u.pathname.endsWith('/library/search')) {
            return Promise.resolve(json({ query: 'report', path: '', truncated: false, entries: [
                { name: 'report.md', path: 'outputs/run/report.md', kind: 'file', size: 5, updated_at: '2026-10-22T00:00:00Z', origin: 'output' },
            ] }));
        }
        if (u.pathname.endsWith('/library/tree')) {
            const path = u.searchParams.get('path') ?? '';
            return Promise.resolve(path in tree ? json({ dir: '/lib', path, entries: tree[path] }) : new Response('{"error":"folder not found"}', { status: 404 }));
        }
        return Promise.resolve(new Response('data'));
    });
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    fireEvent.change(screen.getByPlaceholderText('library.search'), { target: { value: 'report' } });

    // The hit sits in outputs/run, which was never opened; its folder is shown.
    await screen.findByText('outputs/run');
    const searchCalls = m.fetch.mock.calls.filter((c) => String(c[0]).includes('/library/search'));
    expect(searchCalls.length).toBeGreaterThan(0);

    // A file hit opens its preview at once, and the hits stay for the next one.
    fireEvent.click(screen.getByText('report.md'));
    await screen.findByRole('dialog');
    expect(screen.getByRole('list', { name: 'library.searchResults', hidden: true })).toBeInTheDocument();
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());

    // "Show in tree" opens its folders and selects it.
    fireEvent.click(screen.getByRole('button', { name: 'library.showInTree' }));
    await waitFor(() => expect(requestedPaths()).toEqual(expect.arrayContaining(['outputs', 'outputs/run'])));
    expect(JSON.parse(localStorage.getItem('tingly-project.library.expanded.p1')!)).toEqual(expect.arrayContaining(['outputs', 'outputs/run']));
    const row = await screen.findByRole('treeitem', { name: 'report.md' });
    await waitFor(() => expect(row).toHaveAttribute('aria-selected', 'true'));
    // The tree stayed loaded under the hits: the root was listed once.
    expect(requestedPaths().filter((p) => p === '')).toHaveLength(1);
});

it('previews a root-level whole-tree hit without discarding the query', async () => {
    m.fetch.mockImplementation((url: string) => {
        const u = new URL(url, 'http://x');
        if (u.pathname.endsWith('/library/search')) {
            return Promise.resolve(json({ query: 'task', path: '', truncated: false, entries: [
                { name: 'TASK_BUILD.md', path: 'TASK_BUILD.md', kind: 'file', size: 12, updated_at: '2026-10-22T00:00:00Z', origin: 'upload' },
            ] }));
        }
        if (u.pathname.endsWith('/library/tree')) {
            const path = u.searchParams.get('path') ?? '';
            return Promise.resolve(json({ dir: '/lib', path, entries: tree[path] ?? [] }));
        }
        return Promise.resolve(new Response('# Task'));
    });
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    const search = screen.getByPlaceholderText('library.search');
    fireEvent.change(search, { target: { value: 'task' } });
    fireEvent.click(await screen.findByText('TASK_BUILD.md'));

    await screen.findByRole('dialog');
    expect(search).toHaveValue('task');
    expect(screen.getByRole('list', { name: 'library.searchResults', hidden: true })).toBeInTheDocument();
    expect(String(m.fetch.mock.calls.at(-1)![0])).toBe('/api/v1/projects/p1/library/file?path=TASK_BUILD.md');
});

it('downloads a file hit straight from the results without leaving the search', async () => {
    const click = vi.fn();
    const anchor = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(click);
    m.fetch.mockImplementation((url: string) => {
        const u = new URL(url, 'http://x');
        if (u.pathname.endsWith('/library/search')) {
            return Promise.resolve(json({ query: 'task', path: '', truncated: false, entries: [
                { name: 'TASK_BUILD.md', path: 'TASK_BUILD.md', kind: 'file', size: 12, updated_at: '2026-10-22T00:00:00Z', origin: 'upload' },
            ] }));
        }
        if (u.pathname.endsWith('/library/tree')) {
            const path = u.searchParams.get('path') ?? '';
            return Promise.resolve(json({ dir: '/lib', path, entries: tree[path] ?? [] }));
        }
        return Promise.resolve(new Response('data'));
    });
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    const search = screen.getByPlaceholderText('library.search');
    fireEvent.change(search, { target: { value: 'task' } });
    const row = await screen.findByRole('listitem', { name: 'TASK_BUILD.md' });
    fireEvent.click(within(row).getByRole('button', { name: 'library.download' }));

    await waitFor(() => expect(click).toHaveBeenCalled());
    expect(String(m.fetch.mock.calls.at(-1)![0])).toBe('/api/v1/projects/p1/library/file?path=TASK_BUILD.md');
    expect(search).toHaveValue('task');
    expect(screen.getByRole('listitem', { name: 'TASK_BUILD.md' })).toBeInTheDocument();
    anchor.mockRestore();
});

it('opens a folder the filter shows without remembering it, so clearing the filter restores the tree', async () => {
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    fireEvent.click(screen.getByRole('treeitem', { name: 'outputs' }));
    await screen.findByText('a.txt');
    fireEvent.click(screen.getByRole('treeitem', { name: 'run' }));
    await screen.findByText('report.md');
    fireEvent.click(screen.getByRole('treeitem', { name: 'run' }));
    fireEvent.click(screen.getByRole('treeitem', { name: 'outputs' }));
    await waitFor(() => expect(screen.queryByText('a.txt')).not.toBeInTheDocument());
    fireEvent.click(screen.getByRole('button', { name: 'library.searchThisFolder' }));

    fireEvent.change(screen.getByPlaceholderText('library.search'), { target: { value: 'report' } });
    await waitFor(() => expect(rowNames()).toEqual(['outputs', 'run', 'report.md']));
    expect(JSON.parse(localStorage.getItem('tingly-project.library.expanded.p1')!)).toEqual([]);

    fireEvent.change(screen.getByPlaceholderText('library.search'), { target: { value: '' } });
    await screen.findByText('notes.md');
    expect(screen.queryByText('report.md')).not.toBeInTheDocument();
});

it('shows a path asked for from outside: opens its folders, selects and previews it', async () => {
    const view = render(<Library projectId="p1" refreshKey={0} focus={{ path: 'outputs/run/report.md', n: 1 }} />);
    // The preview hides the page from the accessibility tree, hence `hidden`.
    const row = await screen.findByRole('treeitem', { name: 'report.md', hidden: true });
    await waitFor(() => expect(row).toHaveAttribute('aria-selected', 'true'));
    await screen.findByRole('dialog');

    // A path that is not there says so instead of waiting.
    view.rerender(<Library projectId="p1" refreshKey={0} focus={{ path: 'outputs/gone/x.md', n: 2 }} />);
    await waitFor(() => expect(m.notify).toHaveBeenCalledWith('library.notFound', 'warning'));
});

it('says when the whole-tree search found nothing or was truncated', async () => {
    let truncated = false;
    m.fetch.mockImplementation((url: string) => {
        const u = new URL(url, 'http://x');
        if (u.pathname.endsWith('/library/search')) {
            return Promise.resolve(json({ query: 'x', path: '', truncated, entries: truncated ? [
                { name: 'a.txt', path: 'a.txt', kind: 'file', size: 1, updated_at: '2026-10-22T00:00:00Z', origin: 'upload' },
            ] : [] }));
        }
        return Promise.resolve(json({ dir: '/lib', path: '', entries: tree[''] }));
    });
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    const search = screen.getByPlaceholderText('library.search');

    fireEvent.change(search, { target: { value: 'nothing-matches' } });
    await screen.findByText('library.noResults');

    truncated = true;
    fireEvent.change(search, { target: { value: 'x' } });
    await screen.findByText('library.searchTruncated');
});

// Only name/size are read, so a real 200 MB File is not needed.
const tooBig = (name: string, over: number) => ({ name, size: MAX_UPLOAD_BYTES + over, type: 'application/octet-stream' }) as unknown as File;
const uploadCalls = () => m.fetch.mock.calls.filter((c) => (c[1] as RequestInit | undefined)?.method === 'POST');

it('refuses an oversized file before uploading it, naming the limit', async () => {
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    fireEvent.change(screen.getByTestId('library-file-input'), { target: { files: [tooBig('huge.bin', 1)] } });

    await waitFor(() => expect(m.notify).toHaveBeenCalled());
    expect(m.notify.mock.calls[0][1]).toBe('error');
    expect(uploadCalls()).toEqual([]);
});

it('uploads the acceptable files and drops only the oversized one', async () => {
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    const ok = new File(['abc'], 'ok.txt', { type: 'text/plain' });
    fireEvent.change(screen.getByTestId('library-file-input'), { target: { files: [ok, tooBig('huge.bin', 1)] } });

    await waitFor(() => expect(uploadCalls()).toHaveLength(1));
    const body = uploadCalls()[0][1]!.body as FormData;
    expect(body.getAll('files').map((f) => (f as File).name)).toEqual(['ok.txt']);
    expect(m.notify).toHaveBeenCalled();
});

it('shows every entry: dot folders and files (quieter, last), links with their target, special files', async () => {
    const at = '2026-10-22T00:00:00Z';
    m.fetch.mockImplementation((url: string) => {
        const u = new URL(url, 'http://x');
        const path = u.searchParams.get('path') ?? '';
        const entries: Record<string, unknown[]> = {
            '': [
                { name: '.cache', path: '.cache', kind: 'dir', size: 0, updated_at: at, origin: 'cache' },
                { name: '.tmp', path: '.tmp', kind: 'dir', size: 0, updated_at: at, origin: 'scratch' },
                { name: 'outputs', path: 'outputs', kind: 'dir', size: 0, updated_at: at, origin: 'output' },
                { name: '.env', path: '.env', kind: 'file', size: 3, updated_at: at, origin: 'upload' },
                { name: 'etc-link', path: 'etc-link', kind: 'link', size: 0, updated_at: at, origin: 'upload', target: '/etc' },
                { name: 'pipe', path: 'pipe', kind: 'other', size: 0, updated_at: at, origin: 'upload' },
                { name: 'notes.md', path: 'notes.md', kind: 'file', size: 2, updated_at: at, origin: 'upload' },
            ],
            '.cache': [{ name: 'go-mod', path: '.cache/go-mod', kind: 'dir', size: 0, updated_at: at, origin: 'cache' }],
        };
        return Promise.resolve(json({ dir: '/lib', path, entries: entries[path] ?? [] }));
    });
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    // Dot entries are listed after the rest of their group.
    expect(rowNames()).toEqual(['outputs', '.cache', '.tmp', 'etc-link', 'notes.md', 'pipe', '.env']);
    expect(screen.getByText('library.cache')).toBeInTheDocument();
    expect(screen.getByText('library.scratch')).toBeInTheDocument();
    expect(screen.getByText('library.special')).toBeInTheDocument();
    // A link shows its target and is not followed: no actions, nothing opens.
    const link = screen.getByRole('treeitem', { name: 'etc-link' });
    expect(within(link).getByText(/\/etc/)).toBeInTheDocument();
    expect(within(link).queryAllByRole('button')).toHaveLength(0);
    expect(link).not.toHaveAttribute('aria-expanded');
    expect(within(screen.getByRole('treeitem', { name: 'pipe' })).queryAllByRole('button')).toHaveLength(0);
    // A dotfile has the usual actions; .cache opens like any folder.
    expect(within(screen.getByRole('treeitem', { name: '.env' })).getAllByRole('button').map((b) => b.getAttribute('aria-label'))).toEqual(['library.download', 'common.delete']);
    fireEvent.click(screen.getByRole('treeitem', { name: '.cache' }));
    await screen.findByText('go-mod');
    expect(requestedPaths()).toEqual(['', '.cache']);
});

it('pages whole-tree search hits with "show more" rather than dropping them', async () => {
    const hit = (i: number) => ({ name: `f${i}.txt`, path: `big/f${i}.txt`, kind: 'file', size: 1, updated_at: '2026-10-22T00:00:00Z', origin: 'upload' });
    m.fetch.mockImplementation((url: string) => {
        const u = new URL(url, 'http://x');
        if (u.pathname.endsWith('/library/search')) {
            const from = Number(u.searchParams.get('cursor') ?? 0);
            const entries = Array.from({ length: from === 0 ? 200 : 50 }, (_, i) => hit(from + i));
            return Promise.resolve(json({ query: 'f', path: '', truncated: from === 0, next_cursor: from === 0 ? '200' : undefined, entries }));
        }
        return Promise.resolve(json({ dir: '/lib', path: '', entries: tree[''] }));
    });
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    fireEvent.change(screen.getByPlaceholderText('library.search'), { target: { value: 'f' } });
    await screen.findByText('f199.txt');
    expect(screen.getAllByRole('listitem')).toHaveLength(200);
    fireEvent.click(screen.getByRole('button', { name: 'library.showMore' }));
    await screen.findByText('f249.txt');
    expect(screen.getAllByRole('listitem')).toHaveLength(250);
    expect(String(m.fetch.mock.calls.at(-1)![0])).toContain('cursor=200');
    expect(screen.queryByRole('button', { name: 'library.showMore' })).not.toBeInTheDocument();
    expect(screen.queryByText('library.searchTruncated')).not.toBeInTheDocument();
});

it('refreshes the whole tree from the header, keeping open folders, and one folder from its row', async () => {
    localStorage.setItem('tingly-project.library.expanded.p1', JSON.stringify(['outputs', 'outputs/run']));
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('report.md');
    m.fetch.mockClear();
    tree['outputs/run'] = [e('outputs/run/report.md', 'file', 5), e('outputs/run/new.md', 'file', 1)];
    fireEvent.click(screen.getByRole('button', { name: 'library.refresh' }));
    await screen.findByText('new.md');
    expect(requestedPaths().sort()).toEqual(['', 'outputs', 'outputs/run']);
    // Still open, and the tree was never swapped for the page's loading state.
    expect(screen.getByRole('treeitem', { name: 'run' })).toHaveAttribute('aria-expanded', 'true');

    m.fetch.mockClear();
    fireEvent.click(within(screen.getByRole('treeitem', { name: 'run' })).getByRole('button', { name: 'library.refreshFolder' }));
    await waitFor(() => expect(requestedPaths()).toEqual(['outputs/run']));
    tree['outputs/run'] = [e('outputs/run/report.md', 'file', 5)];
});

it('deletes a folder after its name is typed back and drops it from the tree in place', async () => {
    localStorage.setItem('tingly-project.library.expanded.p1', JSON.stringify(['outputs', 'outputs/run']));
    m.get.mockResolvedValue({ path: 'outputs/run', files: 1, folders: 0, bytes: 5, truncated: false });
    m.del.mockResolvedValue({ ok: true });
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('report.md');
    fireEvent.click(within(screen.getByRole('treeitem', { name: 'run' })).getByRole('button', { name: 'library.deleteFolder' }));
    const dialog = await screen.findByRole('dialog');
    const confirm = within(dialog).getByRole('button', { name: 'library.deleteDialog.confirm' });
    expect(confirm).toBeDisabled();
    fireEvent.change(within(dialog).getByRole('textbox'), { target: { value: 'run' } });
    m.fetch.mockClear();
    fireEvent.click(confirm);
    await waitFor(() => expect(m.del).toHaveBeenCalledWith('/api/v1/projects/{id}/library/folder', { params: { path: { id: 'p1' }, query: { path: 'outputs/run' } }, body: { confirm_name: 'run' } }));
    await waitFor(() => expect(screen.queryByRole('treeitem', { name: 'run' })).not.toBeInTheDocument());
    expect(screen.queryByText('report.md')).not.toBeInTheDocument();
    expect(screen.getByText('a.txt')).toBeInTheDocument();
    expect(requestedPaths()).toEqual([]);
    expect(JSON.parse(localStorage.getItem('tingly-project.library.expanded.p1')!)).toEqual(['outputs']);
});
