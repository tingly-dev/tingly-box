import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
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

    it('holds leading pills and the controls in one wrapping row', () => {
        const { rerender } = render(<ComposerStrip leading={<button>Context</button>} trailing={<button>Concise</button>} />);
        const row = screen.getByTestId('composer-strip');
        for (const name of ['Context', 'Concise']) expect(within(row).getByRole('button', { name })).toBeInTheDocument();
        // With a linked thread the pills come before its links.
        rerender(<ComposerStrip thread={thread({ links: [{ kind: 'pr', repo: 'acme/w', number: 12, url: 'https://github.com/acme/w/pull/12', title: 'Add the tool', role: 'opened', state: 'open', created_at: new Date().toISOString() } as ThreadLink] })}
            leading={<button>Context</button>} trailing={<button>Concise</button>} />);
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
});
