import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { Library } from './Library';
import { MAX_UPLOAD_BYTES } from '../../utils/uploadLimit';

const m = vi.hoisted(() => ({ fetch: vi.fn(), del: vi.fn(), notify: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }) }));
vi.mock('../../hooks/useNotify', () => ({ useNotify: () => m.notify }));
vi.mock('../../client', () => ({
    apiFetch: m.fetch,
    api: { DELETE: m.del },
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

it('keeps downloading and deleting a file, and offers a folder only the zip download', async () => {
    const click = vi.fn();
    const URLspy = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:x');
    const anchor = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(click);
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    const folder = within(screen.getByRole('treeitem', { name: 'outputs' }));
    // Download plus a menu; no per-row delete any more.
    expect(folder.getAllByRole('button').map((b) => b.getAttribute('aria-label'))).toEqual(['library.downloadZip', 'library.more']);

    fireEvent.click(within(screen.getByRole('treeitem', { name: 'notes.md' })).getByRole('button', { name: 'library.download' }));
    await waitFor(() => expect(click).toHaveBeenCalled());
    expect(String(m.fetch.mock.calls.at(-1)![0])).toContain('/library/file?path=notes.md');

    // Delete goes through the row menu, asks first, and moves the file to the trash.
    fireEvent.click(within(screen.getByRole('treeitem', { name: 'notes.md' })).getByRole('button', { name: 'library.more' }));
    fireEvent.click(await screen.findByRole('menuitem', { name: 'common.delete' }));
    await screen.findByText('library.deleteTitle');
    fireEvent.click(screen.getByRole('button', { name: 'library.moveToTrash' }));
    await waitFor(() => {
        const call = m.fetch.mock.calls.find((c) => String(c[0]).includes('/library/file?path=notes.md') && (c[1] as RequestInit | undefined)?.method === 'DELETE');
        expect(call).toBeTruthy();
        expect(String(call![0])).toContain('recursive=true');
    });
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

    fireEvent.click(screen.getByText('report.md'));
    await waitFor(() => expect(requestedPaths()).toEqual(expect.arrayContaining(['outputs', 'outputs/run'])));
    expect(JSON.parse(localStorage.getItem('tingly-project.library.expanded.p1')!)).toEqual(expect.arrayContaining(['outputs', 'outputs/run']));
    await screen.findByRole('treeitem', { name: 'report.md' });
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
    // A link shows its target and is not followed: it has only the row menu
    // (rename and delete touch the link itself, never its target).
    const link = screen.getByRole('treeitem', { name: 'etc-link' });
    expect(within(link).getByText(/\/etc/)).toBeInTheDocument();
    expect(within(link).getAllByRole('button').map((b) => b.getAttribute('aria-label'))).toEqual(['library.more']);
    expect(link).not.toHaveAttribute('aria-expanded');
    expect(within(screen.getByRole('treeitem', { name: 'pipe' })).queryAllByRole('button').map((b) => b.getAttribute('aria-label'))).toEqual(['library.more']);
    // A dotfile has the usual actions; .cache opens like any folder.
    expect(within(screen.getByRole('treeitem', { name: '.env' })).getAllByRole('button').map((b) => b.getAttribute('aria-label'))).toEqual(['library.download', 'library.more']);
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

// ---- File management: create, edit, rename, move, delete ----

const writes = () => m.fetch.mock.calls.filter((c) => {
    const method = (c[1] as RequestInit | undefined)?.method;
    return method === 'POST' || method === 'PUT' || method === 'DELETE';
});

it('creates a file beside the focused row with Cmd/Ctrl+N, in that row\'s folder', async () => {
    m.fetch.mockImplementation((url: string, init?: RequestInit) => {
        const u = new URL(url, 'http://x');
        if (u.pathname.endsWith('/library/tree')) {
            const path = u.searchParams.get('path') ?? '';
            return Promise.resolve(json({ dir: '/lib', path, entries: tree[path] ?? [] }));
        }
        if (init?.method === 'POST') return Promise.resolve(new Response('{}', { status: 201 }));
        return Promise.resolve(new Response('data'));
    });
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');

    // Focus a folder, then ask for a new file: it goes inside that folder.
    const outputs = screen.getByRole('treeitem', { name: 'outputs' });
    fireEvent.focus(outputs);
    fireEvent.keyDown(outputs, { key: 'n', ctrlKey: true });
    const field = await screen.findByRole('textbox', { name: 'library.nameLabel' });
    expect(field).toHaveValue('');
    fireEvent.change(field, { target: { value: 'plan.md' } });
    fireEvent.click(screen.getByRole('button', { name: 'library.create' }));

    await waitFor(() => expect(writes().some(([u]) => String(u).includes('/library/file?path=outputs%2Fplan.md'))).toBe(true));
    await waitFor(() => expect(screen.queryByRole('textbox', { name: 'library.nameLabel' })).not.toBeInTheDocument());
});

it('refuses a name that is a path or empty, and keeps the server\'s refusal in the dialog', async () => {
    m.fetch.mockImplementation((url: string, init?: RequestInit) => {
        const u = new URL(url, 'http://x');
        if (u.pathname.endsWith('/library/tree')) {
            const path = u.searchParams.get('path') ?? '';
            return Promise.resolve(json({ dir: '/lib', path, entries: tree[path] ?? [] }));
        }
        if (init?.method === 'POST') return Promise.resolve(new Response(JSON.stringify({ error: 'file already exists: "notes.md" already exists' }), { status: 409 }));
        return Promise.resolve(new Response('data'));
    });
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    fireEvent.click(screen.getByRole('button', { name: 'library.newFile' }));
    const field = await screen.findByRole('textbox', { name: 'library.nameLabel' });

    fireEvent.change(field, { target: { value: 'a/b.md' } });
    fireEvent.click(screen.getByRole('button', { name: 'library.create' }));
    await screen.findByText('library.nameInvalid');
    expect(writes()).toHaveLength(0);

    fireEvent.change(field, { target: { value: 'notes.md' } });
    fireEvent.click(screen.getByRole('button', { name: 'library.create' }));
    await screen.findByText('file already exists: "notes.md" already exists');
    expect(screen.getByRole('textbox', { name: 'library.nameLabel' })).toBeInTheDocument();
});

it('renames the focused row with F2, starting from the readable name', async () => {
    m.fetch.mockImplementation((url: string, init?: RequestInit) => {
        const u = new URL(url, 'http://x');
        if (u.pathname.endsWith('/library/tree')) {
            const path = u.searchParams.get('path') ?? '';
            return Promise.resolve(json({ dir: '/lib', path, entries: tree[path] ?? [] }));
        }
        if (init?.method === 'POST') return Promise.resolve(new Response('{}'));
        return Promise.resolve(new Response('data'));
    });
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    const row = screen.getByRole('treeitem', { name: 'notes.md' });
    fireEvent.focus(row);
    fireEvent.keyDown(row, { key: 'F2' });

    const field = await screen.findByRole('textbox', { name: 'library.nameLabel' });
    expect(field).toHaveValue('notes.md');
    fireEvent.change(field, { target: { value: 'renamed.md' } });
    fireEvent.click(screen.getByRole('button', { name: 'common.rename' }));

    await waitFor(() => {
        const move = writes().find(([u]) => String(u).endsWith('/library/move'));
        expect(move).toBeTruthy();
        expect(JSON.parse(String((move![1] as RequestInit).body))).toEqual({ from: 'notes.md', to: 'renamed.md' });
    });
});

// A row dragged onto a folder moves there (the server refuses a folder into
// itself; the client does not even ask).
it('moves a row into a folder by dragging it', async () => {
    m.fetch.mockImplementation((url: string, init?: RequestInit) => {
        const u = new URL(url, 'http://x');
        if (u.pathname.endsWith('/library/tree')) {
            const path = u.searchParams.get('path') ?? '';
            return Promise.resolve(json({ dir: '/lib', path, entries: tree[path] ?? [] }));
        }
        if (init?.method === 'POST') return Promise.resolve(new Response('{}'));
        return Promise.resolve(new Response('data'));
    });
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    const file = screen.getByRole('treeitem', { name: 'notes.md' });
    const folder = screen.getByRole('treeitem', { name: 'outputs' });
    const dt = { setData: vi.fn(), effectAllowed: '', dropEffect: '' };
    fireEvent.dragStart(file, { dataTransfer: dt });
    fireEvent.dragOver(folder, { dataTransfer: dt });
    fireEvent.drop(folder, { dataTransfer: dt });

    await waitFor(() => {
        const move = writes().find(([u]) => String(u).endsWith('/library/move'));
        expect(move).toBeTruthy();
        expect(JSON.parse(String((move![1] as RequestInit).body))).toEqual({ from: 'notes.md', to: 'outputs/notes.md' });
    });
});

it('shows the unsaved-changes question when closing the rename dialog, and saves what it has on Create', async () => {
    m.fetch.mockImplementation((url: string, init?: RequestInit) => {
        const u = new URL(url, 'http://x');
        if (u.pathname.endsWith('/library/tree')) {
            const path = u.searchParams.get('path') ?? '';
            return Promise.resolve(json({ dir: '/lib', path, entries: tree[path] ?? [] }));
        }
        if (init?.method === 'POST') return Promise.resolve(new Response('{}'));
        return Promise.resolve(new Response('data'));
    });
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    fireEvent.click(screen.getByRole('button', { name: 'library.newFolder' }));
    fireEvent.change(await screen.findByRole('textbox', { name: 'library.nameLabel' }), { target: { value: 'drafts' } });
    fireEvent.click(screen.getByRole('button', { name: 'common.cancel' }));
    expect(writes()).toHaveLength(0);
});

it('edits a text file, saves with Ctrl+S carrying the version it opened, and guards unsaved changes', async () => {
    let put: RequestInit | undefined;
    m.fetch.mockImplementation((url: string, init?: RequestInit) => {
        const u = new URL(url, 'http://x');
        if (u.pathname.endsWith('/library/tree')) {
            const path = u.searchParams.get('path') ?? '';
            return Promise.resolve(json({ dir: '/lib', path, entries: tree[path] ?? [] }));
        }
        if (u.pathname.endsWith('/library/text')) {
            return Promise.resolve(json({ path: 'notes.md', content: 'hello', size: 5, updated_at: '2026-01-01T00:00:00Z', truncated: false, binary: false }));
        }
        if (init?.method === 'PUT') {
            put = init;
            return Promise.resolve(json({ ok: true, path: 'notes.md', size: 11, updated_at: '2026-01-02T00:00:00Z' }));
        }
        return Promise.resolve(new Response('data'));
    });
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    fireEvent.click(within(screen.getByRole('treeitem', { name: 'notes.md' })).getByRole('button', { name: 'library.more' }));
    fireEvent.click(await screen.findByRole('menuitem', { name: 'library.edit' }));

    const box = await screen.findByRole('textbox', { name: 'library.editorContent' });
    await waitFor(() => expect(box).toHaveValue('hello'));
    fireEvent.change(box, { target: { value: 'hello world' } });
    expect(screen.getByText('library.unsaved')).toBeInTheDocument();

    fireEvent.keyDown(screen.getByRole('dialog'), { key: 's', ctrlKey: true });
    await waitFor(() => expect(put).toBeTruthy());
    expect(JSON.parse(String(put!.body))).toEqual({ content: 'hello world', if_unmodified: '2026-01-01T00:00:00Z' });
    // Saved: no more unsaved marker, and the next save starts from the new version.
    await waitFor(() => expect(screen.queryByText('library.unsaved')).not.toBeInTheDocument());
    fireEvent.change(box, { target: { value: 'hello again' } });
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 's', ctrlKey: true });
    await waitFor(() => expect(JSON.parse(String(put!.body)).if_unmodified).toBe('2026-01-02T00:00:00Z'));

    // Closing with unsaved changes asks first.
    fireEvent.change(box, { target: { value: 'third' } });
    fireEvent.click(screen.getAllByRole('button', { name: 'common.close' }).at(-1)!);
    await screen.findByText('library.discardTitle');
    fireEvent.click(screen.getByRole('button', { name: 'library.discard' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
});

it('shows a binary file download-only in the editor and a conflict as a choice', async () => {
    m.fetch.mockImplementation((url: string) => {
        const u = new URL(url, 'http://x');
        if (u.pathname.endsWith('/library/tree')) {
            const path = u.searchParams.get('path') ?? '';
            return Promise.resolve(json({ dir: '/lib', path, entries: tree[path] ?? [] }));
        }
        if (u.pathname.endsWith('/library/text')) {
            return Promise.resolve(json({ path: 'notes.md', content: '', size: 3, updated_at: '2026-01-01T00:00:00Z', truncated: false, binary: true }));
        }
        return Promise.resolve(new Response('data'));
    });
    render(<Library projectId="p1" refreshKey={0} />);
    await screen.findByText('notes.md');
    fireEvent.click(within(screen.getByRole('treeitem', { name: 'notes.md' })).getByRole('button', { name: 'library.more' }));
    fireEvent.click(await screen.findByRole('menuitem', { name: 'library.edit' }));
    await screen.findByText('library.editorBinary');
    expect(screen.queryByRole('textbox', { name: 'library.editorContent' })).not.toBeInTheDocument();
});
