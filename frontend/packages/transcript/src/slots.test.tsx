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
