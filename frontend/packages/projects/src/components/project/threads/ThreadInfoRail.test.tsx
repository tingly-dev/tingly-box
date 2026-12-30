import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { PublishedFile, Subagent, Thread } from '../../../client';

const { writeToClipboard } = vi.hoisted(() => ({ writeToClipboard: vi.fn(() => Promise.resolve()) }));
vi.mock('@tingly/ui/utils/clipboard', async (importOriginal) => ({ ...(await importOriginal<object>()), writeToClipboard }));
import type { BackgroundTaskRow } from '../../workdir/backgroundTasks';
import { readLocal } from '../../../utils/storage';
import { ThreadInfoRail } from './ThreadInfoRail';
import { keepTail } from './infoRail';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, o?: { count?: number; pct?: number }) => (o?.count != null ? `${key}:${o.count}` : o?.pct != null ? `${key}:${o.pct}` : key), i18n: { language: 'en' } }) }));

afterEach(() => {
    cleanup();
    localStorage.clear();
});

const thread = (o: Partial<Thread> = {}): Thread => ({
    id: 't', project_id: 'p', title: 'Fix login', task: '', status: 'idle', origin: 'user', agent: 'claude-code', seq: 1, cwd: '/work/app',
    commits_ahead: 2, files_changed: 3, uncommitted: false, turns: 14, input_tokens: 412000, output_tokens: 38000, cache_read_tokens: 300000, cache_write_tokens: 20000, context_tokens: 150000, context_window: 200000, last_turn_ms: 95000, last_turn_at: new Date().toISOString(), session_id: 'abcd1234-0000', created_at: '', updated_at: '',
    branch: 'tb/fix', base_branch: 'main', model: 'sonnet', ...o,
} as Thread);

const task = (o: Partial<BackgroundTaskRow>): BackgroundTaskRow => ({ taskId: 'a', callId: 'c1', status: 'running', background: true, taskType: 'local_bash', description: 'pnpm test', ended: false, ...o } as BackgroundTaskRow);

const props = { onChanged: () => undefined, onReveal: () => undefined };

