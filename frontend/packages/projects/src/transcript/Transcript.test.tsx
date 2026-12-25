import {act, cleanup, fireEvent, render, screen, waitFor, within} from '@testing-library/react';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
import type {DraftStorage} from './context';
import {createMemoryDraftStorage} from './context';
import Transcript, {SubagentFocus} from './Transcript';
import type {ActivityStep, TranscriptBlock, TranscriptEntry} from './model';
import {buildTranscript} from './model';
import {noteServerDate, resetServerClock} from '../utils/serverClock';

vi.mock('react-i18next', () => ({useTranslation: () => ({i18n: {language: 'en'}, t: (_key: string, opts: {defaultValue: string; count?: number}) => opts.defaultValue.replace('{{count}}', String(opts.count)).replace('Read 1 files', 'Read 1 file').replace('ran 1 commands', 'ran 1 command').replace('edited 1 files', 'edited 1 file')})}));
// A fresh store per test; within one, it outlives unmounts like the host's does.
let drafts: DraftStorage;
beforeEach(() => {drafts = createMemoryDraftStorage();});
afterEach(cleanup);
const request = (id = 'r1', kind = 'approval_request'): TranscriptBlock => ({type: 'request', message: {
    content: 'Bash', kind, request_id: id, payload: {command: 'first line\nsecond line'}, timestamp: '2026-10-04T00:00:00Z',
}});
const show = (respond: (id: string, approved: boolean, answer: string) => Promise<boolean>, block = request()) =>
    render(<Transcript blocks={[block]} pendingRequestId={block.type === 'request' ? block.message.request_id : undefined} working onRespond={respond} drafts={drafts}/>);

describe('pending requests', () => {
    it('shows the whole command being approved and never resubmits an accepted decision while polling catches up', async () => {
        let finish!: (accepted: boolean) => void;
        const respond = vi.fn(() => new Promise<boolean>((resolve) => {finish = resolve;}));
        show(respond);
        expect(screen.getByText(/second line/)).toBeInTheDocument();
        const allow = screen.getByRole('button', {name: 'Allow'});
        fireEvent.click(allow);
        fireEvent.click(allow);
        expect(respond).toHaveBeenCalledTimes(1);
        await act(async () => finish(true));
        expect(allow).toBeDisabled();
        expect(screen.getByRole('button', {name: 'Deny'})).toBeDisabled();
        fireEvent.click(allow);
        expect(respond).toHaveBeenCalledTimes(1);
    });

    it('keeps a failed question answer, allows retry and restores it after navigation', async () => {
        const respond = vi.fn().mockResolvedValueOnce(false).mockResolvedValueOnce(true);
        const view = show(respond, request('question', 'ask_request'));
        const answer = screen.getByRole('textbox', {name: 'Your answer'});
        expect(screen.getByRole('button', {name: 'Answer'})).toBeDisabled();
        expect(answer).not.toHaveFocus();
        fireEvent.change(answer, {target: {value: 'Keep this answer'}});
        await act(async () => fireEvent.keyDown(answer, {key: 'Enter', ctrlKey: true}));
        expect(answer).toHaveValue('Keep this answer');
        expect(screen.getByRole('alert')).toHaveTextContent('try again');
        view.unmount();
        show(respond, request('question', 'ask_request'));
        expect(screen.getByRole('textbox', {name: 'Your answer'})).toHaveValue('Keep this answer');
        await act(async () => fireEvent.click(screen.getByRole('button', {name: 'Answer'})));
        // With no structured questions, the summary stands in as the question.
        expect(respond).toHaveBeenLastCalledWith('question', true, '', undefined, {Bash: 'Keep this answer'});
        expect(drafts.read('questionDraft:question', (saved) => saved)).toMatchObject({status: 'accepted'});
    });

    const ask = (questions: unknown[]): TranscriptBlock => ({type: 'request', message: {
        content: 'Which database?', kind: 'ask_request', request_id: 'q', payload: {questions}, timestamp: '2026-10-04T00:00:00Z',
    }});
    const db = {question: 'Which database?', header: 'DB', options: [
        {label: 'Postgres (Recommended)', description: 'Matches production'}, {label: 'SQLite'},
    ]};

    it('answers a single choice with one click on an option, marking the suggested one', async () => {
        const respond = vi.fn().mockResolvedValue(true);
        show(respond, ask([db]));
        const postgres = screen.getByRole('radio', {name: /Postgres/});
        expect(within(postgres).getByText('Recommended')).toBeInTheDocument();
        expect(within(postgres).queryByText(/\(Recommended\)/)).toBeNull();
        expect(screen.getByText('Matches production')).toBeInTheDocument();
        await act(async () => fireEvent.click(postgres));
        expect(respond).toHaveBeenCalledWith('q', true, '', undefined, {'Which database?': 'Postgres (Recommended)'});
        expect(postgres).toHaveAttribute('aria-checked', 'true');
        expect(screen.getByRole('radio', {name: /SQLite/})).toBeDisabled();
    });

    it('waits for every question, joins several picks and lets typed words stand in', async () => {
        const respond = vi.fn().mockResolvedValue(true);
        show(respond, ask([db, {question: 'Which checks?', multiSelect: true, options: [{label: 'Lint'}, {label: 'Tests'}]}]));
        const send = screen.getByRole('button', {name: 'Answer'});
        fireEvent.click(screen.getByRole('radio', {name: /SQLite/}));
        expect(respond).not.toHaveBeenCalled();
        expect(send).toBeDisabled();
        fireEvent.click(screen.getByRole('checkbox', {name: /Lint/}));
        fireEvent.click(screen.getByRole('checkbox', {name: /Tests/}));
        const [own] = screen.getAllByRole('textbox', {name: 'Or answer in your own words'});
        fireEvent.change(own, {target: {value: 'DuckDB'}});
        expect(screen.getByRole('radio', {name: /SQLite/})).toHaveAttribute('aria-checked', 'false');
        await act(async () => fireEvent.click(send));
        expect(respond).toHaveBeenCalledWith('q', true, '', undefined, {'Which database?': 'DuckDB', 'Which checks?': 'Lint, Tests'});
    });

    it('declines with nothing chosen', async () => {
        const respond = vi.fn().mockResolvedValue(true);
        show(respond, ask([db, {question: 'Second?', options: [{label: 'A'}]}]));
        fireEvent.click(screen.getByRole('radio', {name: /SQLite/}));
        await act(async () => fireEvent.click(screen.getByRole('button', {name: 'Decline'})));
        expect(respond).toHaveBeenCalledWith('q', false, '', undefined, {});
    });

    it('does not carry a submitted decision into a new request in the same transcript slot', async () => {
        const respond = vi.fn().mockResolvedValue(true);
        const view = show(respond);
        await act(async () => fireEvent.click(screen.getByRole('button', {name: 'Allow'})));
        view.rerender(<Transcript blocks={[request('r2')]} pendingRequestId="r2" working onRespond={respond} drafts={drafts}/>);
        expect(screen.getByRole('button', {name: 'Allow'})).toBeEnabled();
    });
});


