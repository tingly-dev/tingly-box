import { act, cleanup, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { ThreadEvent } from '../../../client';
import { forgetTranscripts } from '../../../hooks/useTranscript';
import { OpenThreadPanel, type OpenThreadFeed } from './OpenThreadPanel';

// The real transcript hook: the panel remounts whenever the thread moves
// (side pane, main area, window) or hides (pane closed, window minimised).
const m = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock('../../../client', async (actual) => ({ ...(await actual<typeof import('../../../client')>()), api: { GET: m.get } }));
vi.mock('./ThreadPanel', () => ({
    ThreadPanel: ({ events }: { events: ThreadEvent[] | null }) => <div data-testid="panel">{events?.map((e) => e.id).join(',')}</div>,
}));
beforeEach(() => m.get.mockReset());
afterEach(() => { cleanup(); forgetTranscripts(); });

const ev = (id: string, minute: number): ThreadEvent => {
    const at = new Date(Date.UTC(2026, 9, 21, 0, minute)).toISOString();
    return { id, thread_id: 'a', kind: 'user', content: id, created_at: at, updated_at: at } as ThreadEvent;
};
const answer = (events: ThreadEvent[]) => ({ data: { events, more: false }, response: new Response() });
const queries = () => m.get.mock.calls.map(([, o]) => (o as { params: { query: Record<string, unknown> } }).params.query);
const panel = (feed: { current: OpenThreadFeed | null }) => <OpenThreadPanel feed={feed} projectId="p" threadId="a" disabled={false} onBack={() => undefined} />;

it('keeps what streamed in across a remount and reads what came while it was hidden', async () => {
    const feed: { current: OpenThreadFeed | null } = { current: null };
    m.get.mockResolvedValueOnce(answer([ev('e1', 1)]));
    const first = render(panel(feed));
    await waitFor(() => expect(screen.getByTestId('panel')).toHaveTextContent('e1'));
    act(() => feed.current!.apply(ev('e2', 2)));
    expect(screen.getByTestId('panel')).toHaveTextContent('e1,e2');

    // Hidden (or moving): the page has nowhere to hand the next event.
    first.unmount();
    expect(feed.current).toBeNull();

    // Back: the streamed entries show at once, and one read since the latest brings the one it missed.
    m.get.mockResolvedValueOnce(answer([ev('e2', 2), ev('e3', 3)]));
    render(panel(feed));
    expect(screen.getByTestId('panel')).toHaveTextContent('e1,e2');
    await waitFor(() => expect(screen.getByTestId('panel')).toHaveTextContent('e1,e2,e3'));
    expect(queries()[1]).toEqual({ since: ev('e2', 2).updated_at, clip: true });
    expect(feed.current?.threadId).toBe('a');
});

it('leaves the feed with the newer panel when the older one unmounts after it', async () => {
    m.get.mockResolvedValue(answer([]));
    const feed: { current: OpenThreadFeed | null } = { current: null };
    const older = render(panel(feed));
    const first = feed.current;
    render(panel(feed));
    const second = feed.current;
    expect(second).not.toBe(first);
    older.unmount();
    expect(feed.current).toBe(second);
    await act(async () => undefined);
});
