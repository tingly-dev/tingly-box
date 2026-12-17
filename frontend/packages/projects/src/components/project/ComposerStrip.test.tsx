import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Thread, ThreadLink } from '../../client';
import { ComposerStrip } from './ComposerStrip';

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

    describe('linked issues and PRs', () => {
        const at = (m: number) => new Date(Date.now() - m * 60_000).toISOString();
        const link = (o: Partial<ThreadLink>): ThreadLink => ({
            kind: 'pr', repo: 'acme/w', number: 12, url: 'https://github.com/acme/w/pull/12', title: 'Add the tool',
            role: 'opened', state: 'open', refreshed_at: at(1), attempted_at: at(1), created_at: at(60), ...o,
        } as ThreadLink);

        it('folds to one summary row, remembers it, and lists everything again when opened', () => {
            const th = thread({ links: [link({ ci: 'failing' }), link({ number: 13, kind: 'issue', url: 'https://github.com/acme/w/issues/13' })] });
            const { unmount } = render(<ComposerStrip thread={th} />);
            const strip = screen.getByTestId('composer-strip');
            fireEvent.click(within(strip).getByRole('button', { name: /strip.title/ }));
            expect(within(strip).queryByRole('link', { name: '#12 Add the tool' })).toBeNull();
            expect(within(strip).getByText('2')).toBeInTheDocument();
            expect(within(strip).getByRole('img', { name: 'strip.needsLook' })).toBeInTheDocument();
            unmount();
            render(<ComposerStrip thread={th} />);
            expect(screen.queryByRole('link', { name: '#12 Add the tool' })).toBeNull();
            fireEvent.click(screen.getByRole('button', { name: /strip.title/ }));
            expect(screen.getAllByRole('link')).toHaveLength(2);
        });

        it('lists each link under the title with its title, state and the refresh and details buttons', () => {
            const th = thread({ branch: 'tb/fix', links: [link({ ci: 'passing', merge_state: 'ready' })] });
            render(<ComposerStrip thread={th} />);
            const strip = screen.getByTestId('composer-strip');
            expect(within(strip).getByText('strip.title')).toBeInTheDocument();
            expect(within(strip).getByText('strip.pr')).toBeInTheDocument();
            const a = within(strip).getByRole('link', { name: '#12 Add the tool' });
            expect(a).toHaveAttribute('href', 'https://github.com/acme/w/pull/12');
            expect(within(strip).getByText('links.checksPassing')).toBeInTheDocument();
            expect(within(strip).getByRole('button', { name: 'links.refresh' })).toBeInTheDocument();
            expect(within(strip).getByRole('button', { name: /links\.detailsOf/ })).toHaveAttribute('aria-haspopup', 'dialog');
        });

        it('offers an open PR\'s changes on its line, and nothing of the kind on an issue or a finished PR', () => {
            const th = thread({ branch: 'tb/fix', links: [
                link({ head: 'tb/fix', base: 'main' }),
                link({ number: 13, title: 'Done', state: 'merged', head: 'x', base: 'main' }),
                link({ kind: 'issue', number: 3, title: 'Flaky', url: 'https://github.com/acme/w/issues/3' }),
            ] });
            render(<ComposerStrip thread={th} />);
            expect(screen.getAllByRole('button', { name: /links\.filesOf/ })).toHaveLength(1);
        });

        it('puts an open PR first, then an open issue, then what finished, and lists every one', () => {
            const th = thread({ links: [
                link({ number: 1, state: 'merged', title: 'Old', created_at: at(10) }),
                link({ number: 2, kind: 'issue', title: 'Bug', url: 'https://github.com/acme/w/issues/2', created_at: at(30) }),
                link({ number: 3, title: 'New PR', created_at: at(90) }),
                link({ number: 4, title: 'Older PR', created_at: at(120) }),
            ] });
            render(<ComposerStrip thread={th} />);
            const strip = screen.getByTestId('composer-strip');
            expect(within(strip).getAllByRole('link').map((a) => a.textContent)).toEqual(['#3 New PR', '#4 Older PR', '#2 Bug', '#1 Old']);
        });

        describe('by width', () => {
            // jsdom has no layout: each measured box reports the width its data-measure names.
            let widths: Record<string, number> = {};
            const original = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'clientWidth');
            beforeEach(() => {
                Object.defineProperty(HTMLElement.prototype, 'clientWidth', { configurable: true, get(this: HTMLElement) { return widths[this.dataset.measure ?? ''] ?? 0; } });
            });
            afterEach(() => {
                if (original) Object.defineProperty(HTMLElement.prototype, 'clientWidth', original);
            });
            const th = () => thread({ links: [link({ ci: 'failing' }), link({ number: 13, kind: 'issue', url: 'https://github.com/acme/w/issues/13' })] });
            const controls = <button type="button">detail switch</button>;

            it('shows chips beside the controls when both fit, with the counts and the dot, and they open the list', () => {
                widths = { row: 800, chips: 200, trailing: 300 };
                render(<ComposerStrip thread={th()} trailing={controls} />);
                const strip = screen.getByTestId('composer-strip');
                expect(strip).toHaveAttribute('data-shape', 'chips');
                expect(within(strip).getByRole('button', { name: 'detail switch' })).toBeInTheDocument();
                const all = within(strip).getByRole('button', { name: 'links.titleCount' });
                const open = within(strip).getByRole('button', { name: /strip\.openPrs/ });
                expect(within(open).getByRole('img', { name: 'strip.needsLook' })).toBeInTheDocument();
                // Folded by default: nothing listed yet.
                expect(screen.queryByRole('link')).toBeNull();
                expect(all).toHaveAttribute('aria-expanded', 'false');
                fireEvent.click(all);
                expect(screen.getAllByRole('link').map((a) => a.textContent)).toEqual(['#12 Add the tool', '#13 Add the tool']);
                expect(open).toHaveAttribute('aria-expanded', 'true');
                fireEvent.click(open);
                expect(screen.queryByRole('link')).toBeNull();
                fireEvent.click(open);
                expect(screen.getAllByRole('link')).toHaveLength(2);
            });

            it('counts what the chips say: all links, and only the open PRs', () => {
                widths = { row: 800, chips: 200 };
                const t2 = thread({ links: [link({}), link({ number: 2, state: 'merged' }), link({ number: 3, kind: 'issue', url: 'https://github.com/acme/w/issues/3' })] });
                render(<ComposerStrip thread={t2} />);
                const chips = screen.getAllByRole('button').filter((b) => b.hasAttribute('data-strip-chip'));
                expect(chips.map((b) => b.getAttribute('data-strip-chip'))).toEqual(['all', 'open']);
                fireEvent.click(chips[1]);
                expect(screen.getAllByRole('link')).toHaveLength(3);
                expect(screen.queryByRole('img', { name: 'strip.needsLook' })).toBeNull();
            });

            it('keeps the full-width strip under the controls when the chips and controls do not fit, and it opens the same list', () => {
                widths = { row: 450, chips: 200, trailing: 300 };
                render(<ComposerStrip thread={th()} trailing={controls} />);
                const strip = screen.getByTestId('composer-strip');
                expect(strip).toHaveAttribute('data-shape', 'strip');
                expect(within(strip).queryByRole('button', { name: 'detail switch' })).toBeNull();
                expect(screen.getByRole('button', { name: 'detail switch' })).toBeInTheDocument();
                expect(screen.getAllByRole('link').map((a) => a.textContent)).toEqual(['#12 Add the tool', '#13 Add the tool']);
                expect(document.getElementById('composer-strip-body')).not.toBeNull();
            });

            it('keeps only the controls without a link', () => {
                widths = { row: 800, chips: 200, trailing: 300 };
                render(<ComposerStrip thread={thread({})} trailing={controls} />);
                expect(screen.queryByTestId('composer-strip')).toBeNull();
                expect(screen.getByRole('button', { name: 'detail switch' })).toBeInTheDocument();
            });
        });

        it('is there for a thread that has only links', () => {
            render(<ComposerStrip thread={thread({ cwd: '', links: [link({})] })} />);
            expect(screen.getByTestId('composer-strip')).toBeInTheDocument();
        });
    });
});
