import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { createRef } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Composer, type ComposerAttachment } from './Composer';

vi.mock('@mui/material', async (original) => ({ ...await original<typeof import('@mui/material')>(), useMediaQuery: () => false }));
vi.mock('react-i18next', () => ({
    useTranslation: (ns?: string) => ({
        t: (key: string, opts?: Record<string, unknown>) => {
            if (ns !== 'composer') throw new Error(`read namespace ${ns}`);
            if (key === 'uploadTooLarge') return `${opts?.name} over ${opts?.limit}`;
            if (key === 'tooMany') return `at most ${opts?.count}`;
            return key;
        },
    }),
}));
afterEach(cleanup);

// The core alone: what a host (Projects, Tingly Design) plugs in.
describe('the composer core', () => {
    it('gives a host key handler the key first; true stops the composer', async () => {
        const send = vi.fn();
        const onKeyDown = vi.fn((e: { key: string }) => e.key === 'Enter');
        render(<Composer placeholder="Ask" onSend={send} onKeyDown={onKeyDown} />);
        const box = screen.getByPlaceholderText('Ask');
        fireEvent.change(box, { target: { value: 'hi' } });
        await act(async () => fireEvent.keyDown(box, { key: 'Enter' }));
        expect(onKeyDown).toHaveBeenCalled();
        expect(send).not.toHaveBeenCalled();
    });

    it('draws a host toolbar at the end of the row, before send', () => {
        render(<Composer placeholder="Ask" onSend={vi.fn()} toolbarEnd={<button type="button">Model</button>} />);
        const model = screen.getByRole('button', { name: 'Model' });
        const send = screen.getByRole('button', { name: 'sendShort' });
        expect(model.compareDocumentPosition(send) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    });

    it('lists the commands the host gives, with its own words, and inserts /name', () => {
        render(<Composer placeholder="Ask" onSend={vi.fn()} slashCommands commands={[
            { name: 'review', description: 'Review the diff', kind: 'skill', source: 'project', hint: 'args' },
        ]} />);
        const box = screen.getByPlaceholderText('Ask');
        fireEvent.change(box, { target: { value: '/re' } });
        const row = screen.getByRole('option', { name: /review/ });
        expect(row).toHaveTextContent('skill');
        expect(row).toHaveTextContent('Review the diff');
        expect(row).toHaveTextContent('project');
        fireEvent.mouseDown(row);
        expect(box).toHaveValue('/review ');
    });

    it('refuses a file over maxUploadBytes before attach, and uploads the rest at once', async () => {
        const attach = vi.fn(async (files: File[]): Promise<ComposerAttachment[]> => files.map((f) => ({ name: f.name, path: `uploads/${f.name}` })));
        render(<Composer placeholder="Ask" onSend={vi.fn()} attach={attach} accept=".png" maxUploadBytes={10} />);
        const input = screen.getByTestId('composer-file-input');
        expect(input).toHaveAttribute('accept', '.png');
        const small = new File(['1234'], 'small.png', { type: 'image/png' });
        const big = new File(['01234567890'], 'big.png', { type: 'image/png' });
        URL.createObjectURL ??= () => 'blob:x';
        URL.revokeObjectURL ??= () => {};
        await act(async () => fireEvent.change(input, { target: { files: [small, big] } }));
        expect(attach).toHaveBeenCalledExactlyOnceWith([small]);
        expect(screen.getByRole('alert')).toHaveTextContent('big.png over 10 B');
        const chip = document.querySelector('.attach-chip');
        expect(chip?.querySelector('.name')).toHaveTextContent('small.png');
        expect(chip?.querySelector('.x')).toBeInTheDocument();
    });

    it('carries stable classes and hands the host its box', () => {
        const ref = createRef<HTMLTextAreaElement>();
        const focus = vi.fn();
        const { container } = render(<Composer placeholder="Ask" onSend={vi.fn()} className="prompt" inputRef={ref} onFocusChange={focus} />);
        expect(container.firstElementChild).toHaveClass('prompt');
        expect(container.querySelector('.composer-card')).toBeInTheDocument();
        expect(container.querySelector('.send')).not.toHaveClass('ready');
        fireEvent.change(screen.getByPlaceholderText('Ask'), { target: { value: 'x' } });
        expect(container.querySelector('.send')).toHaveClass('ready');
        expect(ref.current).toBe(screen.getByPlaceholderText('Ask'));
        fireEvent.focus(ref.current!);
        expect(focus).toHaveBeenLastCalledWith(true);
        fireEvent.blur(ref.current!);
        expect(focus).toHaveBeenLastCalledWith(false);
    });

    it('stop carries the send and stop classes while a turn runs', () => {
        const { container } = render(<Composer placeholder="Ask" onSend={vi.fn()} streaming onStop={vi.fn()} />);
        expect(container.querySelector('.send.stop')).toBeInTheDocument();
    });

    it('draws the host action beside a side answer', async () => {
        const onBtw = vi.fn().mockResolvedValue({ answer: 'Yes', question_id: 'q1', answer_id: 'a1' });
        render(<Composer placeholder="Ask" onSend={vi.fn()} onBtw={onBtw} btwAction={(id) => <span>mark {id}</span>} />);
        const box = screen.getByPlaceholderText('Ask');
        fireEvent.change(box, { target: { value: '/btw why?' } });
        await act(async () => fireEvent.keyDown(box, { key: 'Enter' }));
        expect(await screen.findByText('Yes')).toBeInTheDocument();
        expect(screen.getByText('mark q1')).toBeInTheDocument();
        expect(screen.getByText('mark a1')).toBeInTheDocument();
    });

    it('refuses files past maxFiles, saying how many fit', async () => {
        const attach = vi.fn(async (files: File[]): Promise<ComposerAttachment[]> => files.map((f) => ({ name: f.name, path: f.name })));
        render(<Composer placeholder="Ask" onSend={vi.fn()} attach={attach} maxFiles={2} />);
        const input = screen.getByTestId('composer-file-input');
        const files = ['a.txt', 'b.txt', 'c.txt'].map((n) => new File(['x'], n, { type: 'text/plain' }));
        await act(async () => fireEvent.change(input, { target: { files } }));
        expect(attach).toHaveBeenCalledExactlyOnceWith(files.slice(0, 2));
        expect(screen.getByRole('alert')).toHaveTextContent('at most 2');
    });

    it('takes a fixed number of lines and its own accessible name', () => {
        render(<Composer placeholder="Ask anything about the page" ariaLabel="Request" rows={5} onSend={vi.fn()} />);
        const box = screen.getByRole('textbox', { name: 'Request' });
        expect(box).toHaveAttribute('rows', '5');
        expect(box).toHaveAttribute('placeholder', 'Ask anything about the page');
    });

    it('tells the host the stored files as they change, and takes them back from attachSeed', async () => {
        const told: string[][] = [];
        const attach = vi.fn(async (files: File[]): Promise<ComposerAttachment[]> => files.map((f) => ({ name: f.name, path: `uploads/${f.name}` })));
        const view = render(<Composer placeholder="Ask" onSend={vi.fn().mockResolvedValue(true)} attach={attach} onReadyChange={(r) => told.push(r.map((a) => a.path))} />);
        await act(async () => fireEvent.change(screen.getByTestId('composer-file-input'), { target: { files: [new File(['x'], 'a.txt'), new File(['y'], 'b.txt')] } }));
        expect(told.at(-1)).toEqual(['uploads/a.txt', 'uploads/b.txt']);
        fireEvent.click(screen.getAllByRole('button', { name: 'removeAttachment' })[0]);
        expect(told.at(-1)).toEqual(['uploads/b.txt']);
        fireEvent.change(screen.getByPlaceholderText('Ask'), { target: { value: 'go' } });
        await act(async () => fireEvent.keyDown(screen.getByPlaceholderText('Ask'), { key: 'Enter' }));
        expect(told.at(-1)).toEqual([]);
        view.unmount();
        render(<Composer placeholder="Ask" onSend={vi.fn()} attach={attach} attachSeed={[{ name: 'c.txt', path: 'uploads/c.txt' }]} />);
        expect(document.querySelector('.attach-chip .name')).toHaveTextContent('c.txt');
    });

    it('names a chip by what the host stored once it is stored (a pasted image has no name of its own)', async () => {
        const attach = vi.fn(async (): Promise<ComposerAttachment[]> => [{ name: 'Pasted image.png', path: 'uploads/pasted-1.png' }]);
        render(<Composer placeholder="Ask" onSend={vi.fn()} attach={attach} />);
        URL.createObjectURL ??= () => 'blob:x';
        URL.revokeObjectURL ??= () => {};
        await act(async () => fireEvent.change(screen.getByTestId('composer-file-input'), { target: { files: [new File(['x'], '', { type: 'image/png' })] } }));
        expect(document.querySelector('.attach-chip .name')).toHaveTextContent('Pasted image.png');
    });
});
