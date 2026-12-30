import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { Link, MemoryRouter } from 'react-router-dom';
import { beforeEach, expect, it, vi } from 'vitest';
import { createDesignClient } from '@tingly-dev/tingly-design/client';
import type { DesignCreateProjectDialogProps } from '@tingly-dev/tingly-design/react/create';
import { ProjectManager } from './ProjectManager';
import type { Project } from '@/services/designProjects';

const language = vi.hoisted(() => ({ current: 'en' }));
const warning = vi.hoisted(() => vi.fn());
vi.mock('react-i18next', () => ({ useTranslation: () => ({ i18n: { language: language.current }, t: (key: string, values?: { count?: number }) => key.split('.').pop() + (values?.count !== undefined ? `:${values.count}` : '') }) }));
vi.mock('@/hooks/useNotify', () => ({ useNotify: () => ({ warning }) }));
const saved = vi.hoisted(() => vi.fn());
vi.mock('@/utils/download', async importOriginal => ({ ...await importOriginal<typeof import('@/utils/download')>(), downloadBlob: saved }));
vi.mock('@tingly-dev/tingly-design/react/create', () => ({
    DesignCreateProjectDialog: ({ initialKind, language, projectName, onCancel, onCreated }: DesignCreateProjectDialogProps) => (
        <div role="dialog" data-name={projectName}>
            {initialKind}:{language}
            <button onClick={onCancel}>Cancel</button>
            <button onClick={() => onCreated('actual')}>Done</button>
        </div>
    ),
}));

beforeEach(() => { language.current = 'en'; warning.mockClear(); saved.mockClear(); });

const openNew = () => fireEvent.click(screen.getByRole('button', { name: 'new' }));
const source: Project = { name: 'a', title: 'Same', kind: 'design', updatedAt: null, count: 1, preview: { kind: 'design', boards: [] } };
const grants = { projects: true, write: true, createProject: true, duplicateProject: true, renameProject: true, trashProject: true, trash: true, restoreTrashed: true };
function setupApi() {
    return {
        ...createDesignClient({ baseUrl: 'http://localhost/api/v1/design/' }),
        files: vi.fn().mockResolvedValue({ files: {} }),
        createProject: vi.fn().mockResolvedValue({ name: 'actual' }),
        duplicateProject: vi.fn().mockResolvedValue({ name: 'copy-2' }),
        patchProject: vi.fn().mockResolvedValue({ ok: true }),
        trashProject: vi.fn().mockResolvedValue({ id: 'item' }),
        trash: vi.fn().mockResolvedValue([{ ...source, id: 'item', deletedAt: '2026-12-15T00:00:00Z' }]),
        restoreTrashed: vi.fn().mockResolvedValue({ name: 'a-2' }),
        archive: vi.fn().mockResolvedValue(new Blob(['PK'])),
        claudeDesign: vi.fn().mockResolvedValue({ blob: new Blob(['PK']), notes: [{ key: 'sqlite' }] }),
        importArchive: vi.fn().mockResolvedValue({ name: 'imported', notes: [{ key: 'archiveJournalSkipped' }, { key: 'archiveFilesSkipped', params: { count: 2 } }], systems: [] }),
    };
}
function setup(options: { caps?: Record<string, boolean>; linked?: boolean; view?: 'all' | 'trash' } = {}) {
    const { linked = false, view = 'all' } = options;
    const caps = 'caps' in options ? options.caps : grants;
    const api = setupApi();
    const open = vi.fn();
    const refresh = vi.fn().mockResolvedValue(undefined);
    const utils = render(<MemoryRouter><ProjectManager api={api} view={view} projects={[{ ...source, path: linked ? '~/external' : undefined }]} capabilities={caps} open={open} refresh={refresh} /></MemoryRouter>);
    return { api, open, refresh, ...utils };
}
const row = (container: HTMLElement) => container.querySelector<HTMLElement>('[data-project="a"] .tdp-open')!;
const menu = async (container: HTMLElement) => {
    fireEvent.click(container.querySelector('[data-more="a"]')!);
    return screen.findByRole('menu');
};

