import type { ComponentProps } from 'react';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import Box from '@mui/material/Box';
import { ThemeProvider } from '@mui/material/styles';
import createAppTheme from '@tingly/ui/theme';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Thread, ThreadEvent } from '../../../client';
import { Markdown } from '../../Markdown';
import ThreadMarkdown from '@tingly/transcript/Markdown';
import Transcript from '@tingly/transcript/Transcript';
import type { TranscriptBlock } from '@tingly/transcript/model';
import { ConversationPane } from './ConversationPane';
import { ProjectsHostProvider } from '../../../host/ProjectsHost';
import { writeLocal } from '../../../utils/storage';

// The interrupt-and-send controls are hidden by default; these tests cover them.
vi.mock('../../../features', () => ({ ENABLE_INTERRUPT_SEND: true }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));
const composer = vi.hoisted(() => vi.fn());
vi.mock('../../ThreadComposer', () => ({ ThreadComposer: (props: unknown) => { composer(props); return <div data-testid="composer" />; } }));

beforeEach(() => { localStorage.clear(); composer.mockClear(); });
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

const event = (kind: string, content: string, extra: Partial<ThreadEvent> = {}): ThreadEvent => ({
    id: `${kind}-${content}`, kind, content, thread_id: 'coordinator', created_at: '', updated_at: '', ...extra,
});
const props = (messages: ThreadEvent[] = []): ComponentProps<typeof ConversationPane> => ({
    projectId: 'p', threadId: 'coordinator', messages, threads: new Map(), busy: false, disabled: false,
    onSend: vi.fn().mockResolvedValue(true), onOpenThread: vi.fn(), onCardAction: vi.fn().mockResolvedValue(undefined), onChooseDecision: vi.fn().mockResolvedValue(undefined),
});
const wrap = (p: ComponentProps<typeof ConversationPane>) => <MemoryRouter><ProjectsHostProvider host={{ paths: { list: '/projects', project: (id) => `/projects/${id}`, folder: () => '/folders' } }}><ConversationPane {...p} /></ProjectsHostProvider></MemoryRouter>;
const show = (p: ComponentProps<typeof ConversationPane>) => render(wrap(p));

