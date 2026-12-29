import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { MessageBookmarks } from './MessageBookmarks';
import { api } from '../client';
import { Composer } from './Composer';
import { en } from '../i18n/en';
import { zh } from '../i18n/zh';

const { mobile } = vi.hoisted(() => ({ mobile: { value: false } }));
vi.mock('@mui/material', async (original) => ({ ...await original<typeof import('@mui/material')>(), useMediaQuery: () => mobile.value }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => ({ 'composer.sendShort': 'Send', 'composer.stop': 'Stop' })[key] ?? key }) }));
beforeEach(() => { mobile.value = false; });
afterEach(cleanup);

describe('Composer', () => {
    it('keeps secondary settings available without crowding the composer', () => {
        render(<Composer onSend={vi.fn()} contextCollapsible context={<span>Permission options</span>} />);
        const toggle = screen.getByRole('button', { name: 'composer.settings' });
        expect(toggle).toHaveAttribute('aria-expanded', 'false');
        expect(screen.queryByText('Permission options')).not.toBeInTheDocument();
        fireEvent.click(toggle);
        expect(toggle).toHaveAttribute('aria-expanded', 'true');
        expect(screen.getByText('Permission options')).toBeVisible();
    });

    it('clears at once and puts a refused message back while the box is still empty', async () => {
        const send = vi.fn().mockResolvedValueOnce(false);
        render(<Composer placeholder="Reply" onSend={send} />);
        const input = screen.getByPlaceholderText('Reply');
        fireEvent.change(input, { target: { value: 'hello' } });
        await act(async () => fireEvent.keyDown(input, { key: 'Enter' }));
        expect(send).toHaveBeenCalledExactlyOnceWith('hello', []);
        expect(input).toHaveValue('hello');
    });

    it('keeps text until sent, keeps what is typed meanwhile, and never sends twice', async () => {
        let finish!: (accepted: boolean) => void;
        const send = vi.fn(() => new Promise<boolean>((resolve) => { finish = resolve; }));
        render(<Composer placeholder="Reply" keepUntilSent onSend={send} />);
        const input = screen.getByPlaceholderText('Reply');
        fireEvent.change(input, { target: { value: 'first message' } });
        fireEvent.keyDown(input, { key: 'Enter' });
        fireEvent.keyDown(input, { key: 'Enter' });
        fireEvent.change(input, { target: { value: 'next draft' } });
        await act(async () => finish(true));
        expect(send).toHaveBeenCalledExactlyOnceWith('first message', []);
        expect(input).toHaveValue('next draft');
    });

    it('keeps a failed send and clears only an accepted unchanged draft', async () => {
        const send = vi.fn().mockResolvedValueOnce(false).mockResolvedValueOnce(true);
        render(<Composer placeholder="Reply" keepUntilSent onSend={send} />);
        const input = screen.getByPlaceholderText('Reply');
        fireEvent.change(input, { target: { value: 'keep me' } });
        await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Send' })));
        expect(input).toHaveValue('keep me');
        await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Send' })));
        expect(input).toHaveValue('');
    });

    it('does not send when Enter confirms an IME candidate or adds a line', () => {
        const send = vi.fn();
        render(<Composer placeholder="Reply" onSend={send} />);
        const input = screen.getByPlaceholderText('Reply');
        fireEvent.change(input, { target: { value: '中文' } });
        fireEvent.keyDown(input, { key: 'Enter', isComposing: true });
        fireEvent.keyDown(input, { key: 'Enter', shiftKey: true });
        expect(send).not.toHaveBeenCalled();
    });

    it('on a phone, Enter adds a line and Ctrl+Enter sends', async () => {
        mobile.value = true;
        const send = vi.fn().mockResolvedValue(true);
        render(<Composer placeholder="Reply" onSend={send} />);
        const input = screen.getByRole('textbox', { name: 'Reply' });
        fireEvent.change(input, { target: { value: 'Mobile text' } });
        fireEvent.keyDown(input, { key: 'Enter' });
        fireEvent.keyDown(input, { key: 'Enter', ctrlKey: true, isComposing: true });
        expect(send).not.toHaveBeenCalled();
        await act(async () => fireEvent.keyDown(input, { key: 'Enter', ctrlKey: true }));
        expect(send).toHaveBeenCalledExactlyOnceWith('Mobile text', []);
    });

    it('while a turn runs: Stop once at a time, and Send only when the host takes messages meanwhile', async () => {
        let finish!: () => void;
        const stop = vi.fn(() => new Promise<void>((resolve) => { finish = resolve; }));
        const view = render(<Composer placeholder="Reply" streaming onStop={stop} onSend={vi.fn()} />);
        const button = screen.getByRole('button', { name: 'Stop' });
        fireEvent.click(button);
        fireEvent.click(button);
        expect(stop).toHaveBeenCalledOnce();
        expect(button).toBeDisabled();
        await act(async () => finish());
        expect(button).toBeEnabled();
        fireEvent.change(screen.getByPlaceholderText('Reply'), { target: { value: 'later' } });
        expect(screen.queryByRole('button', { name: 'Send' })).not.toBeInTheDocument();
        view.rerender(<Composer placeholder="Reply" streaming sendWhileStreaming onStop={stop} onSend={vi.fn()} />);
        expect(screen.getByRole('button', { name: 'Send' })).toBeEnabled();
    });
});