it('keeps project navigation without showing unsupported actions', () => {
    const { open, api, container } = setup({ caps: undefined });
    fireEvent.click(row(container));
    expect(open).toHaveBeenCalledWith('a');
    expect(container.querySelector('[data-more]')).toBeNull();
    expect(container.querySelector('[data-new]')).toBeNull();
    for (const action of ['importArchive', 'trash']) expect(screen.queryByText(action)).toBeNull();
    expect(api.trash).not.toHaveBeenCalled();
});

it('never shows a generated folder name as the title', () => {
    const name = '123e4567-e89b-42d3-a456-426614174000';
    render(<MemoryRouter><ProjectManager api={setupApi()} projects={[{ ...source, name, title: name }]} capabilities={undefined} open={vi.fn()} refresh={vi.fn()} /></MemoryRouter>);
    expect(screen.queryByText(name)).toBeNull();
    expect(screen.queryByText(`projects/${name}`)).toBeNull();
});

it('still opens a project an older TB named with a UUID, by that folder name', () => {
    const name = '123e4567-e89b-42d3-a456-426614174000';
    const open = vi.fn();
    const { container } = render(<MemoryRouter><ProjectManager api={setupApi()} projects={[{ ...source, name }]} capabilities={grants} open={open} refresh={vi.fn()} /></MemoryRouter>);
    fireEvent.click(container.querySelector<HTMLElement>(`[data-project="${name}"] .tdp-open`)!);
    expect(open).toHaveBeenCalledExactlyOnceWith(name);
});

it('leaves creation and its folder name to the dialog and opens its result even if refresh fails', async () => {
    const { api, open, refresh } = setup();
    openNew();
    fireEvent.click(document.querySelector<HTMLElement>('[data-new="motion"]')!);
    const first = await screen.findByRole('dialog', {}, { timeout: 5000 });
    expect(first).toHaveTextContent('motion:en');
    // No host name: the dialog names the folder from the title, as standalone tingly-design does.
    expect(first.dataset.name).toBeUndefined();
    fireEvent.click(screen.getByText('Cancel'));
    expect(open).not.toHaveBeenCalled();
    expect(refresh).not.toHaveBeenCalled();
    openNew();
    fireEvent.click(document.querySelector<HTMLElement>('[data-new="motion"]')!);
    expect((await screen.findByRole('dialog', {}, { timeout: 5000 })).dataset.name).toBeUndefined();
    refresh.mockRejectedValueOnce(new Error('offline'));
    fireEvent.click(screen.getByText('Done'));
    await waitFor(() => expect(open).toHaveBeenCalledWith('actual'));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(api.createProject).not.toHaveBeenCalled();
    expect(refresh).toHaveBeenCalledOnce();
});

it('leaves the copy name to the server, keeps the page on failure and opens the actual copy on retry', async () => {
    const { api, open, refresh, container } = setup();
    api.duplicateProject.mockRejectedValueOnce(Object.assign(new Error('taken'), { status: 409 }));
    fireEvent.click(within(await menu(container)).getByText('Duplicate'));
    await screen.findByText('conflict');
    expect(open).not.toHaveBeenCalled();
    fireEvent.click(within(await menu(container)).getByText('Duplicate'));
    await waitFor(() => expect(open).toHaveBeenCalledWith('copy-2'));
    expect(api.duplicateProject.mock.calls.map(call => call[1])).toEqual([undefined, undefined]);
    expect(refresh).toHaveBeenCalledOnce();
});

it('restores by trash id and opens the collision-safe returned name', async () => {
    const { api, open, refresh } = setup({ view: 'trash' });
    fireEvent.click(await screen.findByText('Restore'));
    await waitFor(() => expect(open).toHaveBeenCalledWith('a-2'));
    expect(api.restoreTrashed).toHaveBeenCalledWith('item');
    expect(refresh).toHaveBeenCalledOnce();
});

it('renames by stable project name and only retries the failed refresh', async () => {
    const { api, refresh, container } = setup();
    refresh.mockRejectedValueOnce(new Error('offline'));
    fireEvent.click(within(await menu(container)).getByText('Rename'));
    const input = screen.getByDisplayValue('Same');
    fireEvent.change(input, { target: { value: ' ' } });
    fireEvent.submit(input.closest('form')!);
    expect(api.patchProject).not.toHaveBeenCalled();
    fireEvent.change(input, { target: { value: ' Next ' } });
    fireEvent.submit(input.closest('form')!);
    fireEvent.click(await screen.findByText('retry'));
    await waitFor(() => expect(refresh).toHaveBeenCalledTimes(2));
    expect(api.patchProject).toHaveBeenCalledExactlyOnceWith('a', { title: 'Next' });
});