describe('conversation presentation', () => {
    it.each(['light', 'dark', 'claude', 'ds'] as const)('matches Thread message and Markdown styles in %s', (mode) => {
        const text = '# Heading\n\nParagraph with **emphasis** and `inline`.\n\n> Quote\n\n- List item\n\n| Name | Value |\n| --- | --- |\n| One | Two |';
        const blocks: TranscriptBlock[] = [{ type: 'user', message: { kind: 'user', content: 'Same user message', timestamp: '' } }];
        const view = render(<ThemeProvider theme={createAppTheme(mode)}><MemoryRouter>
            <section data-testid="project"><ConversationPane {...props([event('user', 'Same user message'), event('assistant', text)])} /></section>
            <section data-testid="thread"><Transcript blocks={blocks} working={false} onRespond={vi.fn()} /><ThreadMarkdown content={text} /></section>
            <Box data-testid="neutral-fill" sx={{ bgcolor: 'action.hover' }} />
        </MemoryRouter></ThemeProvider>);
        const project = within(screen.getByTestId('project'));
        const thread = within(screen.getByTestId('thread'));
        const a = project.getByText('Same user message');
        const b = thread.getByText('Same user message');
        for (const key of ['color', 'fontSize', 'lineHeight', 'whiteSpace', 'wordBreak'] as const) {
            expect(getComputedStyle(a)[key]).toBe(getComputedStyle(b)[key]);
        }
        for (const key of ['backgroundColor', 'maxWidth', 'padding', 'borderRadius'] as const) {
            expect(getComputedStyle(a.parentElement!)[key]).toBe(getComputedStyle(b.parentElement!)[key]);
        }
        expect(getComputedStyle(a).fontSize).toBe('14px');
        expect(getComputedStyle(a.parentElement!).maxWidth).toBe('80%');
        // The user's bubble is the theme's neutral fill on the paper surface:
        // no primary tint and no hairline (cards own the border).
        const neutral = getComputedStyle(screen.getByTestId('neutral-fill')).backgroundColor;
        expect(neutral).not.toBe('');
        expect(getComputedStyle(a.parentElement!).backgroundColor).toBe(neutral);
        expect(getComputedStyle(a.parentElement!).borderTopWidth).not.toBe('1px');
        for (const label of ['Heading', 'Quote', 'List item', 'Name']) {
            for (const key of ['color', 'fontSize', 'lineHeight', 'fontWeight', 'marginBottom', 'paddingLeft', 'borderLeftColor'] as const) {
                expect(getComputedStyle(project.getByText(label))[key]).toBe(getComputedStyle(thread.getByText(label))[key]);
            }
        }
        expect(view.container.querySelectorAll('table')).toHaveLength(2);
    });

    it('shows the new-session boundary without hiding earlier messages', () => {
        show(props([event('user', 'Earlier message'), event('command', 'clear', { payload: JSON.stringify({ name: 'clear', state: 'ok' }) })]));
        expect(screen.getByText('Earlier message')).toBeInTheDocument();
        expect(screen.getByText('projects.transcript.newStarted')).toBeInTheDocument();
    });

    it('offers a force-insert on each message waiting behind the coordinator turn', async () => {
        const waiting = event('user', 'waiting behind the turn');
        const onInsertQueued = vi.fn().mockResolvedValue(undefined);
        show({ ...props([waiting]), busy: true, insertable: true, queued: [waiting], canInsertQueued: true, onInsertQueued });
        expect(screen.getByRole('list', { name: 'queue.heading' })).toBeInTheDocument();
        fireEvent.click(screen.getByLabelText('queue.insertNow'));
        await waitFor(() => expect(onInsertQueued).toHaveBeenCalledWith(waiting));
        // The coordinator's queued message is not edited or removed here.
        expect(screen.queryByLabelText('queue.edit')).not.toBeInTheDocument();
        expect(screen.queryByLabelText('queue.remove')).not.toBeInTheDocument();
    });

    it('offers stopping the coordinator turn for a queued message, on one click', async () => {
        const waiting = event('user', 'waiting behind the turn');
        const onInterruptQueued = vi.fn().mockResolvedValue(undefined);
        show({ ...props([waiting]), busy: true, queued: [waiting], canInterruptQueued: true, onInterruptQueued });
        expect(screen.queryByLabelText('queue.insertNow')).not.toBeInTheDocument();
        fireEvent.click(screen.getByLabelText('queue.interruptNow'));
        await waitFor(() => expect(onInterruptQueued).toHaveBeenCalledWith(waiting));
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });

    it('offers a way back to the latest messages after scrolling up', () => {
        show(props([event('assistant', 'A reply')]));
        const scroller = screen.getByTestId('conversation-scroll');
        Object.defineProperties(scroller, {
            scrollHeight: { configurable: true, value: 1000 },
            clientHeight: { configurable: true, value: 300 },
            scrollTop: { configurable: true, writable: true, value: 100 },
        });
        scroller.scrollTo = vi.fn();
        fireEvent.scroll(scroller);
        fireEvent.click(screen.getByRole('button', { name: /conversation.latest/ }));
        expect(scroller.scrollTo).toHaveBeenCalledWith({ top: 1000, behavior: 'smooth' });
    });

    it('keeps the existing typography for Markdown outside conversation replies', () => {
        render(<><section data-testid="detail"><Markdown text="# Detail" /></section><section data-testid="reply"><Markdown text="# Reply" conversation /></section></>);
        expect(getComputedStyle(within(screen.getByTestId('detail')).getByRole('heading')).fontSize).toBe('22.4px');
        expect(getComputedStyle(within(screen.getByTestId('reply')).getByRole('heading')).fontSize).toBe('20px');
    });

    it('keeps GFM, safe links, escaped HTML and copyable code in conversation Markdown', async () => {
        const writeText = vi.fn().mockResolvedValue(undefined);
        vi.stubGlobal('isSecureContext', true);
        Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
        const view = render(<Markdown conversation text={'~~removed~~ [Docs](https://example.com)\n\n<script>alert("unsafe")</script>\n\n```js\nconst value = 1;\n```'} />);
        expect(view.container.querySelector('del')).toHaveTextContent('removed');
        expect(screen.getByRole('link', { name: 'Docs' })).toHaveAttribute('target', '_blank');
        expect(screen.getByRole('link', { name: 'Docs' })).toHaveAttribute('rel', 'noopener noreferrer');
        expect(view.container.querySelector('script')).toBeNull();
        await act(async () => fireEvent.click(screen.getByRole('button', { name: 'projects.transcript.codeCopy' })));
        expect(writeText).toHaveBeenCalledWith('const value = 1;');
    });

    it('copies code from the coordinator conversation too (the transcript gets the shared code block)', async () => {
        const writeText = vi.fn().mockResolvedValue(undefined);
        vi.stubGlobal('isSecureContext', true);
        Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
        show(props([event('assistant', '```go\nfmt.Println("x")\n```')]));
        await act(async () => fireEvent.click(screen.getByRole('button', { name: 'projects.transcript.codeCopy' })));
        expect(writeText).toHaveBeenCalledWith('fmt.Println("x")');
    });

    it('preserves attachment-only messages, IM provenance and the live-turn line', () => {
        show({ ...props([
            event('user', '', { source: 'im', source_platform: 'telegram', source_chat_id: 'chat', payload: JSON.stringify({ attachments: [{ name: 'log.txt', path: 'uploads/log.txt', type: 'text/plain', size: 32 }] }) }),
            event('error', 'Connection failed'),
        ]), busy: true });
        expect(screen.getByText('log.txt')).toBeInTheDocument();
        expect(screen.getByTestId('entity-label')).toHaveTextContent('Telegram·chat');
        // The live turn reads through the shared transcript's working line.
        expect(screen.getByRole('status')).toHaveTextContent('projects.transcript.verb_working');
        expect(within(screen.getByRole('status')).getByRole('progressbar')).toBeInTheDocument();
        // An error reads like a thread's: the same error block, no own actions row.
        expect(screen.getByText('Connection failed')).toBeInTheDocument();
        expect(composer).toHaveBeenLastCalledWith(expect.objectContaining({ draftKey: 'coordinator', streaming: true, placeholder: 'conversation.queuePlaceholder' }));
    });

    it('keeps thread opening, suggestions, folded reports and their persisted visibility', async () => {
        const p = props([
            event('thread_started', '', { payload: JSON.stringify({ thread_ids: ['t'] }) }),
            event('suggestions', '', { id: 'suggest', payload: JSON.stringify({ suggestions: [{ title: 'Next task', task: 'Do this' }, { title: 'Other task', task: 'Then this' }] }) }),
            event('thread_update', 'Report details', { payload: JSON.stringify({ thread_id: 't', title: 'Task report', kind: 'finished', status: 'ready' }) }),
        ]);
        p.threads = new Map([['t', { id: 't', title: 'Live task', status: 'working', commits_ahead: 0 } as Thread]]);
        show(p);
        fireEvent.click(screen.getByRole('button', { name: /Live task/ }));
        expect(p.onOpenThread).toHaveBeenCalledWith('t');
        await act(async () => fireEvent.click(screen.getByRole('button', { name: 'conversation.start: Next task' })));
        expect(p.onCardAction).toHaveBeenCalledWith('suggest', 'start', [0]);
        await act(async () => fireEvent.click(screen.getByRole('button', { name: 'conversation.startAll' })));
        expect(p.onCardAction).toHaveBeenCalledWith('suggest', 'start_all', []);
        expect(screen.queryByText('Report details')).toBeNull();
        fireEvent.click(screen.getByRole('button', { expanded: false }));
        expect(screen.getByText('Report details')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'messageDetail.concise' }));
        expect(screen.queryByText('Task report')).toBeNull();
        expect(screen.getByRole('button', { name: /Live task/ })).toBeInTheDocument();
        expect(screen.getByText('Next task')).toBeInTheDocument();
        expect(localStorage.getItem('tingly-project.conversation.messageDetail')).toBe('concise');
        fireEvent.click(screen.getByRole('button', { name: 'messageDetail.detailed' }));
        expect(screen.getByText('Task report')).toBeInTheDocument();
    });

    it('offers to reopen a resolved thread on a card, and shows it settled once picked', async () => {
        const card = (reopen: Record<string, unknown>) => event('suggestions', '', {
            id: 'reopen', payload: JSON.stringify({
                suggestions: [{ title: 'Drop the dot fresh', task: 'Remove the dot in a new thread.' }],
                reopen: { thread_id: 't', seq: 3, title: 'Fix the title dot', message: 'Add the dot back.', reason: 'Its PR is still open.', ...reopen },
                actions: [
                    { id: 'reopen', style: 'primary', scope: 'card' },
                    { id: 'start', style: 'primary', scope: 'item' },
                    { id: 'dismiss', style: 'default', scope: 'card' },
                ],
            }),
        });
        const p = props([card({})]);
        show(p);
        expect(screen.getByTestId('reopen-row')).toHaveTextContent('Fix the title dot');
        expect(screen.getByText('Add the dot back.')).toBeInTheDocument();
        expect(screen.getByText('Its PR is still open.')).toBeInTheDocument();
        expect(screen.getByRole('button', { name: /conversation\.useNew/ })).toBeInTheDocument();
        await act(async () => fireEvent.click(screen.getByRole('button', { name: /conversation\.reopenAction/ })));
        expect(p.onCardAction).toHaveBeenCalledWith('reopen', 'reopen', []);
        await act(async () => fireEvent.click(screen.getByRole('button', { name: /Use new|conversation\.useNew/ })));
        expect(p.onCardAction).toHaveBeenCalledWith('reopen', 'start', [0]);

        cleanup();
        show(props([card({ done: true })]));
        expect(screen.getByText('conversation.reopened')).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: /Reopen|conversation\.reopenAction/ })).toBeNull();
        expect(screen.queryByRole('button', { name: 'conversation.dismiss' })).toBeNull();
    });

    it('lets a decision card be answered in the user\'s own words, and keeps those words after', async () => {
        const options = [{ label: 'Merge now' }, { label: 'Wait for review' }];
        const open = props([event('decision', 'Merge?', { id: 'dec', payload: JSON.stringify({ question: 'Merge?', options, recommended: 1 }) })]);
        const view = show(open);
        fireEvent.click(screen.getByRole('button', { name: 'conversation.customOption' }));
        const box = screen.getByRole('textbox', { name: 'conversation.customPlaceholder' });
        expect(screen.getByRole('button', { name: 'conversation.customSend' })).toBeDisabled();
        fireEvent.change(box, { target: { value: '  Merge after the tests pass  ' } });
        await act(async () => fireEvent.click(screen.getByRole('button', { name: 'conversation.customSend' })));
        expect(open.onChooseDecision).toHaveBeenCalledWith('dec', -1, 'Merge after the tests pass');
        view.unmount();

        show(props([event('decision', 'Merge?', { id: 'dec', payload: JSON.stringify({ question: 'Merge?', options, recommended: 1, custom: 'Merge after the tests pass' }) })]));
        expect(screen.getByText('Merge after the tests pass')).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: 'conversation.customOption' })).toBeNull();
        expect(screen.queryAllByRole('button', { name: 'conversation.choose' })).toHaveLength(0);
    });

    it('cancels the custom answer without sending anything', () => {
        const open = props([event('decision', 'Merge?', { id: 'dec', payload: JSON.stringify({ question: 'Merge?', options: [{ label: 'a' }, { label: 'b' }], recommended: 0 }) })]);
        show(open);
        fireEvent.click(screen.getByRole('button', { name: 'conversation.customOption' }));
        fireEvent.click(screen.getByRole('button', { name: 'conversation.customCancel' }));
        expect(screen.getByRole('button', { name: 'conversation.customOption' })).toBeInTheDocument();
        expect(open.onChooseDecision).not.toHaveBeenCalled();
    });

    it('offers a decision card once and keeps the pick after it is answered', async () => {
        const options = [{ label: 'Merge now', consequence: 'main gets it' }, { label: 'Wait for review' }];
        const open = props([event('decision', 'Merge?', { id: 'dec', payload: JSON.stringify({ question: 'Merge?', options, recommended: 1, reason: 'Cannot be undone' }) })]);
        const view = show(open);
        expect(screen.getByText('Merge?')).toBeInTheDocument();
        expect(screen.getByText('conversation.recommended')).toBeInTheDocument();
        await act(async () => fireEvent.click(screen.getAllByRole('button', { name: 'conversation.choose' })[1]));
        expect(open.onChooseDecision).toHaveBeenCalledWith('dec', 1);
        view.unmount();

        show(props([event('decision', 'Merge?', { id: 'dec', payload: JSON.stringify({ question: 'Merge?', options, recommended: 1, chosen: 1 }) })]));
        expect(screen.queryByRole('button', { name: 'conversation.choose' })).toBeNull();
        expect(screen.getByLabelText('conversation.chosen')).toBeInTheDocument();
    });

    it("marks an auto answer as the coordinator's, not the user's pick", () => {
        const options = [{ label: 'Merge now' }, { label: 'Wait for review' }];
        show(props([
            event('decision', 'Merge?', { id: 'dec', payload: JSON.stringify({ question: 'Merge?', options, recommended: 0, chosen: 0, auto: true }) }),
            event('user', 'Merge now', { id: 'ans', payload: JSON.stringify({ answer: { card: 'dec', question: 'Merge?', auto: true } }) }),
        ]));
        expect(screen.getByLabelText('conversation.autoAnswered')).toBeInTheDocument();
        expect(screen.queryByLabelText('conversation.chosen')).toBeNull();
        expect(screen.getByText(/conversation\.autoAnsweredBy/)).toBeInTheDocument();
    });

    it('says which thread and PR a decision card is about, and opens the thread', () => {
        const options = [{ label: 'Merge base and push' }, { label: "I'll handle it" }];
        const card = (extra: object) => event('decision', 'Resolve?', { id: 'dec', payload: JSON.stringify({ question: 'Resolve?', options, recommended: 0, ...extra }) });
        const p = { ...props([card({ thread_id: 't1', thread_seq: 12, thread_title: 'Old title', number: 2728, link_kind: 'pr' })]), threads: new Map([['t1', { id: 't1', seq: 12, title: 'Fix login' } as Thread]]) };
        const view = show(p);
        expect(screen.getByText('conversation.decisionAbout')).toBeInTheDocument();
        expect(screen.getByText('conversation.decisionPR')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: '#12 Fix login' }));
        expect(p.onOpenThread).toHaveBeenCalledWith('t1');
        view.unmount();

        show(props([card({ number: 9 })]));
        expect(screen.getByText('conversation.decisionNumber')).toBeInTheDocument();
        cleanup();
        show(props([card({})]));
        // A card about no single thread says so, instead of leaving the source blank.
        expect(screen.getByText('conversation.decisionWholeProject')).toBeInTheDocument();
    });

    it('puts the card an answer is for in front of the picked option, apart from the user\'s words', () => {
        const answer = (a: object) => event('user', "I'll handle it", { id: `u-${JSON.stringify(a)}`, payload: JSON.stringify({ answer: { card: 'dec', question: 'Resolve?', ...a } }) });
        show({ ...props([answer({ thread_id: 't1', thread_seq: 12, thread_title: 'Fix login', number: 2728, link_kind: 'pr' }), answer({})]), threads: new Map([['t1', { id: 't1', seq: 12, title: 'Fix login' } as Thread]]) });
        const lead = screen.getByText('conversation.decisionAbout #12 Fix login · conversation.decisionPR');
        const pick = screen.getAllByText("I'll handle it")[0];
        // The line sits above the bubble, like an author line; the bubble holds only the user's words.
        const bubble = pick.parentElement!;
        expect(lead.parentElement).toBe(bubble.parentElement);
        expect(bubble).not.toContainElement(lead);
        expect(lead.compareDocumentPosition(pick) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        expect(screen.getByText('conversation.answerTo')).toBeInTheDocument();
    });

    it('leaves composer configuration, send callbacks and empty-state seeds intact', async () => {
        const strip = vi.fn((trailing: React.ReactNode) => <div data-testid="strip"><span>Pills</span>{trailing}</div>);
        const p = { ...props(), disabled: true, model: 'chosen-model', onModelChange: vi.fn(), strip };
        show(p);
        fireEvent.click(screen.getByText('conversation.example1'));
        const configured = composer.mock.lastCall![0];
        expect(configured).toMatchObject({ disabled: true, seed: 'conversation.example1' });
        expect(configured.modelSlot).toBeTruthy();
        // The row above the box is the page's, with the detail controls handed to it; the thread defaults are not here.
        const row = screen.getByTestId('strip');
        expect(row).toHaveTextContent('Pills');
        expect(within(row).getByRole('button', { name: 'messageDetail.concise' })).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: 'projectSettings.threadDefaults' })).not.toBeInTheDocument();
        expect(configured).not.toHaveProperty('allowClear');
        expect(configured.context).toBeUndefined();
        await configured.onSend('Hello', []);
        expect(p.onSend).toHaveBeenCalledWith('Hello', []);
    });

    it('offers the coordinator the send modes, and passes on whether its turn takes a message now', async () => {
        const p = { ...props(), busy: true, insertable: false };
        show(p);
        const configured = composer.mock.calls.at(-1)?.[0] as { sendModes?: boolean; insertable?: boolean; onSend: (text: string, attachments: [], mode?: string) => Promise<boolean> };
        expect(configured).toMatchObject({ sendModes: true, insertable: false });
        await configured.onSend('later', [], 'next_turn');
        expect(p.onSend).toHaveBeenCalledWith('later', [], 'next_turn');
    });

    it('renders the coordinator tool calls as the shared tool rows a thread gets', () => {
        const messages = [
            event('user', 'Start work.'),
            event('tool_use', 'mcp__tingly-projects__start_thread', { request_id: 'call-1', payload: '{"title": "Ship it"}' }),
            event('tool_result', 'started thread 1234', { request_id: 'call-1' }),
            event('assistant', 'Started a thread.'),
        ];
        show(props(messages));
        // The call is a row of its own, named like the thread transcript names it.
        expect(screen.getByText('mcp__tingly-projects__start_thread')).toBeInTheDocument();
        expect(screen.getByText('Started a thread.')).toBeInTheDocument();
        // The result stays a click away, not a second row.
        expect(screen.queryByText('started thread 1234')).not.toBeInTheDocument();
    });

    it('folds a run of coordinator calls into the shared summary line', () => {
        const messages = [
            event('tool_use', 'mcp__tingly-projects__start_thread', { request_id: 'call-1', payload: '{"title": "Ship it"}' }),
            event('tool_result', 'started thread 1234', { request_id: 'call-1' }),
            event('tool_use', 'mcp__tingly-projects__list_threads', { request_id: 'call-2', payload: '{"limit": 5}' }),
            event('tool_result', 'no threads yet', { request_id: 'call-2' }),
        ];
        show(props(messages));
        // One run, folded like a thread's: the summary line stands in for the rows.
        expect(screen.getByText((content) => typeof content === 'string' && content.toLowerCase().includes('projects.transcript.runother'))).toBeInTheDocument();
        expect(screen.queryByText('mcp__tingly-projects__start_thread')).not.toBeInTheDocument();
    });

    it('hides the coordinator tool calls again in concise detail', () => {
        writeLocal('conversation.messageDetail', 'concise');
        const messages = [
            event('tool_use', 'mcp__tingly-projects__start_thread', { request_id: 'call-1', payload: '{"title": "Ship it"}' }),
            event('tool_result', 'started thread 1234', { request_id: 'call-1' }),
            event('assistant', 'Started a thread.'),
        ];
        show(props(messages));
        expect(screen.queryByText('mcp__tingly-projects__start_thread')).not.toBeInTheDocument();
        expect(screen.getByText('Started a thread.')).toBeInTheDocument();
    });

    it('hands the stop request to the composer while a turn runs', () => {
        const onStop = vi.fn().mockResolvedValue(undefined);
        show({ ...props(), busy: true, onStop });
        const configured = composer.mock.lastCall![0];
        expect(configured).toMatchObject({ streaming: true, onStop });
    });
});

