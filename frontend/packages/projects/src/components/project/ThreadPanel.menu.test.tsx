import { cleanup, fireEvent, render as renderWithHost, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Thread } from '../../client';
import type { TranscriptSubagents } from '../../hooks/useTranscript';
import { ThreadPanel } from './ThreadPanel';
import { ProjectsHostProvider } from '../../host/ProjectsHost';

const host = { paths: { list: '/', project: () => '/', folder: () => '/' } };
const render = (ui: React.ReactElement) => renderWithHost(ui, {
    wrapper: ({ children }) => <ProjectsHostProvider host={host}>{children}</ProjectsHostProvider>,
});

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }) }));
const m = vi.hoisted(() => ({ ops: undefined as Record<string, ReturnType<typeof vi.fn>> | undefined, post: vi.fn() }));
vi.mock('./threadOps', () => ({ threadOps: () => (m.ops!) }));
// The header star is the thread's pin, saved on the backend; the toggle POSTs.
vi.mock('../../client', async (actual) => {
    const real = await actual<typeof import('../../client')>();
    return { ...real, api: { ...real.api, POST: m.post } };
});
vi.mock('../ThreadComposer', () => ({ ThreadComposer: () => <div>Composer</div> }));
vi.mock('./DiffDialog', () => ({ DiffDialog: () => null }));
vi.mock('./ComposerStrip', () => ({ ComposerStrip: () => null }));
vi.mock('../Markdown', () => ({ Markdown: ({ text }: { text: string }) => <div>{text}</div>, CodeBlock: () => null }));

beforeEach(() => {
    localStorage.clear();
    m.post.mockReset().mockResolvedValue({ data: {}, response: new Response() });
    m.ops = {
        respond: vi.fn(), stop: vi.fn(), retry: vi.fn(), finish: vi.fn(), reopen: vi.fn(),
        archiveSession: vi.fn().mockResolvedValue({}), restoreSession: vi.fn().mockResolvedValue({}),
        cleanup: vi.fn().mockResolvedValue({ thread_id: 't', worktree_bytes: 1, tmp_bytes: 1, kept: [], can_archive: true, can_delete: false }),
        deleteThread: vi.fn().mockResolvedValue({}),
        setTitle: vi.fn(), setAutoAnswer: vi.fn(), send: vi.fn(), unqueue: vi.fn(), handoff: vi.fn(),
    };
});
afterEach(() => cleanup());

const th = (over: Partial<Thread>) => ({ id: 't', title: 'Work', status: 'idle', task: '', branch: 'tp/x', cwd: '/repo/.claude/worktrees/x', input_tokens: 0, output_tokens: 0, turns: 0, ...over } as Thread);
const props = (thread: Thread, over: Partial<React.ComponentProps<typeof ThreadPanel>> = {}) => ({ projectId: 'p', threadId: 't', thread, events: [], running: false, disabled: false, onBack: () => {}, onRefresh: vi.fn(), ...over });

const subagents: TranscriptSubagents = {
    list: async () => [],
    own: async () => [],
    locate: async () => {},
    steps: () => ({ loaded: false }),
    load: async () => {},
};

/** The menu in reading order; a rule between groups shows as "—". */
const menuRows = async (): Promise<string[]> => {
    fireEvent.click(screen.getByRole('button', { name: /^(common.more|thread.actions)$/ }));
    const menu = await screen.findByRole('menu');
    const isRule = (el: Element) => el.getAttribute('role') === 'separator' || el.classList.contains('MuiDivider-root') || !!el.querySelector('.MuiDivider-root');
    return [...menu.children].map((el) => (isRule(el) ? '—' : el.textContent || ''));
};

