import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { Library } from './Library';

// The 项目库 / Project files tab: the Library's tree on the project's covered
// directories (/dirs/tree, /dirs/file), read-only, with secrets kept closed.

const m = vi.hoisted(() => ({ fetch: vi.fn(), notify: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }) }));
vi.mock('../../../hooks/useNotify', () => ({ useNotify: () => m.notify }));
vi.mock('../../../client', () => ({ apiFetch: m.fetch, api: { DELETE: vi.fn() }, unwrap: (p: Promise<unknown>) => p }));

const at = '2026-12-20T00:00:00Z';
const roots = [
    { name: 'payments-api', path: '0', kind: 'dir', size: 0, updated_at: at, origin: '', dir: '/home/me/src/payments-api' },
    { name: 'docs', path: '1', kind: 'dir', size: 0, updated_at: at, origin: '', dir: '/home/me/docs' },
];
const level = [
    { name: '.git', path: '0/.git', kind: 'dir', size: 0, updated_at: at, origin: '', blocked: 'sensitive' },
    { name: 'src', path: '0/src', kind: 'dir', size: 0, updated_at: at, origin: '' },
    { name: '.env', path: '0/.env', kind: 'file', size: 0, updated_at: at, origin: '', blocked: 'sensitive' },
    { name: 'README.md', path: '0/README.md', kind: 'file', size: 40, updated_at: at, origin: '' },
    { name: 'main.go', path: '0/main.go', kind: 'file', size: 30, updated_at: at, origin: '' },
    { name: 'app.bin', path: '0/app.bin', kind: 'file', size: 30, updated_at: at, origin: '' },
];
const json = (body: unknown) => new Response(JSON.stringify(body));
const urls = () => m.fetch.mock.calls.map((c) => String(c[0]));

beforeEach(() => {
    URL.createObjectURL = vi.fn(() => 'blob:1');
    URL.revokeObjectURL = vi.fn();
    m.fetch.mockImplementation((url: string) => {
        const u = new URL(url, 'http://x');
        const path = u.searchParams.get('path') ?? '';
        if (u.pathname.endsWith('/dirs/tree')) return Promise.resolve(json({ path, entries: path === '' ? roots : path === '0' ? level : [] }));
        if (path === '0/README.md') return Promise.resolve(new Response('# Payments\n<script>alert(1)</script><img src=x onerror=alert(2)>\n[ok](javascript:alert(3))'));
        if (path === '0/main.go') return Promise.resolve(new Response('package main\n\nfunc main() {}\n'));
        return Promise.resolve(new Response('{"error":"file not found"}', { status: 404 }));
    });
});
afterEach(() => { cleanup(); localStorage.clear(); vi.resetAllMocks(); });

const show = async () => {
    render(<Library projectId="p1" source="dirs" refreshKey={0} />);
    await screen.findByText('payments-api');
};
const expandRoot = async () => {
    fireEvent.click(screen.getByRole('treeitem', { name: 'payments-api' }));
    await screen.findByText('main.go');
};

it('lists the covered directories with their paths, read-only: no upload, delete, zip or whole-tree search', async () => {
    await show();
    expect(urls()[0]).toBe('/api/v1/projects/p1/dirs/tree?path=');
    expect(screen.getByText('projectFiles.intro')).toBeInTheDocument();
    expect(screen.getByText('/home/me/src/payments-api')).toBeInTheDocument();
    expect(screen.getByRole('tree', { name: 'projectFiles.tree' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'library.add' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'library.searchWholeTree' })).toBeNull();
    expect(screen.queryByTestId('library-file-input')).toBeNull();
    await expandRoot();
    expect(screen.queryByRole('button', { name: 'common.delete' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'library.downloadZip' })).toBeNull();
    // Nothing reaches the Library's own endpoints.
    expect(urls().every((u) => u.includes('/dirs/'))).toBe(true);
});

