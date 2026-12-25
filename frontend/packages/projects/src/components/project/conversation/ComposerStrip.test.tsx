import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Thread, ThreadLink } from '../../../client';
import { ComposerStrip, foldStrip } from './ComposerStrip';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

afterEach(() => {
    cleanup();
    localStorage.clear();
});

const thread = (o: Partial<Thread>): Thread => ({
    id: 't', project_id: 'p', title: 'Fix login', task: '', status: 'working', origin: 'user', agent: 'claude-code', seq: 1, cwd: '/work/app',
    commits_ahead: 0, files_changed: 0, uncommitted: false, turns: 0, input_tokens: 0, output_tokens: 0, created_at: '', updated_at: '', ...o,
} as Thread);

describe('ComposerStrip', () => {
    it('leaves where the thread runs to the rail and is not there without a link', () => {
        render(<ComposerStrip thread={thread({ branch: 'tb/fix-login', base_branch: 'main' })} />);
        expect(screen.queryByTestId('composer-strip')).toBeNull();
    });

    it('holds leading pills and the controls in one row', () => {
        const { rerender } = render(<ComposerStrip leading={[<button key="c">Context</button>]} trailing={<button>Concise</button>} />);
        const row = screen.getByTestId('composer-strip');
        for (const name of ['Context', 'Concise']) expect(within(row).getByRole('button', { name })).toBeInTheDocument();
        // With a linked thread the pills come before its links.
        rerender(<ComposerStrip thread={thread({ links: [{ kind: 'pr', repo: 'acme/w', number: 12, url: 'https://github.com/acme/w/pull/12', title: 'Add the tool', role: 'opened', state: 'open', created_at: new Date().toISOString() } as ThreadLink] })}
            leading={[<button key="c">Context</button>]} trailing={<button>Concise</button>} />);
        const context = screen.getByRole('button', { name: 'Context' });
        expect(context.compareDocumentPosition(screen.getByRole('group', { name: 'strip.title' })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    });

    describe('linked issues and PRs', () => {
        const at = (m: number) => new Date(Date.now() - m * 60_000).toISOString();
        const link = (o: Partial<ThreadLink>): ThreadLink => ({
            kind: 'pr', repo: 'acme/w', number: 12, url: 'https://github.com/acme/w/pull/12', title: 'Add the tool',
            role: 'opened', state: 'open', refreshed_at: at(1), attempted_at: at(1), created_at: at(60), ...o,
        } as ThreadLink);
        const controls = <button type="button">detail switch</button>;

        it('shows every issue and PR as a pill beside the controls, each opening it on GitHub', () => {
            const th = thread({ links: [link({ ci: 'failing' }), link({ number: 13, kind: 'issue', url: 'https://github.com/acme/w/issues/13' })] });
            render(<ComposerStrip thread={th} trailing={controls} />);
            const strip = screen.getByTestId('composer-strip');
            expect(within(strip).getByRole('button', { name: 'detail switch' })).toBeInTheDocument();
            const pills = within(within(strip).getByRole('group', { name: 'strip.title' })).getAllByRole('link');
            expect(pills.map((a) => a.getAttribute('data-link-pill'))).toEqual(['pr-12', 'issue-13']);
            expect(pills.map((a) => a.textContent)).toEqual(['#12', '#13']);
            expect(pills[0]).toHaveAttribute('href', 'https://github.com/acme/w/pull/12');
            expect(pills[0]).toHaveAccessibleName(/acme\/w#12 Add the tool/);
            // The failing PR carries the red dot.
            expect(pills[0].querySelectorAll('span[aria-hidden]')).toHaveLength(1);
            expect(pills[1].querySelectorAll('span[aria-hidden]')).toHaveLength(0);
            // No list of lines: the pills are the whole view.
            expect(screen.queryByRole('link', { name: '#12 Add the tool' })).toBeNull();
            expect(screen.queryByRole('button', { name: 'links.refresh' })).toBeNull();
        });

        it('folds the pills behind the count pill and back, shown by default and remembered per browser', () => {
            const th = thread({ links: [link({}), link({ number: 13 })] });
            const { unmount } = render(<ComposerStrip thread={th} />);
            const count = screen.getByRole('button', { name: 'links.titleCount' });
            expect(count).toHaveTextContent('2');
            expect(count).toHaveAttribute('aria-expanded', 'true');
            expect(screen.getAllByRole('link')).toHaveLength(2);
            fireEvent.click(count);
            expect(count).toHaveAttribute('aria-expanded', 'false');
            expect(screen.queryAllByRole('link')).toHaveLength(0);
            unmount();
            render(<ComposerStrip thread={th} />);
            expect(screen.queryAllByRole('link')).toHaveLength(0);
            fireEvent.click(screen.getByRole('button', { name: 'links.titleCount' }));
            expect(screen.getAllByRole('link')).toHaveLength(2);
        });

        it('puts an open PR first, then an open issue, then what finished, and shows every one', () => {
            const th = thread({ links: [
                link({ number: 1, state: 'merged', title: 'Old', created_at: at(10) }),
                link({ number: 2, kind: 'issue', title: 'Bug', url: 'https://github.com/acme/w/issues/2', created_at: at(30) }),
                link({ number: 3, title: 'New PR', created_at: at(90) }),
                link({ number: 4, title: 'Older PR', created_at: at(120) }),
            ] });
            render(<ComposerStrip thread={th} />);
            expect(screen.getAllByRole('link').map((a) => a.textContent)).toEqual(['#3', '#4', '#2', '#1']);
        });

        it('keeps only the controls without a link', () => {
            render(<ComposerStrip thread={thread({})} trailing={controls} />);
            expect(screen.queryByTestId('composer-strip')).toBeNull();
            expect(screen.getByRole('button', { name: 'detail switch' })).toBeInTheDocument();
        });
    });

    describe('what does not fit goes behind ⋯', () => {
        it('folds nothing that fits, then the controls, then the pills from the end, never a pinned one', () => {
            const items = [
                { key: 'count', width: 40, pin: true },
                { key: 'a', width: 50 }, { key: 'b', width: 50 }, { key: 'c', width: 50 },
                { key: 'controls', width: 200, control: true },
            ];
            // 40+150 pills, 3 gaps of 4, 8 before the controls, 200 controls = 410.
            expect([...foldStrip(items, 410, 24)]).toEqual([]);
            expect([...foldStrip(items, 409, 24)]).toEqual(['controls']);
            // Without the controls: 40+150+24 and 4 gaps = 230.
            expect([...foldStrip(items, 230, 24)]).toEqual(['controls']);
            expect([...foldStrip(items, 229, 24)]).toEqual(['controls', 'c']);
            expect([...foldStrip(items, 122, 24)]).toEqual(['controls', 'c', 'b']);
            // However narrow, the pinned count pill stays.
            expect([...foldStrip(items, 10, 24)]).toEqual(['controls', 'c', 'b', 'a']);
        });

        // jsdom has no layout: the row's width and each measured item's width are given here.
        const WIDTHS: Record<string, number> = { count: 50, dots: 24, controls: 200 };
        let room = 0;
        beforeEach(() => {
            vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(function (this: HTMLElement) {
                return this.dataset.testid === 'composer-strip' ? room : 0;
            });
            vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
                const key = this.dataset.measure ?? '';
                const width = WIDTHS[key] ?? (key.startsWith('link-') || key.startsWith('lead-') ? 40 : 0);
                return { width, height: 22, x: 0, y: 0, top: 0, left: 0, right: width, bottom: 22, toJSON: () => ({}) } as DOMRect;
            });
        });
        afterEach(() => vi.restoreAllMocks());

        const at = new Date().toISOString();
        const many = thread({ links: Array.from({ length: 8 }, (_, i) => ({
            kind: 'pr', repo: 'acme/w', number: 10 + i, url: `https://github.com/acme/w/pull/${10 + i}`, title: `PR ${i}`,
            role: 'opened', state: 'open', created_at: at, refreshed_at: at, attempted_at: at,
        } as ThreadLink)) });
        const controls = <button type="button">detail switch</button>;
        const shownPills = () => within(screen.getByRole('group', { name: 'strip.title' })).queryAllByRole('link').map((a) => a.textContent);

        it('shows every pill and the controls where the row is wide', () => {
            // 50 + 8×40 + 8 gaps + 8 + 200 = 610.
            room = 610;
            render(<ComposerStrip thread={many} trailing={controls} />);
            expect(shownPills()).toHaveLength(8);
            expect(screen.getByRole('button', { name: 'detail switch' })).toBeInTheDocument();
            expect(screen.queryByRole('button', { name: 'composer.more' })).toBeNull();
        });

        it('puts the controls behind ⋯ first, keeping the pills while they fit', () => {
            // Pills without the controls: 50 + 320 + 24 + 9 gaps = 430.
            room = 430;
            render(<ComposerStrip thread={many} trailing={controls} />);
            expect(shownPills()).toHaveLength(8);
            expect(screen.queryByRole('button', { name: 'detail switch' })).toBeNull();
            fireEvent.click(screen.getByRole('button', { name: 'composer.more' }));
            const popup = screen.getByRole('presentation');
            expect(within(popup).getByRole('button', { name: 'detail switch' })).toBeInTheDocument();
            expect(within(popup).queryAllByRole('link')).toHaveLength(0);
        });

        it('then folds the last pills into ⋯, where they still open on GitHub, in order', () => {
            // 50 + 3×40 + 24 + 4 gaps = 210: the count and three pills.
            room = 210;
            render(<ComposerStrip thread={many} trailing={controls} />);
            expect(shownPills()).toEqual(['#10', '#11', '#12']);
            fireEvent.click(screen.getByRole('button', { name: 'composer.more' }));
            const popup = screen.getByRole('presentation');
            const folded = within(popup).getAllByRole('link');
            expect(folded.map((a) => a.textContent)).toEqual(['#13', '#14', '#15', '#16', '#17']);
            expect(folded[0]).toHaveAttribute('href', 'https://github.com/acme/w/pull/13');
            expect(within(popup).getByRole('button', { name: 'detail switch' })).toBeInTheDocument();
        });

        it('keeps the count pill folding the pills, which empties the ⋯ of them', () => {
            room = 210;
            render(<ComposerStrip thread={many} trailing={controls} />);
            fireEvent.click(screen.getByRole('button', { name: 'links.titleCount' }));
            expect(shownPills()).toEqual([]);
            // The count and the controls: 50 + 8 + 200 = 258 > 210, so the controls still fold.
            fireEvent.click(screen.getByRole('button', { name: 'composer.more' }));
            const popup = screen.getByRole('presentation');
            expect(within(popup).queryAllByRole('link')).toHaveLength(0);
            expect(within(popup).getByRole('button', { name: 'detail switch' })).toBeInTheDocument();
        });

        it('folds the coordinator pills after the controls, keeping the first', () => {
            // Four 40 px pills and the controls do not fit 150: the controls, then the last two pills, go.
            room = 150;
            render(<ComposerStrip leading={['Coordinator', 'Files', 'Schedules', 'Settings'].map((n) => <button key={n} type="button">{n}</button>)} trailing={controls} />);
            const row = screen.getByTestId('composer-strip');
            expect(within(row).getAllByRole('button').map((b) => b.textContent || b.getAttribute('aria-label'))).toEqual(['Coordinator', 'Files', 'composer.more']);
            fireEvent.click(screen.getByRole('button', { name: 'composer.more' }));
            const popup = screen.getByRole('presentation');
            expect(within(popup).getAllByRole('button').map((b) => b.textContent)).toEqual(['Schedules', 'Settings', 'detail switch']);
        });
    });
});
