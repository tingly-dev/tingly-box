import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ThreadEvent } from '../client';
import { forgetTranscripts, mergeEvents, PAGE, TAIL, useTranscript } from './useTranscript';

const m = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock('../client', async (actual) => ({ ...(await actual<typeof import('../client')>()), api: { GET: m.get } }));

const ev = (id: string, minute: number, thread = 't1', content = id): ThreadEvent => {
    const at = new Date(Date.UTC(2026, 9, 21, 0, minute)).toISOString();
    return { id, thread_id: thread, kind: 'user', content, created_at: at, updated_at: at };
};
const answer = (events: ThreadEvent[], more = false) => ({ data: { events, more }, response: new Response() });
const queries = () => m.get.mock.calls.map(([, o]) => (o as { params: { query: Record<string, unknown> } }).params.query);

beforeEach(() => m.get.mockReset());
afterEach(() => forgetTranscripts());

describe('mergeEvents', () => {
    it('replaces by id, adds new ones in created order, and never adds one older than the window', () => {
        const list = [ev('b', 2), ev('c', 3)];
        const out = mergeEvents(list, [ev('a', 1), { ...ev('c', 3), content: 'changed' }, ev('d', 4), ev('bb', 2.5)]);
        expect(out.map((e) => e.id)).toEqual(['b', 'bb', 'c', 'd']);
        expect(out[2].content).toBe('changed');
    });
    it('moves a replaced event whose time changed to its new place', () => {
        const list = [ev('a', 1), ev('msg', 2), ev('b', 3)];
        const out = mergeEvents(list, [ev('msg', 4)]);
        expect(out.map((e) => e.id)).toEqual(['a', 'b', 'msg']);
    });
});