it('previews a code file highlighted as text, from the project files endpoint', async () => {
    await show();
    await expandRoot();
    fireEvent.click(screen.getByRole('treeitem', { name: 'main.go' }));
    const dialog = await screen.findByRole('dialog', { name: 'main.go' });
    await waitFor(() => expect(dialog.textContent).toContain('func main() {}'));
    expect(urls()).toContain('/api/v1/projects/p1/dirs/file?path=0%2Fmain.go');
});

it('renders Markdown in safe mode: no script, no raw HTML, no javascript: link', async () => {
    await show();
    await expandRoot();
    fireEvent.click(screen.getByRole('treeitem', { name: 'README.md' }));
    const dialog = await screen.findByRole('dialog', { name: 'README.md' });
    await within(dialog).findByText('Payments');
    expect(dialog.querySelector('script, img, iframe')).toBeNull();
    expect(dialog.querySelector('a[href^="javascript"]')).toBeNull();
});

it('opens a file it cannot preview in the dialog with Download, and downloads nothing on the click', async () => {
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
    await show();
    await expandRoot();
    fireEvent.click(screen.getByRole('treeitem', { name: 'app.bin' }));
    const dialog = await screen.findByRole('dialog', { name: 'app.bin' });
    expect(within(dialog).getByText('library.notPreviewable')).toBeInTheDocument();
    expect(within(dialog).getAllByRole('button', { name: 'library.download' })).toHaveLength(2);
    expect(urls().some((u) => u.includes('/dirs/file'))).toBe(false);
    expect(click).not.toHaveBeenCalled();
    click.mockRestore();
});

it('keeps secrets closed: a blocked folder never opens, a blocked file says why and offers no download', async () => {
    await show();
    await expandRoot();
    const git = screen.getByRole('treeitem', { name: '.git' });
    expect(within(git).getByText('projectFiles.sensitive')).toBeInTheDocument();
    fireEvent.click(git);
    expect(within(screen.getByRole('treeitem', { name: '.env' })).queryByRole('button', { name: 'library.download' })).toBeNull();
    fireEvent.click(screen.getByRole('treeitem', { name: '.env' }));
    const dialog = await screen.findByRole('dialog', { name: '.env' });
    expect(within(dialog).getByText('projectFiles.blockedSensitive')).toBeInTheDocument();
    expect(within(dialog).queryByRole('button', { name: 'library.download' })).toBeNull();
    expect(urls().some((u) => u.includes('.git') || u.includes('.env'))).toBe(false);
});

it('forgets the folders left open when the covered directories change, since paths start with their index', async () => {
    localStorage.setItem('tingly-project.dirs.roots.p1', '/home/me/old-repo\n/home/me/src/payments-api');
    localStorage.setItem('tingly-project.dirs.expanded.p1', JSON.stringify(['0']));
    await show();
    await waitFor(() => expect(localStorage.getItem('tingly-project.dirs.roots.p1')).toBe('/home/me/src/payments-api\n/home/me/docs'));
    expect(JSON.parse(localStorage.getItem('tingly-project.dirs.expanded.p1') ?? '[]')).toEqual([]);
    // The same directories keep them.
    cleanup();
    localStorage.setItem('tingly-project.dirs.expanded.p1', JSON.stringify(['0']));
    await show();
    await screen.findByText('main.go');
});

it('shows a code file that is not UTF-8 as one it cannot preview', async () => {
    m.fetch.mockImplementation((url: string) => {
        const u = new URL(url, 'http://x');
        const path = u.searchParams.get('path') ?? '';
        if (u.pathname.endsWith('/dirs/tree')) return Promise.resolve(json({ path, entries: path === '' ? roots : path === '0' ? level : [] }));
        return Promise.resolve(new Response(new Uint8Array([0x47, 0xff, 0xfe, 0x10])));
    });
    await show();
    await expandRoot();
    fireEvent.click(screen.getByRole('treeitem', { name: 'main.go' }));
    const dialog = await screen.findByRole('dialog', { name: 'main.go' });
    await waitFor(() => expect(dialog.textContent).toContain('library.notPreviewable'));
});
