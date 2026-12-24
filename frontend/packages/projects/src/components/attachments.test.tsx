import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AttachmentChips, AttachmentGallery, ToolImageChips } from './attachments';
import { PREVIEW_LIMIT } from './project/LibraryPreview';

const m = vi.hoisted(() => ({ fetch: vi.fn(), notify: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));
vi.mock('../client', () => ({ apiFetch: m.fetch }));
vi.mock('../hooks/useNotify', () => ({ useNotify: () => m.notify }));

const PNG = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0]);
const file = (name: string, type: string, size = 12): { name: string; path: string; type: string; size: number } => ({ name, path: name, type, size });

let blobs: Blob[];
beforeEach(() => {
    blobs = [];
    URL.createObjectURL = vi.fn((b: Blob) => { blobs.push(b); return `blob:${blobs.length}`; });
    URL.revokeObjectURL = vi.fn();
    // A fresh Response per call: a body can be read once.
    m.fetch.mockImplementation(() => Promise.resolve(new Response(PNG)));
});
afterEach(() => { cleanup(); vi.restoreAllMocks(); });

const calls = () => m.fetch.mock.calls.map((c) => String(c[0]));

describe('conversation attachments', () => {
    it('opens an image in a dialog and closes it without opening a page', async () => {
        const open = vi.spyOn(window, 'open');
        render(<AttachmentChips owner={{ threadId: 'thread' }} items={[file('diagram.png', 'image/png', 5)]} />);
        const button = await screen.findByRole('button', { name: 'diagram.png' });
        await waitFor(() => expect(within(button).getByRole('img')).toHaveAttribute('src', 'blob:1'));
        fireEvent.click(button);
        const dialog = screen.getByRole('dialog', { name: 'diagram.png' });
        expect(await within(dialog).findByRole('img', { name: 'diagram.png' })).toHaveAttribute('src', 'blob:2');
        expect(open).not.toHaveBeenCalled();
        fireEvent.click(within(dialog).getByRole('button', { name: 'common.close' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    });

    it('previews a .md attachment like the library does, instead of handing it to the browser', async () => {
        const open = vi.spyOn(window, 'open');
        m.fetch.mockImplementation((url: string) => String(url).includes('notes.md')
            ? Promise.resolve(new Response('# Plan\n\nSome **bold** text.\n\n<script>alert(1)</script>'))
            : Promise.resolve(new Response('gone', { status: 404 })));
        render(<AttachmentChips owner={{ threadId: 't1' }} items={[file('notes.md', 'text/markdown')]} />);
        fireEvent.click(await screen.findByRole('button', { name: /notes\.md/ }));
        const dialog = await screen.findByRole('dialog', { name: 'notes.md' });
        expect(await within(dialog).findByRole('heading', { name: 'Plan' })).toBeInTheDocument();
        expect(within(dialog).getByText('bold').tagName).toBe('STRONG');
        expect(dialog.querySelector('script')).toBeNull();
        // The thread attachment endpoint served it, and nothing was opened in a tab.
        expect(calls()).toEqual(['/api/v1/projects/threads/t1/attachments/file?path=notes.md']);
        expect(open).not.toHaveBeenCalled();
    });

    it('previews a plain-text attachment as text, not rendered', async () => {
        m.fetch.mockImplementation((url: string) => String(url).includes('data.csv')
            ? Promise.resolve(new Response('a,b\n<script>x</script>'))
            : Promise.resolve(new Response('gone', { status: 404 })));
        render(<AttachmentChips owner={{ projectId: 'p1' }} items={[file('data.csv', 'text/csv')]} />);
        fireEvent.click(await screen.findByRole('button', { name: /data\.csv/ }));
        const dialog = await screen.findByRole('dialog');
        const text = await within(dialog).findByText(/a,b/);
        expect(text.tagName).toBe('PRE');
        expect(dialog.querySelector('script')).toBeNull();
        expect(calls()).toEqual(['/api/v1/projects/p1/library/file?path=data.csv']);
    });

    it('steps through the message\'s images, skipping the files between them', async () => {
        render(<AttachmentChips owner={{ threadId: 't1' }} items={[
            file('a.png', 'image/png'), file('notes.md', 'text/markdown'), file('b.png', 'image/png'),
        ]} />);
        const thumb = await screen.findByRole('button', { name: 'a.png' });
        await waitFor(() => expect(within(thumb).getByRole('img')).toBeInTheDocument());
        fireEvent.click(thumb);
        const dialog = await screen.findByRole('dialog');
        await within(dialog).findByRole('img', { name: 'a.png' });
        expect(within(dialog).getByText('1 / 2')).toBeInTheDocument();
        fireEvent.click(within(dialog).getByRole('button', { name: 'library.nextImage' }));
        await within(dialog).findByRole('img', { name: 'b.png' });
        expect(within(dialog).getByText('2 / 2')).toBeInTheDocument();
    });

    it('opens a file it cannot preview in the preview with Download, never a page or a download', async () => {
        // A blob page would run an HTML file's script with the app's origin.
        const open = vi.spyOn(window, 'open').mockReturnValue(null);
        const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
        render(<AttachmentChips owner={{ threadId: 't1' }} items={[file('page.xhtml', 'application/xhtml+xml'), file('a.bin', 'application/octet-stream')]} />);
        for (const name of ['page.xhtml', 'a.bin']) {
            fireEvent.click(await screen.findByRole('button', { name }));
            const dialog = await screen.findByRole('dialog', { name });
            expect(within(dialog).getByText('library.notPreviewable')).toBeInTheDocument();
            expect(within(dialog).getAllByRole('button', { name: 'library.download' }).length).toBeGreaterThan(0);
            fireEvent.click(within(dialog).getByRole('button', { name: 'common.close' }));
            await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        }
        expect(open).not.toHaveBeenCalled();
        expect(click).not.toHaveBeenCalled();
        expect(calls()).toEqual([]);
    });

    it('previews a PDF in a frame from a blob typed and checked as PDF', async () => {
        m.fetch.mockImplementation(() => Promise.resolve(new Response('%PDF-1.7\n...', { headers: { 'Content-Type': 'text/html' } })));
        render(<AttachmentChips owner={{ threadId: 't1' }} items={[file('spec.pdf', 'application/pdf')]} />);
        fireEvent.click(await screen.findByRole('button', { name: /spec\.pdf/ }));
        const dialog = await screen.findByRole('dialog', { name: 'spec.pdf' });
        await waitFor(() => expect(dialog.querySelector('iframe')).toHaveAttribute('src', 'blob:1'));
        expect(blobs[0].type).toBe('application/pdf');
    });

    it('refuses a .pdf that is not a PDF', async () => {
        m.fetch.mockImplementation(() => Promise.resolve(new Response('<html><script>alert(1)</script></html>')));
        render(<AttachmentChips owner={{ threadId: 't1' }} items={[file('spec.pdf', 'application/pdf')]} />);
        fireEvent.click(await screen.findByRole('button', { name: /spec\.pdf/ }));
        const dialog = await screen.findByRole('dialog', { name: 'spec.pdf' });
        expect(await within(dialog).findByText('library.notPreviewable')).toBeInTheDocument();
        expect(dialog.querySelector('iframe, script')).toBeNull();
        expect(URL.createObjectURL).not.toHaveBeenCalled();
    });

    it('saves a file it cannot preview from the dialog under its own name through a link, not a blob URL in a new page', async () => {
        const open = vi.spyOn(window, 'open').mockReturnValue(null);
        const saved: { href: string; download: string }[] = [];
        vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) { saved.push({ href: this.getAttribute('href') ?? '', download: this.download }); });
        render(<AttachmentChips owner={{ threadId: 't1' }} items={[{ name: '季度报告.xlsx', path: 'uploads/0123456789ab-季度报告.xlsx', type: 'application/octet-stream', size: 12 }]} />);
        fireEvent.click(await screen.findByRole('button', { name: /季度报告\.xlsx/ }));
        const dialog = await screen.findByRole('dialog', { name: '季度报告.xlsx' });
        expect(saved).toEqual([]);
        fireEvent.click(within(dialog).getAllByRole('button', { name: 'library.download' })[0]);
        const src = `/api/v1/projects/threads/t1/attachments/file?path=${encodeURIComponent('uploads/0123456789ab-季度报告.xlsx')}`;
        await waitFor(() => expect(saved).toEqual([{ href: src, download: '季度报告.xlsx' }]));
        expect(open).not.toHaveBeenCalled();
        expect(URL.createObjectURL).not.toHaveBeenCalled();
    });

    it('offers the download for an attachment over the preview size cap', async () => {
        const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
        render(<AttachmentChips owner={{ projectId: 'p1' }} items={[file('big.txt', 'text/plain', PREVIEW_LIMIT.text + 1)]} />);
        fireEvent.click(await screen.findByRole('button', { name: /big\.txt/ }));
        const dialog = await screen.findByRole('dialog');
        expect(within(dialog).getByText('library.tooLarge')).toBeInTheDocument();
        expect(calls()).toEqual([]);
        fireEvent.click(within(dialog).getAllByRole('button', { name: 'library.download' })[0]);
        await waitFor(() => expect(click).toHaveBeenCalled());
        expect(calls()).toEqual(['/api/v1/projects/p1/library/file?path=big.txt']);
        click.mockRestore();
    });

    it('disables the chip of an image that is gone', async () => {
        m.fetch.mockRejectedValue(new Error('gone'));
        render(<AttachmentChips owner={{ threadId: 't1' }} items={[file('pic.png', 'image/png')]} />);
        const chip = await screen.findByRole('button', { name: /attachments\.removed/ });
        expect(chip).toBeDisabled();
        fireEvent.click(chip);
        expect(screen.queryByRole('dialog')).toBeNull();
    });

    it('steps through the images of every message when the conversation shares one preview', async () => {
        const first = [file('a.png', 'image/png')];
        const second = [file('b.png', 'image/png')];
        render(
            <AttachmentGallery owner={{ threadId: 't1' }} files={[...first, ...second]}>
                <AttachmentChips owner={{ threadId: 't1' }} items={first} />
                <AttachmentChips owner={{ threadId: 't1' }} items={second} />
            </AttachmentGallery>,
        );
        const thumb = await screen.findByRole('button', { name: 'a.png' });
        await waitFor(() => expect(within(thumb).getByRole('img')).toBeInTheDocument());
        fireEvent.click(thumb);
        const dialog = await screen.findByRole('dialog');
        await within(dialog).findByRole('img', { name: 'a.png' });
        expect(within(dialog).getByText('1 / 2')).toBeInTheDocument();
        fireEvent.keyDown(dialog, { key: 'ArrowRight' });
        await within(dialog).findByRole('img', { name: 'b.png' });
        expect(within(dialog).getByText('2 / 2')).toBeInTheDocument();
        fireEvent.keyDown(dialog, { key: 'ArrowUp' });
        await within(dialog).findByRole('img', { name: 'a.png' });
        expect(screen.getAllByRole('dialog')).toHaveLength(1);
    });

    it('shows what a file was sent with as its tooltip and thumbnail alt', async () => {
        render(<AttachmentChips owner={{ threadId: 't1' }} items={[file('a.png', 'image/png')]} captions={{ 'a.png': 'The diagram' }} />);
        const thumb = await screen.findByRole('button', { name: 'a.png' });
        const img = await within(thumb).findByRole('img');
        expect(img).toHaveAttribute('alt', 'The diagram');
        fireEvent.mouseOver(thumb);
        expect(await screen.findByRole('tooltip')).toHaveTextContent('The diagram');
    });

    it('offers download, copy and attach from a file\'s menu, and leaves out what the surface cannot do', async () => {
        const writeText = vi.fn(() => Promise.resolve());
        Object.assign(navigator, { clipboard: { writeText } });
        const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined);
        const attachToDraft = vi.fn();
        const report = { name: 'report.pdf', path: 'uploads/ab12-report.pdf', type: 'application/pdf', size: 12 };
        render(
            <AttachmentGallery owner={{ threadId: 't1' }} files={[report]} actions={{ attachToDraft }}>
                <AttachmentChips owner={{ threadId: 't1' }} items={[report]} captions={{ [report.path]: 'Q3 numbers' }} />
            </AttachmentGallery>,
        );
        const more = screen.getByRole('button', { name: 'attachments.actionsFor' });
        fireEvent.click(more);
        let menu = await screen.findByRole('menu');
        // No Library on this surface: the item is not offered.
        expect(within(menu).queryByText('attachments.showInLibrary')).toBeNull();
        fireEvent.click(within(menu).getByText('attachments.download'));
        await waitFor(() => expect(click).toHaveBeenCalled());
        expect(calls()).toContain('/api/v1/projects/threads/t1/attachments/file?path=uploads%2Fab12-report.pdf');

        fireEvent.click(more);
        fireEvent.click(within(await screen.findByRole('menu')).getByText('attachments.copyPath'));
        expect(writeText).toHaveBeenLastCalledWith('uploads/ab12-report.pdf');
        fireEvent.click(more);
        fireEvent.click(within(await screen.findByRole('menu')).getByText('attachments.copyCaption'));
        expect(writeText).toHaveBeenLastCalledWith('Q3 numbers');

        // Right-click opens the same menu.
        fireEvent.contextMenu(screen.getByRole('button', { name: /report\.pdf/ }));
        menu = await screen.findByRole('menu');
        fireEvent.click(within(menu).getByText('attachments.attachToDraft'));
        expect(attachToDraft).toHaveBeenCalledExactlyOnceWith(report);
    });

    it('offers "show in Library" when the surface has one, and no caption copy without a caption', async () => {
        const showInLibrary = vi.fn();
        const notes = file('notes.txt', 'text/plain');
        render(
            <AttachmentGallery owner={{ projectId: 'p1' }} files={[notes]} actions={{ showInLibrary }}>
                <AttachmentChips owner={{ projectId: 'p1' }} items={[notes]} />
            </AttachmentGallery>,
        );
        fireEvent.click(screen.getByRole('button', { name: 'attachments.actionsFor' }));
        const menu = await screen.findByRole('menu');
        expect(within(menu).queryByText('attachments.copyCaption')).toBeNull();
        expect(within(menu).queryByText('attachments.attachToDraft')).toBeNull();
        fireEvent.click(within(menu).getByText('attachments.showInLibrary'));
        expect(showInLibrary).toHaveBeenCalledExactlyOnceWith('notes.txt');
    });

    it('offers the file\'s menu in its preview too, and closes the preview to attach it', async () => {
        const writeText = vi.fn(() => Promise.resolve());
        Object.assign(navigator, { clipboard: { writeText } });
        const attachToDraft = vi.fn();
        const shot = file('shot.png', 'image/png');
        render(
            <AttachmentGallery owner={{ threadId: 't1' }} files={[shot]} actions={{ attachToDraft }}>
                <AttachmentChips owner={{ threadId: 't1' }} items={[shot]} captions={{ 'shot.png': 'Before the fix' }} />
            </AttachmentGallery>,
        );
        fireEvent.click(await screen.findByRole('button', { name: 'shot.png' }));
        const dialog = await screen.findByRole('dialog', { name: 'shot.png' });
        fireEvent.click(within(dialog).getByRole('button', { name: 'attachments.actionsFor' }));
        let menu = await screen.findByRole('menu');
        // Already open, and Download sits beside the menu.
        expect(within(menu).queryByText('attachments.open')).toBeNull();
        expect(within(menu).queryByText('attachments.download')).toBeNull();
        fireEvent.click(within(menu).getByText('attachments.copyCaption'));
        expect(writeText).toHaveBeenLastCalledWith('Before the fix');
        fireEvent.click(within(dialog).getByRole('button', { name: 'attachments.actionsFor' }));
        menu = await screen.findByRole('menu');
        fireEvent.click(within(menu).getByText('attachments.attachToDraft'));
        expect(attachToDraft).toHaveBeenCalledExactlyOnceWith(shot);
        await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    });
});


