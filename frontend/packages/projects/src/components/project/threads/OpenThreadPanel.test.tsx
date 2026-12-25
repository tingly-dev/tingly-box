import { act, cleanup, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, expect, it, vi } from 'vitest';
import type { Thread, ThreadEvent } from '../../../client';
import { OpenThreadPanel, threadRunning, type OpenThreadFeed } from './OpenThreadPanel';

const transcript = vi.hoisted(() => vi.fn());
vi.mock('../../../hooks/useTranscript', () => ({ useTranscript: transcript }));
vi.mock('./ThreadPanel', () => ({
    ThreadPanel: ({ threadId, events, running, quotaRing }: { threadId: string; events: ThreadEvent[] | null; running: boolean; quotaRing?: React.ReactNode }) => (
        <div data-testid="panel" data-thread={threadId} data-events={events?.length ?? -1} data-running={running}>{quotaRing}</div>
    ),
}));
afterEach(() => { cleanup(); transcript.mockReset(); });

const ev = (id: string, kind = 'assistant', payload = 'hi') => ({ id, thread_id: 'a', kind, payload }) as ThreadEvent;
const thread = (status: string) => ({ id: 'a', status }) as Thread;

it('counts a turn as running while the thread works or waits on its own pending request', () => {
    expect(threadRunning(thread('working'), null)).toBe(true);
    expect(threadRunning(thread('waiting'), [ev('1', 'approval', '{"state":"pending"}')])).toBe(true);
    expect(threadRunning(thread('waiting'), [ev('1', 'approval', '{"state":"approved"}')])).toBe(false);
    expect(threadRunning(thread('idle'), [ev('1', 'ask', '{"state":"pending"}')])).toBe(false);
    expect(threadRunning(undefined, null)).toBe(false);
});

it('hands the page a feed into its transcript and draws what it is given', () => {
    transcript.mockImplementation(() => {
        const [events, setEvents] = useState<ThreadEvent[]>([]);
        const [apply] = useState(() => (e: ThreadEvent) => setEvents((list) => [...list, e]));
        return { events, apply, catchUp: vi.fn(async () => undefined), subagents: {} };
    });
    const feed: { current: OpenThreadFeed | null } = { current: null };
    const ring = vi.fn((events: ThreadEvent[]) => <span data-testid="ring">{events.length}</span>);
    const { unmount } = render(<OpenThreadPanel feed={feed} projectId="p" threadId="a" thread={thread('waiting')} disabled={false} quotaRing={ring} onBack={() => undefined} />);
    expect(transcript).toHaveBeenCalledWith('a');
    expect(feed.current?.threadId).toBe('a');

    act(() => feed.current!.apply(ev('1', 'approval', '{"state":"pending"}')));
    const panel = screen.getByTestId('panel');
    expect(panel).toHaveAttribute('data-events', '1');
    expect(panel).toHaveAttribute('data-running', 'true');
    expect(screen.getByTestId('ring')).toHaveTextContent('1');

    // Gone with the panel: the page's handler has nothing to call.
    unmount();
    expect(feed.current).toBeNull();
});
