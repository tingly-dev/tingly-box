import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { PublishedFile } from '../../../client';
import { BookmarkScope } from '../../MessageBookmarks';
import { PublishedFilesList, fileSrc, revealAttachment } from './PublishedFiles';

const m = vi.hoisted(() => ({ fetch: vi.fn(), api: { GET: vi.fn(), PUT: vi.fn(), DELETE: vi.fn() } }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, o?: { count?: number }) => (o?.count != null ? `${key}:${o.count}` : key), i18n: { language: 'en' } }) }));
vi.mock('../../../client', async (orig) => ({ ...(await orig<typeof import('../../../client')>()), apiFetch: m.fetch, api: m.api }));

const PNG = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0]);
beforeEach(() => {
    URL.createObjectURL = vi.fn(() => 'blob:thumb');
    URL.revokeObjectURL = vi.fn();
    m.fetch.mockReset();
    m.fetch.mockImplementation(() => Promise.resolve(new Response(PNG)));
});
afterEach(cleanup);

let n = 0;
const file = (o: Partial<PublishedFile> = {}): PublishedFile => ({
    event_id: `e${++n}`, thread_id: 't-pool', thread_title: 'Tune the pool', thread_seq: 1, name: `f${n}.txt`, path: `uploads/${n}-f.txt`,
    type: 'text/plain', size: 2048, caption: '', created_at: new Date().toISOString(), ...o,
} as PublishedFile);