describe('a thread asks to show the coordinator reply', () => {
    it('brings the input into view, marks it, and says it was shown', () => {
        const scrolled = vi.fn();
        Element.prototype.scrollIntoView = scrolled;
        const onFocused = vi.fn();
        const input = event('thread_update', 'PR #11 was merged into main.', { payload: JSON.stringify({ thread_id: 't', title: 'Fix login', kind: 'github', status: 'ready' }) });
        const { container } = show({ ...props([input, event('assistant', 'PR #11 landed.')]), focusEventId: input.id, onFocused });
        const row = container.querySelector(`[data-event-id="${input.id}"]`);
        expect(row).not.toBeNull();
        expect(row!.hasAttribute('data-focused')).toBe(true);
        expect(scrolled).toHaveBeenCalled();
        expect(onFocused).toHaveBeenCalledTimes(1);
    });

    it('brings a decision card into view the same way', () => {
        const scrolled = vi.fn();
        Element.prototype.scrollIntoView = scrolled;
        const onFocused = vi.fn();
        const decision = event('decision', 'Merge?', { payload: JSON.stringify({ question: 'Merge?', options: [{ label: 'a' }, { label: 'b' }], recommended: 0 }) });
        const { container } = show({ ...props([decision]), focusEventId: decision.id, onFocused });
        const row = container.querySelector(`[data-event-id="${decision.id}"]`);
        expect(row).not.toBeNull();
        expect(row!.hasAttribute('data-focused')).toBe(true);
        expect(scrolled).toHaveBeenCalled();
        expect(onFocused).toHaveBeenCalledTimes(1);
    });

    it('leaves an input that is not loaded alone', () => {
        const onFocused = vi.fn();
        show({ ...props([event('assistant', 'Hi.')]), focusEventId: 'older', onFocused });
        expect(onFocused).not.toHaveBeenCalled();
    });
});