describe('Composer send modes', () => {
    const running = (onSend = vi.fn().mockResolvedValue(true), sendModes = true) => {
        render(<Composer placeholder="Reply" streaming sendWhileStreaming sendModes={sendModes} onStop={vi.fn()} onSend={onSend} />);
        fireEvent.change(screen.getByPlaceholderText('Reply'), { target: { value: 'change course' } });
        return onSend;
    };

    it('sends with no mode by default, so the host joins the running turn', async () => {
        const send = running();
        await act(async () => fireEvent.keyDown(screen.getByPlaceholderText('Reply'), { key: 'Enter' }));
        expect(send).toHaveBeenCalledExactlyOnceWith('change course', []);
    });

    it('sends for the next turn on Alt+Enter', async () => {
        const send = running();
        await act(async () => fireEvent.keyDown(screen.getByPlaceholderText('Reply'), { key: 'Enter', altKey: true }));
        expect(send).toHaveBeenCalledExactlyOnceWith('change course', [], 'next_turn');
    });

    it('sends for the next turn from the menu', async () => {
        const send = running();
        fireEvent.click(screen.getByRole('button', { name: 'composer.sendOptions' }));
        await act(async () => fireEvent.click(screen.getByText('composer.sendNextTurnLabel')));
        expect(send).toHaveBeenCalledExactlyOnceWith('change course', [], 'next_turn');
    });

    it('while idle, sends with no mode so the host starts a turn', async () => {
        const send = vi.fn().mockResolvedValue(true);
        render(<Composer placeholder="Reply" onSend={send} />);
        fireEvent.change(screen.getByPlaceholderText('Reply'), { target: { value: 'start' } });
        await act(async () => fireEvent.keyDown(screen.getByPlaceholderText('Reply'), { key: 'Enter' }));
        expect(send).toHaveBeenCalledExactlyOnceWith('start', []);
    });

    it('offers exactly insert and next turn in the menu, and no way to stop-and-send', async () => {
        const send = running();
        fireEvent.click(screen.getByRole('button', { name: 'composer.sendOptions' }));
        expect(screen.getByText('composer.sendInsert')).toBeInTheDocument();
        expect(screen.getByText('composer.sendNextTurnLabel')).toBeInTheDocument();
        expect(screen.queryByText('composer.sendStop')).not.toBeInTheDocument();
        await act(async () => fireEvent.click(screen.getByText('composer.sendInsert')));
        expect(send).toHaveBeenCalledExactlyOnceWith('change course', [], 'insert');
    });

    it('defaults to the next turn, but keeps Insert usable, when the running turn cannot take input', async () => {
        const send = vi.fn().mockResolvedValue(true);
        render(<Composer placeholder="Reply" streaming sendWhileStreaming sendModes insertable={false} onStop={vi.fn()} onSend={send} />);
        fireEvent.change(screen.getByPlaceholderText('Reply'), { target: { value: 'later' } });
        // Enter follows the real capability: with no insert possible, it sends for the next turn.
        await act(async () => fireEvent.keyDown(screen.getByPlaceholderText('Reply'), { key: 'Enter' }));
        expect(send).toHaveBeenCalledExactlyOnceWith('later', [], 'next_turn');
        // Insert is still offered and usable — the server holds it for the next turn rather than the frontend locking it.
        fireEvent.change(screen.getByPlaceholderText('Reply'), { target: { value: 'again' } });
        fireEvent.click(screen.getByRole('button', { name: 'composer.sendOptions' }));
        const insert = screen.getByRole('menuitem', { name: /composer.sendInsert/ });
        expect(insert).not.toHaveAttribute('aria-disabled', 'true');
        expect(screen.getByText('composer.sendInsertWillQueue')).toBeInTheDocument();
        await act(async () => fireEvent.click(insert));
        expect(send).toHaveBeenLastCalledWith('again', [], 'insert');
    });

    it('shows no menu, and ignores Alt+Enter, when no turn runs or the host did not opt in', async () => {
        const send = running(undefined, false);
        expect(screen.queryByRole('button', { name: 'composer.sendOptions' })).not.toBeInTheDocument();
        await act(async () => fireEvent.keyDown(screen.getByPlaceholderText('Reply'), { key: 'Enter', altKey: true }));
        expect(send).toHaveBeenCalledExactlyOnceWith('change course', []);
    });
});