describe('ThreadInfoRail', () => {
    it('starts Status, Environment and Usage folded, each saying the gist in its header; Files stays open', () => {
        const sentFile = { event_id: 'e1', thread_id: 't', name: 'a.md', path: 'uploads/a.md', size: 1, created_at: '' } as PublishedFile;
        render(<ThreadInfoRail {...props} thread={thread({ status: 'working' })} folder={false} tasks={[]} files={[sentFile]} />);
        const header = (name: string) => within(screen.getByRole('region', { name })).getAllByRole('button')[0];
        for (const name of ['rail.status', 'rail.environment', 'rail.usage']) {
            expect(header(name)).toHaveAttribute('aria-expanded', 'false');
        }
        expect(header('sentFiles.title')).toHaveAttribute('aria-expanded', 'true');
        // Status: the state, how full the context is and the window, right in the header (150k of 200k).
        expect(header('rail.status')).toHaveTextContent(/^rail\.statusthread\.status\.working · 75% · 200k$/);
        expect(within(header('rail.status')).queryByTitle(/./)).not.toBeInTheDocument();
        // Environment: the branch, whole on hover.
        expect(within(header('rail.environment')).getByTitle('tb/fix')).toHaveTextContent('tb/fix');
        expect(header('rail.usage')).toHaveTextContent('450k');
        expect(header('sentFiles.title')).toHaveTextContent('1');
        // The PR card keeps opening by default.
        expect(within(screen.getByRole('region', { name: 'links.prs' })).getAllByRole('button')[0]).toHaveAttribute('aria-expanded', 'true');
    });

    it('caps an open card and scrolls inside it, so a long list does not push the rest of the rail away', () => {
        const files = Array.from({ length: 30 }, (_, i) => ({ event_id: `e${i}`, thread_id: 't', name: `f${i}.md`, path: `uploads/f${i}.md`, size: 1, created_at: '' }) as PublishedFile);
        render(<ThreadInfoRail {...props} thread={thread()} folder={false} tasks={[]} files={files} />);
        const card = screen.getByRole('region', { name: 'sentFiles.title' });
        // Like every list card: the latest five, the rest on "show all", and the open card scrolls past its cap.
        expect(within(card).getAllByRole('listitem')).toHaveLength(5);
        fireEvent.click(within(card).getByRole('button', { name: 'rail.showAll:30' }));
        expect(within(card).getAllByRole('listitem')).toHaveLength(30);
        const body = within(card).getByTestId('rail-card-body');
        expect(body).toHaveStyle({ overflowY: 'auto' });
        expect(getComputedStyle(body).maxHeight).not.toBe('none');
    });

    it('names a 1M window in the folded status the same way', () => {
        render(<ThreadInfoRail {...props} thread={thread({ status: 'working', context_tokens: 420_000, context_window: 1_000_000 })} folder={false} tasks={[]} />);
        const header = within(screen.getByRole('region', { name: 'rail.status' })).getAllByRole('button')[0];
        expect(header).toHaveTextContent('thread.status.working · 42% · 1M');
    });

    it('remembers a card the user opened', () => {
        const { unmount } = render(<ThreadInfoRail {...props} thread={thread()} folder={false} tasks={[]} />);
        fireEvent.click(within(screen.getByRole('region', { name: 'rail.status' })).getAllByRole('button')[0]);
        unmount();
        render(<ThreadInfoRail {...props} thread={thread()} folder={false} tasks={[]} />);
        expect(within(screen.getByRole('region', { name: 'rail.status' })).getAllByRole('button')[0]).toHaveAttribute('aria-expanded', 'true');
        expect(within(screen.getByRole('region', { name: 'rail.environment' })).getAllByRole('button')[0]).toHaveAttribute('aria-expanded', 'false');
    });

    it('sums up the environment by the model when there is no branch', () => {
        render(<ThreadInfoRail {...props} thread={thread({ branch: '', base_branch: '' })} configuredModel="claude-sonnet-4-5" folder={false} tasks={[]} />);
        expect(within(screen.getByRole('region', { name: 'rail.environment' })).getAllByRole('button')[0]).toHaveTextContent('claude-sonnet-4-5');
    });

    it('lists the files the thread sent, with a way to the message that carried each', () => {
        const onShowFile = vi.fn();
        const sentFile = { event_id: 'e1', thread_id: 't', name: 'report.md', path: 'uploads/report.md', size: 10, caption: 'The report', created_at: new Date().toISOString() } as PublishedFile;
        const { rerender } = render(<ThreadInfoRail {...props} thread={thread()} folder={false} tasks={[]} />);
        expect(screen.queryByRole('region', { name: 'sentFiles.title' })).not.toBeInTheDocument();
        rerender(<ThreadInfoRail {...props} thread={thread()} folder={false} tasks={[]} files={[sentFile]} onShowFile={onShowFile} />);
        const card = screen.getByRole('region', { name: 'sentFiles.title' });
        expect(within(card).getByText('report.md')).toBeInTheDocument();
        fireEvent.click(within(card).getByRole('button', { name: 'sentFiles.jump' }));
        expect(onShowFile).toHaveBeenCalledWith(sentFile);
        rerender(<ThreadInfoRail {...props} thread={thread()} folder={false} tasks={[]} files={[]} />);
        expect(within(screen.getByRole('region', { name: 'sentFiles.title' })).getByText('sentFiles.empty')).toBeInTheDocument();
    });

    it('shows the PRs and the issues the thread opened in their own cards, and nothing when it opened none', () => {
        const none = { commits_ahead: 0 };
        const { rerender } = render(<ThreadInfoRail {...props} thread={thread(none)} folder={false} tasks={[]} />);
        expect(screen.queryByRole('region', { name: 'links.prs' })).not.toBeInTheDocument();
        expect(screen.queryByRole('region', { name: 'links.issues' })).not.toBeInTheDocument();
        const link = { kind: 'pr', repo: 'acme/w', number: 12, url: 'https://github.com/acme/w/pull/12', title: 'Fix login', role: 'opened', state: 'open', ci: 'passing', head: 'tb/fix', base: 'main', refreshed_at: new Date().toISOString(), attempted_at: '', created_at: '' };
        const issue = { ...link, kind: 'issue', number: 3, title: 'Login is slow', url: 'https://github.com/acme/w/issues/3' };
        rerender(<ThreadInfoRail {...props} thread={thread({ ...none, links: [link, issue] as Thread['links'] })} folder={false} tasks={[]} />);
        expect(within(screen.getByRole('region', { name: 'links.prs' })).getByRole('link', { name: '#12 Fix login' })).toBeInTheDocument();
        expect(within(screen.getByRole('region', { name: 'links.issues' })).getByRole('link', { name: '#3 Login is slow' })).toBeInTheDocument();
        expect(screen.queryByRole('region', { name: 'rail.changes' })).not.toBeInTheDocument();
    });

    it('shows where the thread runs, and for a branch with commits and no PR says so, with no merge button', () => {
        render(<ThreadInfoRail {...props} thread={thread()} folder={false} tasks={[]} />);
        expect(screen.getByText('/work/app')).toBeInTheDocument();
        expect(screen.getByText('main → tb/fix')).toBeInTheDocument();
        expect(within(screen.getByRole('region', { name: 'links.prs' })).getByText(/links\.noPr/)).toBeInTheDocument();
        expect(within(screen.getByRole('region', { name: 'links.prs' })).queryByRole('button', { name: 'thread.mergeIt' })).not.toBeInTheDocument();
        // A project thread with no background tasks has no card for them.
        expect(screen.queryByRole('region', { name: 'session.backgroundTasks' })).not.toBeInTheDocument();
    });

    it('keeps a long folder on one line: the ellipsis leads, the tail stays whole, the hover and the copy carry the whole', async () => {
        const cwd = '/Users/me/.tingly-box/projects/p-latency/threads/t-cache';
        render(<ThreadInfoRail {...props} thread={thread({ cwd })} folder={false} tasks={[]} />);
        // The path abbreviates to its trailing directories from a `/`, never wrapping the card tall.
        const shown = screen.getByText('…/threads/t-cache');
        expect(shown.textContent?.startsWith('…')).toBe(true);
        expect(shown.textContent).not.toContain('.tingly-box');
        expect(screen.queryByText('/work/app')).not.toBeInTheDocument();
        // Hovering tells the whole value through the tooltip.
        fireEvent.mouseOver(shown);
        expect(await screen.findByText(cwd)).toBeInTheDocument();
        // A click copies the whole value, and a check says so.
        fireEvent.click(shown);
        await waitFor(() => expect(writeToClipboard).toHaveBeenCalledWith(cwd));
        await waitFor(() => expect(shown.closest('[role="button"]')?.querySelector('svg')).not.toBeNull());
    });

    it('lets a short value show as it always did, with a click that copies it whole', () => {
        render(<ThreadInfoRail {...props} thread={thread()} folder={false} tasks={[]} />);
        const shown = screen.getByText('/work/app');
        expect(shown.textContent).toBe('/work/app');
        fireEvent.click(shown);
        expect(writeToClipboard).toHaveBeenCalledWith('/work/app');
    });

    it('keeps the permissions row on one line too, with a click that copies it', () => {
        render(<ThreadInfoRail {...props} thread={thread()} folder={false} tasks={[]} permission="Project default · Accept edits" />);
        const shown = screen.getByText('Project default · Accept edits');
        expect(shown.textContent).toBe('Project default · Accept edits');
        fireEvent.click(shown);
        expect(writeToClipboard).toHaveBeenCalledWith('Project default · Accept edits');
    });

    it('copies a session id whole while still showing it short', () => {
        render(<ThreadInfoRail {...props} thread={thread()} folder={false} tasks={[]} />);
        fireEvent.click(screen.getByText('abcd1234'));
        expect(writeToClipboard).toHaveBeenCalledWith('abcd1234-0000');
        expect(screen.getByText('abcd1234').textContent).toBe('abcd1234');
    });

    it('has no background-tasks card for a folder session that runs none either', () => {
        render(<ThreadInfoRail {...props} thread={thread()} folder tasks={[]} />);
        expect(screen.queryByRole('region', { name: 'session.backgroundTasks' })).not.toBeInTheDocument();
    });

    it('draws the same cards at the pane\'s width as a sheet, without the docked column\'s edge or fixed width', () => {
        render(<ThreadInfoRail {...props} sheet thread={thread()} folder={false} tasks={[]} />);
        const frame = screen.getByRole('complementary', { name: 'rail.title' });
        expect(getComputedStyle(frame).borderLeftWidth).not.toBe('1px');
        expect(getComputedStyle(frame).width).not.toBe('288px');
        expect(screen.getByRole('region', { name: 'rail.status' })).toBeInTheDocument();
        expect(screen.getByRole('region', { name: 'rail.environment' })).toBeInTheDocument();
    });

    it('shows the background tasks of a project thread too, not only a folder session', () => {
        render(<ThreadInfoRail {...props} thread={thread({ status: 'working' })} folder={false} tasks={[task({}), task({ taskId: 'b', callId: 'c2', status: 'completed', description: 'old build' })]} />);
        const card = screen.getByRole('region', { name: 'session.backgroundTasks' });
        expect(within(card).getByText('pnpm test')).toBeInTheDocument();
        expect(within(card).getByRole('button', { name: 'tasks.stopTask' })).toBeInTheDocument();
        expect(within(card).getByText('session.tasksRunning:1')).toBeInTheDocument();
    });

    it('shows the same status and usage as the coordinator: state, context fill, turns, cache', () => {
        render(<ThreadInfoRail {...props} thread={thread({ status: 'working' })} folder={false} tasks={[]} />);
        const status = screen.getByRole('region', { name: 'rail.status' });
        fireEvent.click(within(status).getAllByRole('button')[0]);
        fireEvent.click(within(screen.getByRole('region', { name: 'rail.usage' })).getAllByRole('button')[0]);
        expect(within(status).getByText('thread.status.working')).toBeInTheDocument();
        expect(within(status).getByText('150k / 200k · 75%')).toBeInTheDocument();
        expect(within(status).getByRole('progressbar', { name: 'rail.context' })).toHaveAttribute('aria-valuenow', '75');
        expect(within(status).getByText('14')).toBeInTheDocument();
        expect(within(status).getByText('1m 35s')).toBeInTheDocument();
        const usage = screen.getByRole('region', { name: 'rail.usage' });
        expect(within(usage).getByText('412k / 38k')).toBeInTheDocument();
        expect(within(usage).getByText('300k / 20k')).toBeInTheDocument();
        expect(within(usage).getByText('73%')).toBeInTheDocument();
        expect(screen.getByText('abcd1234')).toBeInTheDocument();
    });

    it('lists running tasks with a stop button, finished ones folded behind a count', () => {
        const onReveal = vi.fn();
        render(<ThreadInfoRail {...props} onReveal={onReveal} thread={thread()} folder tasks={[task({}), task({ taskId: 'b', callId: 'c2', status: 'completed', description: 'old build' })]} />);
        expect(screen.getByRole('button', { name: 'tasks.stopTask' })).toBeInTheDocument();
        fireEvent.click(screen.getByText('pnpm test'));
        expect(onReveal).toHaveBeenCalledWith('c1');
        expect(screen.queryByText('old build')).not.toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: /rail.finished:1/ }));
        expect(screen.getByText('old build')).toBeInTheDocument();
    });

    it('remembers a folded card', () => {
        const { unmount } = render(<ThreadInfoRail {...props} thread={thread()} folder={false} tasks={[]} />);
        // Environment starts folded: one click opens it, and that is kept.
        fireEvent.click(screen.getByRole('button', { name: /rail.environment/ }));
        expect(readLocal('thread.rail.env')).toBe('1');
        fireEvent.click(screen.getByRole('button', { name: /rail.environment/ }));
        expect(readLocal('thread.rail.env')).toBe('0');
        unmount();
    });

    it("puts the host's extra cards after Usage", () => {
        render(<ThreadInfoRail {...props} thread={thread()} folder={false} tasks={[]} extra={<section aria-label="host card" />} />);
        const usage = screen.getByRole('region', { name: 'rail.usage' });
        expect(usage.compareDocumentPosition(screen.getByRole('region', { name: 'host card' })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    });

    it("lists the thread's subagents in their own card, a row opening the run on its own", async () => {
        const onOpenAgent = vi.fn();
        const onShowAgent = vi.fn();
        const agents: Subagent[] = [
            { call: 'c-early', background: true, created_at: '2026-11-11T01:00:00Z', description: 'First scout', event_id: 'e1', status: 'completed', steps: 3, subagent_type: 'Explore' },
            { call: 'c-late', background: true, created_at: '2026-11-11T02:00:00Z', description: '', event_id: 'e2', status: 'running', steps: 1 },
        ];
        render(<ThreadInfoRail {...props} thread={thread()} folder={false} tasks={[]}
            subagents={{ list: () => Promise.resolve(agents) }} onOpenAgent={onOpenAgent} onShowAgent={onShowAgent} />);
        const card = await waitFor(() => screen.getByRole('region', { name: 'subagents.title' }));
        expect(within(card).getByText('First scout')).toBeInTheDocument();
        // Newest first; an unnamed run falls back to the card's title.
        expect(within(card).getAllByText('subagents.title').length).toBeGreaterThan(1);
        expect(within(card).getByText('Explore')).toBeInTheDocument();
        fireEvent.click(within(card).getByText('First scout'));
        expect(onOpenAgent).toHaveBeenCalledWith(agents[0]);
        // The rows are newest first, so the first scout's Show button is the second one.
        fireEvent.click(within(card).getAllByRole('button', { name: 'subagents.show' })[1]);
        expect(onShowAgent).toHaveBeenCalledWith(agents[0]);
    });

    it('carries no subagent card for a thread that never ran one', async () => {
        render(<ThreadInfoRail {...props} thread={thread()} folder={false} tasks={[]}
            subagents={{ list: () => Promise.resolve([]) }} onOpenAgent={() => undefined} onShowAgent={() => undefined} />);
        expect(screen.getByText('subagents.loading')).toBeInTheDocument();
        await waitFor(() => expect(screen.queryByText('subagents.loading')).not.toBeInTheDocument());
        expect(screen.queryByRole('region', { name: 'subagents.title' })).not.toBeInTheDocument();
    });
});