describe('proposal cards', () => {
    const suggestion = (payload: unknown, id = 'suggest') => event('suggestions', '', { id, payload: JSON.stringify(payload) });

    it('renders the card from its payload, including a service action', async () => {
        const p = props([suggestion({
            title: 'Release checklist', intent: 'Cut 2.4 after the Redis PR.',
            suggestions: [{ title: 'Prepare 2.4', task: 'tag it' }],
            actions: [
                { id: 'start', style: 'primary', scope: 'item' },
                { id: 'dismiss', style: 'default', scope: 'item' },
                { id: 'remember', label: 'Remember this plan', style: 'default', scope: 'card' },
            ],
        })]);
        show(p);
        expect(screen.getByText('Release checklist')).toBeInTheDocument();
        expect(screen.getByText('Cut 2.4 after the Redis PR.')).toBeInTheDocument();
        await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Remember this plan' })));
        expect(p.onCardAction).toHaveBeenCalledWith('suggest', 'remember', []);
    });

    it('names the thread that asked, and says what auto-start did', () => {
        show(props([
            suggestion({ requested_by: 't3', requested_by_seq: 3, suggestions: [{ title: 'Asked', task: 'a' }] }, 'asked'),
            suggestion({ requested_by: 't3', requested_by_seq: 3, auto_start: { started: 1 }, suggestions: [{ title: 'Auto', task: 'a', thread_id: 'n1', seq: 4 }] }, 'auto'),
            suggestion({ requested_by: 't3', requested_by_seq: 3, auto_start: { started: 0, held: 'busy' }, suggestions: [{ title: 'Held', task: 'a' }] }, 'held'),
        ]));
        expect(screen.getAllByText('conversation.askedBy')).toHaveLength(2);
        expect(screen.getByText('conversation.autoStarted')).toBeInTheDocument();
        expect(screen.getByText('conversation.autoHeld.busy')).toBeInTheDocument();
    });

    it('falls back to the built-in actions when the payload names none', () => {
        show(props([suggestion({ suggestions: [{ title: 'A', task: 'a' }, { title: 'B', task: 'b' }] })]));
        expect(screen.getByRole('button', { name: 'conversation.start: A' })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'conversation.dismiss: A' })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'conversation.startAll' })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'conversation.dismissAll' })).toBeInTheDocument();
    });

    it('asks before dismissing a proposal, and leaves a dismissed one out', async () => {
        const p = props([suggestion({ suggestions: [{ title: 'Keep me', task: 'a' }, { title: 'Gone', task: 'b', dismissed: true }] })]);
        show(p);
        expect(screen.queryByText('Gone')).not.toBeInTheDocument();
        await act(async () => fireEvent.click(screen.getByRole('button', { name: 'conversation.dismiss: Keep me' })));
        const dialog = screen.getByRole('dialog');
        expect(within(dialog).getByText('conversation.dismissConfirmTitle')).toBeInTheDocument();
        await act(async () => fireEvent.click(within(dialog).getByRole('button', { name: 'conversation.dismiss' })));
        expect(p.onCardAction).toHaveBeenCalledWith('suggest', 'dismiss', [0]);
    });

    it('dismisses every proposal at once', async () => {
        const p = props([suggestion({ suggestions: [{ title: 'A', task: 'a' }, { title: 'B', task: 'b' }] })]);
        show(p);
        await act(async () => fireEvent.click(screen.getByRole('button', { name: 'conversation.dismissAll' })));
        const dialog = screen.getByRole('dialog');
        await act(async () => fireEvent.click(within(dialog).getByRole('button', { name: 'conversation.dismiss' })));
        expect(p.onCardAction).toHaveBeenCalledWith('suggest', 'dismiss', []);
    });

    it('keeps a superseded proposal viewable, weak and startable', async () => {
        const p = props([suggestion({ suggestions: [{ title: 'Old plan', task: 'a', superseded: true }] })]);
        show(p);
        expect(screen.getByText('conversation.expired')).toBeInTheDocument();
        expect(getComputedStyle(screen.getByTestId('proposal-row-0')).opacity).toBe('0.55');
        await act(async () => fireEvent.click(screen.getByRole('button', { name: 'conversation.start: Old plan' })));
        expect(p.onCardAction).toHaveBeenCalledWith('suggest', 'start', [0]);
    });

    it('names a started proposal by its number before the thread list catches up', async () => {
        const p = props([suggestion({ suggestions: [{ title: 'Prepare 2.4', task: 'tag it', thread_id: 't9', seq: 7 }] })]);
        show(p);
        const row = screen.getByTestId('proposal-row-0');
        // The seq the start response carried is shown right away, without a thread in the map.
        expect(within(row).getByText('#7')).toBeInTheDocument();
        expect(within(row).getByText('Prepare 2.4')).toBeInTheDocument();
        expect(within(row).queryByRole('button', { name: 'conversation.start: Prepare 2.4' })).not.toBeInTheDocument();
        await act(async () => fireEvent.click(within(row).getByRole('button', { name: 'conversation.openThread' })));
        expect(p.onOpenThread).toHaveBeenCalledWith('t9');
    });

    it('reads like a decision card: same card and row metrics', () => {
        const decision = event('decision', '', { id: 'dec', payload: JSON.stringify({ question: 'Q?', options: [{ label: 'One' }], recommended: 0 }) });
        show(props([suggestion({ suggestions: [{ title: 'A', task: 'a' }] }), decision]));
        const card = getComputedStyle(screen.getByTestId('suggestions-card'));
        const decisionCard = getComputedStyle(screen.getByTestId('decision-card'));
        for (const key of ['padding', 'borderRadius'] as const) expect(card[key]).toBe(decisionCard[key]);
        const row = getComputedStyle(screen.getByTestId('proposal-row-0'));
        const option = getComputedStyle(screen.getByTestId('decision-option-0'));
        for (const key of ['padding', 'borderRadius', 'backgroundColor'] as const) expect(row[key]).toBe(option[key]);
    });

    it('has no hover preview, like the approval card: it is live and its rows are buttons', () => {
        show(props([suggestion({ suggestions: [{ title: 'A', task: 'line 1\nline 2\nline 3\nline 4' }] })]));
        expect(screen.getByTestId('suggestions-card').querySelector('[data-hover-preview]')).toBeNull();
    });

    it('wraps the card actions on a narrow card', () => {
        show(props([suggestion({ suggestions: [{ title: 'A', task: 'a' }, { title: 'B', task: 'b' }] })]));
        expect(getComputedStyle(screen.getByTestId('proposal-card-actions')).flexWrap).toBe('wrap');
    });
});