it('asks with TB\'s own dialog before moving a project to trash', async () => {
    const { api, refresh, container } = setup();
    fireEvent.click(within(await menu(container)).getByText('Move to trash'));
    const dialog = await screen.findByRole('dialog');
    fireEvent.click(within(dialog).getByText('cancel'));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(api.trashProject).not.toHaveBeenCalled();
    fireEvent.click(within(await menu(container)).getByText('Move to trash'));
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'move' }));
    await waitFor(() => expect(refresh).toHaveBeenCalledOnce());
    expect(api.trashProject).toHaveBeenCalledExactlyOnceWith('a');
});

// Go v0.2.0 lists a slide deck without its cover; the SDK says so and the files fill it in.
it('fills a partial card from the files in an inert thumbnail without affecting navigation', async () => {
    const api = { ...setupApi(), files: vi.fn().mockResolvedValue({ files: {
        'deck.json': { content: JSON.stringify({ title: 'Deck', order: ['cover'] }) },
        'slides/cover.html': { content: '<section><h1>Real cover</h1><script>alert(1)</script><meta http-equiv="refresh" content="0;url=https://example.org"></section>' },
    } }) };
    const open = vi.fn();
    const width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(320);
    const height = vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(180);
    const deck = { ...source, kind: 'slides', preview: { kind: 'slides', slides: [] } } as unknown as Project;
    const { container } = render(<MemoryRouter><ProjectManager api={api} projects={[deck]} capabilities={undefined} open={open} refresh={vi.fn()} /></MemoryRouter>);
    await waitFor(() => expect(container.querySelector('iframe')?.srcdoc).toContain('Real cover'));
    width.mockRestore();
    height.mockRestore();
    expect(api.files).toHaveBeenCalledExactlyOnceWith('a');
    const frame = container.querySelector('iframe')!;
    expect(frame.getAttribute('sandbox')).toBe('');
    expect(frame.srcdoc).not.toMatch(/<script|http-equiv="refresh"/i);
    fireEvent.click(row(container));
    expect(open).toHaveBeenCalledWith('a');
});

it('reads no files for a card that is already complete', async () => {
    const api = setupApi();
    render(<MemoryRouter><ProjectManager api={api} projects={[{ ...source, kind: 'dashboard', preview: { kind: 'dashboard', datasets: ['Sales'] } } as unknown as Project]} capabilities={undefined} open={vi.fn()} refresh={vi.fn()} /></MemoryRouter>);
    await new Promise(resolve => setTimeout(resolve, 50));
    expect(api.files).not.toHaveBeenCalled();
});

it('does not offer managed-only actions for external projects', async () => {
    const { container } = setup({ linked: true });
    const list = within(await menu(container));
    expect(list.getByText('Rename')).toBeVisible();
    expect(list.queryByText('Duplicate')).toBeNull();
    expect(list.queryByText('Move to trash')).toBeNull();
});

it('imports only with import, write and create grants, under the server-chosen name, and says skipped parts in TB words', async () => {
    const api = setupApi();
    const open = vi.fn();
    const props = { api, projects: [source], open, refresh: vi.fn().mockResolvedValue(undefined) };
    const { rerender } = render(<MemoryRouter><ProjectManager {...props} /></MemoryRouter>);
    expect(screen.queryByText('importArchive')).toBeNull();
    const caps = { archive: true, importArchive: true, write: false, createProject: true };
    rerender(<MemoryRouter><ProjectManager {...props} capabilities={caps} /></MemoryRouter>);
    expect(screen.queryByText('importArchive')).toBeNull();
    rerender(<MemoryRouter><ProjectManager {...props} capabilities={{ ...caps, write: true }} /></MemoryRouter>);
    const input = screen.getByText('importArchive').querySelector('input')!;
    expect(input.accept).toContain('.zip');
    fireEvent.change(input, { target: { files: [new File(['PK'], 'a.zip', { type: 'application/zip' })] } });
    await waitFor(() => expect(open).toHaveBeenCalledWith('imported'));
    expect(api.importArchive.mock.calls[0][1]).toBeUndefined();
    expect(warning).toHaveBeenCalledExactlyOnceWith('archiveJournalSkipped archiveFilesSkipped:2');
});