describe('keepTail', () => {
    const path = '/home/x/tingly-box/.claude/worktrees/stop-28c4c8';

    it('keeps the last two path directories when they fit the budget', () => {
        expect(keepTail(path, 24)).toBe('…/worktrees/stop-28c4c8');
    });

    it('drops earlier directories before ever cutting the tail', () => {
        expect(keepTail(path, 14)).toBe('…/stop-28c4c8');
    });

    it('clips a too-long last segment at its head, never at its end', () => {
        const shown = keepTail(path, 9);
        expect(shown.startsWith('…')).toBe(true);
        expect(shown.endsWith('28c4c8')).toBe(true);
        expect(shown).toHaveLength(9);
    });

    it('lets a value that fits through untouched', () => {
        expect(keepTail('/work/app', 40)).toBe('/work/app');
    });

    it('cuts a prefixed value after a nearby separator so the tail reads whole', () => {
        expect(keepTail('Project default · Accept edits', 18)).toBe('…· Accept edits');
        expect(keepTail('main → tp/stop-28c4c8', 18)).toBe('…→ tp/stop-28c4c8');
    });

    it('falls back to a plain head ellipsis for one long word', () => {
        const shown = keepTail('claude-sonnet-4-5-20250929', 12);
        expect(shown.startsWith('…')).toBe(true);
        expect(shown.endsWith('20250929')).toBe(true);
        expect(shown).toHaveLength(12);
    });
});