describe('Composer attachments', () => {
    const stored = (name: string) => ({ name, path: `uploads/x/${name}`, type: 'text/plain', size: 3 });

    it('turns a long paste into a text file and sends it with the message', async () => {
        const attach = vi.fn(async (files: File[]) => files.map((f) => stored(f.name)));
        const onSend = vi.fn(async () => true);
        render(<Composer attach={attach} onSend={onSend} />);
        const box = screen.getByRole('textbox');
        const long = Array.from({ length: 60 }, (_, i) => `line ${i}`).join('\n');
        fireEvent.paste(box, { clipboardData: { files: [], getData: () => long } });
        await act(async () => {});
        expect(attach).toHaveBeenCalledTimes(1);
        expect(attach.mock.calls[0][0][0].name).toBe('pasted-text.txt');
        expect((box as HTMLTextAreaElement).value).toBe('');
        // The file alone is enough to send.
        fireEvent.click(screen.getByRole('button', { name: 'Send' }));
        await act(async () => {});
        expect(onSend).toHaveBeenCalledWith('', [stored('pasted-text.txt')]);
    });

    it('leaves a short paste in the box and holds Send while a file uploads', async () => {
        let finish: (a: ReturnType<typeof stored>[]) => void = () => {};
        const attach = vi.fn(() => new Promise<ReturnType<typeof stored>[]>((r) => { finish = r; }));
        const onSend = vi.fn(async () => true);
        render(<Composer attach={attach} onSend={onSend} />);
        fireEvent.paste(screen.getByRole('textbox'), { clipboardData: { files: [], getData: () => 'short' } });
        expect(attach).not.toHaveBeenCalled();
        const file = new File(['abc'], 'notes.txt', { type: 'text/plain' });
        fireEvent.drop(screen.getByRole('textbox'), { dataTransfer: { files: [file], types: ['Files'] } });
        fireEvent.change(screen.getByRole('textbox'), { target: { value: 'see this' } });
        const send = screen.getByRole('button', { name: 'Send' });
        expect(send).toBeDisabled();
        await act(async () => finish([stored('notes.txt')]));
        expect(send).toBeEnabled();
        fireEvent.click(send);
        await act(async () => {});
        expect(onSend).toHaveBeenCalledWith('see this', [stored('notes.txt')]);
    });

    it('shows a failed upload and sends nothing', async () => {
        const attach = vi.fn(async () => { throw new Error('too big'); });
        render(<Composer attach={attach} onSend={vi.fn()} />);
        fireEvent.drop(screen.getByRole('textbox'), { dataTransfer: { files: [new File(['a'], 'a.bin')], types: ['Files'] } });
        await act(async () => {});
        expect(screen.getByRole('alert')).toHaveTextContent('too big');
        expect(screen.getByRole('button', { name: 'Send' })).toBeDisabled();
    });

    it('disables Attach with its hint and ignores dropped files until it is allowed', () => {
        const attach = vi.fn().mockResolvedValue([]);
        render(<Composer placeholder="Reply" onSend={vi.fn()} attach={attach} attachBlocked="Choose a folder first" />);
        expect(screen.getByRole('button', { name: 'composer.add' })).toBeDisabled();
        fireEvent.change(screen.getByTestId('composer-file-input'), { target: { files: [new File(['x'], 'a.txt')] } });
        expect(attach).not.toHaveBeenCalled();
    });
});