describe('the thread menu', () => {
    it('puts resolving first, the reading actions next, and what ends the thread last', async () => {
        render(<ThreadPanel {...props(th({ seq: 3 }), { subagents })} />);
        expect(await menuRows()).toEqual([
            'thread.resolve',
            '—',
            'thread.copyRef',
            'thread.showTrajectory',
            'thread.expandTools',
            'subagents.title',
            '—',
            'session.restart',
            'thread.archive',
        ]);
    });

    it('offers Reopen where Resolve was, and no Restart, for a resolved thread', async () => {
        render(<ThreadPanel {...props(th({ seq: 3, status: 'resolved' }))} />);
        expect(await menuRows()).toEqual([
            'thread.reopen',
            '—',
            'thread.copyRef',
            'thread.showTrajectory',
            'thread.expandTools',
            '—',
            'thread.archive',
        ]);
    });

    it('keeps an archived thread’s restore and delete last, the delete after the restore', async () => {
        render(<ThreadPanel {...props(th({ seq: 3, status: 'resolved', archived_at: '2026-11-01T00:00:00Z' }))} />);
        expect(await menuRows()).toEqual([
            'thread.copyRef',
            'thread.showTrajectory',
            'thread.expandTools',
            '—',
            'thread.restore',
            'thread.delete',
        ]);
    });

    it('uses the session labels for a folder thread, resolving before what archives it', async () => {
        render(<ThreadPanel {...props(th({ seq: 3 }), { folder: true })} />);
        expect(await menuRows()).toEqual([
            'session.resolve',
            '—',
            'thread.copyRef',
            'thread.showTrajectory',
            'thread.expandTools',
            'session.backgroundTasks',
            '—',
            'session.restart',
            'session.handoff',
            'session.archive',
        ]);
    });

    it('no longer shows the run’s model and token usage', async () => {
        render(<ThreadPanel {...props(th({ seq: 3, model: 'cc [1m]', input_tokens: 14_800_000, output_tokens: 58_400 }))} />);
        await menuRows();
        expect(screen.queryByText('cc [1m]')).not.toBeInTheDocument();
        expect(screen.queryByText(/58\.4k out/)).not.toBeInTheDocument();
        // No trailing block after the last action.
        expect(screen.getByRole('menu').lastElementChild).toHaveAttribute('role', 'menuitem');
    });
});