describe('PublishedFilesList', () => {
    it('lists name, caption and size, newest first as given', () => {
        render(<PublishedFilesList files={[file({ name: 'report.md', caption: 'The full report' }), file({ name: 'notes.txt' })]} />);
        const rows = screen.getAllByRole('listitem');
        expect(rows).toHaveLength(2);
        expect(within(rows[0]).getByText('report.md')).toBeInTheDocument();
        expect(within(rows[0]).getByText('The full report')).toBeInTheDocument();
        expect(within(rows[0]).getByText(/2 KB/)).toBeInTheDocument();
    });

    it('shows an image as a thumbnail loaded through its thread', async () => {
        render(<PublishedFilesList files={[file({ name: 'p99.png', path: 'uploads/p99.png', type: 'image/png' })]} />);
        await waitFor(() => expect(screen.getByRole('img', { name: 'p99.png' })).toHaveAttribute('src', 'blob:thumb'));
        expect(m.fetch).toHaveBeenCalledWith('/api/v1/projects/threads/t-pool/attachments/file?path=uploads%2Fp99.png');
    });

    it('marks a missing file and offers no download for it', () => {
        render(<PublishedFilesList files={[file({ name: 'gone.png', type: 'image/png', missing: true })]} />);
        const row = screen.getByRole('listitem');
        expect(within(row).getByText('sentFiles.missing')).toBeInTheDocument();
        expect(within(row).getByRole('button', { name: 'sentFiles.download' })).toBeDisabled();
        // No thumbnail is fetched for a file that is not there.
        expect(m.fetch).not.toHaveBeenCalled();
    });

    it('jumps to the message that carried a file', () => {
        const onJump = vi.fn();
        const f = file({ name: 'report.md' });
        render(<PublishedFilesList files={[f]} onJump={onJump} />);
        fireEvent.click(screen.getByRole('button', { name: 'sentFiles.jump' }));
        expect(onJump).toHaveBeenCalledWith(f);
    });

    it('names the sender and filters by thread and by search', () => {
        const files = [
            file({ name: 'plan.md', main: true, thread_id: 'main', thread_title: 'Latency', thread_seq: 0, caption: 'The plan' }),
            file({ name: 'bench.csv', caption: 'Bench numbers' }),
            file({ name: 'trace.json', thread_id: 't-trace', thread_title: 'Add tracing', thread_seq: 4 }),
        ];
        render(<PublishedFilesList files={files} showThread searchable />);
        expect(screen.getAllByText(/^sentFiles.coordinator · /).length).toBe(1);
        expect(screen.getAllByText(/^#4 Add tracing · /).length).toBe(1);

        fireEvent.change(screen.getByRole('textbox', { name: 'sentFiles.search' }), { target: { value: 'bench' } });
        expect(screen.getAllByRole('listitem').map((r) => within(r).getByTestId('file-name').textContent)).toEqual(['bench.csv']);
        // A caption matches too.
        fireEvent.change(screen.getByRole('textbox', { name: 'sentFiles.search' }), { target: { value: 'the plan' } });
        expect(screen.getAllByRole('listitem').map((r) => within(r).getByTestId('file-name').textContent)).toEqual(['plan.md']);
        fireEvent.change(screen.getByRole('textbox', { name: 'sentFiles.search' }), { target: { value: 'nothing like it' } });
        expect(screen.getByText('sentFiles.noMatch')).toBeInTheDocument();
        fireEvent.change(screen.getByRole('textbox', { name: 'sentFiles.search' }), { target: { value: '' } });

        fireEvent.mouseDown(screen.getByRole('combobox', { name: 'sentFiles.allThreads' }));
        fireEvent.click(screen.getByRole('option', { name: /#4 Add tracing/ }));
        expect(screen.getAllByRole('listitem').map((r) => within(r).getByTestId('file-name').textContent)).toEqual(['trace.json']);
    });

    it('shows a long list a page at a time', () => {
        const files = Array.from({ length: 60 }, () => file());
        render(<PublishedFilesList files={files} />);
        expect(screen.getAllByRole('listitem')).toHaveLength(50);
        fireEvent.click(screen.getByRole('button', { name: 'sentFiles.showMore' }));
        expect(screen.getAllByRole('listitem')).toHaveLength(60);
    });

    it('a compact list shows the latest few and expands to all', () => {
        const files = Array.from({ length: 8 }, () => file());
        render(<PublishedFilesList files={files} compact />);
        expect(screen.getAllByRole('listitem')).toHaveLength(5);
        fireEvent.click(screen.getByRole('button', { name: 'rail.showAll:8' }));
        expect(screen.getAllByRole('listitem')).toHaveLength(8);
    });

    it('says so when nothing was sent', () => {
        render(<PublishedFilesList files={[]} />);
        expect(screen.getByText('sentFiles.empty')).toBeInTheDocument();
    });
});

describe('revealAttachment', () => {
    it('scrolls to and marks the chip of a file in the conversation', () => {
        const root = document.createElement('div');
        root.innerHTML = '<p>hello</p><span data-attachment-path="uploads/a b.png"></span>';
        const chip = root.querySelector('span')!;
        chip.scrollIntoView = vi.fn();
        expect(revealAttachment(root, 'uploads/a b.png')).toBe(true);
        expect(chip.scrollIntoView).toHaveBeenCalled();
        expect(chip).toHaveAttribute('data-focused');
        expect(revealAttachment(root, 'uploads/other.png')).toBe(false);
    });

    it('builds the download address through the sending thread', () => {
        expect(fileSrc(file({ thread_id: 't-x', path: 'uploads/a b.png' }))).toBe('/api/v1/projects/threads/t-x/attachments/file?path=uploads%2Fa%20b.png');
    });
});

describe('Files page bookmarks', () => {
    it('stars each file by its event and shows the saved ones', async () => {
        m.api.GET.mockResolvedValue({ data: { bookmarks: [{ id: 'saved-event', thread_id: 't-pool', files: [] }] }, response: new Response() });
        m.api.PUT.mockResolvedValue({ data: { ok: true }, response: new Response() });
        render(<BookmarkScope project="p"><PublishedFilesList bookmarks files={[file({ event_id: 'saved-event', name: 'a.txt' }), file({ event_id: 'new-event', name: 'b.txt' })]} /></BookmarkScope>);
        const rows = screen.getAllByRole('listitem');
        expect(await within(rows[0]).findByRole('button', { name: 'bookmarks.remove' })).toHaveAttribute('aria-pressed', 'true');
        fireEvent.click(within(rows[1]).getByRole('button', { name: 'bookmarks.addFile' }));
        await waitFor(() => expect(m.api.PUT).toHaveBeenCalledTimes(1));
        expect(m.api.PUT.mock.calls[0][1].params).toEqual({ path: { id: 't-pool', target: 'new-event' }, query: { project: 'p' } });
    });

    it('has no stars outside the Files page', () => {
        render(<PublishedFilesList files={[file()]} />);
        expect(screen.queryByRole('button', { name: 'bookmarks.addFile' })).toBeNull();
    });
});
