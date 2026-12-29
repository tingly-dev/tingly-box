import { cleanup, fireEvent, render } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import MarkdownView from './MarkdownView';
import { ReferenceProvider, type ReferenceHost } from './ReferenceLink';
import { buildIndex } from './references';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }) }));
afterEach(cleanup);

const index = buildIndex({
    threads: [{ id: 'a1b2c3d4-0000-4000-8000-000000000001', seq: 3, title: 'Fix login' }],
    repos: ['acme/app'],
    links: [{ repo: 'acme/app', number: 2994, kind: 'pr', url: 'https://github.com/acme/app/pull/2994' }],
});

const view = (text: string, host: Partial<ReferenceHost> = {}, safe = false) => {
    const value: ReferenceHost = { index, openThread: vi.fn(), threadHref: (id) => `/project/p?thread=${id}`, ...host };
    const ui = (t: string) => <ReferenceProvider value={value}><MarkdownView content={t} safe={safe} /></ReferenceProvider>;
    const r = render(ui(text));
    return { ...r, value, rerenderText: (t: string) => r.rerender(ui(t)) };
};
const links = (c: HTMLElement) => [...c.querySelectorAll('a')].map((a) => [a.textContent, a.getAttribute('href')]);

describe('references in a message', () => {
    it('links PRs, issues, threads and GitHub URLs', () => {
        const { container } = view('PR #12 and acme/docs#4, see [#3 Fix login], thread #3, (#2994), https://github.com/acme/app/pull/12 and https://github.com/acme/docs/issues/4');
        expect(links(container)).toEqual([
            ['PR #12', 'https://github.com/acme/app/pull/12'],
            ['acme/docs#4', 'https://github.com/acme/docs/issues/4'],
            ['#3 Fix login', '/project/p?thread=a1b2c3d4-0000-4000-8000-000000000001'],
            ['thread #3', '/project/p?thread=a1b2c3d4-0000-4000-8000-000000000001'],
            ['#2994', 'https://github.com/acme/app/pull/2994'],
            ['PR #12', 'https://github.com/acme/app/pull/12'],
            ['acme/docs#4', 'https://github.com/acme/docs/issues/4'],
        ]);
        for (const a of container.querySelectorAll('a[href^="https://"]')) {
            expect(a).toHaveAttribute('target', '_blank');
            expect(a).toHaveAttribute('rel', 'noopener noreferrer');
        }
    });

    it('reads "PR #N" as the PR the same message links to, in its repository', () => {
        const { container } = view('Opened PR **#13**: https://github.com/tingly-dev/tingly-ssh/pull/13, and PR #13 is green.');
        expect(links(container)).toEqual([
            ['#13', 'https://github.com/tingly-dev/tingly-ssh/pull/13'],
            ['tingly-dev/tingly-ssh#13', 'https://github.com/tingly-dev/tingly-ssh/pull/13'],
            ['PR #13', 'https://github.com/tingly-dev/tingly-ssh/pull/13'],
        ]);
    });

    it('leaves a bare #N that is not a recorded PR as text', () => {
        expect(view('see #3 and #12').container.querySelector('a')).toBeNull();
    });

    it('opens a thread in the page, and leaves a modified click to the browser', () => {
        const { container, value } = view('thread #3');
        const a = container.querySelector('a')!;
        fireEvent.click(a, { ctrlKey: true });
        expect(value.openThread).not.toHaveBeenCalled();
        fireEvent.click(a);
        expect(value.openThread).toHaveBeenCalledWith('a1b2c3d4-0000-4000-8000-000000000001');
    });

    it('never links inside code', () => {
        const { container } = view('`PR #12` and\n\n```\nPR #12 thread #3\n```');
        expect(container.querySelector('a')).toBeNull();
        expect(container.textContent).toContain('PR #12 thread #3');
    });

    it('links inside emphasis, lists, headings, quotes and tables', () => {
        const { container } = view('**PR #1**\n\n- PR #2\n- *thread #3*\n\n## PR #4\n\n> PR #5\n\n| a |\n| - |\n| PR #6 |');
        expect(links(container).map(([text]) => text)).toEqual(['PR #1', 'PR #2', 'thread #3', 'PR #4', 'PR #5', 'PR #6']);
    });

    it('keeps an explicit link\'s text, and does not nest a reference in it', () => {
        const { container } = view('[the fix for PR #12](https://github.com/acme/app/pull/12)');
        expect(links(container)).toEqual([['the fix for PR #12', 'https://github.com/acme/app/pull/12']]);
    });

    it('shows a typed <tb-ref> as text', () => {
        const { container } = view('<tb-ref data-type="thread" data-id="x">evil</tb-ref>');
        expect(container.querySelector('a, tb-ref')).toBeNull();
        expect(container.textContent).toContain('<tb-ref');
    });

    it('links as the text streams in', () => {
        const { container, rerenderText } = view('merged PR #');
        expect(container.querySelector('a')).toBeNull();
        rerenderText('merged PR #1');
        expect(links(container)).toEqual([['PR #1', 'https://github.com/acme/app/pull/1']]);
        rerenderText('merged PR #12 and');
        expect(links(container)).toEqual([['PR #12', 'https://github.com/acme/app/pull/12']]);
    });

    it('reads a new index: a thread created after the message links once it is known', () => {
        const { container, rerender } = view('thread #4');
        expect(container.querySelector('a')).toBeNull();
        const next = buildIndex({ threads: [{ id: 'new', seq: 4, title: 'New' }] });
        rerender(<ReferenceProvider value={{ index: next, openThread: vi.fn() }}><MarkdownView content="thread #4" /></ReferenceProvider>);
        expect(container.querySelector('a')).toHaveTextContent('thread #4');
    });

    it('reads no reference in a safe document', () => {
        const { container } = view('PR #12 thread #3 https://github.com/acme/app/pull/12', {}, true);
        expect(links(container)).toEqual([['PR #12', 'https://github.com/acme/app/pull/12']]);
    });

    it('without a page to open threads in, shows them as text', () => {
        const { container } = view('thread #3 PR #12', { openThread: undefined });
        expect(links(container)).toEqual([['PR #12', 'https://github.com/acme/app/pull/12']]);
    });

    it('without a provider, links only what names its repository', () => {
        const { container } = render(<MarkdownView content="PR #12 acme/app#3 thread #3 https://github.com/acme/app/pull/9" />);
        expect(links(container)).toEqual([['acme/app#3', 'https://github.com/acme/app/issues/3'], ['acme/app#9', 'https://github.com/acme/app/pull/9']]);
    });

    it('shows the host\'s card on hover', async () => {
        const { container, findByText } = view('thread #3', { threadCard: () => <span>card for #3</span> });
        fireEvent.mouseOver(container.querySelector('a')!);
        expect(await findByText('card for #3')).toBeInTheDocument();
    });
});

describe('library files in a message', () => {
    const lib = buildIndex({ threads: [], library: 'p1' });
    it('opens a path in text, in a code span or as a link target in the Library', () => {
        const openFile = vi.fn();
        const { container } = view('Saved /r/p1/library/outputs/a.md, see `library/b.txt` and [the chart](/r/p1/library/c.png). Not `src/library/x.ts`.', { index: lib, openFile });
        const files = [...container.querySelectorAll('[data-library-path]')].map((a) => a.getAttribute('data-library-path'));
        expect(files).toEqual(['outputs/a.md', 'b.txt', 'c.png']);
        for (const a of container.querySelectorAll('[data-library-path]')) fireEvent.click(a);
        expect(openFile.mock.calls.map((c) => c[0])).toEqual(['outputs/a.md', 'b.txt', 'c.png']);
    });
    it('links nothing without openFile, or in a safe document', () => {
        expect(view('`library/b.txt` library/a.md', { index: lib }).container.querySelector('[data-library-path]')).toBeNull();
        cleanup();
        expect(view('`library/b.txt` library/a.md', { index: lib, openFile: vi.fn() }, true).container.querySelector('[data-library-path]')).toBeNull();
    });
});
