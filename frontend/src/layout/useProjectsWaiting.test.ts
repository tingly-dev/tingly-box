import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ProjectsStreamEvent } from '@/services/projectsEvents';

const m = vi.hoisted(() => ({
    read: vi.fn(),
    leave: vi.fn(),
    emit: undefined as undefined | ((ev: ProjectsStreamEvent) => void),
    reopen: undefined as undefined | (() => void),
}));
vi.mock('@/services/projectsList', async (actual) => ({
    ...(await actual<typeof import('@/services/projectsList')>()),
    waitingByProject: m.read,
}));
vi.mock('@/services/projectsEvents', () => ({
    subscribeProjectsEvents: (onEvent: (ev: ProjectsStreamEvent) => void, onReopen: () => void) => {
        m.emit = onEvent;
        m.reopen = onReopen;
        return m.leave;
    },
}));

import { PROJECTS_CHANGED_EVENT } from '@/services/projectsApi';
import { announceProjectsList, noteProjectsNews, projectsNews, resetProjectsList } from '@/services/projectsList';
import { RELOAD_DEBOUNCE_MS, SAFETY_CHECK_MS, SAFETY_MS, useProjectsWaiting } from './useProjectsWaiting';

const thread = (project_id: string, waiting: number, failed = 0): ProjectsStreamEvent => ({ type: 'thread', project_id, data: {}, threads: { waiting, failed } });
const flush = () => act(() => vi.advanceTimersByTimeAsync(0));

beforeEach(() => {
    vi.useFakeTimers();
    resetProjectsList();
    m.read.mockResolvedValue(new Map([['p1', 0], ['f1', 0]]));
});
afterEach(() => {
    vi.useRealTimers();
    m.read.mockReset();
    m.leave.mockReset();
});

describe('the rail dot', () => {
    it('follows thread events without reading the list again, and does not poll', async () => {
        const view = renderHook(() => useProjectsWaiting(true));
        await flush();
        expect(view.result.current).toBe(false);
        expect(m.read).toHaveBeenCalledTimes(1);

        act(() => m.emit?.(thread('f1', 1)));
        expect(view.result.current).toBe(true);
        act(() => m.emit?.(thread('f1', 0, 1)));
        expect(view.result.current, 'a failed thread waits on the user too').toBe(true);
        act(() => m.emit?.(thread('f1', 0)));
        expect(view.result.current).toBe(false);

        // An idle minute: no request (the old hook read every 30 s).
        await act(() => vi.advanceTimersByTimeAsync(60_000));
        expect(m.read).toHaveBeenCalledTimes(1);
        view.unmount();
        expect(m.leave).toHaveBeenCalledTimes(1);
    });

    it('drops an archived project and reads the list for one it does not know', async () => {
        m.read.mockResolvedValue(new Map([['p1', 2]]));
        const view = renderHook(() => useProjectsWaiting(true));
        await flush();
        expect(view.result.current).toBe(true);

        act(() => m.emit?.({ type: 'project', project_id: 'p1', data: { id: 'p1', archived_at: '2026-12-01T00:00:00Z' } }));
        expect(view.result.current).toBe(false);

        m.read.mockResolvedValue(new Map([['p2', 1]]));
        act(() => m.emit?.(thread('p2', 1)));
        expect(m.read).toHaveBeenCalledTimes(1);
        await act(() => vi.advanceTimersByTimeAsync(RELOAD_DEBOUNCE_MS));
        expect(m.read).toHaveBeenCalledTimes(2);
        expect(view.result.current).toBe(true);
    });

    it('reads the list again after the stream reconnects, so a missed event cannot leave it stale', async () => {
        const view = renderHook(() => useProjectsWaiting(true));
        await flush();
        m.read.mockResolvedValue(new Map([['p1', 1]]));
        act(() => m.reopen?.());
        await flush();
        expect(m.read).toHaveBeenCalledTimes(2);
        expect(view.result.current).toBe(true);
    });

    it('keeps a slow safety read and reads on a Projects page report', async () => {
        renderHook(() => useProjectsWaiting(true));
        await flush();
        await act(() => vi.advanceTimersByTimeAsync(SAFETY_MS + SAFETY_CHECK_MS));
        expect(m.read).toHaveBeenCalledTimes(2);
        act(() => { window.dispatchEvent(new Event(PROJECTS_CHANGED_EVENT)); });
        await act(() => vi.advanceTimersByTimeAsync(RELOAD_DEBOUNCE_MS));
        expect(m.read).toHaveBeenCalledTimes(3);
    });

    it('re-reads when an event lands while the first read is on its way', async () => {
        let answer!: (v: Map<string, number>) => void;
        m.read.mockReturnValueOnce(new Promise((r) => { answer = r; }));
        const view = renderHook(() => useProjectsWaiting(true));
        act(() => m.emit?.(thread('p1', 1)));
        await act(async () => answer(new Map([['p1', 0]])));
        expect(view.result.current).toBe(false);
        m.read.mockResolvedValue(new Map([['p1', 1]]));
        await act(() => vi.advanceTimersByTimeAsync(RELOAD_DEBOUNCE_MS));
        expect(view.result.current).toBe(true);
    });

    it('takes the Projects pages\' reads of the list instead of polling its own', async () => {
        const view = renderHook(() => useProjectsWaiting(true));
        await flush();
        expect(m.read).toHaveBeenCalledTimes(1);
        // The pages read the list every few minutes: the dot follows those reads and reads nothing itself.
        for (let i = 0; i < 3; i++) {
            await act(() => vi.advanceTimersByTimeAsync(SAFETY_MS - SAFETY_CHECK_MS));
            act(() => announceProjectsList({ projects: [{ id: 'p1', threads: { waiting: i % 2 } }] }, projectsNews()));
            expect(view.result.current).toBe(i % 2 === 1);
        }
        expect(m.read).toHaveBeenCalledTimes(1);
    });

    it('ignores a page\'s read that started before a frame the dot applied', async () => {
        const view = renderHook(() => useProjectsWaiting(true));
        await flush();
        const before = projectsNews();
        // The stream bumps the news count before it hands a frame on.
        noteProjectsNews();
        act(() => m.emit?.(thread('p1', 1)));
        expect(view.result.current).toBe(true);
        act(() => announceProjectsList({ projects: [{ id: 'p1', threads: { waiting: 0 } }] }, before));
        expect(view.result.current, 'that answer is older than the frame').toBe(true);
    });

    it('does nothing when Projects is off', async () => {
        const view = renderHook(() => useProjectsWaiting(false));
        await flush();
        expect(m.read).not.toHaveBeenCalled();
        expect(view.result.current).toBe(false);
    });
});
