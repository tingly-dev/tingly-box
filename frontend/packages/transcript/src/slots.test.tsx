import {cleanup, fireEvent, render, screen} from '@testing-library/react';
import {afterEach, describe, expect, it, vi} from 'vitest';
import MarkdownView from './MarkdownView';
import {ReferenceProvider} from './ReferenceLink';
import Transcript from './Transcript';
import {buildTranscript, type TranscriptEntry} from './model';
import {emptyIndex} from './references';

vi.mock('react-i18next', () => ({useTranslation: () => ({i18n: {language: 'en'}, t: (key: string, opts?: {defaultValue?: string}) => opts?.defaultValue ?? key})}));
afterEach(cleanup);

const reply = (extra: Partial<TranscriptEntry> = {}): TranscriptEntry =>
    ({role: 'assistant', content: 'Done.', timestamp: '2026-12-31T08:00:00Z', ...extra});

// The host's parts: what each slot draws, and nothing without it.
describe('host slots', () => {
    it('messageAction draws the host button beside copy for a message the host marks', () => {
        const Star = ({target, aliases}: {target: string; aliases?: string[]}) => <button type="button">{`star ${target} ${aliases?.join(',') ?? ''}`}</button>;
        const entries = [reply({id: 'e1', bookmarkable: true, reportIds: ['r1']}), reply({content: 'Other.', timestamp: '2026-12-31T08:00:05Z'})];
        const {rerender} = render(<Transcript blocks={buildTranscript(entries)} working={false} onRespond={vi.fn()} messageAction={Star}/>);
        expect(screen.getAllByRole('button', {name: /^star /}).map((b) => b.textContent)).toEqual(['star e1 r1']);
        rerender(<Transcript blocks={buildTranscript(entries)} working={false} onRespond={vi.fn()}/>);
        expect(screen.queryByRole('button', {name: /^star /})).toBeNull();
    });

    it('linkTarget lets the host open its own links in place; others stay ordinary links', () => {
        const open = vi.fn();
        const linkTarget = (href: string) => (href.startsWith('?p=') ? {open: () => open(href), title: 'Open the page'} : null);
        const {container} = render(
            <ReferenceProvider value={{index: emptyIndex, linkTarget}}>
                <MarkdownView content="See [the cover](?p=deck#cover) and [docs](https://example.com)."/>
            </ReferenceProvider>,
        );
        const own = screen.getByText('the cover');
        expect(own.getAttribute('title')).toBe('Open the page');
        fireEvent.click(own);
        expect(open).toHaveBeenCalledWith('?p=deck#cover');
        const ordinary = screen.getByText('docs');
        expect(ordinary.getAttribute('target')).toBe('_blank');
        expect(container.querySelectorAll('[data-host-link]')).toHaveLength(1);
    });
});

// A message sent into a running turn says where it stands.
describe('delivery', () => {
    const sent = (extra: Partial<TranscriptEntry>): TranscriptEntry => ({role: 'user', content: 'also check mobile', timestamp: '2026-12-31T08:00:00Z', ...extra});
    const view = (entry: TranscriptEntry) => render(<Transcript blocks={buildTranscript([entry])} working onRespond={vi.fn()}/>);

    it.each([
        ['queued', 'Waits for the next turn'],
        ['read', 'Read in this turn'],
        ['failed', 'Didn’t reach the agent'],
    ] as const)('%s reads as one quiet line', (delivery, label) => {
        const {container} = view(sent({delivery}));
        expect(container.querySelector(`[data-delivery="${delivery}"]`)).toHaveTextContent(label);
    });

    it('a pending message without a delivery reads as sent, with the host\'s Send now', () => {
        const stop = vi.fn();
        render(<Transcript blocks={buildTranscript([sent({pending: true})])} working onRespond={vi.fn()} onStopPending={stop}/>);
        fireEvent.click(screen.getByRole('button', {name: 'Send now'}));
        expect(stop).toHaveBeenCalled();
        expect(document.querySelector('[data-delivery="sent"]')).not.toBeNull();
    });

    it('an ordinary message has no delivery line', () => {
        const {container} = view(sent({}));
        expect(container.querySelector('[data-delivery]')).toBeNull();
    });
});

describe('time marks', () => {
    it('a host drawing the record in pieces can leave them out', () => {
        const entries = [reply({timestamp: '2026-12-30T08:00:00Z'}), reply({content: 'Later.', timestamp: '2026-12-31T08:00:00Z'})];
        const {container, rerender} = render(<Transcript blocks={buildTranscript(entries)} working={false} onRespond={vi.fn()}/>);
        expect(container.querySelectorAll('[data-time-divider]').length).toBeGreaterThan(0);
        rerender(<Transcript blocks={buildTranscript(entries)} working={false} onRespond={vi.fn()} timeMarked={false}/>);
        expect(container.querySelectorAll('[data-time-divider]')).toHaveLength(0);
    });
});
