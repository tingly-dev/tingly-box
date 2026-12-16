import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ChannelBinding } from '../../client/channelBindings';
import type { ProjectEvent } from '../../hooks/useProjectEvents';

const m = vi.hoisted(() => ({
    list: vi.fn(),
    leave: vi.fn(),
    emit: undefined as undefined | ((ev: ProjectEvent) => void),
    reopen: undefined as undefined | (() => void),
}));
vi.mock('../../client/channelBindings', () => ({ listChannelBindings: m.list, bindChannel: vi.fn(), unbindChannel: vi.fn() }));
vi.mock('../../hooks/projectListStore', async (actual) => ({
    ...(await actual<typeof import('../../hooks/projectListStore')>()),
    subscribeProjectList: (_client: unknown, _onChange: () => void, onEvent: (ev: ProjectEvent) => void, onReopen: () => void) => {
        m.emit = onEvent;
        m.reopen = onReopen;
        return m.leave;
    },
}));

import { RELOAD_DEBOUNCE_MS } from '../../hooks/projectListStore';
import { SAFETY_MS, useChannelBindings, withThread } from './useImBindings';

const binding = (over: Partial<ChannelBinding> = {}): ChannelBinding => ({
    id: 'cb1', platform: 'telegram', chat_id: 'tg:1', chat_title: 'Me', project_id: 'p1', thread_id: 't1',
    focus_title: 'Old', focus_seq: 3, created_at: '', updated_at: '', verbose: false, ...over,
});
const flush = () => act(() => vi.advanceTimersByTimeAsync(0));

beforeEach(() => {
    vi.useFakeTimers();
    m.list.mockResolvedValue([binding()]);
});
afterEach(() => {
    vi.useRealTimers();
    m.list.mockReset();
    m.leave.mockReset();
});

describe('useChannelBindings', () => {
    it('reads the list again when the stream says a binding changed, and never polls', async () => {
        const view = renderHook(() => useChannelBindings(true));
        await flush();
        expect(m.list).toHaveBeenCalledTimes(1);

        // An idle minute: no request (the old hook read every 15 s).
        await act(() => vi.advanceTimersByTimeAsync(60_000));
        expect(m.list).toHaveBeenCalledTimes(1);

        m.list.mockResolvedValue([]);
        act(() => m.emit?.({ type: 'channel_bindings', project_id: '', data: null }));
        await act(() => vi.advanceTimersByTimeAsync(RELOAD_DEBOUNCE_MS));
        expect(m.list).toHaveBeenCalledTimes(2);
        expect(view.result.current.bindings).toEqual([]);
        view.unmount();
        expect(m.leave).toHaveBeenCalledTimes(1);
    });

    it('updates a bound thread\'s title from its thread event without a request', async () => {
        const view = renderHook(() => useChannelBindings(true));
        await flush();
        act(() => m.emit?.({ type: 'thread', project_id: 'p1', data: { id: 't1', title: 'New', seq: 3, agent: '' } }));
        expect(view.result.current.bindings?.[0].focus_title).toBe('New');
        expect(m.list).toHaveBeenCalledTimes(1);
    });

    it('resyncs after the stream reconnects, and on the slow safety poll', async () => {
        const view = renderHook(() => useChannelBindings(true));
        await flush();
        m.list.mockResolvedValue([binding({ id: 'cb2' })]);
        act(() => m.reopen?.());
        await flush();
        expect(m.list).toHaveBeenCalledTimes(2);
        expect(view.result.current.bindings?.[0].id).toBe('cb2');
        await act(() => vi.advanceTimersByTimeAsync(SAFETY_MS));
        expect(m.list).toHaveBeenCalledTimes(3);
    });

    it('reads again when a project changes (archiving a folder drops its waiting chats)', async () => {
        renderHook(() => useChannelBindings(true));
        await flush();
        act(() => m.emit?.({ type: 'project', project_id: 'f1', data: { id: 'f1', archived_at: '2026-12-01T00:00:00Z' } }));
        // A memory change names no project row.
        act(() => m.emit?.({ type: 'project', project_id: 'p1', data: { memory: 'notes.md' } }));
        await act(() => vi.advanceTimersByTimeAsync(RELOAD_DEBOUNCE_MS));
        expect(m.list).toHaveBeenCalledTimes(2);
    });
});

describe('withThread', () => {
    it('keeps the same list when no binding names the thread or nothing changed', () => {
        const list = [binding()];
        expect(withThread(list, { id: 'other', title: 'x', seq: 1, agent: '' })).toBe(list);
        expect(withThread(list, { id: 't1', title: 'Old', seq: 3, agent: '' })).toBe(list);
    });

    it('updates the explicit target of a folder session too', () => {
        const list = [binding({ thread_id: 't9', target_thread_id: 't1', target_title: 'Old', target_seq: 3 })];
        const next = withThread(list, { id: 't1', title: 'Renamed', seq: 3, agent: '' });
        expect(next[0].target_title).toBe('Renamed');
        expect(next[0].focus_title).toBe('Old');
    });
});
