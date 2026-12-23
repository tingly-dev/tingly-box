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

    it('holds leading pills and the controls in one wrapping row, with what a pill opened under it', () => {
        const { rerender } = render(<ComposerStrip leading={<button>Context</button>} trailing={<button>Concise</button>} below={<div>Details</div>} />);
        const row = screen.getByTestId('composer-strip');
        expect(row).toHaveAttribute('data-shape', 'pills');
        for (const name of ['Context', 'Concise']) expect(within(row).getByRole('button', { name })).toBeInTheDocument();
        expect(within(row).getByText('Details')).toBeInTheDocument();
        // With a linked thread the pills come before its links, and the panel still opens under the row.
        rerender(<ComposerStrip thread={thread({ links: [{ kind: 'pr', repo: 'acme/w', number: 12, url: 'https://github.com/acme/w/pull/12', title: 'Add the tool', role: 'opened', state: 'open', created_at: new Date().toISOString() } as ThreadLink] })}
            leading={<button>Context</button>} trailing={<button>Concise</button>} below={<div>Details</div>} />);
        const context = screen.getByRole('button', { name: 'Context' });
        expect(context.compareDocumentPosition(screen.getByTestId('composer-strip')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        expect(screen.getByText('Details')).toBeInTheDocument();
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

            it('shows each issue and PR as a chip beside the controls when they all fit, each opening it on GitHub', () => {
                widths = { row: 800, chips: 200, trailing: 300 };
                render(<ComposerStrip thread={th()} trailing={controls} />);
                const strip = screen.getByTestId('composer-strip');
                expect(strip).toHaveAttribute('data-shape', 'chips');
                expect(within(strip).getByRole('button', { name: 'detail switch' })).toBeInTheDocument();
                const chips = within(within(strip).getByRole('group', { name: 'strip.title' })).getAllByRole('link');
                // One chip per link, in the strip's order, numbered and pointing at GitHub; the full list's lines are not there.
                expect(chips.map((a) => a.getAttribute('data-link-pill'))).toEqual(['pr-12', 'issue-13']);
                expect(chips.map((a) => a.textContent)).toEqual(['#12', '#13']);
                expect(chips[0]).toHaveAttribute('href', 'https://github.com/acme/w/pull/12');
                expect(chips[0]).toHaveAccessibleName(/acme\/w#12 Add the tool/);
                // The failing PR carries the red dot.
                expect(chips[0].querySelectorAll('span[aria-hidden]')).toHaveLength(1);
                expect(chips[1].querySelectorAll('span[aria-hidden]')).toHaveLength(0);
                expect(within(strip).queryByText('strip.title')).toBeNull();
                expect(screen.queryByRole('link', { name: '#12 Add the tool' })).toBeNull();
            });

            it('puts a list chip first that opens the strip\'s full list, with each line\'s buttons, and folds it again', () => {
                widths = { row: 800, chips: 260, trailing: 300 };
                render(<ComposerStrip thread={th()} trailing={controls} />);
                const listChip = screen.getByRole('button', { name: 'links.titleCount' });
                expect(within(screen.getByRole('group', { name: 'strip.title' })).getAllByRole('button')[0]).toBe(listChip);
                expect(listChip).toHaveTextContent('2');
                expect(listChip).toHaveAttribute('aria-expanded', 'false');
                expect(screen.queryByRole('link', { name: '#12 Add the tool' })).toBeNull();
                fireEvent.click(listChip);
                expect(listChip).toHaveAttribute('aria-expanded', 'true');
                expect(screen.getByRole('link', { name: '#12 Add the tool' })).toBeInTheDocument();
                expect(screen.getAllByRole('button', { name: 'links.refresh' })).toHaveLength(2);
                expect(document.getElementById('composer-strip-body')).not.toBeNull();
                fireEvent.click(listChip);
                expect(screen.queryByRole('link', { name: '#12 Add the tool' })).toBeNull();
            });

            it('shows chips without controls too, one per link', () => {
                widths = { row: 800, chips: 200 };
                const t2 = thread({ links: [link({}), link({ number: 2, state: 'merged' }), link({ number: 3, kind: 'issue', url: 'https://github.com/acme/w/issues/3' })] });
                render(<ComposerStrip thread={t2} />);
                expect(screen.getByTestId('composer-strip')).toHaveAttribute('data-shape', 'chips');
                expect(within(screen.getByRole('group', { name: 'strip.title' })).getAllByRole('link').map((a) => a.textContent)).toEqual(['#12', '#3', '#2']);
            });

            it('keeps the full-width strip under the controls when the chips and controls do not fit', () => {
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