it('retains a pending and accepted decision when navigating away and back before the transcript updates', async () => {
    let finish!: (accepted: boolean) => void;
    const respond = vi.fn(() => new Promise<boolean>((resolve) => {finish = resolve;}));
    const first = show(respond);
    fireEvent.click(screen.getByRole('button', {name: 'Allow'}));
    first.unmount();
    show(respond);
    expect(screen.getByRole('button', {name: 'Allow'})).toBeDisabled();
    await act(async () => finish(true));
    expect(screen.getByRole('button', {name: 'Allow'})).toBeDisabled();
    expect(screen.getByRole('status')).toHaveTextContent('Response sent');
    expect(respond).toHaveBeenCalledOnce();
});

const msg = (m: Partial<TranscriptEntry>): TranscriptEntry => ({content: '', timestamp: '2026-10-04T00:00:00Z', ...m});
const respondNever = () => Promise.resolve(true);
const renderEntries = (entries: TranscriptEntry[], opts: {pending?: string; working?: boolean; expandAll?: boolean; detail?: 'detailed' | 'concise'} = {}) =>
    render(<Transcript detail={opts.detail} blocks={buildTranscript(entries)} pendingRequestId={opts.pending} working={opts.working ?? false} expandAll={opts.expandAll} onRespond={respondNever} drafts={drafts}/>);

describe('approval card', () => {
    it('shows the command, not the raw input, with the input behind Details', () => {
        renderEntries([
            msg({kind: 'tool_use', content: 'Bash', request_id: 't1', payload: {command: 'go test ./...', description: 'Run the tests'}}),
            msg({kind: 'approval_request', content: 'Bash', request_id: 'r1', payload: {command: 'go test ./...', description: 'Run the tests'}}),
        ], {pending: 'r1', working: true});
        const card = document.querySelector<HTMLElement>('[data-request-id="r1"]')!;
        expect(within(card).getByText('go test ./...')).toHaveAttribute('data-subject', 'command');
        expect(within(card).queryByText(/"description"/)).not.toBeInTheDocument();
        fireEvent.click(within(card).getByRole('button', {name: 'Details'}));
        expect(within(card).getByText(/"description": "Run the tests"/)).toBeInTheDocument();
        // The call it gates says nothing yet: the card is the call to action.
        expect(document.querySelector('[data-call-ids="t1"] [data-outcome]')).toBeNull();
    });

    it('names the file for an edit and the page for a fetch', () => {
        renderEntries([msg({kind: 'approval_request', content: 'Write', request_id: 'r1', payload: {file_path: '/repo/a.go', content: 'package a'}})], {pending: 'r1', working: true});
        expect(screen.getByText('/repo/a.go')).toHaveAttribute('data-subject', 'path');
        expect(screen.queryByText(/package a/)).not.toBeInTheDocument();
        cleanup();
        renderEntries([msg({kind: 'approval_request', content: 'WebFetch', request_id: 'r2', payload: {url: 'https://x.y/doc', prompt: 'read'}})], {pending: 'r2', working: true});
        expect(screen.getByText('https://x.y/doc')).toHaveAttribute('data-subject', 'url');
    });
});

describe('settled requests', () => {
    it('become a tag on the call they gated instead of a second line', () => {
        renderEntries([
            msg({kind: 'tool_use', content: 'Bash', request_id: 't1', payload: {command: 'make test'}}),
            msg({kind: 'approval_request', content: 'Bash', request_id: 'r1', payload: {command: 'make test'}}),
            msg({kind: 'approval_response', content: 'approved', request_id: 'r1'}),
            msg({kind: 'tool_result', content: 'ok', request_id: 't1'}),
            msg({kind: 'tool_use', content: 'WebFetch', request_id: 't2', payload: {url: 'https://x.y'}}),
            msg({kind: 'approval_request', content: 'WebFetch', request_id: 'r2', payload: {url: 'https://x.y'}}),
            msg({kind: 'approval_response', content: 'denied', request_id: 'r2'}),
            msg({kind: 'tool_result', content: 'denied by user', request_id: 't2', payload: {is_error: true}}),
            msg({kind: 'tool_use', content: 'Edit', request_id: 't3', payload: {file_path: 'a.go'}}),
            msg({kind: 'approval_request', content: 'Edit', request_id: 'r3', payload: {file_path: 'a.go'}}),
        ], {expandAll: true});
        expect(screen.getAllByText('make test')).toHaveLength(1);
        const allowed = document.querySelector<HTMLElement>('[data-call-ids="t1"]')!;
        expect(allowed).toHaveAttribute('data-request-id', 'r1');
        expect(within(allowed).getByText('Allowed')).toBeInTheDocument();
        const denied = document.querySelector<HTMLElement>('[data-call-ids="t2"]')!;
        expect(within(denied).getByText('Denied')).toBeInTheDocument();
        // The denial says why it failed; it isn't marked failed on top.
        expect(within(denied).queryByText('failed')).not.toBeInTheDocument();
        // The turn ended without an answer.
        expect(within(document.querySelector<HTMLElement>('[data-call-ids="t3"]')!).getByText('Not answered')).toBeInTheDocument();
    });

    it('stay one quiet line when no call is theirs, and a question reads with its answer', () => {
        renderEntries([
            msg({kind: 'approval_request', content: 'Bash', request_id: 'r1', payload: {command: 'rm -rf dist'}}),
            msg({kind: 'approval_response', content: 'denied', request_id: 'r1'}),
            msg({kind: 'ask_request', content: 'Which branch?', request_id: 'q1'}),
            msg({kind: 'ask_response', content: 'main', request_id: 'q1'}),
        ]);
        const line = document.querySelector<HTMLElement>('[data-request-id="r1"]')!;
        expect(within(line).getByText('rm -rf dist')).toBeInTheDocument();
        expect(within(line).getByText('Denied')).toBeInTheDocument();
        expect(screen.queryByRole('button', {name: 'Allow'})).not.toBeInTheDocument();
        const question = document.querySelector<HTMLElement>('[data-request-id="q1"]')!;
        expect(question).toHaveTextContent('Which branch?');
        expect(question).toHaveTextContent('↳ main');
    });
});