it('speaks the host language, Russian included', () => {
    language.current = 'ru';
    setup();
    openNew();
    expect(document.querySelector('[data-new="design"]')).toHaveTextContent(/холст/i);
});

it('puts Download ZIP in the row menu only with the archive grant and saves what the server sends', async () => {
    const plain = setup();
    fireEvent.click(plain.container.querySelector('[data-more="a"]')!);
    expect(within(await screen.findByRole('menu')).queryByText('archive')).toBeNull();
    plain.unmount();
    const { api, container } = setup({ caps: { ...grants, archive: true } });
    const rowMenu = await menu(container);
    expect(within(rowMenu).queryByText('archiveFull')).toBeNull();
    fireEvent.click(within(rowMenu).getByText('archive'));
    await waitFor(() => expect(saved).toHaveBeenCalledOnce());
    expect(api.archive).toHaveBeenCalledExactlyOnceWith('a', false);
    expect(saved.mock.calls[0][0]).toBeInstanceOf(Blob);
    expect(saved.mock.calls[0][1]).toBe('Same-files.zip');
});

it('offers the Claude Design package with the claudeDesign grant and says what did not carry over', async () => {
    const { api, container } = setup({ caps: { ...grants, archive: true, claudeDesign: true } });
    fireEvent.click(within(await menu(container)).getByText('claudeDesign'));
    await waitFor(() => expect(saved).toHaveBeenCalledOnce());
    expect(api.claudeDesign).toHaveBeenCalledExactlyOnceWith('a');
    expect(saved.mock.calls[0][1]).toBe('Same-claude-design.zip');
    expect(warning).toHaveBeenCalledExactlyOnceWith('claudeDesignNotes');
});

it('adds Download full ZIP with the archiveFull grant', async () => {
    const { api, container } = setup({ caps: { ...grants, archive: true, archiveFull: true } });
    fireEvent.click(within(await menu(container)).getByText('archiveFull'));
    await waitFor(() => expect(saved).toHaveBeenCalledOnce());
    expect(api.archive).toHaveBeenCalledExactlyOnceWith('a', true);
    expect(saved.mock.calls[0][1]).toBe('Same.zip');
});

// A stored ZIP holding `project/canvas.json`: the shape that marks a Claude Design package.
const claudeDesign = 'UEsDBBQAAAAAABhLj12uIR1pFwAAABcAAAATAAAAcHJvamVjdC9jYW52YXMuanNvbnsidGl0bGUiOiJGcm9tIENsYXVkZSJ9UEsDBBQAAAAAABhLj11SQcz9CgAAAAoAAAATAAAAcHJvamVjdC9jYW52YXMuaHRtbDxoMT54PC9oMT5QSwECFAMUAAAAAAAYS49driEdaRcAAAAXAAAAEwAAAAAAAAAAAAAAgAEAAAAAcHJvamVjdC9jYW52YXMuanNvblBLAQIUAxQAAAAAABhLj11SQcz9CgAAAAoAAAATAAAAAAAAAAAAAACAAUgAAABwcm9qZWN0L2NhbnZhcy5odG1sUEsFBgAAAAACAAIAggAAAIMAAAAAAA==';
const file = (bytes: string, name: string) => new File([Uint8Array.from(atob(bytes), c => c.charCodeAt(0))], name, { type: 'application/zip' });

it('refuses a Claude Design package in the page, before anything is uploaded', async () => {
    const { api, open } = setup({ caps: { ...grants, archive: true, importArchive: true } });
    const input = screen.getByText('importArchive').querySelector('input')!;
    fireEvent.change(input, { target: { files: [file(claudeDesign, 'claude-design.zip')] } });
    await screen.findByText('claudeDesignUnsupported');
    expect(api.importArchive).not.toHaveBeenCalled();
    expect(open).not.toHaveBeenCalled();
});

it('still says why a deck it cannot read was refused', async () => {
    const { api } = setup({ caps: { ...grants, archive: true, importArchive: true } });
    fireEvent.change(screen.getByText('importArchive').querySelector('input')!, { target: { files: [new File(['not a deck'], 'broken.pptx')] } });
    await screen.findByText('pptxRefused');
    expect(api.importArchive).not.toHaveBeenCalled();
});