describe('Composer slash menu', () => {
    const setup = (props: Partial<Parameters<typeof Composer>[0]> = {}) => {
        const send = vi.fn().mockResolvedValue(true);
        render(<Composer placeholder="Reply" slashCommands onSend={send} {...props} />);
        return { send, input: screen.getByPlaceholderText('Reply') };
    };

    it('offers /compact when the message starts with a slash, and inserts it on Enter instead of sending', () => {
        const { send, input } = setup();
        fireEvent.change(input, { target: { value: '/' } });
        expect(screen.getByRole('option', { name: /compact/ })).toBeInTheDocument();
        fireEvent.keyDown(input, { key: 'Enter' });
        expect(input).toHaveValue('/compact ');
        expect(send).not.toHaveBeenCalled();
        expect(screen.queryByRole('option')).not.toBeInTheDocument();
    });

    it('explains that old messages remain viewable without automatically inheriting their context', () => {
        expect(en.composer.clearDescription).toBe('Start a new session without automatically inheriting previous conversation context; previous messages remain viewable');
        expect(zh.composer.clearDescription).toBe('开始新会话，不自动继承之前的对话上下文；仍可查看之前的消息');
    });

    it('offers and sends /clear through the normal composer path', async () => {
        const { send, input } = setup();
        fireEvent.change(input, { target: { value: '/cl' } });
        expect(screen.getByRole('option', { name: /clear/ })).toHaveTextContent('composer.clearDescription');
        fireEvent.keyDown(input, { key: 'Tab' });
        expect(input).toHaveValue('/clear ');
        await act(async () => fireEvent.keyDown(input, { key: 'Enter' }));
        expect(send).toHaveBeenCalledExactlyOnceWith('/clear', []);
    });

    it('narrows as the name is typed, completes with Tab and with a click', () => {
        const { input } = setup();
        fireEvent.change(input, { target: { value: '/co' } });
        fireEvent.keyDown(input, { key: 'Tab' });
        expect(input).toHaveValue('/compact ');

        fireEvent.change(input, { target: { value: '/x' } });
        expect(screen.queryByRole('option')).not.toBeInTheDocument();
        fireEvent.change(input, { target: { value: '/' } });
        fireEvent.mouseDown(screen.getByRole('option', { name: /compact/ }));
        expect(input).toHaveValue('/compact ');
    });

    it('sends a complete command on Enter, and closes with Escape', async () => {
        const { send, input } = setup();
        fireEvent.change(input, { target: { value: '/compact' } });
        expect(screen.queryByRole('option')).not.toBeInTheDocument();
        await act(async () => fireEvent.keyDown(input, { key: 'Enter' }));
        expect(send).toHaveBeenCalledExactlyOnceWith('/compact', []);

        fireEvent.change(input, { target: { value: '/com' } });
        fireEvent.keyDown(input, { key: 'Escape' });
        expect(screen.queryByRole('option')).not.toBeInTheDocument();
        fireEvent.change(input, { target: { value: '/comp' } });
        expect(screen.getByRole('option')).toBeInTheDocument();
    });

    it('stays out of the way of ordinary text and when not enabled', () => {
        const { input } = setup();
        fireEvent.change(input, { target: { value: 'compare /etc/hosts' } });
        expect(screen.queryByRole('option')).not.toBeInTheDocument();
        fireEvent.change(input, { target: { value: '/etc/hosts is broken' } });
        expect(screen.queryByRole('option')).not.toBeInTheDocument();
        cleanup();
        const off = setup({ slashCommands: false });
        fireEvent.change(off.input, { target: { value: '/' } });
        expect(screen.queryByRole('option')).not.toBeInTheDocument();
    });

    describe('custom commands', () => {
        const custom = [
            { name: 'review', description: 'Review the working diff', arguments: true },
            { name: 'a2b', description: 'A name with a digit' },
        ];

        it('lists config-defined commands after the built-ins and inserts /name', async () => {
            const { send, input } = setup({ commands: custom });
            fireEvent.change(input, { target: { value: '/' } });
            const options = screen.getAllByRole('option');
            expect(options[0]).toHaveTextContent('/compact');
            expect(screen.getByRole('option', { name: /review/ })).toHaveTextContent('Review the working diff');
            expect(screen.getByRole('option', { name: /review/ })).toHaveTextContent('composer.commandsArgsHint');

            fireEvent.change(input, { target: { value: '/rev' } });
            fireEvent.keyDown(input, { key: 'Tab' });
            expect(input).toHaveValue('/review ');
            await act(async () => fireEvent.keyDown(input, { key: 'Enter' }));
            expect(send).toHaveBeenCalledExactlyOnceWith('/review', []);
        });

        it('shows the kind on the left and the source on the right of every row', () => {
            const long = 'migrate-database-schema-with-rollback-plan';
            const { input } = setup({ commands: [
                { name: 'review', description: 'Own', scope: 'project' },
                { name: 'changelog', description: 'From the repo', scope: 'repo' },
                { name: 'notes', description: 'From home', scope: 'user' },
                { name: 'standup', description: 'From config', scope: 'global' },
                { name: long, description: 'Long', scope: 'repo' },
            ] });
            fireEvent.change(input, { target: { value: '/' } });
            const row = (name: RegExp) => screen.getByRole('option', { name });
            // Built-ins: no kind, no source.
            expect(row(/compact/)).not.toHaveTextContent('composer.tag');
            // Loaded skills: kind "skill"; project and repo read project, home and config.json read global.
            expect(row(/review/)).toHaveTextContent('composer.tag.skill');
            expect(row(/review/)).toHaveTextContent('composer.tag.from.project');
            expect(row(/changelog/)).toHaveTextContent('composer.tag.from.project');
            expect(row(/notes/)).toHaveTextContent('composer.tag.from.global');
            expect(row(/standup/)).toHaveTextContent('composer.tag.from.global');
            // The full name is on the name's tooltip, so a long one can be cut off with an ellipsis.
            expect(screen.getByTitle(`/${long}`)).toBeInTheDocument();
            // The row's tooltip carries the source sentence.
            expect(row(/notes/)).toHaveAttribute('title', expect.stringContaining('composer.tag.tip.global'));
        });

        it('caps the list height, keeps each description on one line with the full text on hover, and scrolls the highlight into view', () => {
            const long = 'Review a Harbor task for correctness and anti-cheat using real agent rollouts as evidence. Pass 1 reads objective metrics as triage.';
            const many = Array.from({ length: 20 }, (_, i) => ({ name: `skill${i}`, description: i === 3 ? long : `Skill ${i}`, scope: 'user' }));
            const scroll = vi.fn();
            const original = Element.prototype.scrollIntoView;
            Element.prototype.scrollIntoView = scroll;
            try {
                const { input } = setup({ commands: many });
                fireEvent.change(input, { target: { value: '/' } });
                const list = screen.getByRole('listbox');
                expect(list).toHaveStyle({ overflowY: 'auto' });
                expect(getComputedStyle(list).maxHeight).not.toBe('');
                expect(getComputedStyle(list).maxHeight).not.toBe('none');
                const desc = screen.getByText(long);
                expect(desc).toHaveStyle({ whiteSpace: 'nowrap', textOverflow: 'ellipsis', overflow: 'hidden' });
                expect(screen.getByRole('option', { name: /skill3/ })).toHaveAttribute('title', expect.stringContaining(long));
                scroll.mockClear();
                fireEvent.keyDown(input, { key: 'ArrowUp' });
                const last = screen.getAllByRole('option').at(-1)!;
                expect(last).toHaveAttribute('aria-selected', 'true');
                expect(scroll.mock.contexts).toContain(last);
            } finally {
                Element.prototype.scrollIntoView = original;
            }
        });

        it('filters names that contain digits', () => {
            const { input } = setup({ commands: custom });
            fireEvent.change(input, { target: { value: '/a2' } });
            expect(screen.getByRole('option', { name: /a2b/ })).toHaveTextContent('A name with a digit');
        });

        it('opens the command list from the add button and inserts /name', () => {
            const { input } = setup({ commands: custom });
            fireEvent.click(screen.getByRole('button', { name: 'composer.add' }));
            const row = screen.getByRole('menuitem', { name: /review/ });
            expect(row).toHaveTextContent('Review the working diff');
            fireEvent.click(row);
            expect(input).toHaveValue('/review ');
        });

        it('offers files and commands from the same add button, files in the bottom action area', () => {
            const attach = vi.fn().mockResolvedValue([]);
            const click = vi.spyOn(HTMLInputElement.prototype, 'click');
            setup({ commands: custom, attach });
            expect(screen.queryByRole('button', { name: 'composer.attach' })).not.toBeInTheDocument();
            fireEvent.click(screen.getByRole('button', { name: 'composer.add' }));
            const items = screen.getAllByRole('menuitem');
            expect(items[0]).toHaveTextContent('/compact', { normalizeWhitespace: false });
            expect(items.at(-1)).toHaveTextContent('composer.attach');
            fireEvent.click(screen.getByRole('menuitem', { name: 'composer.attach' }));
            expect(click).toHaveBeenCalled();
            click.mockRestore();
        });
    });

    describe('/btw', () => {
        it.each([false, true])('stars only the selected event by ID without submitting its text (mobile: %s)', async phone => {
            mobile.value = phone;
            const get = vi.spyOn(api, 'GET').mockResolvedValue({ data: { bookmarks: [] }, response: new Response() });
            const put = vi.spyOn(api, 'PUT').mockResolvedValue({ data: { ok: true }, response: new Response() });
            try {
                const btw = vi.fn().mockResolvedValue({ answer: 'Roll back.', question_id: 'q', answer_id: 'a' });
                render(<MessageBookmarks project="p" thread="t" ready scroller={{ current: null }} prepare={vi.fn()}>
                    <Composer placeholder="Reply" onSend={vi.fn()} onBtw={btw} />
                </MessageBookmarks>);
                fireEvent.change(screen.getByPlaceholderText('Reply'), { target: { value: '/btw What now?' } });
                fireEvent.click(screen.getByRole('button', { name: 'Send' }));
                const stars = await screen.findAllByRole('button', { name: 'bookmarks.add' });
                expect(stars).toHaveLength(2);
                fireEvent.click(stars[1]);
                await waitFor(() => expect(put).toHaveBeenCalledWith('/api/v1/projects/threads/{id}/bookmarks/{target}', {
                    params: { path: { id: 't', target: 'a' }, query: { project: 'p' } },
                }));
            } finally {
                get.mockRestore();
                put.mockRestore();
            }
        });

        it('asks beside the conversation, never sends, and shows the answer in a card', async () => {
            const send = vi.fn();
            const btw = vi.fn().mockResolvedValue({ answer: 'because of Rayleigh scattering' });
            render(<Composer placeholder="Reply" onSend={send} onBtw={btw} />);
            const input = screen.getByPlaceholderText('Reply');
            fireEvent.change(input, { target: { value: '/BTW why is the sky blue?' } });
            await act(async () => fireEvent.keyDown(input, { key: 'Enter' }));

            expect(send).not.toHaveBeenCalled();
            expect(btw).toHaveBeenCalledTimes(1);
            expect(btw.mock.calls[0][0]).toBe('why is the sky blue?');
            expect(input).toHaveValue('');
            const card = await screen.findByRole('status');
            expect(card).toHaveTextContent('because of Rayleigh scattering');
            expect(card).toHaveTextContent('composer.btwLabel');
        });

        it('asks while a turn is running, without waiting for it', async () => {
            const btw = vi.fn().mockResolvedValue({ answer: 'ok' });
            render(<Composer placeholder="Reply" streaming onStop={vi.fn()} onSend={vi.fn()} onBtw={btw} />);
            const input = screen.getByPlaceholderText('Reply');
            fireEvent.change(input, { target: { value: '/btw are you there?' } });
            await act(async () => fireEvent.keyDown(input, { key: 'Enter' }));
            expect(btw).toHaveBeenCalledExactlyOnceWith('are you there?', expect.any(AbortSignal));
        });

        it('prompts for a question instead of asking an empty one', async () => {
            const btw = vi.fn();
            render(<Composer placeholder="Reply" onSend={vi.fn()} onBtw={btw} />);
            const input = screen.getByPlaceholderText('Reply');
            fireEvent.change(input, { target: { value: '/btw' } });
            await act(async () => fireEvent.keyDown(input, { key: 'Enter' }));
            expect(btw).not.toHaveBeenCalled();
            expect(input).toHaveValue('/btw');
            expect(screen.getByRole('status')).toHaveTextContent('composer.btwEmpty');
        });

        it('closing the card cancels the question', async () => {
            let signal!: AbortSignal;
            const btw = vi.fn((_q: string, s: AbortSignal) => {
                signal = s;
                return new Promise<{ answer: string }>((resolve) => {
                    s.addEventListener('abort', () => resolve({ answer: 'too late' }));
                });
            });
            render(<Composer placeholder="Reply" onSend={vi.fn()} onBtw={btw} />);
            const input = screen.getByPlaceholderText('Reply');
            fireEvent.change(input, { target: { value: '/btw slow' } });
            await act(async () => fireEvent.keyDown(input, { key: 'Enter' }));
            expect(screen.getByRole('status')).toHaveTextContent('composer.btwAsking');
            fireEvent.click(screen.getByRole('button', { name: 'composer.btwClose' }));
            expect(signal.aborted).toBe(true);
            await waitFor(() => expect(screen.queryByRole('status')).not.toBeInTheDocument());
        });

        it('shows an error when the question fails', async () => {
            const btw = vi.fn().mockRejectedValue(new Error('no live session'));
            render(<Composer placeholder="Reply" onSend={vi.fn()} onBtw={btw} />);
            const input = screen.getByPlaceholderText('Reply');
            fireEvent.change(input, { target: { value: '/btw anything' } });
            await act(async () => fireEvent.keyDown(input, { key: 'Enter' }));
            const card = await screen.findByRole('status');
            await waitFor(() => expect(card).toHaveTextContent('no live session'));
        });

        it('only treats a whole message as /btw', async () => {
            const send = vi.fn().mockResolvedValue(true);
            const btw = vi.fn();
            render(<Composer placeholder="Reply" onSend={send} onBtw={btw} />);
            const input = screen.getByPlaceholderText('Reply');
            fireEvent.change(input, { target: { value: 'please /btw this' } });
            await act(async () => fireEvent.keyDown(input, { key: 'Enter' }));
            expect(btw).not.toHaveBeenCalled();
            expect(send).toHaveBeenCalledWith('please /btw this', []);
        });
    });
});

