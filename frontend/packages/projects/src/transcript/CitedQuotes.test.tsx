import {act, cleanup, fireEvent, render, screen} from '@testing-library/react';
import {afterEach, describe, expect, it, vi} from 'vitest';
import Transcript from './Transcript';
import type {ActivityStep, TranscriptBlock, TranscriptEntry} from './model';
import {PREVIEW_OPEN_DELAY} from './HoverPreview';
import {QUOTE_NOTE, citeKey, splitQuote} from './citedQuote';
import {citedIds} from './threadToolPreview';

vi.mock('react-i18next', () => ({useTranslation: () => ({i18n: {language: 'en'}, t: (_key: string, opts: {defaultValue: string} & Record<string, unknown>) => opts.defaultValue.replace(/\{\{(\w+)\}\}/g, (_m, k: string) => String(opts[k]))})}));

afterEach(() => {
    cleanup();
    vi.useRealTimers();
});

const ID = 'cd94625e-1111-2222-3333-444455556666';
const asked: TranscriptEntry = {id: ID, role: 'user', content: 'Yes, merge it once CI passes.', timestamp: '2026-12-12T08:30:00Z', author: 'Web'};

describe('splitQuote', () => {
    it('takes the system’s quote off a message: the text, and each quoted message with its lines and note', () => {
        const msg = 'Go ahead and merge.' + QUOTE_NOTE + "\n> [m:cd94625e] yes\n> merge it\n> [m:0badf00d] Merge\n(the user's pick on the decision card \"Merge?\")";
        expect(splitQuote(msg)).toEqual({
            text: 'Go ahead and merge.',
            quotes: [
                {id: 'cd94625e', text: 'yes\nmerge it'},
                {id: '0badf00d', text: 'Merge', note: "the user's pick on the decision card \"Merge?\""},
            ],
        });
    });

    it('leaves a message without a quote, or with only the note, as it is', () => {
        expect(splitQuote('plain')).toEqual({text: 'plain', quotes: []});
        expect(splitQuote('x' + QUOTE_NOTE)).toEqual({text: 'x' + QUOTE_NOTE, quotes: []});
    });

    it('reads a cited id however the coordinator wrote it', () => {
        expect(['cd94625e', 'm:cd94625e', '[m:cd94625e]', ' cd94625e '].map(citeKey)).toEqual(Array(4).fill('cd94625e'));
    });
});

describe('citedIds', () => {
    it('collects the ids each citing tool carries, once each', () => {
        expect(citedIds('mcp__tingly-projects__message_thread', {thread_id: '#3', message: 'go', cite: ['a1', 'b2']})).toEqual(['a1', 'b2']);
        expect(citedIds('mcp__tingly-projects__stop_thread', {thread_id: '#3', cite: ['a1']})).toEqual(['a1']);
        expect(citedIds('mcp__tingly-projects__propose_threads', {threads: [{task: 'x', cite: ['a1']}, {task: 'y', cite: ['a1', 'c3']}]})).toEqual(['a1', 'c3']);
        expect(citedIds('Bash', {command: 'ls', cite: ['a1']})).toEqual([]);
    });
});

const call = (name: string, input: unknown): ActivityStep => ({type: 'tool', id: name, name, input, result: 'sent; the thread is working on it', isError: false});
const show = (blocks: TranscriptBlock[], cited?: (ids: string[]) => Promise<TranscriptEntry[]>) =>
    render(<Transcript blocks={blocks} working={false} onRespond={vi.fn()} cited={cited}/>);
const flush = () => act(async () => { await Promise.resolve(); await Promise.resolve(); });

describe('a coordinator call that cites the user', () => {
    it('shows the cited message’s text, time and source in the hover preview, not just its id', async () => {
        vi.useFakeTimers();
        const cited = vi.fn(async () => [asked]);
        show([{type: 'activity', steps: [call('mcp__tingly-projects__message_thread', {thread_id: '#3', message: 'Merge when green.', cite: ['cd94625e']})]}], cited);
        fireEvent.pointerEnter(screen.getByRole('button', {name: /message_thread/}), {pointerType: 'mouse'});
        act(() => { vi.advanceTimersByTime(PREVIEW_OPEN_DELAY + 10); });
        await flush();
        const tip = screen.getByRole('tooltip');
        expect(cited).toHaveBeenCalledWith(['cd94625e']);
        expect(tip).toHaveTextContent('Merge when green.');
        expect(tip).toHaveTextContent('Yes, merge it once CI passes.');
        expect(tip).toHaveTextContent('m:cd94625e');
        expect(tip).toHaveTextContent('Web');
    });

    it('shows the quotes in the opened row, and says when an id is not the user’s', async () => {
        show([{type: 'activity', steps: [call('mcp__tingly-projects__start_thread', {title: 'Merge', task: 'Merge it.', cite: ['cd94625e', 'deadbeef']})]}], async () => [asked]);
        fireEvent.click(screen.getByRole('button', {name: /start_thread/}));
        await flush();
        const quotes = document.querySelectorAll('[data-cited]');
        expect(quotes).toHaveLength(2);
        expect(quotes[0]).toHaveTextContent('Yes, merge it once CI passes.');
        expect(quotes[1]).toHaveTextContent('m:deadbeef');
        expect(quotes[1]).toHaveTextContent('Not found among the user’s messages');
    });

    it('folds a long quote to its first lines; a click opens it, and hovering shows it whole', async () => {
        const long = {...asked, content: Array.from({length: 8}, (_, i) => `line ${i}`).join('\n')};
        show([{type: 'activity', steps: [call('mcp__tingly-projects__message_thread', {thread_id: '#3', message: 'go', cite: ['cd94625e']})]}], async () => [long]);
        fireEvent.click(screen.getByRole('button', {name: /message_thread/}));
        await flush();
        const body = screen.getByRole('button', {name: /line 0/});
        expect(body).toHaveAttribute('aria-expanded', 'false');
        expect(body).toHaveAttribute('title', long.content);
        fireEvent.click(body);
        expect(body).toHaveAttribute('aria-expanded', 'true');
    });
});

describe('a message to a thread that quotes the user', () => {
    const msg: TranscriptEntry = {role: 'user', author: 'Coordinator', timestamp: '2026-12-12T08:31:00Z', content: 'Merge when green.' + QUOTE_NOTE + '\n> [m:cd94625e] Yes, merge it once CI passes.'};

    it('shows the coordinator’s text with the user’s words as a quote, with their time and source', async () => {
        show([{type: 'user', message: msg}], async () => [asked]);
        await flush();
        expect(screen.queryByText(/quoted by the system/)).toBeNull();
        expect(screen.getByText('Merge when green.')).toBeInTheDocument();
        const quote = document.querySelector('[data-cited="cd94625e"]');
        expect(quote).toHaveTextContent('Yes, merge it once CI passes.');
        expect(quote).toHaveTextContent('Web');
    });

    it('falls back to the words the message itself quotes when the host cannot read them', () => {
        show([{type: 'user', message: msg}]);
        expect(document.querySelector('[data-cited="cd94625e"]')).toHaveTextContent('Yes, merge it once CI passes.');
    });
});