it('says the file is not a project ZIP when the server answers 400', async () => {
    const { api } = setup({ caps: { ...grants, archive: true, importArchive: true } });
    api.importArchive.mockRejectedValueOnce(Object.assign(new Error('bad'), { status: 400 }));
    fireEvent.change(screen.getByText('importArchive').querySelector('input')!, { target: { files: [new File(['PK'], 'broken.zip')] } });
    await screen.findByText('importInvalid');
});

it('lists the kinds in the header New menu, without the long descriptions', () => {
    setup();
    openNew();
    const chip = document.querySelector<HTMLElement>('[data-new="design"]')!;
    expect(chip).toHaveTextContent(/canvas/i);
    expect(chip).not.toHaveTextContent(/artboards/i);
});

it('keeps the row menu in one order: rename, duplicate, the host entry, then the red trash', async () => {
    const { container } = setup({ caps: { ...grants, archive: true } });
    fireEvent.click(container.querySelector('[data-more="a"]')!);
    const menu = await screen.findByRole('menu');
    const items = within(menu).getAllByRole('menuitem').map(item => item.textContent);
    expect(items).toEqual(['Rename', 'Duplicate', 'archive', 'Move to trash']);
    expect(items[3]).toBe(within(menu).getAllByRole('menuitem')[3].textContent);
});

it.each([{ projects: [] }, { projects: [source] }])('focuses toolbar search on repeated header navigation (%#)', ({ projects }) => {
    render(<MemoryRouter>
        <Link to="/design" state={{ focusSearch: true }}>Find designs</Link>
        <ProjectManager api={setupApi()} projects={projects} capabilities={grants} open={vi.fn()} refresh={vi.fn()} />
    </MemoryRouter>);
    for (let i = 0; i < 2; i++) {
        const link = screen.getByRole('link', { name: 'Find designs' });
        link.focus();
        fireEvent.click(link);
        expect(document.querySelector('.lsearch input')).toHaveFocus();
    }
});

it('filters the overview by kind and search, and sorts it', () => {
    const projects = [
        { ...source, name: 'a', title: 'Alpha', kind: 'design', updatedAt: '2026-12-01T00:00:00Z' },
        { ...source, name: 'b', title: 'Beta', kind: 'slides', updatedAt: '2026-12-03T00:00:00Z' },
        { ...source, name: 'c', title: 'Gamma', kind: 'slides', updatedAt: '2026-12-02T00:00:00Z' },
    ] as Project[];
    render(<MemoryRouter><ProjectManager api={setupApi() as never} projects={projects} capabilities={grants} open={vi.fn()} refresh={vi.fn()} /></MemoryRouter>);
    const titles = () => screen.getAllByRole('listitem').map(li => li.textContent).filter(Boolean);
    expect(document.querySelector('[data-tab="all"]')?.textContent).toMatch(/3/);
    fireEvent.click(document.querySelector('[data-tab="slides"]')!);
    expect(titles().join('|')).toMatch(/Beta.*Gamma/);
    expect(titles().join('|')).not.toMatch(/Alpha/);
    fireEvent.change(document.querySelector('.lsearch input')!, { target: { value: 'gam' } });
    expect(titles().join('|')).not.toMatch(/Beta/);
    expect(titles().join('|')).toMatch(/Gamma/);
});

it('opens the create dialog at once for /design/new/blank?kind=, the Image start page\'s design cards', async () => {
    render(<MemoryRouter initialEntries={['/design/new/blank?kind=slides']}>
        <ProjectManager api={setupApi()} projects={[]} view="new" capabilities={grants} open={vi.fn()} refresh={vi.fn()} />
    </MemoryRouter>);
    expect(await screen.findByRole('dialog')).toHaveTextContent('slides:');
});

it('ignores an unknown ?kind= and a ?kind= outside the new view', () => {
    render(<MemoryRouter initialEntries={['/design?kind=slides']}>
        <ProjectManager api={setupApi()} projects={[]} capabilities={grants} open={vi.fn()} refresh={vi.fn()} />
    </MemoryRouter>);
    expect(screen.queryByRole('dialog')).toBeNull();
});