describe('tool calls', () => {
    const run = [
        msg({role: 'user', content: 'fix it'}),
        msg({kind: 'thinking', content: 'look at main.go'}),
        msg({kind: 'thinking', content: 'then run the tests'}),
        msg({kind: 'tool_use', content: 'Read', request_id: 't1', payload: {file_path: 'main.go'}}),
        msg({kind: 'tool_use', content: 'Bash', request_id: 't2', payload: {command: 'go test ./...'}}),
        msg({kind: 'tool_result', content: 'package main', request_id: 't1'}),
        msg({kind: 'tool_result', content: 'FAIL main_test.go:12', request_id: 't2', payload: {is_error: true}}),
        msg({role: 'assistant', content: 'Found it.'}),
    ];

    it('get one line each, with thinking folded into one Thought line', () => {
        renderEntries(run);
        fireEvent.click(screen.getByRole('button', {name: /Read 1 file, ran 1 command/}));
        expect(screen.getAllByText('Thought')).toHaveLength(1);
        expect(screen.queryByText(/Used \d/)).not.toBeInTheDocument();
        const read = document.querySelector<HTMLElement>('[data-call-ids="t1"]')!;
        expect(read).toHaveTextContent('Readmain.go');
        const bash = document.querySelector<HTMLElement>('[data-call-ids="t2"]')!;
        expect(within(bash).getByText('failed')).toBeInTheDocument();
        expect(within(read).queryByText('failed')).not.toBeInTheDocument();
        expect(screen.queryByText('package main')).not.toBeInTheDocument();
    });

    it('read a clipped call whole when one is opened, and offer it under expand all', async () => {
        const entries = [
            msg({kind: 'tool_use', content: 'Read', request_id: 'r1', payload: {file_path: 'big.go'}}),
            msg({kind: 'tool_result', content: 'first lines', request_id: 'r1', clipped: true}),
        ];
        const whole = vi.fn(() => Promise.resolve());
        const subagents = {steps: () => ({loaded: true as const, more: false}), load: async () => undefined, whole};
        const view = render(<Transcript blocks={buildTranscript(entries)} working={false} onRespond={respondNever} drafts={drafts} subagents={subagents}/>);
        const row = document.querySelector<HTMLElement>('[data-call-ids="r1"]')!;
        expect(whole).not.toHaveBeenCalled();
        fireEvent.click(within(row).getByRole('button'));
        expect(whole).toHaveBeenCalledWith('r1');
        await waitFor(() => expect(within(row).getByRole('button', {name: 'Show all'})).toBeInTheDocument());
        view.unmount();

        // Expand all opens every row at once: nothing is read until asked.
        whole.mockClear();
        render(<Transcript blocks={buildTranscript(entries)} working={false} expandAll onRespond={respondNever} drafts={drafts} subagents={subagents}/>);
        const opened = document.querySelector<HTMLElement>('[data-call-ids="r1"]')!;
        expect(within(opened).getByText('first lines')).toBeInTheDocument();
        expect(whole).not.toHaveBeenCalled();
        fireEvent.click(within(opened).getByRole('button', {name: 'Show all'}));
        expect(whole).toHaveBeenCalledWith('r1');
    });

    it('open to their input and output one at a time', () => {
        renderEntries(run);
        fireEvent.click(screen.getByRole('button', {name: /Read 1 file, ran 1 command/}));
        const bash = document.querySelector<HTMLElement>('[data-call-ids="t2"]')!;
        fireEvent.click(within(bash).getByRole('button'));
        expect(within(bash).getByText(/"command": "go test/)).toBeInTheDocument();
        expect(within(bash).getByText('FAIL main_test.go:12')).toBeInTheDocument();
        expect(screen.queryByText('package main')).not.toBeInTheDocument();
        expect(screen.queryByText('look at main.go')).not.toBeInTheDocument();
    });

    it('all open with expand all, and each still closes on its own', async () => {
        renderEntries(run, {expandAll: true});
        expect(screen.getByText('package main')).toBeInTheDocument();
        expect(screen.getByText('FAIL main_test.go:12')).toBeInTheDocument();
        expect(screen.getByText('look at main.go')).toBeInTheDocument();
        expect(screen.getByText('then run the tests')).toBeInTheDocument();
        fireEvent.click(within(document.querySelector<HTMLElement>('[data-call-ids="t1"]')!).getAllByRole('button')[0]);
        await waitFor(() => expect(screen.queryByText('package main')).not.toBeInTheDocument());
        expect(screen.getByText('FAIL main_test.go:12')).toBeInTheDocument();
    });

    it('carry the live spinner on the last line while the turn runs', () => {
        renderEntries(run.slice(0, 5), {working: true});
        const bash = document.querySelector<HTMLElement>('[data-call-ids="t2"]')!;
        expect(bash.querySelector('.MuiCircularProgress-root')).not.toBeNull();
        expect(document.querySelector('[data-call-ids="t1"] .MuiCircularProgress-root')).toBeNull();
        expect(screen.getByRole('status')).toHaveTextContent('Running a command');
    });
});

describe('working line', () => {
    afterEach(() => {
        vi.useRealTimers();
        resetServerClock();
    });

    it('counts from the ask on the server clock when the browser clock is ahead of it', () => {
        // The server stamped the ask at 00:00:00 by its own clock, which runs
        // 3m behind the browser's: a follow-up must not open at "Thinking 3m".
        vi.useFakeTimers({now: Date.parse('2026-10-04T00:03:02Z'), toFake: ['Date', 'setInterval', 'clearInterval']});
        noteServerDate('Sun, 04 Oct 2026 00:00:00 GMT');
        renderEntries([msg({role: 'user', content: 'and then?', timestamp: '2026-10-04T00:00:00Z'})], {working: true});
        expect(screen.getByRole('status')).not.toHaveTextContent('3m');
        expect(screen.getByRole('status')).toHaveTextContent(/[0-3]s$/);
    });

    it('names what the turn does and how long it has run since the ask', () => {
        vi.useFakeTimers({now: Date.parse('2026-10-04T00:01:05Z'), toFake: ['Date', 'setInterval', 'clearInterval']});
        renderEntries([
            msg({role: 'user', content: 'fix it', timestamp: '2026-10-04T00:00:00Z'}),
            msg({kind: 'tool_use', content: 'Edit', request_id: 't1', payload: {file_path: 'a.go'}, timestamp: '2026-10-04T00:00:30Z'}),
        ], {working: true});
        const line = screen.getByRole('status');
        expect(line).toHaveTextContent('Editing');
        expect(line).toHaveTextContent('1m 5s');
    });

    it('hides lifecycle lines in concise mode for live turns, waiting requests and background tasks', () => {
        renderEntries([msg({role: 'user', content: 'go', timestamp: '2026-10-04T00:00:00Z'})], {working: true, detail: 'concise'});
        expect(document.querySelector('[data-working]')).toBeNull();
        cleanup();
        renderEntries([msg({kind: 'approval_request', content: 'Bash', request_id: 'r1', payload: {command: 'ls'}})], {pending: 'r1', working: true, detail: 'concise'});
        expect(document.querySelector('[data-working]')).toBeNull();
        expect(screen.getByRole('button', {name: 'Allow'})).toBeInTheDocument();
        cleanup();
        render(<Transcript blocks={buildTranscript([msg({role: 'assistant', content: 'done'})])} working={false} backgroundTasks={2} detail="concise" onRespond={respondNever} drafts={drafts}/>);
        expect(document.querySelector('[data-working]')).toBeNull();
        expect(screen.getByText('done')).toBeInTheDocument();
    });

    it('gives way to the card a request waits on', () => {
        renderEntries([msg({kind: 'approval_request', content: 'Bash', request_id: 'r1', payload: {command: 'ls'}})], {pending: 'r1', working: true});
        expect(document.querySelector('[data-working]')).toBeNull();
    });
});

describe('a message sent into the running turn', () => {
    it('says it is read next step and offers stopping the turn while it looks unread', () => {
        const onStopPending = vi.fn();
        render(<Transcript blocks={buildTranscript([msg({role: 'user', content: 'and then?', pending: true})])} working onRespond={respondNever} drafts={drafts} onStopPending={onStopPending}/>);
        expect(screen.getByText('In the current turn — read at its next step (cannot be withdrawn)')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', {name: 'Send now'}));
        expect(onStopPending).toHaveBeenCalledTimes(1);
    });

    it('offers no action when the host does not (the coordinator)', () => {
        renderEntries([msg({role: 'user', content: 'and then?', pending: true})]);
        expect(screen.queryByRole('button', {name: 'Send now'})).not.toBeInTheDocument();
    });
});

describe('new since last visit', () => {
    const entries = [
        msg({role: 'user', content: 'start', timestamp: '2026-10-04T00:00:00Z'}),
        msg({role: 'assistant', content: 'seen reply', timestamp: '2026-10-04T00:01:00Z'}),
        msg({role: 'assistant', content: 'unseen reply', timestamp: '2026-10-04T00:05:00Z'}),
    ];
    const at = (newSince?: string) => render(<Transcript blocks={buildTranscript(entries)} working={false} onRespond={respondNever} drafts={drafts} newSince={newSince}/>);

    it('draws the divider right above the first unseen message', () => {
        at('2026-10-04T00:02:00Z');
        const divider = screen.getByText('New').closest('[role="separator"]') as HTMLElement;
        expect(divider.compareDocumentPosition(screen.getByText('seen reply')) & Node.DOCUMENT_POSITION_PRECEDING).toBeTruthy();
        expect(divider.compareDocumentPosition(screen.getByText('unseen reply')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    });

    it('draws none on a first visit or when nothing is new', () => {
        at(undefined);
        expect(screen.queryByText('New')).toBeNull();
        cleanup();
        at('2026-10-04T00:05:00Z');
        expect(screen.queryByText('New')).toBeNull();
    });
});

describe('host extensions', () => {
    it('offers to remember an approval only when the host labels it', async () => {
        const respond = vi.fn().mockResolvedValue(true);
        const view = show(respond);
        expect(screen.getAllByRole('button')).toHaveLength(3); // Allow, Details, Deny
        view.unmount();
        render(<Transcript blocks={[request('r3')]} pendingRequestId="r3" working onRespond={respond} drafts={drafts} rememberLabel={(tool) => `Always allow ${tool}`}/>);
        await act(async () => fireEvent.click(screen.getByRole('button', {name: 'Always allow Bash'})));
        expect(respond).toHaveBeenLastCalledWith('r3', true, '', true);
    });

    it('names who sent a message when the host knows', () => {
        const message = (author?: string): TranscriptBlock => ({type: 'user', message: {role: 'user', content: 'Do it', author, timestamp: '2026-10-04T00:00:00Z'}});
        render(<Transcript blocks={[message('Coordinator'), message()]} working={false} onRespond={vi.fn()} drafts={drafts}/>);
        expect(screen.getAllByText('Coordinator')).toHaveLength(1);
        expect(screen.getAllByText('Do it')).toHaveLength(2);
    });

    it('renders a host-provided message source next to the corresponding user message', () => {
        const entries: TranscriptEntry[] = [
            {role: 'user', content: 'From IM', imSource: {platform: 'telegram', chatId: '42'}, timestamp: '2026-10-04T00:00:00Z'},
            {role: 'user', content: 'From web', timestamp: '2026-10-04T00:00:01Z'},
        ];
        render(<Transcript blocks={buildTranscript(entries)} working={false} onRespond={vi.fn()} messageSource={(m) => m.imSource && <span>From {m.imSource.platform} · {m.imSource.chatId}</span>}/>);
        const im = screen.getByText('From IM').closest('[data-block]')!;
        const web = screen.getByText('From web').closest('[data-block]')!;
        expect(im).toHaveTextContent('From telegram · 42');
        expect(web).not.toHaveTextContent('From telegram');
        // The source shares the footer line with the time and copy action, under the message.
        const footer = im.querySelector('.message-footer')!;
        expect(footer).toHaveTextContent('From telegram · 42');
        expect(footer.querySelector('time.message-stamp')).not.toBeNull();
        expect(footer.querySelector('button[data-copy-state]')).not.toBeNull();
        expect(screen.getByText('From IM').compareDocumentPosition(footer) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    });

    it('puts every message footer (time, copy) under its message, never above', () => {
        const entries: TranscriptEntry[] = [
            {role: 'user', content: 'ask', timestamp: '2026-10-04T00:00:00Z'},
            {role: 'assistant', content: 'reply', timestamp: '2026-10-04T00:00:01Z'},
        ];
        const {container} = render(<Transcript blocks={buildTranscript(entries)} working={false} onRespond={vi.fn()}/>);
        const blocks = [...container.querySelectorAll('[data-block]')];
        expect(blocks).toHaveLength(2);
        for (const block of blocks) {
            const footer = block.querySelector('.message-footer')!;
            expect(footer).not.toBeNull();
            expect(block.lastElementChild).toBe(footer);
            expect(footer.querySelector('time.message-stamp')).not.toBeNull();
            expect(footer.querySelector('button[data-copy-state]')).not.toBeNull();
        }
        // Mirrored: copy at the outer edge, the time reading inward from it.
        const order = (block: Element) => {
            const footer = block.querySelector('.message-footer')!;
            const copy = footer.querySelector('button[data-copy-state]')!;
            const time = footer.querySelector('time.message-stamp')!;
            return copy.compareDocumentPosition(time) & Node.DOCUMENT_POSITION_FOLLOWING ? 'copy-time' : 'time-copy';
        };
        expect(blocks[0].querySelector('.message-footer')).toHaveAttribute('data-align', 'end');
        expect(order(blocks[0])).toBe('time-copy');
        expect(blocks[1].querySelector('.message-footer')).toHaveAttribute('data-align', 'start');
        expect(order(blocks[1])).toBe('copy-time');
    });
});

describe('checklist card', () => {
    const write = (todos: unknown) => buildTranscript([
        {role: 'user', content: 'go', timestamp: '2026-10-04T00:00:00Z'},
        {kind: 'tool_use', content: 'TodoWrite', request_id: 't', payload: {todos}, timestamp: '2026-10-04T00:00:01Z'},
    ]);

    it('pins the progress list, open while work remains', () => {
        render(<Transcript blocks={write([{content: 'Plan', status: 'completed'}, {content: 'Build', activeForm: 'Building', status: 'in_progress'}, {content: 'Ship', status: 'pending'}])} working onRespond={vi.fn()} drafts={drafts}/>);
        expect(screen.getByText('{{done}} of {{total}} done')).toBeInTheDocument();
        expect(screen.getByText('Building')).toBeInTheDocument();
        expect(screen.getByText('Ship')).toBeInTheDocument();
    });

    it('folds once everything is done', () => {
        render(<Transcript blocks={write([{content: 'Plan', status: 'completed'}])} working={false} onRespond={vi.fn()} drafts={drafts}/>);
        expect(screen.getByText('{{done}} of {{total}} done')).toBeInTheDocument();
        expect(screen.queryByText('Plan')).not.toBeInTheDocument();
    });
});

describe('run of calls', () => {
    const call = (id: string, name: string, input: unknown, isError = false): ActivityStep => ({type: 'tool', id, name, input, isError, timestamp: '2026-10-04T00:00:00Z'});
    const run = (...steps: ActivityStep[]): TranscriptBlock => ({type: 'activity', steps});
    const shown = (blocks: TranscriptBlock[], working = false) =>
        render(<Transcript blocks={blocks} working={working} onRespond={vi.fn()} drafts={drafts}/>);
    const calls = [call('a', 'Read', {file_path: '/x/a.ts'}), call('b', 'Read', {file_path: '/x/b.ts'}), call('c', 'Bash', {command: 'go test'}), call('d', 'Edit', {file_path: '/x/a.ts'})];

    it('folds a settled run into one line that says what it did, and opens to the calls', () => {
        shown([run(...calls), {type: 'assistant', message: {content: 'done', timestamp: '2026-10-04T00:01:00Z'}}]);
        const fold = screen.getByRole('button', {name: /Read 2 files, ran 1 command, edited 1 file/});
        expect(screen.queryByText('go test')).not.toBeInTheDocument();
        fireEvent.click(fold);
        expect(screen.getByText('go test')).toBeInTheDocument();
    });

    it('keeps the run in progress open, and shows a failure on the fold', () => {
        const {rerender} = shown([run(...calls)], true);
        expect(screen.getByText('go test')).toBeInTheDocument();
        rerender(<Transcript blocks={[run(call('a', 'Read', {}), call('b', 'Bash', {command: 'make'}, true)), {type: 'assistant', message: {content: 'x', timestamp: '2026-10-04T00:01:00Z'}}]} working={false} onRespond={vi.fn()} drafts={drafts}/>);
        expect(screen.getByText('1 failed')).toBeInTheDocument();
    });

    it('leaves a lone call as its own row', () => {
        shown([run(call('a', 'Bash', {command: 'ls'}))]);
        expect(screen.getByText('ls')).toBeInTheDocument();
    });

    it('opens every fold under expand all', () => {
        render(<Transcript blocks={[run(...calls), {type: 'assistant', message: {content: 'x', timestamp: '2026-10-04T00:01:00Z'}}]} working={false} expandAll onRespond={vi.fn()} drafts={drafts}/>);
        expect(screen.getByText('go test')).toBeInTheDocument();
    });
});

describe('subagent steps read on open', () => {
    const entries = (withSteps: boolean): TranscriptEntry[] => [
        {kind: 'tool_use', content: 'Agent', request_id: 'a1', payload: {description: 'Scan repo'}, timestamp: '2026-10-04T00:00:00Z'},
        ...(withSteps ? [{role: 'assistant', content: 'step two', parent: 'a1', timestamp: '2026-10-04T00:00:01Z'} as TranscriptEntry] : []),
        {kind: 'tool_result', content: 'done', request_id: 'a1', timestamp: '2026-10-04T00:00:02Z'},
    ];

    it('reads the steps the first time the card opens, and offers earlier ones while more exist', async () => {
        const load = vi.fn(() => Promise.resolve());
        const subagents = {steps: () => ({loaded: false} as const), load};
        const view = render(<Transcript blocks={buildTranscript(entries(false))} working={false} onRespond={vi.fn()} drafts={drafts} subagents={subagents}/>);
        expect(load).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', {name: /Scan repo/}));
        await waitFor(() => expect(load).toHaveBeenCalledWith('a1', false));

        const loaded = {steps: () => ({loaded: true, more: true} as const), load};
        view.rerender(<Transcript blocks={buildTranscript(entries(true))} working={false} onRespond={vi.fn()} drafts={drafts} subagents={loaded}/>);
        expect(load).toHaveBeenCalledTimes(1);
        fireEvent.click(screen.getByRole('button', {name: 'Show earlier steps'}));
        expect(load).toHaveBeenLastCalledWith('a1', true);
    });

    it('opens a subagent on its own from its card without folding the card', () => {
        const focus = vi.fn();
        const subagents = {steps: () => ({loaded: true, more: false} as const), load: vi.fn(() => Promise.resolve()), focus};
        render(<Transcript blocks={buildTranscript(entries(true))} working={false} onRespond={vi.fn()} drafts={drafts} subagents={subagents}/>);
        fireEvent.click(screen.getByRole('button', {name: 'Open on its own'}));
        expect(focus).toHaveBeenCalledWith('a1');
        expect(screen.getByRole('button', {name: /Scan repo/})).toHaveAttribute('aria-expanded', 'false');
    });

    it('shows an opened subagent whole and reads its steps, leaving older ones to the host', async () => {
        const load = vi.fn(() => Promise.resolve());
        const block = buildTranscript(entries(true))[0];
        if (block.type !== 'agent') throw new Error('not an agent');
        render(<SubagentFocus block={block} working={false} onRespond={vi.fn()} drafts={drafts} subagents={{steps: () => ({loaded: false} as const), load}}/>);
        await waitFor(() => expect(load).toHaveBeenCalledWith('a1', false));
        expect(screen.getByText('step two')).toBeInTheDocument();
        expect(screen.queryByRole('button', {name: 'Show earlier steps'})).toBeNull();
    });
});



describe('message detail', () => {
    it('hides tool calls/results without mutating paired data or changing message anchors', () => {
        const blocks = buildTranscript([
            msg({role: 'user', content: 'Please check'}),
            msg({kind: 'tool_use', content: 'Bash', request_id: 'call', payload: {command: 'secret-command'}}),
            msg({kind: 'tool_result', content: 'tool-output', request_id: 'call'}),
            msg({role: 'assistant', content: 'Checked.'}),
        ]);
        const original = JSON.stringify(blocks);
        const view = render(<Transcript blocks={blocks} detail="concise" expandAll working={false} onRespond={respondNever}/>);
        expect(screen.getByText('Please check')).toBeInTheDocument();
        expect(screen.getByText('Checked.')).toBeInTheDocument();
        expect(screen.queryByText('Bash')).toBeNull();
        expect(screen.queryByText('tool-output')).toBeNull();
        expect(document.querySelector('[data-block="2"]')).toHaveTextContent('Checked.');
        expect(JSON.stringify(blocks)).toBe(original);
        view.rerender(<Transcript blocks={blocks} detail="detailed" expandAll working={false} onRespond={respondNever}/>);
        expect(screen.getByText('Bash')).toBeInTheDocument();
        expect(screen.getByText('tool-output')).toBeInTheDocument();
    });

    it('hides lifecycle notes and successful commands but preserves errors across mode switches', () => {
        const blocks = buildTranscript([
            msg({role: 'user', content: 'Continue please'}),
            msg({kind: 'system', content: 'Stopped.'}),
            msg({kind: 'thinking', content: 'Internal thought'}),
            msg({kind: 'command', content: '', payload: {name: 'clear', state: 'ok'}}),
            msg({kind: 'command', content: '', payload: {name: 'compact', state: 'failed', reason: 'compaction error'}}),
            msg({kind: 'error', content: 'Connection failed'}),
            msg({role: 'assistant', content: 'Please try again'}),
        ]);
        const original = JSON.stringify(blocks);
        const view = render(<Transcript blocks={blocks} detail="concise" expandAll working onRespond={respondNever}/>);
        expect(screen.getByText('Continue please')).toBeInTheDocument();
        expect(screen.getByText('Please try again')).toBeInTheDocument();
        expect(screen.getByText('Connection failed')).toBeInTheDocument();
        expect(screen.getByText(/Could not compact/)).toBeInTheDocument();
        expect(screen.queryByText('Stopped.')).toBeNull();
        expect(screen.queryByText('Internal thought')).toBeNull();
        expect(screen.queryByText('New session started')).toBeNull();
        expect(document.querySelector('[data-working]')).toBeNull();
        expect(JSON.stringify(blocks)).toBe(original);
        view.rerender(<Transcript blocks={blocks} detail="detailed" expandAll working onRespond={respondNever}/>);
        expect(screen.getByText('Stopped.')).toBeInTheDocument();
        expect(screen.getByText('Internal thought')).toBeInTheDocument();
        expect(screen.getByText('New session started')).toBeInTheDocument();
        expect(document.querySelector('[data-working]')).not.toBeNull();
    });

    it('hides subagent background and lifecycle metadata while keeping its report', () => {
        const blocks: TranscriptBlock[] = [{type: 'agent', call: {type: 'tool', id: 'agent', name: 'Agent', input: {description: 'Check files'}, isError: false}, children: [], task: {status: 'completed', background: true, summary: 'Files checked'}}];
        const view = render(<Transcript blocks={blocks} detail="concise" expandAll working={false} onRespond={respondNever}/>);
        expect(screen.getByText('Files checked')).toBeInTheDocument();
        expect(screen.queryByText('background')).toBeNull();
        expect(screen.queryByTitle('done')).toBeNull();
        view.rerender(<Transcript blocks={blocks} detail="detailed" expandAll working={false} onRespond={respondNever}/>);
        expect(screen.getByText('background')).toBeInTheDocument();
        expect(screen.getByTitle('done')).toBeInTheDocument();
    });

    it('keeps permission decisions operable and prevents resubmission across detail switches', async () => {
        const blocks = buildTranscript([
            msg({kind: 'tool_use', content: 'Bash', request_id: 'call', payload: {command: 'go test ./...'}}),
            msg({kind: 'approval_request', content: 'Bash', request_id: 'permission', payload: {command: 'go test ./...'}}),
        ]);
        const respond = vi.fn().mockResolvedValue(true);
        const props = {blocks, pendingRequestId: 'permission', working: true, onRespond: respond, drafts};
        const view = render(<Transcript {...props} detail="concise"/>);
        expect(document.querySelector('[data-call-ids="call"]')).toBeNull();
        expect(screen.getByText('go test ./...')).toBeInTheDocument();
        await act(async () => fireEvent.click(screen.getByRole('button', {name: 'Allow'})));
        expect(respond).toHaveBeenCalledWith('permission', true, '');
        view.rerender(<Transcript {...props} detail="detailed"/>);
        view.rerender(<Transcript {...props} detail="concise"/>);
        expect(screen.getByRole('button', {name: 'Allow'})).toBeDisabled();
        expect(respond).toHaveBeenCalledOnce();
    });

    it('keeps structured questions, answers and decline usable when calls are hidden', async () => {
        const respond = vi.fn().mockResolvedValue(true);
        const blocks = buildTranscript([
            msg({kind: 'tool_use', content: 'AskUserQuestion', request_id: 'call'}),
            msg({kind: 'ask_request', content: 'Choose?', request_id: 'question', payload: {questions: [
                {question: 'Choose?', options: [{label: 'Keep'}, {label: 'Change'}]},
            ]}}),
        ]);
        const view = render(<Transcript blocks={blocks} detail="concise" pendingRequestId="question" working onRespond={respond} drafts={drafts}/>);
        expect(screen.queryByText('AskUserQuestion')).toBeNull();
        await act(async () => fireEvent.click(screen.getByRole('radio', {name: 'Keep'})));
        expect(respond).toHaveBeenCalledWith('question', true, '', undefined, {'Choose?': 'Keep'});
        view.unmount();
        render(<Transcript blocks={[request('decline', 'ask_request')]} detail="concise" pendingRequestId="decline" working onRespond={respond} drafts={drafts}/>);
        await act(async () => fireEvent.click(screen.getByRole('button', {name: 'Decline'})));
        expect(respond).toHaveBeenLastCalledWith('decline', false, '', undefined, {});
    });

    it('retains settled linked decisions rather than losing them with the tool row', () => {
        renderEntries([
            msg({kind: 'tool_use', content: 'Bash', request_id: 'call', payload: {command: 'check'}}),
            msg({kind: 'approval_request', content: 'Bash', request_id: 'decision', payload: {command: 'check'}}),
            msg({kind: 'approval_response', content: 'denied', request_id: 'decision'}),
        ], {detail: 'concise'});
        expect(document.querySelector('[data-call-ids="call"]')).toBeNull();
        expect(document.querySelector('[data-request-id="decision"] [data-outcome="denied"]')).not.toBeNull();
    });

    it('retains subagent report fallbacks and older-step navigation in concise mode', async () => {
        const load = vi.fn().mockResolvedValue(undefined);
        const blocks: TranscriptBlock[] = [{type: 'agent', call: {type: 'tool', id: 'agent', name: 'Agent', input: {prompt: 'hidden prompt'}, isError: false}, children: [], task: {status: 'completed', background: false, summary: 'Finished checking'}}];
        const view = render(<Transcript blocks={blocks} detail="concise" working={false} onRespond={respondNever}
            subagents={{steps: () => ({loaded: true, more: true}), load}}/>);
        const card = document.querySelector<HTMLElement>('[data-call-ids="agent"]')!;
        expect(card).toBeInTheDocument();
        fireEvent.click(within(card).getByRole('button', {expanded: false}));
        expect(screen.getByText('hidden prompt')).toBeInTheDocument();
        expect(screen.getByText('Finished checking')).toBeInTheDocument();
        await act(async () => fireEvent.click(screen.getByRole('button', {name: 'Show earlier steps'})));
        expect(load).toHaveBeenCalledWith('agent', true);
        view.rerender(<Transcript blocks={blocks} detail="detailed" working={false} onRespond={respondNever}/>);
        view.rerender(<Transcript blocks={blocks} detail="concise" working={false} onRespond={respondNever}/>);
        expect(screen.getByText('Finished checking')).toBeInTheDocument();
        fireEvent.click(within(card).getByRole('button', {expanded: true}));
        await waitFor(() => expect(screen.queryByText('Finished checking')).not.toBeInTheDocument());
    });

    it('keeps the subagent card and exposes its nested request in concise mode', async () => {
        const respond = vi.fn().mockResolvedValue(true);
        const blocks: TranscriptBlock[] = [{type: 'agent', call: {type: 'tool', id: 'agent', name: 'Agent', input: undefined, isError: false}, children: [request('nested')]}];
        const load = vi.fn().mockResolvedValue(undefined);
        render(<Transcript blocks={blocks} detail="concise" pendingRequestId="nested" working onRespond={respond} drafts={drafts}
            subagents={{steps: () => ({loaded: false}), load}}/>);
        expect(document.querySelector('[data-call-ids="agent"]')).toBeInTheDocument();
        await waitFor(() => expect(load).toHaveBeenCalledWith('agent', false));
        await act(async () => fireEvent.click(screen.getByRole('button', {name: 'Deny'})));
        expect(respond).toHaveBeenCalledWith('nested', false, '');
    });
});


it('shows the current group and lets the reader revisit earlier groups', () => {
    const entries = [
        {kind: 'tool_use', content: 'TaskCreate', request_id: 'a', payload: {subject: 'Earlier'}, timestamp: '2026-10-04T00:00:01Z'},
        {kind: 'tool_result', content: 'Task #1 created successfully: Earlier', request_id: 'a', timestamp: '2026-10-04T00:00:02Z'},
        {kind: 'tool_use', content: 'TaskUpdate', request_id: 'b', payload: {taskId: '1', status: 'completed'}, timestamp: '2026-10-04T00:00:03Z'},
        {kind: 'tool_result', content: 'Updated task #1', request_id: 'b', timestamp: '2026-10-04T00:00:04Z'},
        {kind: 'tool_use', content: 'TaskCreate', request_id: 'c', payload: {subject: 'Current'}, timestamp: '2026-10-04T00:00:05Z'},
        {kind: 'tool_result', content: 'Task #2 created successfully: Current', request_id: 'c', timestamp: '2026-10-04T00:00:06Z'},
    ];
    const {container} = render(<Transcript blocks={buildTranscript(entries)} working onRespond={respondNever}/>);
    const card = container.querySelector('[data-checklist]')!;
    expect(within(card as HTMLElement).getByText('Current')).toBeInTheDocument();
    expect(within(card as HTMLElement).queryByText('Earlier')).not.toBeInTheDocument();
    fireEvent.click(within(card as HTMLElement).getByRole('button', {name: /Previous task groups/}));
    const buttons = within(card as HTMLElement).getAllByRole('button');
    fireEvent.click(buttons[2]);
    expect(within(card as HTMLElement).getByText('Earlier')).toBeInTheDocument();
});

describe('streamed entries', () => {
    // What a live turn does: each event rebuilds every block from the events
    // (new objects throughout), one more at the end.
    const entries = (n: number): TranscriptEntry[] => Array.from({length: n}, (_, i) => (
        i % 2 === 0
            ? {id: `u${i}`, role: 'user', content: `question ${i}`, timestamp: `2026-10-04T00:00:${String(i).padStart(2, '0')}Z`}
            : {id: `a${i}`, role: 'assistant', content: `answer ${i}`, timestamp: `2026-10-04T00:00:${String(i).padStart(2, '0')}Z`}
    ));
    const blocks = (n: number) => buildTranscript(JSON.parse(JSON.stringify(entries(n))) as TranscriptEntry[]);

    it('draws only the new row when an event arrives, not the rows that did not change', () => {
        const source = vi.fn(() => null);
        const respond = async () => true;
        const view = render(<Transcript blocks={blocks(6)} working onRespond={respond} drafts={drafts} messageSource={source}/>);
        expect(screen.getByText('answer 5')).toBeInTheDocument();
        // Three user messages, each drawn once.
        expect(source).toHaveBeenCalledTimes(3);
        source.mockClear();
        view.rerender(<Transcript blocks={blocks(7)} working onRespond={respond} drafts={drafts} messageSource={source}/>);
        expect(screen.getByText('question 6')).toBeInTheDocument();
        // Only the new user message is drawn.
        expect(source).toHaveBeenCalledTimes(1);
        expect(source).toHaveBeenCalledWith(expect.objectContaining({id: 'u6'}));
    });

    it('draws a row again when its own content changes', () => {
        const source = vi.fn(() => null);
        const respond = async () => true;
        const view = render(<Transcript blocks={blocks(4)} working onRespond={respond} drafts={drafts} messageSource={source}/>);
        source.mockClear();
        const changed = blocks(4);
        const first = changed[0];
        if (first.type !== 'user') throw new Error('expected a user block');
        changed[0] = {...first, message: {...first.message, content: 'question 0, edited'}};
        view.rerender(<Transcript blocks={changed} working onRespond={respond} drafts={drafts} messageSource={source}/>);
        expect(screen.getByText('question 0, edited')).toBeInTheDocument();
        expect(source).toHaveBeenCalledTimes(1);
    });
});
