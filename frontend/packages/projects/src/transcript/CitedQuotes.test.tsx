import {act, cleanup, fireEvent, render, screen} from '@testing-library/react';
import {afterEach, describe, expect, it, vi} from 'vitest';
import Transcript from './Transcript';
import type {ActivityStep, TranscriptEntry} from './model';
import {PREVIEW_OPEN_DELAY} from './HoverPreview';
import {QUOTE_NOTE, citeKey, splitQuote} from './citedQuote';
import {citedIds} from './threadToolPreview';

vi.mock('react-i18next', () => ({useTranslation: () => ({i18n: {language: 'en'}, t: (_key: string, opts: {defaultValue: string} & Record<string, unknown>) => opts.defaultValue.replace(/\{\{(\w+)\}\}/g, (_m, k: string) => String(opts[k]))})}));

afterEach(() => {
    cleanup();
    vi.useRealTimers();
});

const ID = 'cd94625e-1111-2222-3333-444455556666';
const asked: TranscriptEntry = {id: ID, role: 'user', content: 'Yes, merge it once CI passes.', timestamp: '2026-12-12T08:30:00Z'};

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
// The conversation as the coordinator's page loads it: the user's message, then the call citing it.
const show = (steps: ActivityStep[]) => render(<Transcript blocks={[{type: 'user', message: asked}, {type: 'activity', steps}]} working={false} onRespond={vi.fn()}/>);

describe('a coordinator call that cites the user', () => {
    it('shows the cited message’s text, time and source in the hover preview, not just its id', () => {
        vi.useFakeTimers();
        show([call('mcp__tingly-projects__message_thread', {thread_id: '#3', message: 'Merge when green.', cite: ['cd94625e']})]);
        fireEvent.pointerEnter(screen.getByRole('button', {name: /message_thread/}), {pointerType: 'mouse'});
        act(() => { vi.advanceTimersByTime(PREVIEW_OPEN_DELAY + 10); });
        const tip = screen.getByRole('tooltip');
        expect(tip).toHaveTextContent('Merge when green.');
        expect(tip).toHaveTextContent('Yes, merge it once CI passes.');
        expect(tip).toHaveTextContent('m:cd94625e');
        expect(tip).toHaveTextContent('Web');
    });

    it('shows the quotes in the opened row; an id not on the page shows as the id alone', () => {
        show([call('mcp__tingly-projects__start_thread', {title: 'Merge', task: 'Merge it.', cite: ['cd94625e', 'deadbeef']})]);
        fireEvent.click(screen.getByRole('button', {name: /start_thread/}));
        const quotes = document.querySelectorAll('[data-cited]');
        expect(quotes).toHaveLength(2);
        expect(quotes[0]).toHaveTextContent('Yes, merge it once CI passes.');
        expect(quotes[1]).toHaveTextContent('m:deadbeef');
    });

    it('folds a long quote to its first lines; a click opens it, and hovering shows it whole', () => {
        const long = Array.from({length: 8}, (_, i) => `line ${i}`).join('\n');
        render(<Transcript blocks={[{type: 'user', message: {...asked, content: long}}, {type: 'activity', steps: [call('mcp__tingly-projects__message_thread', {thread_id: '#3', message: 'go', cite: ['cd94625e']})]}]} working={false} onRespond={vi.fn()}/>);
        fireEvent.click(screen.getByRole('button', {name: /message_thread/}));
        const body = screen.getAllByRole('button', {name: /line 0/}).at(-1)!;
        expect(body).toHaveAttribute('aria-expanded', 'false');
        expect(body).toHaveAttribute('title', long);
        fireEvent.click(body);
        expect(body).toHaveAttribute('aria-expanded', 'true');
    });
});

describe('a message to a thread that quotes the user', () => {
    it('shows the coordinator’s text with the user’s words as a quote, not the raw quote lines', () => {
        const msg: TranscriptEntry = {role: 'user', author: 'Coordinator', timestamp: '2026-12-12T08:31:00Z', content: 'Merge when green.' + QUOTE_NOTE + '\n> [m:cd94625e] Yes, merge it once CI passes.'};
        render(<Transcript blocks={[{type: 'user', message: msg}]} working={false} onRespond={vi.fn()}/>);
        expect(screen.queryByText(/quoted by the system/)).toBeNull();
        expect(screen.getByText('Merge when green.')).toBeInTheDocument();
        expect(document.querySelector('[data-cited="cd94625e"]')).toHaveTextContent('Yes, merge it once CI passes.');
    });
});