describe('conversation scroll position', () => {
    // jsdom has no layout: give every element a transcript-sized scroller so
    // the "at the bottom" maths behaves, and let a test grow the content.
    const layout = { scrollHeight: 1000, clientHeight: 300 };
    let restoreLayout: (() => void) | null = null;

    beforeEach(() => {
        layout.scrollHeight = 1000;
        layout.clientHeight = 300;
        const proto = HTMLElement.prototype as unknown as Record<string, unknown>;
        const keys = ['scrollHeight', 'clientHeight', 'scrollTop'] as const;
        const saved = new Map<string, PropertyDescriptor | undefined>();
        for (const k of keys) saved.set(k, Object.getOwnPropertyDescriptor(proto, k));
        Object.defineProperty(proto, 'scrollHeight', { configurable: true, get: () => layout.scrollHeight });
        Object.defineProperty(proto, 'clientHeight', { configurable: true, get: () => layout.clientHeight });
        Object.defineProperty(proto, 'scrollTop', { configurable: true, writable: true, value: 0 });
        restoreLayout = () => {
            for (const k of keys) {
                const d = saved.get(k);
                if (d) Object.defineProperty(proto, k, d);
                else delete proto[k];
            }
        };
    });
    afterEach(() => { restoreLayout?.(); restoreLayout = null; });

    it('opens at the latest entry', () => {
        show(props([event('assistant', 'one'), event('user', 'two')]));
        expect(screen.getByTestId('conversation-scroll').scrollTop).toBe(1000);
        expect(screen.queryByRole('button', { name: /conversation.latest/ })).toBeNull();
    });

    it('keeps the position the user scrolled to when the chat is opened again', () => {
        const p = props([event('assistant', 'one'), event('user', 'two')]);
        const first = show(p);
        const scroller = screen.getByTestId('conversation-scroll');
        scroller.scrollTop = 400;
        fireEvent.scroll(scroller);
        // Leaving records the position (the throttled write flushes on unmount).
        first.unmount();
        show(p);
        expect(screen.getByTestId('conversation-scroll').scrollTop).toBe(400);
        expect(screen.getByRole('button', { name: /conversation.latest/ })).toBeInTheDocument();
    });

    it('swaps the jump pill for the loading pill while a read is slow', async () => {
        const p = props([event('assistant', 'one'), event('user', 'two')]);
        const first = show(p);
        const scroller = screen.getByTestId('conversation-scroll');
        scroller.scrollTop = 400;
        fireEvent.scroll(scroller);
        first.unmount();
        const view = show({ ...p, loading: true });
        // Not at once: a fast read never flashes it.
        expect(screen.queryByTestId('loading-pill')).toBeNull();
        expect(screen.getByRole('button', { name: /conversation.latest/ })).toBeInTheDocument();
        await waitFor(() => expect(screen.getByTestId('loading-pill')).toHaveTextContent('conversation.loading'));
        expect(screen.queryByRole('button', { name: /conversation.latest/ })).toBeNull();
        view.rerender(wrap({ ...p, loading: false }));
        expect(screen.queryByTestId('loading-pill')).toBeNull();
        expect(screen.getByRole('button', { name: /conversation.latest/ })).toBeInTheDocument();
    });

    it('follows a new entry when the view is at the bottom', () => {
        const first = event('assistant', 'one', { id: 'a1' });
        const view = show(props([first]));
        expect(screen.getByTestId('conversation-scroll').scrollTop).toBe(1000);
        layout.scrollHeight = 1600;
        view.rerender(wrap(props([first, event('user', 'two', { id: 'u2' })])));
        expect(screen.getByTestId('conversation-scroll').scrollTop).toBe(1600);
    });

    it('leaves a reader who scrolled up where they are when a new entry arrives', () => {
        const view = show(props([event('assistant', 'one', { id: 'a1' })]));
        const scroller = screen.getByTestId('conversation-scroll');
        scroller.scrollTop = 400;
        fireEvent.scroll(scroller);
        layout.scrollHeight = 1600;
        view.rerender(wrap(props([event('assistant', 'one', { id: 'a1' }), event('user', 'two', { id: 'u2' })])));
        expect(screen.getByTestId('conversation-scroll').scrollTop).toBe(400);
    });

    it('returns to the latest when the user sends a message', async () => {
        show(props([event('assistant', 'one', { id: 'a1' })]));
        const scroller = screen.getByTestId('conversation-scroll');
        scroller.scrollTop = 400;
        fireEvent.scroll(scroller);
        const configured = composer.mock.lastCall![0] as { onSend: (text: string, attachments: []) => Promise<boolean> };
        await act(async () => { await configured.onSend('hello', []); });
        expect(screen.getByTestId('conversation-scroll').scrollTop).toBe(1000);
    });

    it('keeps a follower at the bottom when content grows without a new message', () => {
        const triggers: (() => void)[] = [];
        vi.stubGlobal('ResizeObserver', class {
            constructor(cb: ResizeObserverCallback) {
                // useElementWidth reads the entry's width; the scroll hook only needs the signal.
                triggers.push(() => cb([{ contentRect: { width: 0, height: layout.scrollHeight } } as ResizeObserverEntry], this as unknown as ResizeObserver));
            }
            observe() { /* observed */ }
            unobserve() { /* noop */ }
            disconnect() { /* noop */ }
        });
        show(props([event('assistant', 'one', { id: 'a1' })]));
        expect(screen.getByTestId('conversation-scroll').scrollTop).toBe(1000);
        // An image finishes loading, say: the content box grows, no event changes.
        layout.scrollHeight = 1800;
        act(() => triggers.forEach((run) => run()));
        expect(screen.getByTestId('conversation-scroll').scrollTop).toBe(1800);
    });
});