describe('Composer input history', () => {
    afterEach(() => localStorage.clear());

    it('Up recalls earlier messages, Down brings the draft back', () => {
        render(<Composer placeholder="Reply" history={['newest', 'older']} onSend={vi.fn()} />);
        const input = screen.getByPlaceholderText('Reply') as HTMLTextAreaElement;
        fireEvent.change(input, { target: { value: 'draft' } });
        input.setSelectionRange(0, 0);
        fireEvent.keyDown(input, { key: 'ArrowUp' });
        expect(input).toHaveValue('newest');
        fireEvent.keyDown(input, { key: 'ArrowUp' });
        expect(input).toHaveValue('older');
        fireEvent.keyDown(input, { key: 'ArrowDown' });
        fireEvent.keyDown(input, { key: 'ArrowDown' });
        expect(input).toHaveValue('draft');
    });

    it('the slash menu keeps Up and Down while it is open', () => {
        render(<Composer placeholder="Reply" slashCommands history={['earlier']} onSend={vi.fn()} />);
        const input = screen.getByPlaceholderText('Reply');
        fireEvent.change(input, { target: { value: '/' } });
        expect(screen.getAllByRole('option')[0]).toHaveAttribute('aria-selected', 'true');
        fireEvent.keyDown(input, { key: 'ArrowUp' });
        expect(input).toHaveValue('/');
        expect(screen.getAllByRole('option').at(-1)).toHaveAttribute('aria-selected', 'true');
    });

    it('a recalled command does not open the slash menu, so Up keeps browsing', () => {
        render(<Composer placeholder="Reply" slashCommands history={['/co', 'first']} onSend={vi.fn()} />);
        const input = screen.getByPlaceholderText('Reply');
        fireEvent.keyDown(input, { key: 'ArrowUp' });
        expect(input).toHaveValue('/co');
        expect(screen.queryByRole('listbox')).not.toBeInTheDocument();
        fireEvent.keyDown(input, { key: 'ArrowUp' });
        expect(input).toHaveValue('first');
    });

    it('remembers what was sent under historyKey', async () => {
        const send = vi.fn().mockResolvedValue(true);
        const view = render(<Composer placeholder="Reply" historyKey="test.history" onSend={send} />);
        const input = screen.getByPlaceholderText('Reply');
        fireEvent.change(input, { target: { value: 'sent once' } });
        await act(async () => fireEvent.keyDown(input, { key: 'Enter' }));
        expect(input).toHaveValue('');
        view.unmount();
        render(<Composer placeholder="Reply" historyKey="test.history" onSend={send} />);
        const again = screen.getByPlaceholderText('Reply');
        fireEvent.keyDown(again, { key: 'ArrowUp' });
        expect(again).toHaveValue('sent once');
    });

    it('does not remember a refused message', async () => {
        const send = vi.fn().mockResolvedValue(false);
        render(<Composer placeholder="Reply" historyKey="test.refused" onSend={send} />);
        const input = screen.getByPlaceholderText('Reply');
        fireEvent.change(input, { target: { value: 'nope' } });
        await act(async () => fireEvent.keyDown(input, { key: 'Enter' }));
        expect(localStorage.getItem('test.refused')).toBeNull();
    });
});