describe('thread header actions', () => {
    const resolveButton = () => screen.queryByRole('button', { name: 'thread.resolveQuick' });

    it('orders Resolve, star, Details and More, and resolves in one click', async () => {
        render(<ThreadPanel {...props(th({ seq: 3 }))} />);
        const resolve = resolveButton()!;
        expect(resolve).toBeEnabled();
        const star = screen.getByRole('button', { name: 'overview.pin' });
        const details = screen.getByRole('button', { name: /^rail\./ });
        const more = screen.getByRole('button', { name: 'thread.actions' });
        expect(resolve.compareDocumentPosition(star) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        expect(star.compareDocumentPosition(details) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        expect(details.compareDocumentPosition(more) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        fireEvent.click(resolve);
        expect(m.ops!.finish).toHaveBeenCalledTimes(1);
        // More keeps its readable Resolve item too.
        expect(more).toHaveAttribute('aria-expanded', 'false');
        fireEvent.click(more);
        expect(more).toHaveAttribute('aria-expanded', 'true');
        expect(await screen.findByRole('menuitem', { name: 'thread.resolve' })).toBeEnabled();
    });

    it('keeps the info button a plain icon whether the details are open or not', () => {
        render(<ThreadPanel {...props(th({ seq: 3 }))} />);
        const details = screen.getByRole('button', { name: /^rail\./ });
        expect(details).toHaveAttribute('aria-expanded', 'false');
        // The styles compile to the class: any open-state tint would change it.
        const closed = details.className;
        fireEvent.click(details);
        expect(details).toHaveAttribute('aria-expanded', 'true');
        expect(details.className).toBe(closed);
    });

    it('keeps quick resolve for a folder session', () => {
        render(<ThreadPanel {...props(th({ seq: 3 }), { folder: true })} />);
        fireEvent.click(resolveButton()!);
        expect(m.ops!.finish).toHaveBeenCalledTimes(1);
    });

    it('is gone once the thread is resolved or archived', () => {
        render(<ThreadPanel {...props(th({ seq: 3, status: 'resolved' }))} />);
        expect(resolveButton()).not.toBeInTheDocument();
        cleanup();
        render(<ThreadPanel {...props(th({ seq: 3, archived_at: '2026-11-01T00:00:00Z' }))} />);
        expect(resolveButton()).not.toBeInTheDocument();
    });
});

describe('forking from the thread menu', () => {
    it('offers Fork with the session actions once the thread has a turn, and opens the fork', async () => {
        const fork = th({ id: 'f', title: 'Work (fork)', turns: 2 });
        m.ops!.fork = vi.fn().mockResolvedValue(fork);
        const onForked = vi.fn();
        render(<ThreadPanel {...props(th({ seq: 3, turns: 2 }), { onForked })} />);
        const rows = await menuRows();
        expect(rows.slice(rows.indexOf('session.restart'))).toEqual(['session.restart', 'thread.fork', 'thread.archive']);
        fireEvent.click(screen.getByRole('menuitem', { name: 'thread.fork' }));
        await vi.waitFor(() => expect(onForked).toHaveBeenCalledWith(fork));
        expect(m.ops!.fork).toHaveBeenCalledTimes(1);
    });

    it('waits for the running turn, and has nothing to fork before the first turn', async () => {
        render(<ThreadPanel {...props(th({ seq: 3, turns: 2, status: 'working' }), { onForked: vi.fn(), running: true })} />);
        expect(await menuRows()).toContain('thread.forkBusy');
        expect(screen.getByRole('menuitem', { name: 'thread.forkBusy' })).toHaveAttribute('aria-disabled', 'true');
        cleanup();
        render(<ThreadPanel {...props(th({ seq: 3, turns: 0 }), { onForked: vi.fn() })} />);
        expect(await menuRows()).not.toContain('thread.fork');
    });

    it('forks a resolved thread too', async () => {
        render(<ThreadPanel {...props(th({ seq: 3, turns: 1, status: 'resolved' }), { onForked: vi.fn() })} />);
        expect(await menuRows()).toContain('thread.fork');
    });
});

describe('the menu icons', () => {
    it('gives every item one', async () => {
        render(<ThreadPanel {...props(th({ seq: 3, turns: 1 }), { subagents, onPopOut: vi.fn(), onForked: vi.fn() })} />);
        await menuRows();
        for (const item of screen.getAllByRole('menuitem')) expect(item.querySelector('svg')).not.toBeNull();
    });
});

describe('popping the thread out', () => {
    it('is a menu item right under Resolve, not a header button', async () => {
        const onPopOut = vi.fn();
        render(<ThreadPanel {...props(th({}), { onPopOut })} />);
        expect(screen.queryByRole('button', { name: 'window.float' })).not.toBeInTheDocument();
        expect((await menuRows()).slice(0, 3)).toEqual(['thread.resolve', 'window.float', '—']);
        fireEvent.click(screen.getByRole('menuitem', { name: 'window.float' }));
        expect(onPopOut).toHaveBeenCalledTimes(1);
    });
});

describe('the header star', () => {
    it('pins and unpins the thread on the backend', () => {
        render(<ThreadPanel {...props(th({}))} />);
        fireEvent.click(screen.getByRole('button', { name: 'overview.pin' }));
        expect(m.post).toHaveBeenLastCalledWith('/api/v1/projects/threads/{id}/pin', { params: { path: { id: 't' } } });
        // The star lights at once, before the thread row comes back.
        fireEvent.click(screen.getByRole('button', { name: 'overview.unpin' }));
        expect(m.post).toHaveBeenLastCalledWith('/api/v1/projects/threads/{id}/unpin', { params: { path: { id: 't' } } });
    });

    it('shows the pin the row carries, so a pin made in another browser or the list is lit here', () => {
        render(<ThreadPanel {...props(th({ pinned_at: '2026-12-20T00:00:00Z' }))} />);
        expect(screen.getByRole('button', { name: 'overview.unpin' })).toBeInTheDocument();
        expect(m.post).not.toHaveBeenCalled();
    });
});
