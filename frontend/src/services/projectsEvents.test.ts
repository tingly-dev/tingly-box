import { afterEach, describe, expect, it, vi } from 'vitest';

const m = vi.hoisted(() => ({ fetch: vi.fn() }));
vi.mock('./projectsApi', () => ({ projectsFetch: m.fetch }));

import { MAX_RETRY_MS, PROJECTS_EVENTS_URL, RETRY_MS, subscribeProjectsEvents, type ProjectsStreamEvent } from './projectsEvents';

/** A stream response the test writes frames into, and ends to simulate a drop. */
function liveStream() {
    let ctl!: ReadableStreamDefaultController<Uint8Array>;
    const body = new ReadableStream<Uint8Array>({ start: (c) => { ctl = c; } });
    return {
        res: new Response(body),
        send: (ev: ProjectsStreamEvent) => ctl.enqueue(new TextEncoder().encode(`data: ${JSON.stringify(ev)}\n\n`)),
        drop: () => ctl.close(),
    };
}

afterEach(() => {
    vi.useRealTimers();
    m.fetch.mockReset();
});

describe('the shared all-projects stream', () => {
    it('opens one connection for every subscriber and closes it with the last', async () => {
        const s = liveStream();
        m.fetch.mockResolvedValue(s.res);
        const a = vi.fn();
        const b = vi.fn();
        const leaveA = subscribeProjectsEvents(a);
        const leaveB = subscribeProjectsEvents(b);
        const ev: ProjectsStreamEvent = { type: 'channel_bindings', project_id: '', data: null };
        await vi.waitFor(() => expect(m.fetch).toHaveBeenCalledTimes(1));
        s.send(ev);
        await vi.waitFor(() => expect(b).toHaveBeenCalledWith(ev));
        expect(a).toHaveBeenCalledWith(ev);
        expect(m.fetch).toHaveBeenCalledWith(PROJECTS_EVENTS_URL, expect.anything());

        const signal = (m.fetch.mock.calls[0][1] as RequestInit).signal!;
        leaveA();
        expect(signal.aborted).toBe(false);
        leaveB();
        expect(signal.aborted).toBe(true);
    });

    it('reconnects after a drop and tells every subscriber, so each reads again', async () => {
        vi.useFakeTimers();
        const first = liveStream();
        const second = liveStream();
        m.fetch.mockResolvedValueOnce(first.res).mockResolvedValueOnce(second.res);
        const reopen = vi.fn();
        const onEvent = vi.fn();
        const leave = subscribeProjectsEvents(onEvent, reopen);
        await vi.advanceTimersByTimeAsync(0);
        expect(reopen).not.toHaveBeenCalled();

        first.drop();
        await vi.advanceTimersByTimeAsync(RETRY_MS);
        expect(m.fetch).toHaveBeenCalledTimes(2);
        expect(reopen).toHaveBeenCalledTimes(1);
        second.send({ type: 'thread', project_id: 'p1', data: {} });
        await vi.advanceTimersByTimeAsync(0);
        expect(onEvent).toHaveBeenCalledTimes(1);
        leave();
    });

    it('catches up when the initial connection failed before headers', async () => {
        vi.useFakeTimers();
        m.fetch.mockRejectedValueOnce(new TypeError('offline')).mockResolvedValueOnce(liveStream().res);
        const reopen = vi.fn();
        const leave = subscribeProjectsEvents(vi.fn(), reopen);
        await vi.advanceTimersByTimeAsync(RETRY_MS);
        leave();
        expect(reopen).toHaveBeenCalledTimes(1);
    });

    it('backs off while the stream is refused', async () => {
        vi.useFakeTimers();
        m.fetch.mockResolvedValue(new Response('', { status: 401 }));
        const leave = subscribeProjectsEvents(vi.fn());
        await vi.advanceTimersByTimeAsync(0);
        expect(m.fetch).toHaveBeenCalledTimes(1);
        // 2 s, 4 s, 8 s, 16 s, 32 s, then every 60 s.
        await vi.advanceTimersByTimeAsync(RETRY_MS + 2 * RETRY_MS + 4 * RETRY_MS);
        expect(m.fetch).toHaveBeenCalledTimes(4);
        await vi.advanceTimersByTimeAsync(8 * RETRY_MS + 16 * RETRY_MS + MAX_RETRY_MS);
        expect(m.fetch).toHaveBeenCalledTimes(7);
        await vi.advanceTimersByTimeAsync(MAX_RETRY_MS - 1);
        expect(m.fetch).toHaveBeenCalledTimes(7);
        leave();
    });
});