describe('Composer input history keeps the box steady', () => {
    // jsdom has no layout: a textarea is 23px a line, as it renders here.
    let restore: () => void;
    beforeEach(() => {
        const desc = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'offsetHeight')!;
        Object.defineProperty(HTMLElement.prototype, 'offsetHeight', {
            configurable: true,
            get(this: HTMLElement) { return this instanceof HTMLTextAreaElement ? 23 * this.value.split('\n').length : 0; },
        });
        restore = () => Object.defineProperty(HTMLElement.prototype, 'offsetHeight', desc);
    });
    afterEach(() => restore());

    const setup = () => {
        render(<Composer placeholder="Reply" modelSlot={<span />} history={['short', 'line one\nline two\nline three', 'old']} onSend={vi.fn()} />);
        return screen.getByPlaceholderText('Reply') as HTMLTextAreaElement;
    };
    const layout = () => screen.getByTestId('composer-grid').getAttribute('data-layout');

    it('while browsing, never goes back from the stacked layout or shrinks; leaving history settles it', () => {
        const input = setup();
        expect(layout()).toBe('row');
        fireEvent.keyDown(input, { key: 'ArrowUp' });
        expect(input).toHaveValue('short');
        expect(layout()).toBe('row');
        fireEvent.keyDown(input, { key: 'ArrowUp' });
        expect(layout()).toBe('stacked');
        // Older and shorter again: the box holds its size instead of snapping back.
        fireEvent.keyDown(input, { key: 'ArrowUp' });
        expect(input).toHaveValue('old');
        expect(layout()).toBe('stacked');
        expect(input.style.minHeight).toBe('69px');
        fireEvent.keyDown(input, { key: 'ArrowDown' });
        fireEvent.keyDown(input, { key: 'ArrowDown' });
        expect(input).toHaveValue('short');
        expect(layout()).toBe('stacked');
        // Back at the draft: the box fits its own text again.
        fireEvent.keyDown(input, { key: 'ArrowDown' });
        expect(input).toHaveValue('');
        expect(layout()).toBe('row');
        expect(input.style.minHeight).toBe('');
    });

    it('editing a recalled entry ends the hold, so the box fits what is typed', () => {
        const input = setup();
        fireEvent.keyDown(input, { key: 'ArrowUp' });
        fireEvent.keyDown(input, { key: 'ArrowUp' });
        fireEvent.keyDown(input, { key: 'ArrowDown' });
        expect(layout()).toBe('stacked');
        fireEvent.change(input, { target: { value: 'short!' } });
        expect(layout()).toBe('row');
        expect(input.style.minHeight).toBe('');
    });

    it('adds files already stored to the message once, and sends them with it', async () => {
        const onSend = vi.fn();
        const stored = { name: 'report.pdf', path: 'uploads/ab12-report.pdf', type: 'application/pdf', size: 12 };
        const { rerender } = render(<Composer placeholder="Reply" attach={vi.fn()} onSend={onSend} attachSeed={[stored]} />);
        expect(screen.getByText('report.pdf')).toBeInTheDocument();
        // The same file again is not added twice.
        rerender(<Composer placeholder="Reply" attach={vi.fn()} onSend={onSend} attachSeed={[{ ...stored }]} />);
        expect(screen.getAllByText('report.pdf')).toHaveLength(1);
        await act(async () => fireEvent.keyDown(screen.getByPlaceholderText('Reply'), { key: 'Enter' }));
        expect(onSend).toHaveBeenCalledExactlyOnceWith('', [stored]);
    });
});