describe('useTranscript', () => {
    it('locates an old message by event ID, keeping the tail contiguous without rereading it', async () => {
        m.get.mockResolvedValueOnce(answer([ev('tail', 55)], true));
        const { result } = renderHook(() => useTranscript('t1'));
        await waitFor(() => expect(result.current.events).toHaveLength(1));
        m.get.mockResolvedValueOnce(answer([ev('old', 1), ev('middle', 2)], true));
        await act(() => result.current.locateMessage('old'));
        expect(queries()[1]).toEqual({ from: 'old', before: 'tail', clip: true });
        expect(result.current.events?.map(e => e.id)).toEqual(['old', 'middle', 'tail']);
        await act(() => result.current.locateMessage('middle'));
        expect(queries()).toHaveLength(2);
    });
    it('opens on the latest page, loads earlier ones on request, and on return reads only what changed', async () => {
        m.get.mockResolvedValueOnce(answer([ev('c', 3), ev('d', 4)], true));
        const { result, rerender } = renderHook(({ id }) => useTranscript(id), { initialProps: { id: 't1' } });
        await waitFor(() => expect(result.current.events?.map((e) => e.id)).toEqual(['c', 'd']));
        expect(result.current.more).toBe(true);
        expect(queries()[0]).toEqual({ limit: TAIL, clip: true });

        m.get.mockResolvedValueOnce(answer([ev('a', 1), ev('b', 2)], false));
        await act(() => result.current.loadEarlier());
        expect(result.current.events?.map((e) => e.id)).toEqual(['a', 'b', 'c', 'd']);
        expect(result.current.more).toBe(false);
        expect(queries()[1]).toEqual({ limit: PAGE, before: 'c', clip: true });

        // Away and back: the cached transcript shows at once, then only what changed is read.
        m.get.mockResolvedValueOnce(answer([], false));
        rerender({ id: 't2' });
        await waitFor(() => expect(m.get).toHaveBeenCalledTimes(3));
        m.get.mockResolvedValueOnce(answer([{ ...ev('b', 2), content: 'answered', updated_at: ev('x', 9).created_at }, ev('e', 5)]));
        rerender({ id: 't1' });
        expect(result.current.events?.map((e) => e.id)).toEqual(['a', 'b', 'c', 'd']);
        await waitFor(() => expect(result.current.events?.map((e) => e.id)).toEqual(['a', 'b', 'c', 'd', 'e']));
        expect(result.current.events?.[1].content).toBe('answered');
        expect(queries()[3]).toEqual({ since: ev('d', 4).updated_at, clip: true });
    });

    it('reports loading while a read is in flight: the first page, then an earlier one', async () => {
        let land: (v: unknown) => void = () => undefined;
        m.get.mockReturnValueOnce(new Promise((r) => (land = r)));
        const { result } = renderHook(() => useTranscript('t1'));
        await waitFor(() => expect(result.current.loading).toBe(true));
        expect(result.current.events).toBeNull();
        await act(async () => land(answer([ev('c', 3)], true)));
        expect(result.current.loading).toBe(false);

        m.get.mockReturnValueOnce(new Promise((r) => (land = r)));
        let earlier: Promise<void> = Promise.resolve();
        act(() => { earlier = result.current.loadEarlier(); });
        expect(result.current.loading).toBe(true);
        await act(async () => { land(answer([ev('a', 1)])); await earlier; });
        expect(result.current.loading).toBe(false);
    });

    it('stops loading when a read fails', async () => {
        m.get.mockRejectedValueOnce(new Error('offline'));
        const { result } = renderHook(() => useTranscript('t1'));
        await waitFor(() => expect(m.get).toHaveBeenCalledTimes(1));
        await waitFor(() => expect(result.current.loading).toBe(false));
        expect(result.current.events).toBeNull();
    });

    it('does not carry one thread\'s read over to another', async () => {
        m.get.mockReturnValueOnce(new Promise(() => undefined));
        const { result, rerender } = renderHook(({ id }) => useTranscript(id), { initialProps: { id: 't1' } });
        await waitFor(() => expect(result.current.loading).toBe(true));
        m.get.mockResolvedValueOnce(answer([ev('a', 1, 't2')]));
        rerender({ id: 't2' });
        await waitFor(() => expect(result.current.events?.map((e) => e.id)).toEqual(['a']));
        expect(result.current.loading).toBe(false);
    });

    it('keeps a live entry that arrives before the first read lands', async () => {
        let land: (v: unknown) => void = () => undefined;
        m.get.mockReturnValueOnce(new Promise((r) => (land = r)));
        const { result } = renderHook(() => useTranscript('t1'));
        act(() => result.current.apply(ev('live', 5)));
        await act(async () => land(answer([ev('a', 1)])));
        expect(result.current.events?.map((e) => e.id)).toEqual(['a', 'live']);
    });
    it('keeps the current thread’s live entries when an earlier thread read finishes late', async () => {
        let finishFirst: (v: unknown) => void = () => undefined;
        let finishSecond: (v: unknown) => void = () => undefined;
        m.get.mockReturnValueOnce(new Promise((resolve) => { finishFirst = resolve; }));
        m.get.mockReturnValueOnce(new Promise((resolve) => { finishSecond = resolve; }));
        const { result, rerender } = renderHook(({ id }) => useTranscript(id), { initialProps: { id: 't1' } });

        rerender({ id: 't2' });
        act(() => result.current.apply(ev('live', 5, 't2')));
        await act(async () => finishFirst(answer([ev('old', 1)])));
        await act(async () => finishSecond(answer([ev('new', 1, 't2')])));

        expect(result.current.events?.map((event) => event.id)).toEqual(['new', 'live']);
    });

    it('pages the conversation from its own first event, not a usage event before it, and reads a subagent\'s steps on request', async () => {
        const usage = { ...ev('u0', 0), kind: 'usage' };
        m.get.mockResolvedValueOnce(answer([usage, ev('c', 3), { ...ev('call', 4), kind: 'tool_use', request_id: 'a1' }], true));
        const { result } = renderHook(() => useTranscript('t1'));
        await waitFor(() => expect(result.current.events).toHaveLength(3));

        m.get.mockResolvedValueOnce(answer([usage, ev('b', 2)], false));
        await act(() => result.current.loadEarlier());
        expect(queries()[1]).toEqual({ limit: PAGE, before: 'c', clip: true });
        expect(result.current.events?.map((e) => e.id)).toEqual(['u0', 'b', 'c', 'call']);

        expect(result.current.subagents.steps('a1')).toEqual({ loaded: false });
        m.get.mockResolvedValueOnce(answer([{ ...ev('s2', 6), parent: 'a1' }], true));
        await act(() => result.current.subagents.load('a1'));
        expect(queries()[2]).toEqual({ parent: 'a1', limit: TAIL, clip: true });
        expect(result.current.subagents.steps('a1')).toEqual({ loaded: true, more: true });
        m.get.mockResolvedValueOnce(answer([{ ...ev('s1', 5), parent: 'a1' }], false));
        await act(() => result.current.subagents.load('a1', true));
        expect(queries()[3]).toEqual({ parent: 'a1', limit: PAGE, before: 's2', clip: true });
        expect(result.current.events?.map((e) => e.id)).toEqual(['u0', 'b', 'c', 'call', 's1', 's2']);
        expect(result.current.subagents.steps('a1')).toEqual({ loaded: true, more: false });
    });

    it('loads the conversation back to a call in one read, finding the call first when its event is not known', async () => {
        m.get.mockResolvedValueOnce(answer([ev('d', 4), ev('e', 5)], true));
        const { result } = renderHook(() => useTranscript('t1'));
        await waitFor(() => expect(result.current.events).not.toBeNull());

        const call = { ...ev('b', 2), kind: 'tool_use', content: 'Agent', request_id: 'a1' };
        m.get.mockResolvedValueOnce(answer([call]));
        m.get.mockResolvedValueOnce(answer([call, ev('c', 3)], true));
        await act(() => result.current.subagents.locate('a1'));
        expect(queries().slice(1)).toEqual([{ call: 'a1' }, { from: 'b', before: 'd', clip: true }]);
        expect(result.current.events?.map((e) => e.id)).toEqual(['b', 'c', 'd', 'e']);
        expect(result.current.more).toBe(true);

        // Loaded now: nothing more to read.
        await act(() => result.current.subagents.locate('a1', 'b'));
        expect(m.get).toHaveBeenCalledTimes(3);
    });

    it('reads a clipped call whole, and a clipped copy read again later does not undo it', async () => {
        const call = { ...ev('call', 1), kind: 'tool_use', content: 'Read', request_id: 'r1' };
        const cut = { ...ev('out', 2), kind: 'tool_result', content: 'first lines', request_id: 'r1', clipped: true };
        m.get.mockResolvedValueOnce(answer([call, cut]));
        const { result } = renderHook(() => useTranscript('t1'));
        await waitFor(() => expect(result.current.events).not.toBeNull());

        m.get.mockResolvedValueOnce(answer([call, { ...cut, content: 'first lines and the rest', clipped: undefined }]));
        await act(() => result.current.subagents.whole!('r1'));
        expect(queries()[1]).toEqual({ call: 'r1' });
        expect(result.current.events?.[1].content).toBe('first lines and the rest');

        act(() => result.current.apply(cut));
        expect(result.current.events?.[1].content).toBe('first lines and the rest');
        act(() => result.current.apply({ ...cut, content: 'changed', updated_at: ev('x', 9).created_at }));
        expect(result.current.events?.[1].content).toBe('changed');
    });
});