describe('images a tool showed the agent', () => {
    const HASH = 'f'.repeat(64);
    it('loads them from the project\'s tool images, and previews them on their own, inside a conversation\'s gallery too', async () => {
        render(
            <AttachmentGallery owner={{ projectId: 'p1' }} files={[file('sent.png', 'image/png')]}>
                <ToolImageChips projectId="p1" items={[{ name: 'shot.png', path: `${HASH}.png`, type: 'image/png', size: 12 }]} />
            </AttachmentGallery>,
        );
        const button = await screen.findByRole('button', { name: 'shot.png' });
        await waitFor(() => expect(within(button).getByRole('img')).toHaveAttribute('src', 'blob:1'));
        expect(calls()).toEqual([`/api/v1/projects/p1/tool-images/${HASH}.png`]);
        fireEvent.click(button);
        const dialog = await screen.findByRole('dialog', { name: 'shot.png' });
        expect(await within(dialog).findByRole('img', { name: 'shot.png' })).toBeInTheDocument();
        // Not an upload: the ⋯ menu offers no attach or library.
        fireEvent.click(screen.getAllByRole('button', { name: 'attachments.actionsFor' })[0]);
        expect(screen.queryByRole('menuitem', { name: 'attachments.attachToDraft' })).toBeNull();
        expect(screen.queryByRole('menuitem', { name: 'attachments.showInLibrary' })).toBeNull();
    });

    it('marks an image no longer stored as gone', async () => {
        m.fetch.mockImplementation(() => Promise.resolve(new Response('image not found', { status: 404 })));
        render(<ToolImageChips projectId="p1" items={[{ name: 'shot.png', path: `${HASH}.png`, type: 'image/png', size: 12 }]} />);
        expect(await screen.findByRole('button', { name: 'attachments.removed' })).toBeDisabled();
    });
});