describe('Composer readline caret', () => {
    const setup = (value: string) => {
        render(<Composer placeholder="Reply" onSend={vi.fn()} />);
        const input = screen.getByPlaceholderText('Reply') as HTMLTextAreaElement;
        fireEvent.change(input, { target: { value } });
        return input;
    };

    it('Ctrl+A and Ctrl+E move the caret to the start and end, replacing select-all', () => {
        const input = setup('hello world');
        input.setSelectionRange(6, 6);
        expect(fireEvent.keyDown(input, { key: 'a', ctrlKey: true })).toBe(false);
        expect([input.selectionStart, input.selectionEnd]).toEqual([0, 0]);
        expect(fireEvent.keyDown(input, { key: 'e', ctrlKey: true })).toBe(false);
        expect([input.selectionStart, input.selectionEnd]).toEqual([11, 11]);
    });

    it('collapses an existing selection to the target offset', () => {
        const input = setup('hello world');
        input.setSelectionRange(2, 8);
        fireEvent.keyDown(input, { key: 'A', ctrlKey: true });
        expect([input.selectionStart, input.selectionEnd]).toEqual([0, 0]);
        input.setSelectionRange(2, 8);
        fireEvent.keyDown(input, { key: 'E', ctrlKey: true });
        expect([input.selectionStart, input.selectionEnd]).toEqual([11, 11]);
    });

    it('moves within the current line of a multiline input', () => {
        const input = setup('first\nsecond line\nthird');
        input.setSelectionRange(10, 10); // inside "second line"
        fireEvent.keyDown(input, { key: 'a', ctrlKey: true });
        expect([input.selectionStart, input.selectionEnd]).toEqual([6, 6]);
        fireEvent.keyDown(input, { key: 'e', ctrlKey: true });
        expect([input.selectionStart, input.selectionEnd]).toEqual([17, 17]);
        // Already at a line boundary: stays on that line.
        input.setSelectionRange(6, 6);
        fireEvent.keyDown(input, { key: 'a', ctrlKey: true });
        expect([input.selectionStart, input.selectionEnd]).toEqual([6, 6]);
        input.setSelectionRange(17, 17);
        fireEvent.keyDown(input, { key: 'e', ctrlKey: true });
        expect([input.selectionStart, input.selectionEnd]).toEqual([17, 17]);
    });

    it('leaves modifier combinations and IME composition alone', () => {
        const input = setup('hello world');
        input.setSelectionRange(2, 8);
        expect(fireEvent.keyDown(input, { key: 'a', ctrlKey: true, shiftKey: true })).toBe(true);
        expect(fireEvent.keyDown(input, { key: 'e', ctrlKey: true, altKey: true })).toBe(true);
        expect(fireEvent.keyDown(input, { key: 'a', metaKey: true })).toBe(true);
        expect(fireEvent.keyDown(input, { key: 'a', ctrlKey: true, isComposing: true })).toBe(true);
        expect([input.selectionStart, input.selectionEnd]).toEqual([2, 8]);
    });
});

